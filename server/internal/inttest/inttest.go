// Package inttest prepara las pruebas de integración que se ejecutan contra un
// PostgreSQL real. Solo lo importan archivos _test.go.
//
// Las pruebas usan dos variables de entorno, documentadas en .env.example:
//
//   - TEST_DATABASE_ADMIN_URL: usuario con permisos DDL; aplica las migraciones.
//   - TEST_DATABASE_APP_URL:   usuario de la aplicación; es la conexión que se prueba.
//
// Si alguna falta, la prueba se omite de forma visible con t.Skip. Para que corran,
// define ambas variables (o crea un .env en la raíz del repositorio a partir de
// .env.example y levanta `docker compose up -d`).
package inttest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/local/pinlens-server/internal/config"
	"github.com/local/pinlens-server/internal/db"
)

const (
	// AdminURLVar es la variable con la URL del usuario que aplica las migraciones.
	AdminURLVar = "TEST_DATABASE_ADMIN_URL"
	// AppURLVar es la variable con la URL del usuario de la aplicación.
	AppURLVar = "TEST_DATABASE_APP_URL"
)

// loadDotEnv busca un .env en la raíz del repositorio o en el directorio actual. Las
// variables ya exportadas en el entorno tienen prioridad, como exige CI.
func loadDotEnv() {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	dir := cwd
	for range 6 {
		if _, err := os.Stat(filepath.Join(dir, ".env")); err == nil {
			_, _ = config.LoadDotEnv(filepath.Join(dir, ".env"))
			return
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
}

// URLs devuelve las dos URLs de prueba. El booleano indica si están las dos definidas.
func URLs() (admin, app string, ok bool) {
	loadDotEnv()
	admin = os.Getenv(AdminURLVar)
	app = os.Getenv(AppURLVar)
	return admin, app, admin != "" && app != ""
}

// IsSameRole informa si las dos URLs apuntan a la misma base de datos con el mismo
// usuario, situación habitual en desarrollo local y en la que no tiene sentido probar
// la separación de privilegios entre el migrador y la aplicación.
func IsSameRole() bool {
	admin, app, _ := URLs()
	a1, err1 := pgx.ParseConfig(admin)
	a2, err2 := pgx.ParseConfig(app)
	return err1 == nil && err2 == nil && a1.User == a2.User && a1.Database == a2.Database &&
		a1.Host == a2.Host && a1.Port == a2.Port
}

// MigrationsDir localiza el directorio migrations/ subiendo desde el directorio actual.
func MigrationsDir(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("leyendo el directorio actual: %v", err)
	}
	for {
		candidate := filepath.Join(dir, "migrations")
		if _, err := os.Stat(filepath.Join(candidate, "001_spatial.sql")); err == nil {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no se encontró el directorio migrations/")
		}
		dir = parent
	}
}

// Migrate aplica las migraciones con la URL de administrador o hace t.Skip si las
// variables no están definidas.
func Migrate(t testing.TB) {
	t.Helper()
	admin, _, ok := URLs()
	if !ok {
		t.Skipf("prueba de integración omitida: define %s y %s para ejecutarla contra PostgreSQL", AdminURLVar, AppURLVar)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := db.Migrate(ctx, admin, MigrationsDir(t)); err != nil {
		t.Fatalf("aplicando migraciones: %v", err)
	}
}

// Setup aplica las migraciones y devuelve un pool conectado con la URL de la
// aplicación, cerrado al terminar la prueba. Omite la prueba si falta alguna URL.
func Setup(t testing.TB) *pgxpool.Pool {
	t.Helper()
	_, app, ok := URLs()
	if !ok {
		t.Skipf("prueba de integración omitida: define %s y %s para ejecutarla contra PostgreSQL", AdminURLVar, AppURLVar)
	}
	Migrate(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, app, 8)
	if err != nil {
		t.Fatalf("abriendo la conexión de la aplicación: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// ExecPool abre una conexión directa con la URL de administrador para las pruebas
// que necesitan SQL crudo (violación de restricciones, privilegios). Omite la prueba
// si falta alguna URL.
func ExecPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	admin, _, ok := URLs()
	if !ok {
		t.Skipf("prueba de integración omitida: define %s y %s para ejecutarla contra PostgreSQL", AdminURLVar, AppURLVar)
	}
	Migrate(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, admin, 4)
	if err != nil {
		t.Fatalf("abriendo la conexión de administrador: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// IsSQLState informa si el error es un error de PostgreSQL con el código SQLSTATE dado.
func IsSQLState(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
