"use client";

import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";

import {
  fitViewport,
  interpolate,
  isInsideBlueprint,
  normalizedToScreen,
  panBy,
  screenDistance,
  screenToNormalized,
  zoomAt,
  type NormalizedPoint,
  type Point,
  type Viewport,
} from "@/lib/geometry";
import type { Blueprint, Pin } from "@/lib/types";

export interface InterpolationSelection {
  aId: string;
  bId: string;
  t: number;
}

interface BlueprintCanvasProps {
  blueprint: Blueprint;
  pins: Pin[];
  selectedPinId: string | null;
  addMode: boolean;
  interpolation: InterpolationSelection | null;
  onSelectPin: (pinId: string | null) => void;
  onCreatePin: (point: NormalizedPoint) => void;
}

const CATEGORY_COLORS: Record<string, string> = {
  general: "#f59e0b",
  structural: "#38bdf8",
  electrical: "#a78bfa",
  plumbing: "#34d399",
  damage: "#fb7185",
};

function categoryColor(category: string): string {
  return CATEGORY_COLORS[category] ?? CATEGORY_COLORS.general;
}

function localPoint(event: { clientX: number; clientY: number }, element: HTMLElement): Point {
  const rect = element.getBoundingClientRect();
  return { x: event.clientX - rect.left, y: event.clientY - rect.top };
}

/**
 * Canvas 2D interactivo del plano. Dibuja el plano con una retícula SVG y coloca los
 * pines en coordenadas normalizadas. Soporta zoom con rueda (anclado al cursor), pan
 * con arrastre y creación de pines con clic en modo "añadir".
 */
