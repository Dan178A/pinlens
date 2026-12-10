package store

import (
	"context"
	"strings"
	"testing"

	"github.com/local/pinlens-server/internal/db"
	"github.com/local/pinlens-server/internal/inttest"
)

// TestPostgresCapturesCannotBeUpdated verifica que la inmutabilidad del historial la
// impone la base de datos: cualquier UPDATE sobre photo_capture falla.
func TestPostgresCapturesCannotBeUpdated(t *testing.T) {
	pool := inttest.ExecPool(t)
	ctx := context.Background()
	s := NewPostgres(pool)
	pin := mkPin(t, s, mkBlueprint(t, s).ID)
	c := mustCapture(t, s, NewCapture{PinID: pin.ID, FilePath: "inmutable.jpg", Notes: "original"})

	_, err := pool.Exec(ctx, `UPDATE photo_capture SET notes = 'modificado', captured_at = now() WHERE id = $1::uuid`, c.ID)
	if err == nil {
		t.Fatalf("el UPDATE sobre photo_capture debería haber fallado")
	}
	if !strings.Contains(err.Error(), "solo adjuntar") {
		t.Fatalf("el error no es el del disparador de inmutabilidad: %v", err)
	}

	// El historial solo crece: agregar otra captura sí está permitido.
	mustCapture(t, s, NewCapture{PinID: pin.ID, FilePath: "posterior.jpg"})
	history, err := s.ListCaptures(ctx, pin.ID)
	if err != nil {
		t.Fatalf("ListCaptures: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("el historial tiene %d entradas, se esperaban 2", len(history))
	}
	again, err := s.GetCapture(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetCapture: %v", err)
	}
	if again.Notes != "original" {
		t.Fatalf("las notas cambiaron a %q pese a que el UPDATE falló", again.Notes)
	}
}

// TestMigrateIsIdempotent comprueba el migrador sobre PostgreSQL real: la primera
// llamada aplica (o revalida) los archivos y la segunda no tiene nada pendiente.
func TestMigrateIsIdempotent(t *testing.T) {
	admin, _, ok := inttest.URLs()
	if !ok {
		t.Skipf("prueba de integración omitida: define %s y %s para ejecutarla contra PostgreSQL",
			inttest.AdminURLVar, inttest.AppURLVar)
	}
	ctx := context.Background()
	dir := inttest.MigrationsDir(t)

	// Primera llamada: deja el esquema al día.
	if _, err := db.Migrate(ctx, admin, dir); err != nil {
		t.Fatalf("primera migración: %v", err)
	}
	// Segunda llamada: todo registrado, nada pendiente.
	applied, err := db.Migrate(ctx, admin, dir)
	if err != nil {
		t.Fatalf("segunda migración: %v", err)
	}
	if len(applied) != 0 {
		t.Fatalf("la segunda llamada reaplicó archivos sin cambios: %+v", applied)
	}
}

// TestAppConnectionCannotRunDDL comprueba la separación de privilegios cuando las
// URLs de prueba usan usuarios distintos: la aplicación solo puede leer y escribir
// datos, no alterar el esquema.
func TestAppConnectionCannotRunDDL(t *testing.T) {
	if inttest.IsSameRole() {
		t.Skipf("prueba omitida: %s y %s usan el mismo usuario; no hay separación de privilegios que comprobar",
			inttest.AdminURLVar, inttest.AppURLVar)
	}
	pool := inttest.Setup(t)
	_, err := pool.Exec(context.Background(), `CREATE TABLE no_permitida (id int)`)
	if !inttest.IsSQLState(err, "42501") {
		t.Fatalf("se esperaba «permiso denegado» (42501) al crear una tabla con la conexión de la aplicación, obtuvo %v", err)
	}
}
