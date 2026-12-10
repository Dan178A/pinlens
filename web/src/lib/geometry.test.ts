import { describe, expect, it } from "vitest";

import {
  clamp01,
  clampNormalized,
  fitViewport,
  interpolate,
  isInsideBlueprint,
  normalizedToScreen,
  panBy,
  screenToNormalized,
  screenToNormalizedRaw,
  zoomAt,
  type Viewport,
} from "./geometry";

function expectPointClose(actual: { x: number; y: number }, expected: { x: number; y: number }, digits = 6) {
  expect(actual.x).toBeCloseTo(expected.x, digits);
  expect(actual.y).toBeCloseTo(expected.y, digits);
}

describe("clamp01", () => {
  it("limita al rango 0..1 y neutraliza valores no finitos", () => {
    expect(clamp01(-3)).toBe(0);
    expect(clamp01(0)).toBe(0);
    expect(clamp01(0.42)).toBe(0.42);
    expect(clamp01(1)).toBe(1);
    expect(clamp01(7)).toBe(1);
    expect(clamp01(Number.NaN)).toBe(0);
    expect(clamp01(Number.POSITIVE_INFINITY)).toBe(0);
  });

  it("clampNormalized aplica el límite a ambos ejes sin mutar la entrada", () => {
    const input = { x: -1, y: 4 };
    expect(clampNormalized(input)).toEqual({ x: 0, y: 1 });
    expect(input).toEqual({ x: -1, y: 4 });
  });
});

describe("conversión pantalla ↔ normalizado", () => {
  it("hace ida y vuelta exacta bajo cualquier zoom, pan y tamaño", () => {
    const viewports: Viewport[] = [];
    const base = fitViewport(800, 600, 1600, 1200);
    viewports.push(base);
    viewports.push(zoomAt(base, 2.5, { x: 400, y: 300 }));
    viewports.push(panBy(zoomAt(base, 0.6, { x: 100, y: 50 }), -37, 82));
    viewports.push(fitViewport(1280, 400, 800, 1600));
    viewports.push(zoomAt(fitViewport(300, 900, 1000, 1000), 4, { x: 10, y: 850 }));

    const points = [
      { x: 0, y: 0 },
      { x: 1, y: 1 },
      { x: 0.3, y: 0.72 },
      { x: 0.999, y: 0.001 },
    ];
    for (const viewport of viewports) {
      for (const point of points) {
        const screen = normalizedToScreen(point, viewport);
        expectPointClose(screenToNormalized(screen, viewport), point);
      }
    }
  });

  it("la inversa sin límites permite detectar clics fuera del plano", () => {
    const viewport = fitViewport(800, 600, 1600, 1200);
    const outside = screenToNormalizedRaw({ x: -50, y: -20 }, viewport);
    expect(outside.x).toBeLessThan(0);
    expect(outside.y).toBeLessThan(0);
    expect(isInsideBlueprint({ x: -50, y: -20 }, viewport)).toBe(false);
    expect(screenToNormalized({ x: -50, y: -20 }, viewport)).toEqual({ x: 0, y: 0 });

    const farRight = normalizedToScreen({ x: 1, y: 1 }, viewport);
    expect(screenToNormalized({ x: farRight.x + 100, y: farRight.y + 100 }, viewport)).toEqual({ x: 1, y: 1 });
  });

  it("el zoom mantiene fija la coordenada normalizada bajo el ancla", () => {
    const viewport = fitViewport(1024, 768, 1600, 900);
    const anchor = { x: 640, y: 410 };
    const before = screenToNormalizedRaw(anchor, viewport);
    let zoomed = viewport;
    for (const factor of [1.2, 1.7, 0.5]) {
      zoomed = zoomAt(zoomed, factor, anchor);
      expectPointClose(screenToNormalizedRaw(anchor, zoomed), before);
    }
  });

  it("respeta los límites de escala", () => {
    const viewport = fitViewport(800, 600, 1600, 1200);
    let zoomed = viewport;
    for (let i = 0; i < 40; i++) zoomed = zoomAt(zoomed, 2, { x: 0, y: 0 });
    expect(zoomed.scale).toBeLessThanOrEqual(12);
    for (let i = 0; i < 80; i++) zoomed = zoomAt(zoomed, 0.5, { x: 0, y: 0 });
    expect(zoomed.scale).toBeGreaterThanOrEqual(0.25);
  });

  it("fitViewport centra el plano conservando la relación de aspecto", () => {
    const viewport = fitViewport(1000, 500, 2000, 1000);
    expect(viewport.baseWidth).toBeCloseTo(1000);
    expect(viewport.baseHeight).toBeCloseTo(500);
    expect(viewport.offsetX).toBeCloseTo(0);
    expect(viewport.offsetY).toBeCloseTo(0);

    const tall = fitViewport(1000, 500, 500, 1000);
    expect(tall.baseWidth).toBeCloseTo(250);
    expect(tall.baseHeight).toBeCloseTo(500);
    expect(tall.offsetX).toBeCloseTo(375);
    expect(tall.offsetY).toBeCloseTo(0);
  });
});

describe("interpolación lineal", () => {
  const a = { x: 0.1, y: 0.9 };
  const b = { x: 0.7, y: 0.3 };

  it("devuelve los extremos en t=0 y t=1", () => {
    expectPointClose(interpolate(a, b, 0), a);
    expectPointClose(interpolate(a, b, 1), b);
  });

  it("devuelve el punto medio en t=0.5", () => {
    expectPointClose(interpolate(a, b, 0.5), { x: 0.4, y: 0.6 });
  });

  it("limita t fuera de rango", () => {
    expectPointClose(interpolate(a, b, -3), a);
    expectPointClose(interpolate(a, b, 9), b);
    expectPointClose(interpolate(a, b, Number.NaN), a);
  });
});
