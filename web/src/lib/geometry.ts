// Lógica pura de transformación entre pantalla y coordenadas normalizadas.
//
// Convención: un pin se guarda como fracción (norm_x, norm_y) del ancho y alto del
// plano base, con origen en la esquina superior izquierda. El viewport describe cómo
// se dibuja ese plano en un contenedor CSS:
//
//   pantalla = offsetX + norm_x * baseWidth  * scale
//   pantalla = offsetY + norm_y * baseHeight * scale
//
// baseWidth/baseHeight son las dimensiones del plano ajustadas al contenedor con
// scale = 1; el zoom multiplica esa escala y el desplazamiento mueve el plano. Toda
// conversión usa estas mismas fórmulas, así que es correcta con cualquier zoom, pan o
// tamaño de contenedor.

export interface Point {
  x: number;
  y: number;
}

export interface NormalizedPoint {
  x: number;
  y: number;
}

export interface Viewport {
  containerWidth: number;
  containerHeight: number;
  baseWidth: number;
  baseHeight: number;
  scale: number;
  offsetX: number;
  offsetY: number;
}

export const MIN_SCALE = 0.25;
export const MAX_SCALE = 12;

/** Limita un valor a 0..1; los no finitos se convierten en 0. */
export function clamp01(value: number): number {
  if (!Number.isFinite(value)) return 0;
  if (value < 0) return 0;
  if (value > 1) return 1;
  return value;
}

/** Limita un punto normalizado a 0..1 en ambos ejes. */
export function clampNormalized(point: NormalizedPoint): NormalizedPoint {
  return { x: clamp01(point.x), y: clamp01(point.y) };
}

/**
 * Calcula el viewport inicial que encaja el plano dentro del contenedor conservando
 * su relación de aspecto. Si el contenedor aún no tiene tamaño, devuelve un viewport
 * neutro de 960x600.
 */
export function fitViewport(
  containerWidth: number,
  containerHeight: number,
  blueprintWidth: number,
  blueprintHeight: number,
): Viewport {
  const cw = containerWidth > 0 ? containerWidth : 960;
  const ch = containerHeight > 0 ? containerHeight : 600;
  const bw = blueprintWidth > 0 ? blueprintWidth : 1;
  const bh = blueprintHeight > 0 ? blueprintHeight : 1;
  const baseScale = Math.min(cw / bw, ch / bh);
  const baseWidth = bw * baseScale;
  const baseHeight = bh * baseScale;
  return {
    containerWidth: cw,
    containerHeight: ch,
    baseWidth,
    baseHeight,
    scale: 1,
    offsetX: (cw - baseWidth) / 2,
    offsetY: (ch - baseHeight) / 2,
  };
}

/** Convierte una coordenada normalizada a píxeles del contenedor. */
export function normalizedToScreen(point: NormalizedPoint, viewport: Viewport): Point {
  const { baseWidth, baseHeight, scale, offsetX, offsetY } = viewport;
  return {
    x: offsetX + point.x * baseWidth * scale,
    y: offsetY + point.y * baseHeight * scale,
  };
}

/**
 * Convierte un punto de pantalla a coordenada normalizada y lo limita a 0..1.
 * El clamp es explícito: quien necesite saber si el clic cayó fuera del plano puede
 * comparar el valor devuelto con la inversa sin límites (screenToNormalizedRaw).
 */
export function screenToNormalized(point: Point, viewport: Viewport): NormalizedPoint {
  return clampNormalized(screenToNormalizedRaw(point, viewport));
}

/** Convierte sin limitar el resultado a 0..1. */
export function screenToNormalizedRaw(point: Point, viewport: Viewport): NormalizedPoint {
  const { baseWidth, baseHeight, scale, offsetX, offsetY } = viewport;
  const denomX = baseWidth * scale;
  const denomY = baseHeight * scale;
  return {
    x: denomX === 0 ? 0 : (point.x - offsetX) / denomX,
    y: denomY === 0 ? 0 : (point.y - offsetY) / denomY,
  };
}

/** Indica si un punto de pantalla cae dentro del rectángulo dibujado del plano. */
export function isInsideBlueprint(point: Point, viewport: Viewport): boolean {
  const raw = screenToNormalizedRaw(point, viewport);
  return raw.x >= 0 && raw.x <= 1 && raw.y >= 0 && raw.y <= 1;
}

/**
 * Aplica zoom manteniendo fijo el punto de anclaje (habitualmente el cursor): la
 * coordenada normalizada bajo el ancla no cambia. El factor es multiplicativo.
 */
export function zoomAt(viewport: Viewport, factor: number, anchor: Point): Viewport {
  if (!Number.isFinite(factor) || factor <= 0) return viewport;
  const nextScale = Math.min(MAX_SCALE, Math.max(MIN_SCALE, viewport.scale * factor));
  if (nextScale === viewport.scale) return viewport;
  const raw = screenToNormalizedRaw(anchor, viewport);
  return {
    ...viewport,
    scale: nextScale,
    offsetX: anchor.x - raw.x * viewport.baseWidth * nextScale,
    offsetY: anchor.y - raw.y * viewport.baseHeight * nextScale,
  };
}

/** Desplaza el plano por un delta en píxeles de pantalla. */
export function panBy(viewport: Viewport, dx: number, dy: number): Viewport {
  if (!Number.isFinite(dx) || !Number.isFinite(dy)) return viewport;
  return { ...viewport, offsetX: viewport.offsetX + dx, offsetY: viewport.offsetY + dy };
}

/**
 * Interpolación lineal entre dos pines. t se limita a 0..1; t=0 devuelve a, t=1
 * devuelve b y t=0.5 el punto medio. El resultado queda dentro del plano porque los
 * extremos pertenecen a 0..1.
 */
export function interpolate(a: NormalizedPoint, b: NormalizedPoint, t: number): NormalizedPoint {
  const clampedT = clamp01(t);
  return {
    x: clamp01(a.x + (b.x - a.x) * clampedT),
    y: clamp01(a.y + (b.y - a.y) * clampedT),
  };
}

/** Distancia euclídea en píxeles (útil para distinguir clic de arrastre). */
export function screenDistance(a: Point, b: Point): number {
  return Math.hypot(a.x - b.x, a.y - b.y);
}
