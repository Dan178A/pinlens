package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/local/pinlens-server/internal/model"
)

// Postgres persiste las entidades en PostgreSQL a través de un pool de pgx.
type Postgres struct {
	pool *pgxpool.Pool
}

// NewPostgres envuelve un pool abierto con db.Open.
func NewPostgres(pool *pgxpool.Pool) *Postgres {
	return &Postgres{pool: pool}
}

// Close libera el pool subyacente.
func (s *Postgres) Close() { s.pool.Close() }

// Ping comprueba la conexión a la base de datos.
func (s *Postgres) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// errDB traduce los errores de PostgreSQL al vocabulario del contrato del almacén.
// ErrNotFound se envuelve con %w para que errors.Is siga funcionando.
func errDB(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23503": // violación de clave foránea: la entidad referenciada no existe
			return fmt.Errorf("%s: %w (clave foránea %s)", op, ErrNotFound, pgErr.ConstraintName)
		case "23505": // violación de unicidad
			return fmt.Errorf("%s: ya existe un elemento con el mismo identificador (%s)", op, pgErr.ConstraintName)
		case "23514": // violación de CHECK, p. ej. coordenada normalizada fuera de 0..1
			return fmt.Errorf("%s: valor fuera del rango permitido (%s)", op, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

// ---------------------------------------------------------------------------
// Planos
// ---------------------------------------------------------------------------

const blueprintCols = `id::text, title, image_path, width_px, height_px, created_at, updated_at`

func scanBlueprint(row pgx.Row) (*model.Blueprint, error) {
	var b model.Blueprint
	if err := row.Scan(&b.ID, &b.Title, &b.ImagePath, &b.WidthPx, &b.HeightPx, &b.CreatedAt, &b.UpdatedAt); err != nil {
		return nil, err
	}
	return &b, nil
}

// CreateBlueprint inserta un plano.
func (s *Postgres) CreateBlueprint(ctx context.Context, in NewBlueprint) (*model.Blueprint, error) {
	const op = "creando plano"
	row := s.pool.QueryRow(ctx, `INSERT INTO blueprint (title, image_path, width_px, height_px)
		VALUES ($1, $2, $3, $4) RETURNING `+blueprintCols,
		in.Title, in.ImagePath, in.WidthPx, in.HeightPx)
	b, err := scanBlueprint(row)
	if err != nil {
		return nil, errDB(op, err)
	}
	return b, nil
}

// ListBlueprints devuelve los planos, el más reciente primero.
func (s *Postgres) ListBlueprints(ctx context.Context) ([]model.Blueprint, error) {
	const op = "listando planos"
	rows, err := s.pool.Query(ctx, `SELECT `+blueprintCols+` FROM blueprint ORDER BY created_at DESC, title`)
	if err != nil {
		return nil, errDB(op, err)
	}
	defer rows.Close()
	out := make([]model.Blueprint, 0)
	for rows.Next() {
		b, err := scanBlueprint(rows)
		if err != nil {
			return nil, errDB(op, err)
		}
		out = append(out, *b)
	}
	return out, errDB(op, rows.Err())
}

// GetBlueprint devuelve un plano por su id.
func (s *Postgres) GetBlueprint(ctx context.Context, id string) (*model.Blueprint, error) {
	const op = "leyendo plano"
	b, err := scanBlueprint(s.pool.QueryRow(ctx, `SELECT `+blueprintCols+` FROM blueprint WHERE id = $1::uuid`, id))
	if err != nil {
		return nil, errDB(op, err)
	}
	return b, nil
}

// UpdateBlueprint modifica un plano; los campos nil dejan el valor actual.
func (s *Postgres) UpdateBlueprint(ctx context.Context, id string, in BlueprintPatch) (*model.Blueprint, error) {
	const op = "actualizando plano"
	row := s.pool.QueryRow(ctx, `UPDATE blueprint SET
		title      = COALESCE($2, title),
		image_path = COALESCE($3, image_path),
		width_px   = COALESCE($4, width_px),
		height_px  = COALESCE($5, height_px)
		WHERE id = $1::uuid RETURNING `+blueprintCols,
		id, in.Title, in.ImagePath, in.WidthPx, in.HeightPx)
	b, err := scanBlueprint(row)
	if err != nil {
		return nil, errDB(op, err)
	}
	return b, nil
}

// DeleteBlueprint elimina un plano y, en cascada, sus pines y capturas.
func (s *Postgres) DeleteBlueprint(ctx context.Context, id string) error {
	const op = "eliminando plano"
	tag, err := s.pool.Exec(ctx, `DELETE FROM blueprint WHERE id = $1::uuid`, id)
	if err != nil {
		return errDB(op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Pines
// ---------------------------------------------------------------------------

const pinCols = `id::text, blueprint_id::text, label, norm_x, norm_y, category, created_at, updated_at`

func scanPin(row pgx.Row) (*model.Pin, error) {
	var p model.Pin
	if err := row.Scan(&p.ID, &p.BlueprintID, &p.Label, &p.NormX, &p.NormY, &p.Category, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	return &p, nil
}

// CreatePin inserta un pin en coordenadas normalizadas. Devuelve ErrNotFound si el
// plano no existe; la base de datos rechaza además las coordenadas fuera de 0..1.
func (s *Postgres) CreatePin(ctx context.Context, in NewPin) (*model.Pin, error) {
	const op = "creando pin"
	if in.Category == "" {
		in.Category = "general"
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO spatial_pin (blueprint_id, label, norm_x, norm_y, category)
		VALUES ($1::uuid, $2, $3, $4, $5) RETURNING `+pinCols,
		in.BlueprintID, in.Label, in.NormX, in.NormY, in.Category)
	p, err := scanPin(row)
	if err != nil {
		return nil, errDB(op, err)
	}
	return p, nil
}

// ListPins devuelve los pines de un plano ordenados por su creación, que es el orden
// natural del recorrido entre puntos.
func (s *Postgres) ListPins(ctx context.Context, blueprintID string) ([]model.Pin, error) {
	const op = "listando pines"
	rows, err := s.pool.Query(ctx, `SELECT `+pinCols+` FROM spatial_pin
		WHERE blueprint_id = $1::uuid ORDER BY created_at, id`, blueprintID)
	if err != nil {
		return nil, errDB(op, err)
	}
	defer rows.Close()
	out := make([]model.Pin, 0)
	for rows.Next() {
		p, err := scanPin(rows)
		if err != nil {
			return nil, errDB(op, err)
		}
		out = append(out, *p)
	}
	return out, errDB(op, rows.Err())
}

// GetPin devuelve un pin por su id.
func (s *Postgres) GetPin(ctx context.Context, id string) (*model.Pin, error) {
	const op = "leyendo pin"
	p, err := scanPin(s.pool.QueryRow(ctx, `SELECT `+pinCols+` FROM spatial_pin WHERE id = $1::uuid`, id))
	if err != nil {
		return nil, errDB(op, err)
	}
	return p, nil
}

// UpdatePin modifica un pin; los campos nil dejan el valor actual.
func (s *Postgres) UpdatePin(ctx context.Context, id string, in PinPatch) (*model.Pin, error) {
	const op = "actualizando pin"
	row := s.pool.QueryRow(ctx, `UPDATE spatial_pin SET
		label    = COALESCE($2, label),
		norm_x   = COALESCE($3, norm_x),
		norm_y   = COALESCE($4, norm_y),
		category = COALESCE($5, category)
		WHERE id = $1::uuid RETURNING `+pinCols,
		id, in.Label, in.NormX, in.NormY, in.Category)
	p, err := scanPin(row)
	if err != nil {
		return nil, errDB(op, err)
	}
	return p, nil
}

// DeletePin elimina un pin y, en cascada, todas sus capturas.
func (s *Postgres) DeletePin(ctx context.Context, id string) error {
	const op = "eliminando pin"
	tag, err := s.pool.Exec(ctx, `DELETE FROM spatial_pin WHERE id = $1::uuid`, id)
	if err != nil {
		return errDB(op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Capturas (solo adjuntar)
// ---------------------------------------------------------------------------

// captureCols son las columnas de lectura de una captura. Requiere que la consulta
// use los alias c (photo_capture) y p (spatial_pin).
const captureCols = `c.id::text, c.pin_id::text, p.blueprint_id::text, c.file_path, c.thumb_path,
	c.thumb_webp_path, c.thumb_width, c.thumb_height, c.width_px, c.height_px, c.captured_at, c.notes,
	c.source, c.orientation, c.latitude, c.longitude, c.exif, c.seq, c.created_at`

func scanCapture(row pgx.Row) (*model.Capture, error) {
	var c model.Capture
	var exifRaw []byte
	err := row.Scan(&c.ID, &c.PinID, &c.BlueprintID, &c.FilePath, &c.ThumbPath, &c.ThumbWebPPath,
		&c.ThumbWidth, &c.ThumbHeight, &c.WidthPx, &c.HeightPx, &c.CapturedAt, &c.Notes, &c.Source,
		&c.Orientation, &c.Latitude, &c.Longitude, &exifRaw, &c.Seq, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	c.Exif = map[string]any{}
	if len(exifRaw) > 0 {
		// La columna es JSONB NOT NULL DEFAULT '{}': un valor mal formado no es posible,
		// pero un objeto de forma distinta a la esperada no debe descartar la captura.
		_ = json.Unmarshal(exifRaw, &c.Exif)
	}
	return &c, nil
}

// AddCapture inserta siempre una fila nueva en el historial del pin. El INSERT parte
// del pin (INSERT ... SELECT), así que un pin inexistente no crea nada y devuelve
// ErrNotFound; una captura existente nunca se sobrescribe.
func (s *Postgres) AddCapture(ctx context.Context, in NewCapture) (*model.Capture, error) {
	const op = "agregando captura"
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	if in.Source == "" {
		in.Source = "upload"
	}
	if in.Orientation < 1 || in.Orientation > 8 {
		in.Orientation = 1
	}
	exif := []byte("{}")
	if in.Exif != nil {
		if b, err := json.Marshal(in.Exif); err == nil {
			exif = b
		}
	}
	row := s.pool.QueryRow(ctx, `WITH objetivo AS (
			SELECT id, blueprint_id FROM spatial_pin WHERE id = $2::uuid
		), nueva AS (
			INSERT INTO photo_capture (
				id, pin_id, file_path, thumb_path, thumb_webp_path, thumb_width, thumb_height,
				width_px, height_px, captured_at, notes, source, orientation, latitude, longitude, exif)
			SELECT $1::uuid, id, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16::jsonb
			FROM objetivo
			RETURNING id, pin_id, file_path, thumb_path, thumb_webp_path, thumb_width, thumb_height,
				width_px, height_px, captured_at, notes, source, orientation, latitude, longitude,
				exif, seq, created_at
		)
		SELECT n.id::text, n.pin_id::text, o.blueprint_id::text, n.file_path, n.thumb_path,
			n.thumb_webp_path, n.thumb_width, n.thumb_height, n.width_px, n.height_px, n.captured_at,
			n.notes, n.source, n.orientation, n.latitude, n.longitude, n.exif, n.seq, n.created_at
		FROM nueva n JOIN objetivo o ON o.id = n.pin_id`,
		in.ID, in.PinID, in.FilePath, in.ThumbPath, in.ThumbWebPPath, in.ThumbWidth, in.ThumbHeight,
		in.WidthPx, in.HeightPx, in.CapturedAt, in.Notes, in.Source, in.Orientation, in.Latitude,
		in.Longitude, exif)
	c, err := scanCapture(row)
	if err != nil {
		return nil, errDB(op, err)
	}
	return c, nil
}

// ListCaptures devuelve el historial de un pin en orden cronológico ascendente.
// Las capturas con la misma captured_at conservan el orden de ingesta (seq).
func (s *Postgres) ListCaptures(ctx context.Context, pinID string) ([]model.Capture, error) {
	const op = "listando capturas"
	rows, err := s.pool.Query(ctx, `SELECT `+captureCols+` FROM photo_capture c
		JOIN spatial_pin p ON p.id = c.pin_id
		WHERE c.pin_id = $1::uuid ORDER BY c.captured_at, c.seq`, pinID)
	if err != nil {
		return nil, errDB(op, err)
	}
	defer rows.Close()
	out := make([]model.Capture, 0)
	for rows.Next() {
		c, err := scanCapture(rows)
		if err != nil {
			return nil, errDB(op, err)
		}
		out = append(out, *c)
	}
	return out, errDB(op, rows.Err())
}

// GetCapture devuelve una captura por su id.
func (s *Postgres) GetCapture(ctx context.Context, id string) (*model.Capture, error) {
	const op = "leyendo captura"
	c, err := scanCapture(s.pool.QueryRow(ctx, `SELECT `+captureCols+` FROM photo_capture c
		JOIN spatial_pin p ON p.id = c.pin_id WHERE c.id = $1::uuid`, id))
	if err != nil {
		return nil, errDB(op, err)
	}
	return c, nil
}
