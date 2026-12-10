-- PinLens: esquema espacial (PostgreSQL 17)
--
-- Este archivo lo aplican dos rutas equivalentes:
--   1) el contenedor de desarrollo, a través de docker-entrypoint-initdb.d (volumen vacío);
--   2) el migrador `go run ./cmd/migrate`, que registra los archivos aplicados en schema_migration.
-- Todo el DDL es idempotente (IF NOT EXISTS / OR REPLACE) para que ambas rutas puedan superponerse.
--
-- Reglas de negocio reflejadas en el esquema:
--   - Los pines se guardan en coordenadas normalizadas (norm_x, norm_y) en el rango 0.0..1.0
--     respecto al ancho/alto del plano base. Nunca en píxeles de pantalla.
--   - El historial de capturas es de solo adjuntar: cada foto de un pin es una fila nueva con su
--     propia captured_at. Las filas existentes de photo_capture no se pueden modificar.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Marca de tiempo de actualización gestionada por la base de datos.
CREATE OR REPLACE FUNCTION pinlens_touch_updated_at() RETURNS trigger AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Planos base. width_px/height_px son las dimensiones intrínsecas de la imagen del plano
-- (o del lienzo sintético) y sirven de referencia para la relación de aspecto; las
-- coordenadas de los pines se expresan como fracción de esas dimensiones.
CREATE TABLE IF NOT EXISTS blueprint (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  title TEXT NOT NULL,
  image_path TEXT NOT NULL DEFAULT '',
  width_px INT NOT NULL CHECK (width_px > 0),
  height_px INT NOT NULL CHECK (height_px > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

DROP TRIGGER IF EXISTS blueprint_touch_updated_at ON blueprint;
CREATE TRIGGER blueprint_touch_updated_at
  BEFORE UPDATE ON blueprint
  FOR EACH ROW EXECUTE FUNCTION pinlens_touch_updated_at();

-- Pines anclados al plano en coordenadas normalizadas.
CREATE TABLE IF NOT EXISTS spatial_pin (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  blueprint_id UUID NOT NULL REFERENCES blueprint(id) ON DELETE CASCADE,
  label TEXT NOT NULL,
  norm_x DOUBLE PRECISION NOT NULL
    CONSTRAINT spatial_pin_norm_x_range CHECK (norm_x >= 0 AND norm_x <= 1),
  norm_y DOUBLE PRECISION NOT NULL
    CONSTRAINT spatial_pin_norm_y_range CHECK (norm_y >= 0 AND norm_y <= 1),
  category TEXT NOT NULL DEFAULT 'general',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

DROP TRIGGER IF EXISTS spatial_pin_touch_updated_at ON spatial_pin;
CREATE TRIGGER spatial_pin_touch_updated_at
  BEFORE UPDATE ON spatial_pin
  FOR EACH ROW EXECUTE FUNCTION pinlens_touch_updated_at();

-- Capturas fotográficas: historial temporal de un pin.
-- captured_at proviene de la fecha EXIF (o del momento de ingesta si no existe) y nunca cambia.
-- seq es un contador monotónico que desempata capturas con la misma captured_at.
CREATE TABLE IF NOT EXISTS photo_capture (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  pin_id UUID NOT NULL REFERENCES spatial_pin(id) ON DELETE CASCADE,
  file_path TEXT NOT NULL,
  thumb_path TEXT NOT NULL DEFAULT '',
  captured_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  notes TEXT NOT NULL DEFAULT '',
  thumb_webp_path TEXT NOT NULL DEFAULT '',
  thumb_width INT NOT NULL DEFAULT 0 CHECK (thumb_width >= 0),
  thumb_height INT NOT NULL DEFAULT 0 CHECK (thumb_height >= 0),
  width_px INT CHECK (width_px IS NULL OR width_px > 0),
  height_px INT CHECK (height_px IS NULL OR height_px > 0),
  source TEXT NOT NULL DEFAULT 'upload' CHECK (source IN ('upload', 'watch')),
  orientation SMALLINT NOT NULL DEFAULT 1 CHECK (orientation BETWEEN 1 AND 8),
  latitude DOUBLE PRECISION CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
  longitude DOUBLE PRECISION CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180),
  exif JSONB NOT NULL DEFAULT '{}',
  seq BIGINT GENERATED ALWAYS AS IDENTITY (SEQUENCE NAME photo_capture_seq),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- El historial es inmutable: se agregan filas, nunca se actualizan.
CREATE OR REPLACE FUNCTION pinlens_forbid_capture_update() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'photo_capture es de solo adjuntar: las capturas no se pueden modificar (id=%)', OLD.id
    USING ERRCODE = 'P0001';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS photo_capture_immutable ON photo_capture;
CREATE TRIGGER photo_capture_immutable
  BEFORE UPDATE ON photo_capture
  FOR EACH ROW EXECUTE FUNCTION pinlens_forbid_capture_update();

-- Índices para los accesos más frecuentes.
CREATE INDEX IF NOT EXISTS spatial_pin_blueprint_idx ON spatial_pin (blueprint_id, created_at, id);
CREATE INDEX IF NOT EXISTS photo_capture_pin_time_idx ON photo_capture (pin_id, captured_at, seq);
CREATE INDEX IF NOT EXISTS photo_capture_captured_at_idx ON photo_capture (captured_at);
