"use client";

import { interpolate, type NormalizedPoint } from "@/lib/geometry";
import type { Pin } from "@/lib/types";

export interface InterpolationState {
  aId: string;
  bId: string;
  t: number;
}

interface InterpolationPanelProps {
  pins: Pin[];
  active: boolean;
  selection: InterpolationState | null;
  onToggle: (active: boolean) => void;
  onChange: (selection: InterpolationState) => void;
  onCreateAt: (point: NormalizedPoint) => void;
}

/**
 * Control de interpolación lineal entre dos pines: elige los extremos, mueve el
 * parámetro t y muestra la coordenada resultante. La misma coordenada se dibuja en
 * el canvas como un marcador sobre la recta que une ambos pines.
 */
export function InterpolationPanel({
  pins,
  active,
  selection,
  onToggle,
  onChange,
  onCreateAt,
}: InterpolationPanelProps) {
  const a = pins.find((pin) => pin.id === selection?.aId) ?? null;
  const b = pins.find((pin) => pin.id === selection?.bId) ?? null;
  const point =
    a && b && selection
      ? interpolate({ x: a.norm_x, y: a.norm_y }, { x: b.norm_x, y: b.norm_y }, selection.t)
      : null;

  if (pins.length < 2) {
    return (
      <div className="rounded-xl border border-white/10 bg-white/[0.03] p-3 text-xs text-zinc-500">
        Necesitas al menos dos pines para interpolar un recorrido.
      </div>
    );
  }

  if (!active) {
    return (
      <button
        type="button"
        onClick={() => onToggle(true)}
        className="w-full rounded-xl border border-white/10 bg-white/[0.03] px-3 py-2 text-sm text-zinc-300 transition hover:border-amber-400/40 hover:text-amber-200"
      >
        Interpolar recorrido entre dos pines
      </button>
    );
  }

  const current: InterpolationState = selection ?? {
    aId: pins[0]?.id ?? "",
    bId: pins[1]?.id ?? "",
    t: 0.5,
  };

  return (
    <div className="space-y-3 rounded-xl border border-amber-400/20 bg-amber-400/[0.04] p-3">
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold text-amber-200">Interpolación lineal</h3>
        <button
          type="button"
          onClick={() => onToggle(false)}
          className="text-xs text-zinc-400 underline-offset-2 hover:text-zinc-200 hover:underline"
        >
          cerrar
        </button>
      </div>

      <div className="grid grid-cols-2 gap-2">
        <label className="text-xs text-zinc-400">
          Pin A
          <select
            value={current.aId}
            onChange={(event) => onChange({ ...current, aId: event.target.value })}
            className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2 py-1.5 text-xs text-zinc-100 outline-none focus:border-amber-400/60"
          >
            {pins.map((pin) => (
              <option key={pin.id} value={pin.id}>
                {pin.label}
              </option>
            ))}
          </select>
        </label>
        <label className="text-xs text-zinc-400">
          Pin B
          <select
            value={current.bId}
            onChange={(event) => onChange({ ...current, bId: event.target.value })}
            className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2 py-1.5 text-xs text-zinc-100 outline-none focus:border-amber-400/60"
          >
            {pins.map((pin) => (
              <option key={pin.id} value={pin.id}>
                {pin.label}
              </option>
            ))}
          </select>
        </label>
      </div>

      <label className="block text-xs text-zinc-400">
        t = {current.t.toFixed(2)}
        <input
          type="range"
          min={0}
          max={1}
          step={0.01}
          value={current.t}
          onChange={(event) => onChange({ ...current, t: Number(event.target.value) })}
          className="mt-2 w-full accent-amber-400"
        />
      </label>

      {point ? (
        <div className="flex items-center justify-between gap-2 rounded-lg bg-black/30 px-2.5 py-2">
          <p className="font-mono text-[11px] text-zinc-300">
            norm ({point.x.toFixed(3)}, {point.y.toFixed(3)})
          </p>
          <button
            type="button"
            onClick={() => onCreateAt(point)}
            className="rounded-lg border border-amber-400/40 px-2 py-1 text-[11px] font-medium text-amber-200 transition hover:bg-amber-400/10"
          >
            Crear pin aquí
          </button>
        </div>
      ) : null}
    </div>
  );
}
