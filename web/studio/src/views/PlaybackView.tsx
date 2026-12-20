import { useEffect, useState } from "react";
import { api, q } from "../lib/api";
import { Button } from "../components/ui";

interface Session {
  id: number;
  username: string;
  title: string;
  library: string;
  startedAt: string;
  lastAt: string;
  state: "start" | "playing" | "paused" | "ended";
  positionMs: number;
  durationMs: number;
  completed: boolean;
}

interface Page {
  sessions: Session[];
  more: boolean;
}

const states = { start: "Started", playing: "Playing", paused: "Paused", ended: "Ended" };
const date = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "medium" });

function position(ms: number) {
  const seconds = Math.floor(ms / 1000);
  const pad = (n: number) => String(n).padStart(2, "0");
  const hours = Math.floor(seconds / 3600);
  return (hours ? hours + ":" : "") + pad(Math.floor(seconds / 60) % 60) + ":" + pad(seconds % 60);
}

export function PlaybackView() {
  const [search, setSearch] = useState("");
  const [cursors, setCursors] = useState<number[]>([]);
  const [page, setPage] = useState<Page>();
  const [error, setError] = useState("");
  const before = cursors.at(-1);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setError("");
    setPage(undefined);
    async function load() {
      try {
        const data = await api<Page>(q("/api/v1/studio/playback", { q: search.trim(), before }), { signal });
        if (signal.aborted) return;
        setPage(data);
        setError("");
      } catch (e) {
        if (signal.aborted) return;
        setError(e instanceof Error ? e.message : "Could not load playback");
      }
      timer = window.setTimeout(load, 15000);
    }
    let timer = window.setTimeout(load, search ? 250 : 0);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [search, before]);

  return (
    <div className="h-full overflow-y-auto p-4 text-sm text-ink">
      <div className="mx-auto max-w-6xl space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="font-display text-base font-bold">Playback history</h2>
            <p className="text-xs text-ink-2">All accounts · Local time · Refreshes every 15 seconds</p>
          </div>
          <input type="search" aria-label="Search by username or title" placeholder="Search by username or title"
            className="w-full rounded-md border border-line bg-panel px-3 py-2 text-sm sm:w-72"
            value={search} onChange={(e) => { setSearch(e.target.value); setCursors([]); }} />
        </div>
        {error && <p role="alert" className="text-danger">{error}</p>}
        {!page && !error && <p role="status">Loading playback…</p>}
        {page && !page.sessions.length && <p className="text-ink-2">
          {search ? "No matching sessions." : "No playback sessions recorded yet."}
        </p>}
        {!!page?.sessions.length && (
          <ul className="divide-y divide-line rounded-lg border border-line bg-panel">
            {page.sessions.map((s) => (
              <li key={s.id} className="grid items-center gap-2 p-4 text-xs text-ink-2 md:grid-cols-[1fr_2fr_1.2fr_2fr] md:gap-4">
                <strong className="break-all text-sm text-ink">{s.username}</strong>
                <div className="min-w-0 break-words">
                  <div className="text-sm font-medium text-ink">{s.title}</div>
                  {s.library}
                </div>
                <div>
                  <div className={s.state === "ended" ? "font-medium" : "font-semibold text-accent"}>
                    {s.completed && s.state === "ended" ? "Completed" : states[s.state]}
                  </div>
                  <div className="tabular-nums">{position(s.positionMs)}{s.durationMs > 0 && " / " + position(s.durationMs)}</div>
                </div>
                <div>
                  <div>Started <time dateTime={s.startedAt}>{date.format(new Date(s.startedAt))}</time></div>
                  <div>Last report <time dateTime={s.lastAt}>{date.format(new Date(s.lastAt))}</time></div>
                </div>
              </li>
            ))}
          </ul>
        )}
        {(before || page?.more) && (
          <div className="flex justify-end gap-2">
            <Button disabled={!before} onClick={() => setCursors(cursors.slice(0, -1))}>Newer</Button>
            <Button disabled={!page?.more} onClick={() => {
              const last = page?.sessions.at(-1);
              if (last) setCursors([...cursors, last.id]);
            }}>Older</Button>
          </div>
        )}
      </div>
    </div>
  );
}
