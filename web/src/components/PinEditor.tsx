"use client";

import { useEffect, useState, type FormEvent } from "react";

import type { Pin } from "@/lib/types";

interface PinEditorProps {
  pin: Pin;
  busy: boolean;
  onSave: (values: { label: string; category: string; norm_x: number; norm_y: number }) => Promise<void>;
  onDelete: () => Promise<void>;
}

export function PinEditor({ pin, busy, onSave, onDelete }: PinEditorProps) {
  const [label, setLabel] = useState(pin.label);
  const [category, setCategory] = useState(pin.category);
  const [normX, setNormX] = useState(String(pin.norm_x));
  const [normY, setNormY] = useState(String(pin.norm_y));
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setLabel(pin.label);
    setCategory(pin.category);
    setNormX(String(pin.norm_x));
    setNormY(String(pin.norm_y));
    setError(null);
  }, [pin.id, pin.label, pin.category, pin.norm_x, pin.norm_y]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const trimmed = label.trim();
    if (!trimmed) {
      setError("La etiqueta es obligatoria.");
      return;
    }
    const x = Number(normX);
    const y = Number(normY);
    if (!Number.isFinite(x) || !Number.isFinite(y) || x < 0 || x > 1 || y < 0 || y > 1) {
      setError("Las coordenadas normalizadas deben estar entre 0 y 1.");
      return;
    }
    setError(null);
    await onSave({ label: trimmed, category: category.trim() || "general", norm_x: x, norm_y: y });
  };

  return (
    <form onSubmit={submit} className="space-y-3 rounded-xl border border-white/10 bg-white/[0.03] p-3">
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold text-zinc-100">Pin seleccionado</h3>
        <span className="rounded bg-amber-400/10 px-2 py-0.5 font-mono text-[10px] text-amber-300">
          {pin.id.slice(0, 8)}
        </span>
      </div>

      <label className="block text-xs text-zinc-400">
        Etiqueta
        <input
          value={label}
          onChange={(event) => setLabel(event.target.value)}
          className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2.5 py-1.5 text-sm text-zinc-100 outline-none focus:border-amber-400/60"
          placeholder="Fisura en columna"
        />
      </label>

      <div className="grid grid-cols-2 gap-2">
        <label className="block text-xs text-zinc-400">
          norm_x (0..1)
          <input
            type="number"
            min={0}
            max={1}
            step={0.001}
            value={normX}
            onChange={(event) => setNormX(event.target.value)}
            className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2.5 py-1.5 font-mono text-sm text-zinc-100 outline-none focus:border-amber-400/60"
          />
        </label>
        <label className="block text-xs text-zinc-400">
          norm_y (0..1)
          <input
            type="number"
            min={0}
            max={1}
            step={0.001}
            value={normY}
            onChange={(event) => setNormY(event.target.value)}
            className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2.5 py-1.5 font-mono text-sm text-zinc-100 outline-none focus:border-amber-400/60"
          />
        </label>
      </div>

      <label className="block text-xs text-zinc-400">
        Categoría
        <input
          value={category}
          onChange={(event) => setCategory(event.target.value)}
          list="pinlens-categories"
          className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2.5 py-1.5 text-sm text-zinc-100 outline-none focus:border-amber-400/60"
          placeholder="general"
        />
        <datalist id="pinlens-categories">
          <option value="general" />
          <option value="structural" />
          <option value="electrical" />
          <option value="plumbing" />
          <option value="damage" />
        </datalist>
      </label>

      {error ? <p className="text-xs text-rose-400">{error}</p> : null}

      <div className="flex gap-2">
        <button
          type="submit"
          disabled={busy}
          className="flex-1 rounded-lg bg-amber-400 px-3 py-1.5 text-sm font-semibold text-black transition hover:bg-amber-300 disabled:cursor-not-allowed disabled:opacity-50"
        >
          Guardar cambios
        </button>
        <button
          type="button"
          onClick={() => void onDelete()}
          disabled={busy}
          className="rounded-lg border border-rose-500/40 px-3 py-1.5 text-sm text-rose-300 transition hover:bg-rose-500/10 disabled:opacity-50"
        >
          Eliminar
        </button>
      </div>
    </form>
  );
}
