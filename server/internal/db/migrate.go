package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Migration describe el resultado de aplicar (o revalidar) un archivo de migración.
type Migration struct {
	Filename  string
	Reapplied bool // true si el archivo ya estaba registrado y su contenido cambió
}

// advisoryLockKey identifica el candado de PostgreSQL que serializa los migradores.
const advisoryLockKey = 47_411_829

// Migrate aplica en orden alfabético los archivos *.sql de dir usando una conexión con
// permisos DDL (adminURL) y registra cada uno en schema_migration.
//
// Los archivos deben contener DDL idempotente: si un archivo ya registrado cambió de
// contenido (nuevo checksum) se reaplica en lugar de fallar. Los archivos sin cambios se
// omiten. Devuelve la lista de archivos aplicados en esta llamada.
func Migrate(ctx context.Context, adminURL, dir string) ([]Migration, error) {
	files, err := migrationFiles(dir)
	if err != nil {
		return nil, err
	}

	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return nil, fmt.Errorf("URL de administrador inválida: %w", err)
	}
	// El protocolo simple permite ejecutar varias sentencias en una sola llamada.
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("conectando como administrador de migraciones: %w", err)
	}
	defer conn.Close(ctx)

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, advisoryLockKey); err != nil {
		return nil, fmt.Errorf("obteniendo el candado de migraciones: %w", err)
	}
	defer func(ctx context.Context) {
		_, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, advisoryLockKey)
	}(context.WithoutCancel(ctx))

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migration (
		filename  TEXT PRIMARY KEY,
		checksum  TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		return nil, fmt.Errorf("creando schema_migration: %w", err)
	}

	applied := make([]Migration, 0, len(files))
	for _, path := range files {
		name := filepath.Base(path)
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("leyendo %s: %w", name, err)
		}
		if len(bytes.TrimSpace(content)) == 0 {
			continue
		}
		// El contenido se normaliza a LF para que el checksum no dependa de si Git
		// convirtió los finales de línea al extraer el archivo (CRLF en Windows).
		content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
		sum := checksum(content)

		var known string
		err = conn.QueryRow(ctx, `SELECT checksum FROM schema_migration WHERE filename = $1`, name).Scan(&known)
		reapplied := false
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return nil, fmt.Errorf("consultando schema_migration: %w", err)
		case known == sum:
			continue // ya aplicado y sin cambios
		default:
			reapplied = true
			fmt.Fprintf(os.Stderr, "aviso: la migración %s cambió de contenido y se reaplica (debe ser idempotente)\n", name)
		}

		if err := applyFile(ctx, conn, name, content, sum); err != nil {
			return nil, err
		}
		applied = append(applied, Migration{Filename: name, Reapplied: reapplied})
	}
	return applied, nil
}

func applyFile(ctx context.Context, conn *pgx.Conn, name string, content []byte, sum string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("iniciando la transacción de %s: %w", name, err)
	}
	defer func(ctx context.Context) { _ = tx.Rollback(ctx) }(context.WithoutCancel(ctx))

	if _, err := tx.Exec(ctx, string(content)); err != nil {
		return fmt.Errorf("aplicando %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migration (filename, checksum) VALUES ($1, $2)
		ON CONFLICT (filename) DO UPDATE SET checksum = EXCLUDED.checksum, applied_at = now()`, name, sum); err != nil {
		return fmt.Errorf("registrando %s: %w", name, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("confirmando %s: %w", name, err)
	}
	return nil
}

func migrationFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("leyendo el directorio de migraciones %s: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".sql") {
			continue
		}
		files = append(files, filepath.Join(dir, e.Name()))
	}
	sort.Strings(files)
	return files, nil
}

func checksum(content []byte) string {
	h := sha256.Sum256(content)
	return hex.EncodeToString(h[:])
}
