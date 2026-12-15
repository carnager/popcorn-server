import { ChevronRight, Loader2, WifiOff } from "lucide-react";
import type { InboxState, ScanStatus, StorageJob, StudioLib, UpkeepState } from "../lib/types";
import { ProgressBar } from "./ui";

type Task = { label: string; current?: string; done?: number; total?: number };

export function BackgroundProgress({ storage, upkeep, scans, libraries, inbox, disconnected, onJobs }: {
  storage: StorageJob | null;
  upkeep: UpkeepState | null;
  scans: ScanStatus[];
  libraries?: StudioLib[];
  inbox: InboxState | null;
  disconnected: boolean;
  onJobs?: () => void;
}) {
  const tasks: Task[] = [];
  if (storage?.running) {
    const p = storage.progress;
    const name = storage.applying ? "Storage cleanup" : "Storage inspection";
    tasks.push(!storage.id ? { label: storage.applying ? "Sending cleanup request" : "Sending inspection request" } : { ...p, label: p?.stage ? `${name} · ${p.stage}` : name });
  }
  if (upkeep?.task?.running) tasks.push({ ...upkeep.task, label: upkeep.task.stage || "Updating library" });
  if (upkeep?.audit.auditing) tasks.push({ ...upkeep.audit, label: upkeep.audit.stage || "Checking library" });
  const imports = inbox?.jobs.filter(j => j.status === "running" || j.status === "queued") || [];
  for (const j of imports.filter(j => j.status === "running")) {
    tasks.push({ label: j.stage || "Importing", current: j.title, done: j.done, total: j.total });
  }
  for (const scan of scans) {
    const library = libraries?.find(l => l.id === scan.libraryId)?.name || scan.libraryId;
    tasks.push({ label: `Scanning ${library}`, current: `${scan.filesSeen.toLocaleString()} files seen · ${scan.itemsImported.toLocaleString()} imported` });
  }
  if (inbox?.matching) tasks.push({ label: "Matching titles", done: inbox.matchDone, total: inbox.matchTotal });
  else if (inbox?.scanning) tasks.push({ label: "Checking inbox" });
  const queued = imports.filter(j => j.status === "queued").length;
  if (queued) tasks.push({ label: `${queued} queued for import` });
  const task = tasks[0];
  if (!task) return null;
  return (
    <section aria-label="Background activity" className="shrink-0 flex items-center gap-3 border-b border-accent/30 bg-accent-soft/35 px-4 py-2">
      {disconnected ? <WifiOff className="h-4 w-4 shrink-0 text-warn" /> : <Loader2 className="h-4 w-4 shrink-0 animate-spin text-accent" />}
      <div className="min-w-0 flex-1">
        {disconnected && <div role="status" className="text-xs font-medium text-warn">Progress unavailable · reconnecting…</div>}
        {task.total ? <ProgressBar label={task.label} done={task.done} total={task.total} /> :
          <div className="truncate text-xs font-medium text-ink">{task.label}…</div>}
        {task.current && <div className="mt-1 truncate text-xs text-ink-2" title={task.current}>{task.current}</div>}
      </div>
      {onJobs && <button type="button" className="flex items-center gap-1 shrink-0 cursor-pointer text-xs font-semibold text-accent" onClick={onJobs}>
        {tasks.length > 1 ? `Jobs (${tasks.length})` : "View job"} <ChevronRight className="h-3.5 w-3.5" />
      </button>}
    </section>
  );
}