export function BlueprintCanvas({
  blueprint,
  pins,
  selectedPinId,
  addMode,
  interpolation,
  onSelectPin,
  onCreatePin,
}: BlueprintCanvasProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [size, setSize] = useState({ width: 0, height: 0 });
  const [viewport, setViewport] = useState<Viewport>(() =>
    fitViewport(960, 600, blueprint.width_px, blueprint.height_px),
  );
  const dragRef = useRef<{ pointerId: number; last: Point; start: Point; moved: boolean } | null>(null);

  // Observa el tamaño real para recalcular el encaje del plano.
  useEffect(() => {
    const element = containerRef.current;
    if (!element) return;
    const observer = new ResizeObserver((entries) => {
      const rect = entries[0]?.contentRect;
      if (rect) setSize({ width: rect.width, height: rect.height });
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  // Cada cambio de plano o de tamaño reinicia la vista al encaje completo.
  useEffect(() => {
    setViewport(fitViewport(size.width, size.height, blueprint.width_px, blueprint.height_px));
  }, [blueprint.id, blueprint.width_px, blueprint.height_px, size.width, size.height]);

  // La rueda se registra nativa y no pasiva para poder impedir el scroll de la página.
  useEffect(() => {
    const element = containerRef.current;
    if (!element) return;
    const onWheel = (event: WheelEvent) => {
      event.preventDefault();
      const anchor = localPoint(event, element);
      const factor = Math.exp(-event.deltaY * 0.0015);
      setViewport((current) => zoomAt(current, factor, anchor));
    };
    element.addEventListener("wheel", onWheel, { passive: false });
    return () => element.removeEventListener("wheel", onWheel);
  }, []);

  const handlePointerDown = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return;
    const element = containerRef.current;
    if (!element) return;
    const point = localPoint(event, element);
    dragRef.current = { pointerId: event.pointerId, last: point, start: point, moved: false };
    element.setPointerCapture(event.pointerId);
  }, []);

  const handlePointerMove = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    const element = containerRef.current;
    if (!drag || !element || drag.pointerId !== event.pointerId) return;
    const point = localPoint(event, element);
    const dx = point.x - drag.last.x;
    const dy = point.y - drag.last.y;
    if (screenDistance(point, drag.start) > 4) drag.moved = true;
    if (drag.moved) setViewport((current) => panBy(current, dx, dy));
    drag.last = point;
  }, []);

  const handlePointerUp = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      const drag = dragRef.current;
      const element = containerRef.current;
      dragRef.current = null;
      if (!drag || !element) return;
      try {
        element.releasePointerCapture(event.pointerId);
      } catch {
        // El puntero ya no está capturado; no hay nada que liberar.
      }
      if (drag.moved) return;
      const point = localPoint(event, element);
      if (addMode) {
        if (isInsideBlueprint(point, viewport)) {
          onCreatePin(screenToNormalized(point, viewport));
        }
        return;
      }
      onSelectPin(null);
    },
    [addMode, onCreatePin, onSelectPin, viewport],
  );

  const scale = viewport.baseWidth > 0 ? viewport.baseWidth * viewport.scale : 1;
  const interpolationPins = interpolation
    ? {
        a: pins.find((pin) => pin.id === interpolation.aId) ?? null,
        b: pins.find((pin) => pin.id === interpolation.bId) ?? null,
      }
    : null;

  return (
    <div
      ref={containerRef}
      data-testid="blueprint-canvas"
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={handlePointerUp}
      onPointerCancel={handlePointerUp}
      className={`relative h-full w-full touch-none select-none overflow-hidden rounded-2xl border border-white/10 bg-[#080c11] ${
        addMode ? "cursor-crosshair" : "cursor-grab active:cursor-grabbing"
      }`}
    >
      {/* Plano base */}
      <div
        className="absolute origin-top-left"
        style={{
          left: viewport.offsetX,
          top: viewport.offsetY,
          width: viewport.baseWidth * viewport.scale,
          height: viewport.baseHeight * viewport.scale,
          boxShadow: "0 0 0 1px rgba(245, 158, 11, 0.45), 0 24px 80px rgba(0, 0, 0, 0.55)",
        }}
      >
        <BlueprintDrawing blueprint={blueprint} />
      </div>

      {/* Pines */}
      {pins.map((pin) => {
        const screen = normalizedToScreen({ x: pin.norm_x, y: pin.norm_y }, viewport);
        const selected = pin.id === selectedPinId;
        const color = categoryColor(pin.category);
        return (
          <button
            key={pin.id}
            type="button"
            title={`${pin.label} (${(pin.norm_x * 100).toFixed(1)}%, ${(pin.norm_y * 100).toFixed(1)}%)`}
            aria-label={`Pin ${pin.label}`}
            aria-pressed={selected}
            onPointerDown={(event) => event.stopPropagation()}
            onClick={(event) => {
              event.stopPropagation();
              onSelectPin(pin.id);
            }}
            className="absolute z-10 flex h-6 w-6 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full border-2 shadow-lg transition-transform hover:scale-125"
            style={{
              left: screen.x,
              top: screen.y,
              borderColor: selected ? "#ffffff" : color,
              background: selected ? color : "rgba(8, 12, 17, 0.9)",
              outline: selected ? `3px solid ${color}55` : "none",
            }}
          >
            <span className="h-2 w-2 rounded-full" style={{ background: color }} />
          </button>
        );
      })}

      {/* Interpolación */}
      {interpolationPins?.a && interpolationPins.b && interpolation ? (
        <svg className="pointer-events-none absolute inset-0 h-full w-full" aria-hidden>
          {(() => {
            const a = normalizedToScreen(
              { x: interpolationPins.a.norm_x, y: interpolationPins.a.norm_y },
              viewport,
            );
            const b = normalizedToScreen(
              { x: interpolationPins.b.norm_x, y: interpolationPins.b.norm_y },
              viewport,
            );
            const mid = normalizedToScreen(
              interpolate(
                { x: interpolationPins.a.norm_x, y: interpolationPins.a.norm_y },
                { x: interpolationPins.b.norm_x, y: interpolationPins.b.norm_y },
                interpolation.t,
              ),
              viewport,
            );
            return (
              <>
                <line
                  x1={a.x}
                  y1={a.y}
                  x2={b.x}
                  y2={b.y}
                  stroke="#f59e0b"
                  strokeWidth={2}
                  strokeDasharray="7 6"
                  opacity={0.85}
                />
                <circle cx={mid.x} cy={mid.y} r={8} fill="#fde68a" stroke="#b45309" strokeWidth={2} />
                <circle cx={mid.x} cy={mid.y} r={2.5} fill="#78350f" />
              </>
            );
          })()}
        </svg>
      ) : null}

      {/* HUD */}
      <div className="pointer-events-none absolute left-3 top-3 rounded-lg border border-white/10 bg-black/50 px-2.5 py-1.5 text-[11px] font-medium tracking-wide text-zinc-300 backdrop-blur">
        {blueprint.width_px}×{blueprint.height_px} px · zoom {Math.round(viewport.scale * 100)}%
      </div>
      <div className="pointer-events-none absolute bottom-3 left-3 rounded-lg border border-white/10 bg-black/50 px-2.5 py-1.5 text-[11px] text-zinc-400 backdrop-blur">
        {addMode
          ? "Clic en el plano para colocar el pin · arrastra para mover"
          : "Rueda para zoom · arrastra para mover · clic en un pin para editarlo"}
      </div>
      <span className="sr-only">Ancho de referencia del plano: {scale.toFixed(0)} px</span>
    </div>
  );
}

