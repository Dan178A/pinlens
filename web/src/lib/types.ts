// Tipos compartidos entre la API, el canvas y los paneles de la interfaz.

export interface Blueprint {
  id: string;
  title: string;
  image_path: string;
  width_px: number;
  height_px: number;
  created_at: string;
  updated_at: string;
}

export interface Pin {
  id: string;
  blueprint_id: string;
  label: string;
  norm_x: number;
  norm_y: number;
  category: string;
  created_at: string;
  updated_at: string;
}

export interface Capture {
  id: string;
  pin_id: string;
  blueprint_id: string;
  file_path: string;
  thumb_path: string;
  thumb_webp_path: string;
  thumb_width: number;
  thumb_height: number;
  width_px: number | null;
  height_px: number | null;
  captured_at: string;
  notes: string;
  source: "upload" | "watch";
  orientation: number;
  latitude: number | null;
  longitude: number | null;
  exif: Record<string, unknown>;
  seq: number;
  created_at: string;
}

export interface LiveEvent {
  type: string;
  data?: unknown;
}

export interface PhotoReadyData {
  capture: Capture;
  file_url: string;
  thumb_url: string;
  webp_url: string;
}

export interface PhotoFailedData {
  pin_id?: string;
  file?: string;
  original_name?: string;
  error?: string;
}
