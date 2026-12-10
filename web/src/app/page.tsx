"use client";

import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";

import { BlueprintCanvas } from "@/components/BlueprintCanvas";
import { ComparisonViewer } from "@/components/ComparisonViewer";
import { InterpolationPanel, type InterpolationState } from "@/components/InterpolationPanel";
import { PinEditor } from "@/components/PinEditor";
import {
  API_URL,
  createBlueprint,
  createPin,
  deletePin,
  listBlueprints,
  listCaptures,
  listPins,
  updatePin,
  uploadCapture,
} from "@/lib/api";
import { formatCapturedAt, sortCapturesByDate } from "@/lib/captures";
import type { NormalizedPoint } from "@/lib/geometry";
import type {
  Blueprint,
  Capture,
  PhotoFailedData,
  PhotoReadyData,
  Pin,
} from "@/lib/types";
import { useLiveEvents } from "@/lib/useLiveEvents";

const DEFAULT_BLUEPRINT = { title: "Plano de obra", width: 1600, height: 1200 };

export default function HomePage() {
  const [blueprints, setBlueprints] = useState<Blueprint[]>([]);
  const [selectedBlueprintId, setSelectedBlueprintId] = useState<string | null>(null);
  const [pins, setPins] = useState<Pin[]>([]);
  const [selectedPinId, setSelectedPinId] = useState<string | null>(null);
  const [captures, setCaptures] = useState<Capture[]>([]);
  const [addMode, setAddMode] = useState(false);
  const [draftPoint, setDraftPoint] = useState<NormalizedPoint | null>(null);
  const [interpolationActive, setInterpolationActive] = useState(false);
  const [interpolation, setInterpolation] = useState<InterpolationState | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [newBlueprint, setNewBlueprint] = useState(DEFAULT_BLUEPRINT);

  const blueprint = useMemo(
    () => blueprints.find((item) => item.id === selectedBlueprintId) ?? null,
    [blueprints, selectedBlueprintId],
  );
  const selectedPin = useMemo(
    () => pins.find((item) => item.id === selectedPinId) ?? null,
    [pins, selectedPinId],
  );
  const orderedCaptures = useMemo(() => sortCapturesByDate(captures), [captures]);

  const loadBlueprints = useCallback(async () => {
    const list = await listBlueprints();
    setBlueprints(list);
    setSelectedBlueprintId((prev) =>
      prev && list.some((item) => item.id === prev) ? prev : (list[0]?.id ?? null),
    );
  }, []);

  const refreshPins = useCallback(
    async (blueprintId?: string | null) => {
      const id = blueprintId ?? selectedBlueprintId;
      if (!id) return;
      const list = await listPins(id);
      setPins(list);
      setSelectedPinId((prev) => (prev && list.some((pin) => pin.id === prev) ? prev : null));
    },
    [selectedBlueprintId],
  );

  const refreshCaptures = useCallback(
    async (pinId?: string | null) => {
      const id = pinId ?? selectedPinId;
      if (!id) {
        setCaptures([]);
        return;
      }
      setCaptures(await listCaptures(id));
    },
    [selectedPinId],
  );

  useEffect(() => {
    let cancelled = false;
    loadBlueprints().catch((err: unknown) => {
      if (!cancelled) setError(errorMessage(err));
    });
    return () => {
      cancelled = true;
    };
  }, [loadBlueprints]);

  useEffect(() => {
    if (!selectedBlueprintId) {
      setPins([]);
      setSelectedPinId(null);
      return;
    }
    let cancelled = false;
    listPins(selectedBlueprintId)
      .then((list) => {
        if (cancelled) return;
        setPins(list);
        setSelectedPinId((prev) => (prev && list.some((pin) => pin.id === prev) ? prev : null));
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(errorMessage(err));
      });
    return () => {
      cancelled = true;
    };
  }, [selectedBlueprintId]);

  useEffect(() => {
    if (!selectedPinId) {
      setCaptures([]);
      return;
    }
    let cancelled = false;
    listCaptures(selectedPinId)
      .then((list) => {
        if (!cancelled) setCaptures(list);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(errorMessage(err));
      });
    return () => {
      cancelled = true;
    };
  }, [selectedPinId]);

  // Eventos en vivo: la foto llega cuando el worker termina de procesarla.
  const { connected } = useLiveEvents(
    useCallback(
      (event) => {
        switch (event.type) {
          case "photo_ready": {
            const data = event.data as PhotoReadyData | undefined;
            const pinId = data?.capture?.pin_id;
            if (pinId) {
              setNotice(`Foto lista para el pin ${pinId.slice(0, 8)}.`);
              if (pinId === selectedPinId) void refreshCaptures(pinId);
            }
            break;
          }
          case "photo_failed": {
            const data = event.data as PhotoFailedData | undefined;
            setError(data?.error ? `Ingesta fallida: ${data.error}` : "No se pudo procesar una foto.");
            break;
          }
          case "pin_created":
          case "pin_updated":
          case "pin_deleted":
            void refreshPins();
            break;
          case "blueprint_updated":
            void loadBlueprints();
            break;
          default:
            break;
        }
      },
      [loadBlueprints, refreshCaptures, refreshPins, selectedPinId],
    ),
  );

  // Mantiene coherente la pareja de interpolación cuando cambian los pines.
  useEffect(() => {
    if (!interpolationActive) return;
    if (pins.length < 2) {
      setInterpolationActive(false);
      setInterpolation(null);
      return;
    }
    setInterpolation((prev) => {
      const valid =
        prev &&
        pins.some((pin) => pin.id === prev.aId) &&
        pins.some((pin) => pin.id === prev.bId);
      if (valid) return prev;
      return { aId: pins[0].id, bId: pins[1].id, t: prev?.t ?? 0.5 };
    });
  }, [pins, interpolationActive]);

  const handleCreateBlueprint = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const created = await createBlueprint({
        title: newBlueprint.title.trim() || "Plano sin título",
        width_px: Math.max(1, Math.round(newBlueprint.width)),
        height_px: Math.max(1, Math.round(newBlueprint.height)),
      });
      await loadBlueprints();
      setSelectedBlueprintId(created.id);
      setNewBlueprint(DEFAULT_BLUEPRINT);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const handleSelectBlueprint = (id: string) => {
    setSelectedBlueprintId(id);
    setSelectedPinId(null);
    setDraftPoint(null);
    setAddMode(false);
    setInterpolationActive(false);
    setInterpolation(null);
  };

  const handleCanvasCreate = (point: NormalizedPoint) => {
    setDraftPoint(point);
    setSelectedPinId(null);
    setNotice(null);
  };

  const handleSaveDraft = async (label: string, category: string) => {
    if (!selectedBlueprintId || !draftPoint) return;
    setBusy(true);
    setError(null);
    try {
      const pin = await createPin(selectedBlueprintId, {
        label,
        category,
        norm_x: draftPoint.x,
        norm_y: draftPoint.y,
      });
      setDraftPoint(null);
      setAddMode(false);
      await refreshPins(selectedBlueprintId);
      setSelectedPinId(pin.id);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const handleSavePin = async (values: {
    label: string;
    category: string;
    norm_x: number;
    norm_y: number;
  }) => {
    if (!selectedPin) return;
    setBusy(true);
    setError(null);
    try {
      await updatePin(selectedPin.id, values);
      await refreshPins();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const handleDeletePin = async () => {
    if (!selectedPin) return;
    setBusy(true);
    setError(null);
    try {
      await deletePin(selectedPin.id);
      setSelectedPinId(null);
      await refreshPins();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const handleUpload = async (file: File) => {
    if (!selectedPinId) return;
    setError(null);
    setNotice(`Subiendo ${file.name}…`);
    try {
      await uploadCapture(selectedPinId, file);
      setNotice(`${file.name} en cola. Aparecerá al procesarse (evento en vivo).`);
    } catch (err) {
      setError(errorMessage(err));
      setNotice(null);
    }
  };

  const handleToggleInterpolation = (active: boolean) => {
    setInterpolationActive(active);
    if (active && pins.length >= 2) {
      setInterpolation({ aId: pins[0].id, bId: pins[1].id, t: 0.5 });
    } else {
      setInterpolation(null);
    }
  };

  const handleCreateAtInterpolation = (point: NormalizedPoint) => {
    setDraftPoint(point);
    setSelectedPinId(null);
  };

  return (
    <main className="min-h-screen bg-[#06090d] text-zinc-200">
      <header className="sticky top-0 z-20 border-b border-white/10 bg-[#06090d]/90 backdrop-blur">
        <div className="mx-auto flex max-w-[1680px] items-center justify-between gap-4 px-4 py-3">
          <div className="flex items-center gap-3">
            <div className="grid h-10 w-10 place-items-center rounded-xl border border-amber-400/40 bg-amber-400/10 text-lg font-black text-amber-300">
              P
            </div>
            <div>
              <h1 className="text-lg font-semibold tracking-tight text-zinc-50">PinLens</h1>
              <p className="text-[11px] uppercase tracking-[0.18em] text-zinc-500">
                Evidencia fotográfica sobre planos
              </p>
            </div>
          </div>
          <div className="flex items-center gap-3">
            <span
              className={`flex items-center gap-2 rounded-full border px-3 py-1 text-xs font-medium ${
                connected
                  ? "border-emerald-400/30 bg-emerald-400/10 text-emerald-300"
                  : "border-amber-400/30 bg-amber-400/10 text-amber-300"
              }`}
            >
              <span
                className={`h-2 w-2 rounded-full ${connected ? "bg-emerald-400" : "bg-amber-400 animate-pulse"}`}
              />
              {connected ? "En vivo" : "Reconectando…"}
            </span>
            <code className="hidden text-[11px] text-zinc-600 lg:block">{API_URL}</code>
          </div>
        </div>
      </header>

      {(error || notice) && (
        <div className="mx-auto max-w-[1680px] px-4 pt-3">
          {error ? (
            <div className="flex items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-sm text-rose-200">
              <span>{error}</span>
              <button type="button" onClick={() => setError(null)} className="text-rose-300/80">
                ×
              </button>
            </div>
          ) : null}
          {notice ? (
            <div className="mt-2 flex items-start justify-between gap-3 rounded-xl border border-sky-500/25 bg-sky-500/10 px-3 py-2 text-sm text-sky-200">
              <span>{notice}</span>
              <button type="button" onClick={() => setNotice(null)} className="text-sky-300/80">
                ×
              </button>
            </div>
          ) : null}
        </div>
      )}

      <div className="mx-auto grid max-w-[1680px] gap-4 p-4 lg:grid-cols-[270px_minmax(0,1fr)_380px]">
        {/* Planos */}
        <aside className="space-y-4">
          <section className="rounded-2xl border border-white/10 bg-white/[0.02] p-3">
            <h2 className="mb-2 text-xs font-semibold uppercase tracking-[0.16em] text-zinc-500">
              Planos
            </h2>
            {blueprints.length === 0 ? (
              <p className="text-sm text-zinc-500">Todavía no hay planos. Crea el primero abajo.</p>
            ) : (
              <ul className="space-y-1">
                {blueprints.map((item) => {
                  const active = item.id === selectedBlueprintId;
                  return (
                    <li key={item.id}>
                      <button
                        type="button"
                        onClick={() => handleSelectBlueprint(item.id)}
                        className={`w-full rounded-lg px-2.5 py-2 text-left transition ${
                          active
                            ? "bg-amber-400/10 text-amber-100 ring-1 ring-inset ring-amber-400/30"
                            : "text-zinc-300 hover:bg-white/5"
                        }`}
                      >
                        <span className="block truncate text-sm font-medium">{item.title}</span>
                        <span className="block font-mono text-[10px] text-zinc-500">
                          {item.width_px}×{item.height_px}
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>

          <form
            onSubmit={handleCreateBlueprint}
            className="space-y-2 rounded-2xl border border-white/10 bg-white/[0.02] p-3"
          >
            <h2 className="text-xs font-semibold uppercase tracking-[0.16em] text-zinc-500">
              Nuevo plano
            </h2>
            <input
              value={newBlueprint.title}
              onChange={(event) => setNewBlueprint({ ...newBlueprint, title: event.target.value })}
              className="w-full rounded-lg border border-white/10 bg-black/40 px-2.5 py-1.5 text-sm outline-none focus:border-amber-400/60"
              placeholder="Título"
            />
            <div className="grid grid-cols-2 gap-2">
              <label className="text-[11px] text-zinc-500">
                Ancho px
                <input
                  type="number"
                  min={1}
                  value={newBlueprint.width}
                  onChange={(event) =>
                    setNewBlueprint({ ...newBlueprint, width: Number(event.target.value) })
                  }
                  className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2 py-1.5 font-mono text-xs text-zinc-100 outline-none focus:border-amber-400/60"
                />
              </label>
              <label className="text-[11px] text-zinc-500">
                Alto px
                <input
                  type="number"
                  min={1}
                  value={newBlueprint.height}
                  onChange={(event) =>
                    setNewBlueprint({ ...newBlueprint, height: Number(event.target.value) })
                  }
                  className="mt-1 w-full rounded-lg border border-white/10 bg-black/40 px-2 py-1.5 font-mono text-xs text-zinc-100 outline-none focus:border-amber-400/60"
                />
              </label>
            </div>
            <button
              type="submit"
              disabled={busy}
              className="w-full rounded-lg bg-amber-400 px-3 py-1.5 text-sm font-semibold text-black transition hover:bg-amber-300 disabled:opacity-50"
            >
              Crear plano
            </button>
          </form>

          <section className="rounded-2xl border border-white/10 bg-white/[0.02] p-3 text-[11px] leading-relaxed text-zinc-500">
            <p className="mb-1 font-semibold text-zinc-400">Cómo funciona</p>
            <p>
              Los pines se guardan en coordenadas normalizadas <code>(0..1)</code>, no en píxeles. Cada
              foto nueva del mismo pin se añade al historial con su fecha, sin modificar las anteriores.
            </p>
          </section>
        </aside>

        {/* Canvas */}
        <section className="flex min-h-[480px] flex-col gap-3">
          {blueprint ? (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h2 className="text-base font-semibold text-zinc-100">{blueprint.title}</h2>
                  <p className="text-xs text-zinc-500">
                    {pins.length} pines · {captures.length} capturas en el pin seleccionado
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => setAddMode((value) => !value)}
                    className={`rounded-lg border px-3 py-1.5 text-xs font-medium transition ${
                      addMode
                        ? "border-amber-400/50 bg-amber-400/15 text-amber-200"
                        : "border-white/10 bg-white/[0.03] text-zinc-300 hover:border-amber-400/40"
                    }`}
                  >
                    {addMode ? "Cancelar colocación" : "Añadir pin"}
                  </button>
                  <button
                    type="button"
                    onClick={() => void refreshPins()}
                    className="rounded-lg border border-white/10 bg-white/[0.03] px-3 py-1.5 text-xs text-zinc-300 transition hover:border-white/30"
                  >
                    Actualizar
                  </button>
                </div>
              </div>
              <div className="h-[calc(100vh-190px)] min-h-[480px]">
                <BlueprintCanvas
                  blueprint={blueprint}
                  pins={pins}
                  selectedPinId={selectedPinId}
                  addMode={addMode}
                  interpolation={interpolationActive ? interpolation : null}
                  onSelectPin={(pinId) => {
                    setSelectedPinId(pinId);
                    setDraftPoint(null);
                  }}
                  onCreatePin={handleCanvasCreate}
                />
              </div>
            </>
          ) : (
            <div className="flex h-[480px] flex-col items-center justify-center gap-2 rounded-2xl border border-dashed border-white/10 bg-white/[0.02] text-center">
              <p className="text-sm text-zinc-400">Selecciona o crea un plano para empezar.</p>
              <p className="max-w-sm text-xs text-zinc-600">
                Después podrás colocar pines con un clic, subir fotos y comparar el antes y el después
                de cada punto.
              </p>
            </div>
          )}
        </section>

        {/* Panel lateral */}
        <aside className="max-h-[calc(100vh-120px)] space-y-3 overflow-y-auto pr-1">
          <InterpolationPanel
            pins={pins}
            active={interpolationActive}
            selection={interpolation}
            onToggle={handleToggleInterpolation}
            onChange={setInterpolation}
            onCreateAt={handleCreateAtInterpolation}
          />

          {draftPoint ? (
            <NewPinForm
              point={draftPoint}
              busy={busy}
              onCancel={() => setDraftPoint(null)}
              onCreate={handleSaveDraft}
            />
          ) : null}

          {selectedPin ? (
            <>
              <PinEditor
                pin={selectedPin}
                busy={busy}
                onSave={handleSavePin}
                onDelete={handleDeletePin}
              />

              <section className="space-y-3 rounded-xl border border-white/10 bg-white/[0.03] p-3">
                <div className="flex items-center justify-between">
                  <h3 className="text-sm font-semibold text-zinc-100">Historial del pin</h3>
                  <button
                    type="button"
                    onClick={() => void refreshCaptures()}
                    className="text-xs text-zinc-400 underline-offset-2 hover:text-zinc-200 hover:underline"
                  >
                    actualizar
                  </button>
                </div>

                <label className="block rounded-lg border border-dashed border-white/15 px-3 py-3 text-center text-xs text-zinc-400 transition hover:border-amber-400/40">
                  <input
                    type="file"
                    accept="image/*"
                    className="sr-only"
                    onChange={(event) => {
                      const file = event.target.files?.[0];
                      event.target.value = "";
                      if (file) void handleUpload(file);
                    }}
                  />
                  Subir una foto a este pin
                </label>

                <ComparisonViewer captures={captures} />

                {orderedCaptures.length > 0 ? (
                  <ol className="space-y-1">
                    {orderedCaptures.map((capture) => (
                      <li
                        key={capture.id}
                        className="flex items-center justify-between gap-2 rounded-lg bg-black/30 px-2 py-1.5 text-[11px]"
                      >
                        <span className="truncate text-zinc-300">
                          {formatCapturedAt(capture.captured_at)}
                        </span>
                        <span className="shrink-0 rounded bg-white/5 px-1.5 py-0.5 text-[10px] uppercase tracking-wide text-zinc-500">
                          {capture.source}
                        </span>
                      </li>
                    ))}
                  </ol>
                ) : null}
              </section>
            </>
          ) : (
            <p className="rounded-xl border border-dashed border-white/10 p-4 text-sm text-zinc-500">
              Selecciona un pin en el plano para editar sus datos y ver su historial comparativo.
            </p>
          )}

          {!blueprint ? null : (
            <section className="rounded-xl border border-white/10 bg-white/[0.03] p-3 text-[11px] text-zinc-500">
              <p className="font-semibold text-zinc-400">Coordenadas</p>
              <p className="mt-1">
                Cada pin guarda <code>norm_x</code> y <code>norm_y</code> como fracción del plano. Al
                hacer zoom o cambiar el tamaño de la ventana la posición relativa no cambia.
              </p>
            </section>
          )}
        </aside>
      </div>
    </main>
  );
}

function NewPinForm({
  point,
  busy,
  onCancel,
  onCreate,
}: {
  point: NormalizedPoint;
  busy: boolean;
  onCancel: () => void;
  onCreate: (label: string, category: string) => Promise<void>;
}) {
  const [label, setLabel] = useState("");
  const [category, setCategory] = useState("general");
  const [formError, setFormError] = useState<string | null>(null);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const trimmed = label.trim();
    if (!trimmed) {
      setFormError("La etiqueta es obligatoria.");
      return;
    }
    setFormError(null);
    await onCreate(trimmed, category.trim() || "general");
  };

  return (
    <form onSubmit={submit} className="space-y-2 rounded-xl border border-amber-400/30 bg-amber-400/[0.06] p-3">
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold text-amber-100">Nuevo pin</h3>
        <span className="font-mono text-[10px] text-amber-300/80">
          {point.x.toFixed(3)}, {point.y.toFixed(3)}
        </span>
      </div>
      <input
        autoFocus
        value={label}
        onChange={(event) => setLabel(event.target.value)}
        placeholder="¿Qué hay en este punto?"
        className="w-full rounded-lg border border-white/10 bg-black/40 px-2.5 py-1.5 text-sm text-zinc-100 outline-none focus:border-amber-400/60"
      />
      <input
        value={category}
        onChange={(event) => setCategory(event.target.value)}
        list="pinlens-categories"
        placeholder="categoría (general)"
        className="w-full rounded-lg border border-white/10 bg-black/40 px-2.5 py-1.5 text-sm text-zinc-100 outline-none focus:border-amber-400/60"
      />
      {formError ? <p className="text-xs text-rose-400">{formError}</p> : null}
      <div className="flex gap-2">
        <button
          type="submit"
          disabled={busy}
          className="flex-1 rounded-lg bg-amber-400 px-3 py-1.5 text-sm font-semibold text-black transition hover:bg-amber-300 disabled:opacity-50"
        >
          Crear pin
        </button>
        <button
          type="button"
          onClick={onCancel}
          className="rounded-lg border border-white/15 px-3 py-1.5 text-sm text-zinc-300 hover:bg-white/5"
        >
          Cancelar
        </button>
      </div>
    </form>
  );
}

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : "Ocurrió un error inesperado.";
}