function BlueprintDrawing({ blueprint }: { blueprint: Blueprint }) {
  const grid = Math.max(10, Math.round(Math.min(blueprint.width_px, blueprint.height_px) / 20));
  return (
    <svg
      viewBox={`0 0 ${blueprint.width_px} ${blueprint.height_px}`}
      preserveAspectRatio="none"
      className="h-full w-full"
      role="img"
      aria-label={`Plano ${blueprint.title}`}
    >
      <defs>
        <pattern id="pinlens-grid" width={grid} height={grid} patternUnits="userSpaceOnUse">
          <path
            d={`M ${grid} 0 L 0 0 0 ${grid}`}
            fill="none"
            stroke="#1e293b"
            strokeWidth={Math.max(1, grid / 60)}
          />
        </pattern>
        <pattern id="pinlens-grid-major" width={grid * 5} height={grid * 5} patternUnits="userSpaceOnUse">
          <rect width={grid * 5} height={grid * 5} fill="url(#pinlens-grid)" />
          <path
            d={`M ${grid * 5} 0 L 0 0 0 ${grid * 5}`}
            fill="none"
            stroke="#27364a"
            strokeWidth={Math.max(1, grid / 30)}
          />
        </pattern>
        <radialGradient id="pinlens-glow" cx="50%" cy="45%" r="70%">
          <stop offset="0%" stopColor="#0f1b2a" />
          <stop offset="100%" stopColor="#070b10" />
        </radialGradient>
      </defs>
      <rect width={blueprint.width_px} height={blueprint.height_px} fill="url(#pinlens-glow)" />
      <rect width={blueprint.width_px} height={blueprint.height_px} fill="url(#pinlens-grid-major)" />
      <rect
        x={2}
        y={2}
        width={blueprint.width_px - 4}
        height={blueprint.height_px - 4}
        fill="none"
        stroke="#f59e0b"
        strokeOpacity={0.4}
        strokeWidth={Math.max(2, blueprint.width_px / 800)}
      />
      <text
        x={blueprint.width_px * 0.03}
        y={blueprint.height_px * 0.08}
        fill="#f8fafc"
        fillOpacity={0.75}
        fontSize={Math.max(14, blueprint.width_px / 48)}
        fontFamily="ui-monospace, SFMono-Regular, Menlo, monospace"
      >
        {blueprint.title}
      </text>
      <text
        x={blueprint.width_px * 0.03}
        y={blueprint.height_px * 0.12}
        fill="#f59e0b"
        fillOpacity={0.65}
        fontSize={Math.max(10, blueprint.width_px / 80)}
        fontFamily="ui-monospace, SFMono-Regular, Menlo, monospace"
      >
        {blueprint.width_px} × {blueprint.height_px}
      </text>
    </svg>
  );
}
