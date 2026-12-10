import { describe, expect, it } from "vitest";

import {
  compareCaptures,
  defaultComparisonPair,
  findCapture,
  formatCapturedDate,
  formatCapturedAt,
  sortCapturesByDate,
  sortCapturesNewestFirst,
} from "./captures";
import type { Capture } from "./types";

function capture(id: string, capturedAt: string, seq: number): Capture {
  return {
    id,
    pin_id: "pin-1",
    blueprint_id: "bp-1",
    file_path: `captures/${id}.jpg`,
    thumb_path: `thumbs/${id}.jpg`,
    thumb_webp_path: `thumbs/${id}.webp`,
    thumb_width: 100,
    thumb_height: 75,
    width_px: 640,
    height_px: 480,
    captured_at: capturedAt,
    notes: "",
    source: "upload",
    orientation: 1,
    latitude: null,
    longitude: null,
    exif: {},
    seq,
    created_at: capturedAt,
  };
}

const early = capture("early", "2024-01-10T08:00:00Z", 1);
const late = capture("late", "2025-09-02T18:30:00Z", 3);
const middle = capture("middle", "2024-06-01T12:00:00Z", 2);

describe("orden del historial", () => {
  it("ordena por captured_at ascendente sin mutar la entrada", () => {
    const input = [late, early, middle];
    const sorted = sortCapturesByDate(input);
    expect(sorted.map((c) => c.id)).toEqual(["early", "middle", "late"]);
    expect(input.map((c) => c.id)).toEqual(["late", "early", "middle"]);
  });

  it("desempata por seq cuando captured_at coincide", () => {
    const a = capture("a", "2025-05-05T12:00:00Z", 10);
    const b = capture("b", "2025-05-05T12:00:00Z", 11);
    expect(sortCapturesByDate([b, a]).map((c) => c.id)).toEqual(["a", "b"]);
    expect(compareCaptures(a, b)).toBeLessThan(0);
    expect(compareCaptures(b, a)).toBeGreaterThan(0);
  });

  it("coloca las fechas inválidas al final", () => {
    const bad = capture("bad", "no-es-fecha", 99);
    const sorted = sortCapturesByDate([bad, late, early]);
    expect(sorted.map((c) => c.id)).toEqual(["early", "late", "bad"]);
  });

  it("ordena de más reciente a más antiguo", () => {
    expect(sortCapturesNewestFirst([early, late, middle]).map((c) => c.id)).toEqual([
      "late",
      "middle",
      "early",
    ]);
  });
});

describe("visor comparativo", () => {
  it("elige la captura más antigua y la más reciente por defecto", () => {
    const [first, last] = defaultComparisonPair([middle, late, early]);
    expect(first?.id).toBe("early");
    expect(last?.id).toBe("late");
  });

  it("con una sola captura usa la misma en ambos lados", () => {
    const [first, last] = defaultComparisonPair([middle]);
    expect(first?.id).toBe("middle");
    expect(last?.id).toBe("middle");
  });

  it("sin capturas devuelve null", () => {
    expect(defaultComparisonPair([])).toEqual([null, null]);
  });

  it("busca capturas por id", () => {
    expect(findCapture([early, late], "late")?.id).toBe("late");
    expect(findCapture([early, late], "nope")).toBeNull();
    expect(findCapture([early, late], null)).toBeNull();
  });
});

describe("formato de fechas", () => {
  it("formatea de forma estable en UTC", () => {
    const text = formatCapturedAt("2025-09-02T18:30:00Z");
    expect(text).toContain("2025");
    expect(text).toContain("18:30");
    expect(formatCapturedDate("2024-01-10T08:00:00Z")).toContain("2024");
  });

  it("etiqueta fechas inválidas", () => {
    expect(formatCapturedAt("no-es-fecha")).toBe("fecha desconocida");
    expect(formatCapturedDate("no-es-fecha")).toBe("fecha desconocida");
  });
});
