import { useEffect, useRef, useState } from "react";
import { api, q } from "../lib/api";
import { Button } from "../components/ui";

interface DocumentStatus {
  id: string;
  library: string;
  path: string;
  attempts: number;
  due: number;
  state: "pending" | "paused" | "conflict";
  message?: string;
}

interface Queue {
  agentState?: "connected" | "offline";
  rate: number;
  lastSuccess: number;
  documents: DocumentStatus[];
  paused: string[];
}

interface Review {
  disk: string;
  saved: string;
  revision: number;
  fingerprint: string;
}

export function ExportQueue({ onSettings, onChanged }: { onSettings: () => void; onChanged: () => void }) {
  const [queue, setQueue] = useState<Queue>();
  const [error, setError] = useState("");
  const [filter, setFilter] = useState("");
  const [limit, setLimit] = useState(30);
  const [revision, refresh] = useState(0);
  const [review, setReview] = useState<{ doc: DocumentStatus; copies: Review }>();
  const [busy, setBusy] = useState(false);
  const panel = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    const load = async () => {
      try {
        const next = await api<Queue>("/api/v1/studio/exports", { signal: controller.signal });
        if (controller.signal.aborted) return;
        setQueue(next);
        setError("");
        if (next.agentState || next.documents.some(doc => doc.state === "pending")) timer = window.setTimeout(load, 8000);
      } catch (e) {
        if (!controller.signal.aborted) setError((e as Error).message);
      }
    };
    void load();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [revision]);

  const compare = async (doc: DocumentStatus) => {
    setBusy(true);
    setError("");
    setReview(undefined);
    try {
      const copies = await api<Review>(q("/api/v1/studio/title/export", { id: doc.id }));
      setReview({ doc, copies });
      panel.current?.scrollTo(0, 0);
    } catch (e) {
      setError((e as Error).message);
      panel.current?.scrollTo(0, 0);
    } finally { setBusy(false); }
  };

  const resolve = async (choice: "disk" | "saved") => {
    if (!review || busy) return;
    const { doc, copies } = review;
    if (!window.confirm(choice === "disk" ? "Replace the saved metadata with the file on disk?" : "Replace the NFO on disk with the saved metadata?")) return;
    setBusy(true);
    try {
      await api(q("/api/v1/studio/title/export", { id: doc.id }), {
        method: "POST", body: { choice, revision: copies.revision, fingerprint: copies.fingerprint },
      });
      setReview(undefined);
      refresh(n => n + 1);
      onChanged();
    } catch (e) {
      setReview(undefined);
      setError((e as Error).message);
    } finally { setBusy(false); }
  };

  const control = async (body: {rate: number} | {syncNow: true}) => {
    setBusy(true);
    setError("");
    try {
      await api("/api/studio/exports/control", { method: "POST", body });
      refresh(n => n + 1);
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };

  const docs = queue?.documents ?? [];
  const pending = docs.filter(doc => doc.state === "pending").length;
  const paused = docs.filter(doc => doc.state === "paused").length;
  const retries = docs.filter(doc => doc.state === "pending" && doc.attempts > 0).length;
  const visible = docs.filter(doc => (doc.library + " " + doc.path + " " + doc.state).toLowerCase().includes(filter.toLowerCase()));
  const conflicts = docs.filter(doc => doc.state === "conflict").length;
  return (
    <div ref={panel} className="h-full overflow-y-auto p-4 text-sm">
      <div className="mx-auto max-w-5xl space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="font-semibold">NFO synchronization</h2>
          <div className="flex items-center gap-2">
            {pending > 0 && <Button variant="primary" disabled={busy} onClick={() => void control({syncNow: true})}>Sync now ({pending})</Button>}
            <Button disabled={busy} onClick={() => refresh(n => n + 1)}>Refresh</Button>
          </div>
        </div>
        {error && <p role="alert" className="text-danger">{error}</p>}
        {queue && <p role="status" className="text-ink-2">{docs.length
          ? `${pending - retries} queued · ${retries} retrying · ${paused} paused · ${conflicts} conflicts.`
          : "No pending exports or conflicts."} Edits are saved in popcornd before files are updated.</p>}
        {queue && <div className="space-y-3 text-xs text-ink-2">
          {queue.agentState && <p className={queue.agentState === "offline" ? "text-warn" : "text-ink-2"}>
            {queue.agentState === "connected" ? "NAS agent connected" : "NAS agent offline · queued exports resume when it reconnects"}
          </p>}
          {queue.lastSuccess > 0 && <p>Last successful export · {new Date(queue.lastSuccess * 1000).toLocaleString()}</p>}
          <details className="rounded border border-line bg-panel p-3">
            <summary>Export speed · up to {queue.rate} files per second</summary>
            <label>Maximum files per second
              <select value={queue.rate} disabled={busy} className="ml-2 rounded border border-line bg-surface px-2 py-1"
                onChange={e => void control({rate: Number(e.target.value)})}>
                {Array.from({length: 32}, (_, i) => <option key={i} value={i + 1}>{i + 1}</option>)}
              </select>
            </label>
            <p className="mt-2">Lower this limit for slow storage. Sync now skips retry delays and keeps the speed limit, pauses and conflict checks in place.</p>
          </details>
        </div>}
        {!queue && !error && <p>Loading exports…</p>}
        {!!queue?.paused.length && <div className="flex flex-wrap items-center gap-3 text-warn">
          Exports paused for {queue.paused.join(", ")}
          <Button onClick={onSettings}>Manage libraries</Button>
        </div>}
        {review && <section className="space-y-3 rounded-lg border border-warn/40 bg-panel p-3">
          <h3 className="break-all font-semibold">{review.doc.path}</h3>
          <div className="grid gap-3 md:grid-cols-2">
            {(["saved", "disk"] as const).map(choice => <div key={choice} className="min-w-0">
              <strong>{choice === "saved" ? "Saved in popcornd" : "On disk"}</strong>
              <pre className="my-2 max-h-64 overflow-auto bg-canvas p-2 text-xs">{review.copies[choice] || "File missing"}</pre>
              <Button disabled={busy || !review.copies[choice]} onClick={() => void resolve(choice)}>
                {choice === "saved" ? "Replace file with saved version" : "Import file into database"}
              </Button>
            </div>)}
          </div>
          <Button variant="ghost" disabled={busy} onClick={() => setReview(undefined)}>Cancel</Button>
        </section>}
        {docs.length > 0 && <>
          <input className="w-full rounded-md border border-line bg-panel p-2" type="search" aria-label="Filter exports"
            placeholder="Search by library, file or state" value={filter} onChange={e => { setFilter(e.target.value); setLimit(30); }} />
          {!visible.length && <p>No matching files</p>}
          {visible.slice(0, limit).map(doc => <div key={doc.id} className="flex flex-wrap items-center gap-3 border-b border-line pb-3">
            <div className="min-w-0 flex-1 basis-64">
              <div className="break-all text-xs text-ink-2">{doc.library} · {doc.path}</div>
              {doc.message && <div className="break-words text-xs text-warn">{doc.message}</div>}
              {doc.state === "pending" && doc.attempts > 0 && <div className="text-xs text-ink-3">
                Attempts · {doc.attempts} · {doc.due * 1000 > Date.now() ? "Next retry " + new Date(doc.due * 1000).toLocaleTimeString() : "Retry queued"}
              </div>}
            </div>
            {doc.state === "conflict" ? <Button disabled={busy} onClick={() => void compare(doc)}>Review conflict</Button>
              : <span>{doc.state === "paused" ? "Paused" : doc.message ? "Retry scheduled" : "Pending"}</span>}
          </div>)}
          {visible.length > limit && <Button onClick={() => setLimit(limit + 30)}>Show more</Button>}
        </>}
      </div>
    </div>
  );
}
