// Command migrate aplica a una base de datos PostgreSQL los archivos *.sql de un
// directorio de migraciones y registra cada uno en schema_migration.
//
// Se ejecuta desde server/:
//
//	go run ./cmd/migrate [-dir ../migrations] [-url URL_DE_ADMINISTRADOR]
//
// La URL de conexión se toma de -url o, si se omite, de ADMIN_DATABASE_URL y después
// de DATABASE_URL (el archivo .env de la raíz del repositorio se carga si existe).
// El comando termina con código de salida distinto de cero si alguna migración falla,
// para que un despliegue pueda detenerse antes de arrancar el servidor.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/local/pinlens-server/internal/config"
	"github.com/local/pinlens-server/internal/db"
)

func main() {
	dir := flag.String("dir", "../migrations", "directorio con los archivos *.sql a aplicar")
	urlFlag := flag.String("url", "", "URL de conexión del usuario con permisos DDL")
	flag.Parse()
	if err := run(*dir, *urlFlag); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(dir, url string) error {
	if _, err := config.LoadDotEnv(".env", "../.env"); err != nil {
		return fmt.Errorf("leyendo .env: %w", err)
	}
	if url == "" {
		url = os.Getenv("ADMIN_DATABASE_URL")
	}
	if url == "" {
		url = os.Getenv("DATABASE_URL")
	}
	if url == "" {
		return fmt.Errorf("no hay URL de conexión: usa -url o define ADMIN_DATABASE_URL / DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	applied, err := db.Migrate(ctx, url, dir)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		fmt.Println("sin migraciones pendientes")
		return nil
	}
	for _, m := range applied {
		state := "aplicada"
		if m.Reapplied {
			state = "reaplicada"
		}
		fmt.Printf("%-12s %s\n", state, m.Filename)
	}
	return nil
}
