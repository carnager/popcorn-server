import { useEffect, useState } from "react";
import { api } from "../lib/api";
import type { StudioHygieneReport, StudioHygieneResult } from "../lib/types";
import { Button } from "../components/ui";

export function MetadataHealth({ onOpenTitle, onChanged }: {
  onOpenTitle: (id: string) => void;
  onChanged: () => void;
}) {
  const [report, setReport] = useState<StudioHygieneReport>();
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState("");
  const [limit, setLimit] = useState(50);
  const [reload, setReload] = useState(0);
  const [error, setError] = useState("");
  const [result, setResult] = useState<StudioHygieneResult>();
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    const load = async () => {
      try {
        const next = await api<StudioHygieneReport>("/api/studio/metadata/health", { signal: controller.signal });
        if (controller.signal.aborted) return;
        setReport(next);
        setError("");
        if (next.pending) timer = window.setTimeout(load, 2000);
      } catch (e) {
        if (!controller.signal.aborted) setError((e as Error).message);
      }
    };
    void load();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [reload]);

  const items = report?.items || [];
  const visible = items.filter(item => (!kind || item.kind === kind) &&
    [item.title, item.relPath, item.detail].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
  const repair = async (target: "missing_tmdb" | "dead_thumbs") => {
    const ids = visible.filter(item => item.kind === target).map(item => item.id);
    const action = target === "missing_tmdb" ? "Look up missing IDs on TMDb" : "Replace legacy actor links or remove broken references";
    if (!ids.length || !window.confirm(`${action} for ${ids.length} matching titles? Changes are saved in popcornd and queued for NFO export.`)) return;
    setBusy(true);
    setResult(undefined);
    try {
      const updated = await api<StudioHygieneResult>("/api/studio/hygiene/apply", {
        method: "POST", body: { ids, fillTmdbIds: target === "missing_tmdb", fixDeadThumbs: target === "dead_thumbs" },
      });
      setResult(updated);
      setReload(n => n + 1);
      if (updated.filesModified) onChanged();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };

  return <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
    <div className="mx-auto max-w-5xl space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="font-semibold">{report ? `${report.scannedNfos.toLocaleString()} metadata records checked · ${items.length.toLocaleString()} findings` : "Metadata health"}</h2>
        <Button size="xs" disabled={busy} onClick={() => setReload(n => n + 1)}>Refresh results</Button>
      </div>
      <p className="text-xs text-ink-2">popcornd checks saved movies, shows and episodes after each change, even while storage is offline. Multiple records can share one NFO file.</p>
      {error && <p role="alert" className="text-danger">{error}</p>}
      {report?.pending ? <p role="status">{report.pending.toLocaleString()} documents waiting for checks…</p> : null}
      {result && <div role="status" className="text-xs">
        {result.filesModified} updated · {result.tmdbIdsAdded} IDs added · {result.thumbsReplaced} links replaced · {result.thumbsStripped} removed
        {result.errors?.map((e, i) => <p key={i} className="text-warn">{e}</p>)}
      </div>}
      {report && !report.pending && !items.length && <p className="text-ok">{report.scannedNfos ? "No issues found." : "No saved metadata yet."}</p>}
      {items.length > 0 && <>
        <div className="flex flex-wrap items-center gap-2">
          <input type="search" aria-label="Filter findings" placeholder="Search findings…" className="h-8 min-w-0 flex-1 rounded border border-line bg-panel px-2 text-xs"
            value={query} onChange={e => { setQuery(e.target.value); setLimit(50); }} />
          <select aria-label="Issue type" className="h-8 rounded border border-line bg-panel px-2 text-xs" value={kind}
            onChange={e => { setKind(e.target.value); setLimit(50); }}>
            <option value="">All findings</option>
            {Object.entries({ missing_tmdb: "Missing TMDb IDs", dead_thumbs: "Legacy actor links", duplicate: "Shared IDs", unmatched: "No provider ID", invalid: "Invalid XML", incomplete: "Missing title", inconsistent: "Wrong document type", missing: "Missing XML" }).map(([id, label]) =>
              <option key={id} value={id}>{label}</option>)}
          </select>
        </div>
        {(["dead_thumbs", "missing_tmdb"] as const).some(k => visible.some(i => i.kind === k)) && <details className="rounded border border-line bg-panel p-3 text-xs">
          <summary>Repair matching titles</summary>
          <p className="mb-2 text-ink-2">Repairs may contact TMDb and image providers. Only matching results are changed, including those below the current page.</p>
          {(["dead_thumbs", "missing_tmdb"] as const).map(k => {
            const count = visible.filter(i => i.kind === k).length;
            return count > 0 && <Button key={k} className="mr-2" disabled={busy || !!report?.pending} onClick={() => void repair(k)}>
              {k === "missing_tmdb" ? "Fill TMDb IDs" : "Repair actor links"} ({count})
            </Button>;
          })}
        </details>}
        {busy && <p role="status">Repairing metadata…</p>}
        {!visible.length && <p>No matching findings</p>}
        {visible.slice(0, limit).map(item => <div key={item.id + item.kind} className="flex flex-wrap items-center gap-2 border-b border-line pb-3">
          <div className="min-w-0 flex-1 basis-56">
            <div className="break-words font-medium">{item.title}</div>
            <div className="break-all text-xs text-ink-3">{item.relPath}</div>
          </div>
          <span className="text-xs text-warn">{item.detail}</span>
          {item.id && !item.id.startsWith("e:") && <Button size="xs" onClick={() => onOpenTitle(item.id!)}>Inspect</Button>}
        </div>)}
        {visible.length > limit && <Button onClick={() => setLimit(limit + 50)}>Show more</Button>}
      </>}
    </div>
  </div>;
}
