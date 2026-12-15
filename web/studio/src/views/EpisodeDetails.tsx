import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import { api, q } from "../lib/api";
import { formatBytes, resolutionTag } from "../lib/format";
import type { StudioEpisode, StudioTitleDetail } from "../lib/types";
import { Button } from "../components/ui";
import { useToast } from "../components/Toast";

export function EpisodeDetails({ show, episode, onClose, onSaved }: {
  show: string;
  episode: StudioEpisode;
  onClose: () => void;
  onSaved: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const { toast } = useToast();
  const id = "e:" + episode.id;
  const [detail, setDetail] = useState<StudioTitleDetail>();
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [dirty, setDirty] = useState(false);
  const code = "S" + String(episode.season).padStart(2, "0") + "E" + String(episode.episode).padStart(2, "0");

  useEffect(() => {
    const node = dialog.current!;
    node.showModal();
    const ac = new AbortController();
    api<StudioTitleDetail>(q("/api/v1/studio/title", { id }), { signal: ac.signal })
      .then(setDetail).catch(e => { if (!ac.signal.aborted) setError(e.message); });
    return () => { ac.abort(); node.close(); };
  }, [id]);

  function close() {
    if (!saving && (!dirty || window.confirm("Discard your episode edits?"))) onClose();
  }

  async function save(form: FormData) {
    if (!detail || saving || detail.multiEpisode) return;
    const value = (key: string) => String(form.get(key) || "").trim();
    const names = (key: string) => value(key).split("\n").map(v => v.trim()).filter(Boolean);
    setSaving(true);
    setError("");
    try {
      const updated = await api<StudioTitleDetail>(q("/api/v1/studio/title/nfo", { id, revision: detail.revision }), {
        method: "PUT",
        body: { ...detail.nfo, title: value("title"), plot: value("plot"), premiered: value("premiered"),
          runtime: Number(value("runtime")), directors: names("directors"), writers: names("writers") },
      });
      toast(updated.exportState === "paused" ? "Episode saved. NFO exports paused." : "Episode saved. NFO export queued.", "ok");
      onSaved();
    } catch (e) {
      setError((e as Error).message);
      setSaving(false);
    }
  }

  const field = "mt-1 w-full rounded-md border border-line-strong bg-surface px-2.5 py-2 text-sm text-ink";
  const n = detail?.nfo;
  const t = detail?.title;
  return (
    <dialog ref={dialog} aria-labelledby="episode-heading"
      onKeyDown={e => e.stopPropagation()} onCancel={e => { e.preventDefault(); close(); }}
      className="m-auto w-[min(94vw,580px)] max-h-[90dvh] rounded-xl border border-line bg-panel text-ink shadow-xl backdrop:bg-black/50">
      <form className="flex max-h-[88dvh] flex-col" onSubmit={e => { e.preventDefault(); void save(new FormData(e.currentTarget)); }} onChange={() => setDirty(true)}>
        <header className="flex items-center gap-3 border-b border-line px-5 py-4">
          <div className="min-w-0 flex-1">
            <div className="text-xs font-medium text-accent">{show} · {code}</div>
            <h2 id="episode-heading" className="truncate font-semibold">{n?.title || episode.title || episode.file}</h2>
          </div>
          <Button aria-label="Close episode" variant="ghost" disabled={saving} onClick={close}><X size={16} /></Button>
        </header>
        <div className="min-h-0 overflow-y-auto p-5 text-xs text-ink-2">
          {!detail && !error && <p role="status">Loading episode…</p>}
          {t && n && <>
            <div className="mb-4 rounded-lg bg-surface-2 p-3">
              <div className="font-medium text-ink">{[resolutionTag(t.width,t.height),t.videoCodec?.toUpperCase(),t.audioCodec?.toUpperCase(),formatBytes(t.sizeBytes)].filter(Boolean).join(" · ")}</div>
              <div className="mt-1 break-all">{episode.relPath}</div>
            </div>
            {detail.multiEpisode && <p className="mb-3 text-warn">This file contains multiple episodes. The first episode is read-only.</p>}
            {detail.exportState === "conflict" && <p className="mb-3 text-warn">Review the NFO conflict in the episode list before editing.</p>}
            <fieldset disabled={saving || detail.multiEpisode || detail.exportState === "conflict"} className="grid min-w-0 grid-cols-2 gap-3">
              <label className="col-span-2">Episode title<input className={field} required name="title" defaultValue={n.title} /></label>
              <label>Air date<input className={field} name="premiered" defaultValue={n.premiered} placeholder="YYYY-MM-DD" /></label>
              <label>Runtime (minutes)<input className={field} name="runtime" type="number" min="0" defaultValue={n.runtime || ""} /></label>
              <label className="col-span-2">Overview<textarea className={field} name="plot" rows={5} defaultValue={n.plot} /></label>
              <label>Directors<textarea className={field} name="directors" rows={2} defaultValue={n.directors?.join("\n")} /></label>
              <label>Writers<textarea className={field} name="writers" rows={2} defaultValue={n.writers?.join("\n")} /></label>
              <p className="col-span-2 text-ink-3">Enter one name per line.</p>
            </fieldset>
          </>}
        </div>
        {error && <p role="alert" className="px-5 pb-3 text-xs text-warn">{error}</p>}
        <footer className="flex justify-end gap-2 border-t border-line px-5 py-3">
          <Button onClick={close} disabled={saving}>{dirty ? "Cancel" : "Close"}</Button>
          <Button type="submit" variant="primary" loading={saving} disabled={!dirty}>Save episode</Button>
        </footer>
      </form>
    </dialog>
  );
}
