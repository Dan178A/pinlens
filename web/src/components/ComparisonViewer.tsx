"use client";

import { useEffect, useMemo, useState } from "react";

import { mediaUrl } from "@/lib/api";
import {
  defaultComparisonPair,
  findCapture,
  formatCapturedAt,
  sortCapturesByDate,
} from "@/lib/captures";
import type { Capture } from "@/lib/types";

interface ComparisonViewerProps {
  captures: Capture[];
}

/**
 * Visor comparativo de fechas para un mismo pin. Muestra dos capturas del historial
 * lado a lado; por defecto la más antigua y la más reciente, y permite elegir
 * cualquier otra pareja del historial (que es inmutable y siempre crece).
 */
export function ComparisonViewer({ captures }: ComparisonViewerProps) {
  const ordered = useMemo(() => sortCapturesByDate(captures), [captures]);
  const [aId, setAId] = useState<string | null>(null);
  const [bId, setBId] = useState<string | null>(null);

  useEffect(() => {
    const [first, last] = defaultComparisonPair(ordered);
    setAId(first?.id ?? null);
    setBId(last?.id ?? null);
  }, [ordered]);

  const a = findCapture(ordered, aId);
  const b = findCapture(ordered, bId);

  if (ordered.length === 0) {
    return (
      <p className="rounded-xl border border-dashed border-white/10 p-4 text-sm text-zinc-500">
        Este pin todavía no tiene fotos. Sube una o arrastra imágenes a{" "}
        <code className="text-zinc-300">WATCH_DIR</code> para crear historial.
      </p>
    );
  }

  const options = ordered.map((capture) => (
    <option key={capture.id} value={capture.id}>
      {formatCapturedAt(capture.captured_at)}
      {capture.notes ? ` — ${capture.notes}` : ""}
    </option>
  ));

  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-2">
        <label className="text-xs text-zinc-400">
          Fecha A
          <select
            value={aId ?? ""}
            onChange={(event) => setAId(event.target.value)}
            className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2 py-1.5 text-xs text-zinc-100 outline-none focus:border-amber-400/60"
          >
            {options}
          </select>
        </label>
        <label className="text-xs text-zinc-400">
          Fecha B
          <select
            value={bId ?? ""}
            onChange={(event) => setBId(event.target.value)}
            className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2 py-1.5 text-xs text-zinc-100 outline-none focus:border-amber-400/60"
          >
            {options}
          </select>
        </label>
      </div>

      <div className="grid grid-cols-2 gap-2">
        <CapturePanel label="Antes / A" capture={a} />
        <CapturePanel label="Después / B" capture={b} />
      </div>
    </div>
  );
}

function CapturePanel({ label, capture }: { label: string; capture: Capture | null }) {
  if (!capture) {
    return (
      <div className="flex aspect-[4/3] items-center justify-center rounded-xl border border-white/10 bg-black/30 text-xs text-zinc-600">
        Sin captura
      </div>
    );
  }
  const source = capture.thumb_path || capture.file_path;
  return (
    <figure className="overflow-hidden rounded-xl border border-white/10 bg-black/30">
      <img
        src={mediaUrl(source)}
        alt={`Captura del ${formatCapturedAt(capture.captured_at)}`}
        className="aspect-[4/3] w-full object-contain"
        loading="lazy"
      />
      <figcaption className="space-y-0.5 p-2">
        <p className="text-[11px] font-semibold uppercase tracking-wide text-amber-300">{label}</p>
        <p className="text-xs text-zinc-300">{formatCapturedAt(capture.captured_at)}</p>
        <p className="text-[11px] text-zinc-500">
          {capture.source === "watch" ? "vigilancia" : "subida"}
          {capture.width_px && capture.height_px ? ` · ${capture.width_px}×${capture.height_px}` : ""}
          {capture.orientation !== 1 ? ` · orientación ${capture.orientation}` : ""}
        </p>
        {capture.notes ? <p className="truncate text-[11px] text-zinc-400">{capture.notes}</p> : null}
      </figcaption>
    </figure>
  );
}
