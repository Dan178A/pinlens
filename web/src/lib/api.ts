// Cliente tipado de la API REST de PinLens.

import type { Blueprint, Capture, Pin } from "./types";

const configured = process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8186";

/** URL base de la API, sin barra final. */
export const API_URL = configured.replace(/\/+$/, "");

/** Construye la URL pública de un archivo servido por /media. */
export function mediaUrl(relativePath: string | null | undefined): string {
  if (!relativePath) return "";
  return `${API_URL}/media/${relativePath.replace(/^\/+/, "")}`;
}

/** URL del WebSocket de eventos en vivo. */
export function websocketUrl(): string {
  return `${API_URL.replace(/^http/, "ws")}/ws`;
}

interface ApiErrorBody {
  error?: string;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${API_URL}${path}`, {
    ...init,
    headers: {
      ...(init?.body instanceof FormData ? {} : { "Content-Type": "application/json" }),
      ...init?.headers,
    },
  });
  if (!response.ok) {
    let message = `HTTP ${response.status}`;
    try {
      const body = (await response.json()) as ApiErrorBody;
      if (body?.error) message = body.error;
    } catch {
      // La respuesta de error no era JSON; se conserva el código HTTP.
    }
    throw new Error(message);
  }
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

export function listBlueprints(): Promise<Blueprint[]> {
  return request<Blueprint[]>("/api/blueprints");
}

export function createBlueprint(input: {
  title: string;
  width_px: number;
  height_px: number;
  image_path?: string;
}): Promise<Blueprint> {
  return request<Blueprint>("/api/blueprints", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function updateBlueprint(
  id: string,
  patch: Partial<Pick<Blueprint, "title" | "image_path" | "width_px" | "height_px">>,
): Promise<Blueprint> {
  return request<Blueprint>(`/api/blueprints/${id}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
}

export function deleteBlueprint(id: string): Promise<void> {
  return request<void>(`/api/blueprints/${id}`, { method: "DELETE" });
}

export function listPins(blueprintId: string): Promise<Pin[]> {
  return request<Pin[]>(`/api/blueprints/${blueprintId}/pins`);
}

export function createPin(
  blueprintId: string,
  input: { label: string; norm_x: number; norm_y: number; category?: string },
): Promise<Pin> {
  return request<Pin>(`/api/blueprints/${blueprintId}/pins`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function updatePin(
  id: string,
  patch: Partial<Pick<Pin, "label" | "norm_x" | "norm_y" | "category">>,
): Promise<Pin> {
  return request<Pin>(`/api/pins/${id}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
}

export function deletePin(id: string): Promise<void> {
  return request<void>(`/api/pins/${id}`, { method: "DELETE" });
}

export function listCaptures(pinId: string): Promise<Capture[]> {
  return request<Capture[]>(`/api/pins/${pinId}/captures`);
}

/*/** Sube una foto como multipart; la API responde 202 y el resultado llega por WS. */
export function uploadCapture(pinId: string, file: File): Promise<{ status: string }> {
  const form = new FormData();
  form.append("photo", file);
  return request<{ status: string }>(`/api/pins/${pinId}/captures`, {
    method: "POST",
    body: form,
  });
}

export function getCapture(id: string): Promise<Capture> {
  return request<Capture>(`/api/captures/${id}`);
}
