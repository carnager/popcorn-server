import { useEffect, useRef, useState } from "react";
import { Captions, Download, Undo2 } from "lucide-react";
import { Button } from "../components/ui";
import { api, getToken } from "../lib/api";

type Track = { id: string; name: string; backup: boolean };
type Listing = { available: boolean; tracks: Track[] };
type Report = {
  needsAudio?: false;
  reference: string;
  total: number;
  agreement?: { before: number; after: number };
  changed: number;
  minMs: number;
  maxMs: number;
  token?: string;
  samples: { before: string; after: string }[];
};
type Result = Report | { needsAudio: true };
type Action = "analyze" | "audio" | "apply" | "undo" | "download";

function offset(ms: number) {
  return `${ms > 0 ? "+" : ""}${(ms / 1000).toFixed(3)} s`;
}

function TimingPreview({ report }: { report: Report }) {
  return <>
    <div className="text-ink-3">{report.reference} · {report.total} cues</div>
    {report.changed === 0 ? <p>No timing changes suggested.</p> : <>
      <p className="font-medium text-ink">
        {report.changed} cues changed · {offset(report.minMs)}
        {report.maxMs !== report.minMs && ` to ${offset(report.maxMs)}`}
      </p>
      {report.agreement && <p>
        Starts within 0.5 s of the reference · {report.agreement.before} → {report.agreement.after} of {report.total}
      </p>}
      <div className="grid grid-cols-2 gap-1 font-mono tabular-nums">
        <span className="text-ink-3">Current start</span><span className="text-ink-3">Proposed start</span>
        {report.samples.flatMap(({ before, after }, i) => [
          <span key={`b${i}`}>{before}</span>, <span key={`a${i}`}>{after}</span>,
        ])}
      </div>
      <p>Apply replaces this subtitle and keeps the original beside the movie for undo.</p>
    </>}
  </>;
}

export function SubtitleRepair({ itemId, onChanged }: { itemId: number; onChanged: () => void }) {
  const path = `/api/studio/items/${itemId}/subtitles`;
  const [list, setList] = useState<Listing>();
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState<{ id: string; action: Action }>();
  const [preview, setPreview] = useState<{ id: string; result: Result }>();
  const analysis = useRef<AbortController | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    api<Listing>(path, { signal: controller.signal }).then(setList).catch(e => {
      if (!controller.signal.aborted) setError(e.message);
    });
    return () => { controller.abort(); analysis.current?.abort(); };
  }, [path]);

  async function run(track: Track, action: Action, token?: string) {
    setBusy({ id: track.id, action });
    setError("");
    setMessage("");
    const analyzing = action === "analyze" || action === "audio";
    const controller = analyzing ? new AbortController() : null;
    analysis.current = controller;
    try {
      if (action === "download") {
        const bearer = getToken();
        const response = await fetch(`/api/v1/items/${itemId}/external-subtitles/${track.id}`, {
          headers: bearer ? { Authorization: `Bearer ${bearer}` } : {},
        });
        if (!response.ok) throw new Error("Could not download subtitle.");
        const link = document.createElement("a");
        link.href = URL.createObjectURL(await response.blob());
        link.download = track.name;
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 10000);
        return;
      }
      setPreview(undefined);
      const result = await api<Result>(`${path}/${track.id}/${action}`, {
        method: "POST", body: { token }, signal: controller?.signal,
      });
      if (analyzing) {
        setPreview({ id: track.id, result });
      } else {
        setMessage(action === "undo" ? "Original subtitle restored." : "Timing fix applied. You can undo it below.");
        onChanged();
        setList(await api<Listing>(path));
      }
    } catch (e) {
      if (!controller?.signal.aborted) setError(e instanceof Error ? e.message : "Subtitle operation failed.");
    } finally {
      setBusy(undefined);
      analysis.current = null;
    }
  }

  if (!error && !list?.tracks.length) return null;
  return <section className="flex flex-col gap-2 text-xs">
    <h3 className="flex items-center gap-1.5 text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
      <Captions className="h-3.5 w-3.5" /> External subtitles
    </h3>
    {list && !list.available && <p className="text-ink-3">Install alass on the server to enable sync analysis.</p>}
    {error && <p role="alert" className="text-danger">{error}</p>}
    {message && <p role="status" className="text-ink-2">{message}</p>}
    <div className="divide-y divide-line rounded-lg border border-line bg-surface">
      {list?.tracks.map(track => {
        const result = preview?.id === track.id ? preview.result : undefined;
        const running = busy?.id === track.id ? busy.action : undefined;
        return <div key={track.id} className="p-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className="min-w-24 flex-1 truncate font-mono text-ink-2" title={track.name}>{track.name}</span>
            <Button size="xs" variant="ghost" title="Download subtitle" aria-label={`Download ${track.name}`}
              disabled={!!busy} onClick={() => run(track, "download")}><Download className="h-3.5 w-3.5" /></Button>
            {track.backup ?
              <Button size="xs" disabled={!!busy} loading={running === "undo"} onClick={() => run(track, "undo")}>
                <Undo2 className="h-3.5 w-3.5" /> Undo fix
              </Button> :
              list.available && !result && <Button size="xs" disabled={!!busy} loading={!!running && running !== "download"}
                onClick={() => run(track, "analyze")}>
                {running === "audio" ? "Analyzing audio…" : running === "analyze" ? "Analyzing…" : running === "apply" ? "Applying…" : "Analyze sync"}
              </Button>}
            {(running === "analyze" || running === "audio") &&
              <Button size="xs" onClick={() => analysis.current?.abort()}>Cancel</Button>}
          </div>
          {result && <div className="mt-2 flex flex-col gap-2 rounded-md bg-panel p-3 text-ink-2" aria-live="polite">
            {result.needsAudio ?
              <p>No usable embedded text reference found. Analyzing audio can read the entire movie from storage and may take several minutes.</p>
              : <TimingPreview report={result} />}
            <div className="flex gap-2">
              {result.needsAudio ?
                <Button size="xs" variant="primary" disabled={!!busy} onClick={() => run(track, "audio")}>Analyze audio</Button>
                : result.token && <Button size="xs" variant="primary" disabled={!!busy} onClick={() => run(track, "apply", result.token)}>Apply fix</Button>}
              <Button size="xs" onClick={() => setPreview(undefined)}>{!result.needsAudio && !result.changed ? "Close" : "Cancel"}</Button>
            </div>
          </div>}
        </div>;
      })}
    </div>
  </section>;
}
