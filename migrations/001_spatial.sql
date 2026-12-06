-- PinLens Spatial Schema (PostgreSQL 17)
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE blueprint (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  title TEXT NOT NULL,
  image_path TEXT NOT NULL,
  width_px INT NOT NULL CHECK (width_px > 0),
  height_px INT NOT NULL CHECK (height_px > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE spatial_pin (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  blueprint_id UUID NOT NULL REFERENCES blueprint(id) ON DELETE CASCADE,
  label TEXT NOT NULL,
  norm_x DOUBLE PRECISION NOT NULL CHECK (norm_x >= 0 AND norm_x <= 1),
  norm_y DOUBLE PRECISION NOT NULL CHECK (norm_y >= 0 AND norm_y <= 1),
  category TEXT NOT NULL DEFAULT 'general'
);

CREATE TABLE photo_capture (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  pin_id UUID NOT NULL REFERENCES spatial_pin(id) ON DELETE CASCADE,
  file_path TEXT NOT NULL,
  thumb_path TEXT NOT NULL,
  captured_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  notes TEXT NOT NULL DEFAULT ''
);
