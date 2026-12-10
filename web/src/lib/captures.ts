// Utilidades puras sobre el historial de capturas de un pin.

import type { Capture } from "./types";

/**
 * Compara dos capturas por captured_at ascendente. Las capturas con la misma fecha
 * se ordenan por seq, que refleja el orden de ingesta. Las fechas inválidas van al
 * final para no romper la línea de tiempo.
 */
export function compareCaptures(a: Capture, b: Capture): number {
  const ta = Date.parse(a.captured_at);
  const tb = Date.parse(b.captured_at);
  const aValid = Number.isFinite(ta);
  const bValid = Number.isFinite(tb);
  if (!aValid && !bValid) return a.seq - b.seq;
  if (!aValid) return 1;
  if (!bValid) return -1;
  if (ta !== tb) return ta - tb;
  return a.seq - b.seq;
}

/** Devuelve una copia ordenada de más antigua a más reciente (no muta la entrada). */
export function sortCapturesByDate(captures: Capture[]): Capture[] {
  return [...captures].sort(compareCaptures);
}

/** Devuelve una copia ordenada de más reciente a más antigua (no muta la entrada). */
export function sortCapturesNewestFirst(captures: Capture[]): Capture[] {
  return [...captures].sort((a, b) => compareCaptures(b, a));
}

/**
 * Elige el par por defecto para el visor comparativo: la captura más antigua y la
 * más reciente. Con una sola captura, las dos posiciones apuntan a ella.
 */
export function defaultComparisonPair(captures: Capture[]): [Capture | null, Capture | null] {
  if (captures.length === 0) return [null, null];
  const sorted = sortCapturesByDate(captures);
  return [sorted[0], sorted[sorted.length - 1]];
}

/** Busca una captura por id. */
export function findCapture(captures: Capture[], id: string | null): Capture | null {
  if (!id) return null;
  return captures.find((c) => c.id === id) ?? null;
}

/**
 * Formatea captured_at para mostrarla en la interfaz. Se fija UTC para que el
 * resultado no dependa de la zona horaria del navegador (y sea estable en pruebas).
 */
export function formatCapturedAt(iso: string): string {
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "fecha desconocida";
  return new Intl.DateTimeFormat("es-ES", {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone: "UTC",
  }).format(date);
}

/** Etiqueta corta de fecha (día/mes/año) para listas y selectores. */
export function formatCapturedDate(iso: string): string {
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "fecha desconocida";
  return new Intl.DateTimeFormat("es-ES", {
    dateStyle: "medium",
    timeZone: "UTC",
  }).format(date);
}
