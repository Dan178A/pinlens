// Package model contiene las entidades que comparten la API, el almacenamiento y
// la ingesta de PinLens.
package model

import "time"

// Blueprint es el plano base sobre el que se anclan los pines.
//
// WidthPx y HeightPx son las dimensiones intrínsecas del plano (en píxeles de la
// imagen original o del lienzo sintético). Nunca determinan la posición de un pin:
// las posiciones se guardan normalizadas en Pin.
type Blueprint struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	ImagePath string    `json:"image_path"`
	WidthPx   int       `json:"width_px"`
	HeightPx  int       `json:"height_px"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Pin es un punto de interés anclado a un plano.
//
// NormX y NormY son fracciones del ancho y del alto del plano, siempre en 0.0..1.0.
// El origen (0,0) es la esquina superior izquierda del plano, como en pantalla.
type Pin struct {
	ID          string    `json:"id"`
	BlueprintID string    `json:"blueprint_id"`
	Label       string    `json:"label"`
	NormX       float64   `json:"norm_x"`
	NormY       float64   `json:"norm_y"`
	Category    string    `json:"category"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Capture es una fotografía asociada a un pin.
//
// Las capturas son inmutables y de solo adjuntar: cada foto nueva de un pin crea
// una fila nueva con su propia CapturedAt, lo que permite comparar antes/después.
// Seq desempata capturas con la misma CapturedAt conservando el orden de ingesta.
type Capture struct {
	ID            string         `json:"id"`
	PinID         string         `json:"pin_id"`
	BlueprintID   string         `json:"blueprint_id"`
	FilePath      string         `json:"file_path"`
	ThumbPath     string         `json:"thumb_path"`
	ThumbWebPPath string         `json:"thumb_webp_path"`
	ThumbWidth    int            `json:"thumb_width"`
	ThumbHeight   int            `json:"thumb_height"`
	WidthPx       *int           `json:"width_px"`
	HeightPx      *int           `json:"height_px"`
	CapturedAt    time.Time      `json:"captured_at"`
	Notes         string         `json:"notes"`
	Source        string         `json:"source"`
	Orientation   int            `json:"orientation"`
	Latitude      *float64       `json:"latitude"`
	Longitude     *float64       `json:"longitude"`
	Exif          map[string]any `json:"exif"`
	Seq           int64          `json:"seq"`
	CreatedAt     time.Time      `json:"created_at"`
}
