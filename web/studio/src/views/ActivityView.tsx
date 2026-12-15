import { useMemo, useState } from "react";
import {
  Activity,
  AlertCircle,
  CheckCircle2,
  FolderSearch,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  XCircle,
} from "lucide-react";
import { api } from "../lib/api";
import { cx, formatRelTime } from "../lib/format";
import type { InboxState, JobView, ScanStatus, StorageJob, StudioLib, UpkeepState, UpkeepTask } from "../lib/types";
import { Button, EmptyBox, ProgressBar } from "../components/ui";
import { useToast } from "../components/Toast";

type ActivityCategory = "all" | "scan" | "import" | "upkeep";

interface ActivityLogRow {
  key: string;
  category: Exclude<ActivityCategory, "all">;
  typeLabel: string;
  title: string;
  summary: string;
  status: "ok" | "warn" | "error";
  finishedAt?: string;
  timestamp: number;
  details?: Array<{ label?: string; text: string; tone?: "warn" | "muted" }>;
  retryReleaseId?: string;
}

function jobActive(j: JobView) {
  return j.status === "queued" || j.status === "running";
}

function formatUpkeepResult(t: UpkeepTask): string {
  if (t.error) return t.error;
  if (t.cancelled) return "Stopped";
  if (t.kind === "season-scan") return "Rescan finished";
  if (t.kind === "ratings") {
    return `${(t.changed || 0).toLocaleString()} ratings updated · ${(t.unchanged || 0).toLocaleString()} unchanged`;
  }
  if (t.kind === "rescrape") {
    const parts: string[] = [];
    parts.push(`${(t.changed || 0).toLocaleString()} title${t.changed === 1 ? "" : "s"} updated`);
    if (t.failed) parts.push(`${t.failed.toLocaleString()} failed`);
    return parts.join(" · ");
  }
  const added = t.added || 0;
  const parts: string[] = [];
  parts.push(`${added.toLocaleString()} file${added === 1 ? "" : "s"} added`);
  if (t.unavailable) parts.push(`${t.unavailable.toLocaleString()} unavailable online`);
  if (t.failed) parts.push(`${t.failed.toLocaleString()} failed`);
  return parts.join(" · ");
}

function upkeepKindLabel(t: UpkeepTask): string {
  if (t.kind === "season-scan") return t.stage || t.subject || "Season rescan";
  if (t.kind === "ratings") return t.dry ? "Ratings dry-run" : "Ratings update";
  if (t.kind === "rescrape") return t.stage || "Batch re-scrape";
  return "Library upkeep fill";
}

function formatScanSummary(s: ScanStatus): string {
  if (s.status === "failed" && s.message) return s.message;
  const imported = s.itemsImported || 0;
  const mediaFound = s.mediaFound || 0;
  const filesSeen = s.filesSeen || 0;
  const filesSkipped = s.filesSkipped || 0;
  const errors = s.errors || 0;
  const parts: string[] = [];
  if (imported > 0) parts.push(`${imported.toLocaleString()} imported`);
  parts.push(`${mediaFound.toLocaleString()} media`);
  if (filesSeen > 0) parts.push(`${filesSeen.toLocaleString()} files seen`);
  if (filesSkipped > 0) parts.push(`${filesSkipped.toLocaleString()} skipped`);
  if (errors > 0) parts.push(`${errors.toLocaleString()} error${errors === 1 ? "" : "s"}`);
  return parts.join(" · ");
}

function parseTime(iso?: string): number {
  if (!iso) return 0;
  const ms = Date.parse(iso);
  return Number.isNaN(ms) ? 0 : ms;
}

export function ActivityView({
  inbox,
  upkeep,
  scans = [],
  libraries = [],
  storageJob,
  onViewStorage,
  onReload,
  onTriggerScan,
  onCancelUpkeep,
}: {
  inbox: InboxState | null;
  upkeep: UpkeepState | null;
  scans?: ScanStatus[];
  libraries?: StudioLib[];
  storageJob: StorageJob | null;
  onViewStorage: () => void;
  onReload: () => void;
  onTriggerScan?: () => void;
  onCancelUpkeep: () => void;
}) {
  const { toast } = useToast();
  const [category, setCategory] = useState<ActivityCategory>("all");
  const [search, setSearch] = useState("");

  const libName = (id: string) => libraries.find((l) => l.id === id)?.name || id;

  const jobs = inbox?.jobs || [];
  const activeJobs = jobs.filter(jobActive);
  const doneJobs = jobs.filter((j) => !jobActive(j) && j.status !== "cancelled");
  const activeUpkeep = upkeep?.task?.running ? upkeep.task : null;
  const auditRunning = Boolean(upkeep?.audit?.auditing);
  const upkeepHistory = upkeep?.history || [];
  const runningScans = scans.filter((s) => s.status === "running");
  const doneScans = scans.filter((s) => s.status !== "running" && (s.finishedAt || s.startedAt));

  const runningCount =
    runningScans.length +
    activeJobs.length +
    (activeUpkeep ? 1 : 0) +
    (auditRunning ? 1 : 0) +
    (storageJob?.running ? 1 : 0);

  // Unified chronological history rows
  const allRows = useMemo<ActivityLogRow[]>(() => {
    const out: ActivityLogRow[] = [];

    if (storageJob?.finishedAt) {
      const result = storageJob.result;
      out.push({
        key: `storage-${storageJob.id}`,
        category: "upkeep",
        typeLabel: "Storage",
        title: storageJob.applying ? "Storage cleanup" : "Storage inspection",
        summary: storageJob.error || (result
          ? `${result.sceneNfosRemoved} release NFOs and ${result.clutterRemoved} artwork files removed · ${result.actorsConsolidated} portraits consolidated`
          : `${storageJob.report?.items?.length || 0} cleanup candidates`),
        status: storageJob.error ? "error" : result?.errors?.length ? "warn" : "ok",
        finishedAt: storageJob.finishedAt,
        timestamp: parseTime(storageJob.finishedAt),
        details: [{ text: `Job ${storageJob.id}` }],
      });
    }
    for (const s of doneScans) {
      const failed = s.status === "failed";
      const ts = s.finishedAt || s.startedAt;
      out.push({
        key: `scan-done-${s.libraryId}-${ts || ""}`,
        category: "scan",
        typeLabel: s.message === "incremental" ? "Inc. Scan" : "Scan",
        title: libName(s.libraryId),
        summary: formatScanSummary(s),
        status: failed ? "error" : s.errors > 0 ? "warn" : "ok",
        finishedAt: ts,
        timestamp: parseTime(ts),
      });
    }

    for (const t of upkeepHistory) {
      out.push({
        key: `upkeep-${t.id}`,
        category: "upkeep",
        typeLabel: t.kind === "season-scan" ? "Rescan" : t.kind === "ratings" ? "Ratings" : t.kind === "rescrape" ? "Re-scrape" : "Upkeep",
        title: upkeepKindLabel(t),
        summary: formatUpkeepResult(t),
        status: t.error ? "error" : t.failed > 0 || t.cancelled ? "warn" : "ok",
        finishedAt: t.finishedAt,
        timestamp: parseTime(t.finishedAt),
        details: t.issues?.map((iss) => ({ label: iss.title, text: iss.message, tone: "muted" as const })),
      });
    }

    for (const j of doneJobs) {
      const failed = j.status === "failed";
      const ts = j.finishedAt || j.createdAt;
      out.push({
        key: `job-${j.id}`,
        category: "import",
        typeLabel: "Import",
        title: j.title,
        summary: failed ? j.error || "Import failed" : j.target ? `Imported → ${j.target}` : "Imported",
        status: failed ? "error" : (j.warnings?.length || 0) > 0 ? "warn" : "ok",
        finishedAt: ts,
        timestamp: parseTime(ts),
        details: j.warnings?.map((w) => ({ text: w, tone: "warn" as const })),
        retryReleaseId: failed ? j.releaseId : undefined,
      });
    }

    out.sort((a, b) => b.timestamp - a.timestamp);
    return out;
  }, [doneScans, upkeepHistory, doneJobs, libraries, storageJob]);

  const counts = useMemo(() => {
    let scan = 0;
    let imp = 0;
    let up = 0;
    for (const r of allRows) {
      if (r.category === "scan") scan++;
      else if (r.category === "import") imp++;
      else up++;
    }
    return { all: allRows.length, scan, import: imp, upkeep: up };
  }, [allRows]);

  const visibleRows = useMemo(() => {
    const q = search.trim().toLowerCase();
    return allRows.filter((r) => {
      if (category !== "all" && r.category !== category) return false;
      if (q) {
        const hay = `${r.typeLabel} ${r.title} ${r.summary}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [allRows, category, search]);

  const cancelJob = async (id: number) => {
    try {
      await api(`/api/v1/inbox/jobs/${id}/cancel`, { method: "POST" });
      toast("Import cancelled");
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const retryJob = async (releaseId: string) => {
    try {
      await api(`/api/inbox/releases/${encodeURIComponent(releaseId)}/import`, { method: "POST" });
      toast("Import re-queued", "ok");
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Top workstation toolbar */}
      <div className="shrink-0 border-b border-line bg-panel px-4 py-2.5 flex flex-wrap items-center gap-2">
        <div className="inline-flex rounded-md border border-line bg-surface p-0.5">
          {(
            [
              ["all", `All (${counts.all})`],
              ["scan", `Scans (${counts.scan})`],
              ["import", `Imports (${counts.import})`],
              ["upkeep", `Upkeep (${counts.upkeep})`],
            ] as const
          ).map(([id, label]) => (
            <button
              key={id}
              type="button"
              onClick={() => setCategory(id)}
              className={cx(
                "h-6 rounded px-2.5 text-[12.5px] font-medium transition-colors cursor-pointer tabular-nums",
                category === id ? "bg-surface-2 text-ink shadow-sm" : "text-ink-3 hover:text-ink-2",
              )}
            >
              {label}
            </button>
          ))}
        </div>

        <label className="relative flex items-center flex-1 min-w-[180px] max-w-xs">
          <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter activity…"
            className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-2.5 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
          />
        </label>

        {runningCount > 0 && (
          <span className="inline-flex items-center gap-1.5 rounded-md border border-accent/35 bg-accent-soft px-2.5 h-7 text-[12px] font-medium text-accent tabular-nums">
            <Loader2 className="h-3 w-3 animate-spin" />
            {runningCount} active
          </span>
        )}

        <div className="ml-auto flex items-center gap-1.5">
          <Button size="sm" variant="ghost" onClick={onReload}>
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </Button>
          {onTriggerScan && (
            <Button size="sm" variant="secondary" disabled={runningScans.length > 0} onClick={onTriggerScan}>
              <FolderSearch className={cx("h-3.5 w-3.5", runningScans.length > 0 && "animate-pulse")} />
              {runningScans.length > 0 ? "Scanning…" : "Scan libraries"}
            </Button>
          )}
        </div>
      </div>

      {/* Running jobs strip */}
      {runningCount > 0 && (
        <div className="shrink-0 border-b border-line bg-rail divide-y divide-line">
          <div className="px-4 py-1.5 text-[11px] font-semibold uppercase tracking-wider text-accent">
            Running Now
          </div>

          {runningScans.map((s) => (
            <div key={`scan-${s.libraryId}`} className="px-4 py-2.5 flex items-center gap-4">
              <div className="flex items-center gap-2 w-52 shrink-0 min-w-0">
                <FolderSearch className="h-3.5 w-3.5 text-accent shrink-0" />
                <span className="truncate text-xs font-semibold text-ink">
                  {libName(s.libraryId)}
                  {s.message === "incremental" ? " (inc.)" : ""}
                </span>
              </div>
              <div className="flex-1 min-w-0">
                <ProgressBar
                  label={
                    (s.filesSeen || 0) > 0 || (s.mediaFound || 0) > 0
                      ? `${(s.filesSeen || 0).toLocaleString()} files seen · ${(s.mediaFound || 0).toLocaleString()} media found · ${(s.itemsImported || 0).toLocaleString()} imported`
                      : "Walking library folders…"
                  }
                  indeterminate
                />
              </div>
            </div>
          ))}

          {auditRunning && upkeep?.audit && (
            <div className="px-4 py-2.5 flex items-center gap-4">
              <div className="w-52 shrink-0 text-xs font-semibold text-ink">Library health audit</div>
              <div className="flex-1 min-w-0">
                <ProgressBar
                  label={`${upkeep.audit.stage || "Checking library"}${upkeep.audit.current ? ` · ${upkeep.audit.current}` : ""}`}
                  done={upkeep.audit.done || 0}
                  total={upkeep.audit.total || 0}
                  indeterminate={!upkeep.audit.total}
                />
              </div>
              <Button size="xs" variant="danger" onClick={onCancelUpkeep}>
                <XCircle className="h-3.5 w-3.5" />
                Stop
              </Button>
            </div>
          )}

          {storageJob?.running && (
            <div className="px-4 py-2.5 flex items-center gap-4">
              <div className="w-52 shrink-0 text-xs font-semibold text-ink">
                {storageJob.applying ? "Storage cleanup" : "Storage inspection"}
              </div>
              <div className="text-xs text-ink-2">
                {storageJob.id ? `Accepted by popcornd · Job ${storageJob.id}` : "Waiting for popcornd to confirm…"}
              </div>
            </div>
          )}

          {activeUpkeep && (
            <div className="px-4 py-2.5 flex items-center gap-4">
              <div className="w-52 shrink-0 truncate text-xs font-semibold text-ink">
                {upkeepKindLabel(activeUpkeep)}
              </div>
              <div className="flex-1 min-w-0">
                <ProgressBar
                  label={`${activeUpkeep.stage || "Working"}${activeUpkeep.current ? ` · ${activeUpkeep.current}` : ""}`}
                  done={activeUpkeep.done}
                  total={activeUpkeep.total}
                  indeterminate={!activeUpkeep.total}
                />
              </div>
              <Button size="xs" variant="danger" onClick={onCancelUpkeep}>
                <XCircle className="h-3.5 w-3.5" />
                Stop
              </Button>
            </div>
          )}

          {activeJobs.map((j) => {
            const hasTotal = (j.total || 0) > 0;
            const pct = hasTotal ? Math.min(100, Math.round(((j.done || 0) / (j.total || 1)) * 100)) : 0;
            return (
              <div key={j.id} className="px-4 py-2.5 flex items-center gap-4">
                <div className="w-52 shrink-0 truncate text-xs font-semibold text-ink">{j.title}</div>
                <div className="flex-1 min-w-0">
                  <ProgressBar
                    label={j.stage || j.status}
                    done={pct}
                    total={100}
                    indeterminate={j.status === "queued" || !hasTotal}
                  />
                </div>
                <Button size="xs" variant="danger" onClick={() => void cancelJob(j.id)}>
                  Cancel
                </Button>
              </div>
            );
          })}
        </div>
      )}

      {/* Full-bleed Activity log table */}
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
        {visibleRows.length > 0 && (
          <div
            className="shrink-0 grid items-center gap-3 border-b border-line bg-rail px-4 py-2 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3 select-none"
            data-layout="activity" style={{ gridTemplateColumns: "24px 86px minmax(160px,1fr) minmax(220px,2fr) 110px 76px" }}
          >
            <div />
            <div>Type</div>
            <div>Task</div>
            <div>Summary</div>
            <div className="text-right">Finished</div>
            <div className="text-right">Action</div>
          </div>
        )}

        <div className="flex-1 overflow-y-auto divide-y divide-line/60">
          {visibleRows.length === 0 ? (
            <EmptyBox
              icon={<Activity className="h-7 w-7" />}
              title={allRows.length === 0 ? "No recent activity" : "No matching activity"}
              subtitle={
                allRows.length === 0
                  ? "Library scans, imports, upkeep runs, and ratings updates appear here."
                  : "Try switching the category filter or clearing your search."
              }
            />
          ) : (
            visibleRows.map((row) => (
              <div key={row.key} className="hover:bg-surface/60 transition-colors">
                <div
                  data-layout="activity" style={{ gridTemplateColumns: "24px 86px minmax(160px,1fr) minmax(220px,2fr) 110px 76px" }}
                  className="grid items-center gap-3 px-4 py-2.5 text-[12.5px]"
                >
                  <div className="flex items-center justify-center">
                    {row.status === "error" ? (
                      <AlertCircle className="h-4 w-4 text-danger" />
                    ) : row.status === "warn" ? (
                      <AlertCircle className="h-4 w-4 text-warn" />
                    ) : (
                      <CheckCircle2 className="h-4 w-4 text-ok" />
                    )}
                  </div>

                  <div>
                    <span className="inline-flex rounded border border-line bg-surface px-1.5 py-0.5 text-[11px] font-semibold uppercase tracking-wide text-ink-2">
                      {row.typeLabel}
                    </span>
                  </div>

                  <div className="truncate font-medium text-ink" title={row.title}>
                    {row.title}
                  </div>

                  <div
                    className={cx(
                      "truncate tabular-nums",
                      row.status === "error" ? "text-danger" : "text-ink-2",
                    )}
                    title={row.summary}
                  >
                    {row.summary}
                  </div>

                  <div className="text-right text-[12px] text-ink-3 tabular-nums">
                    {formatRelTime(row.finishedAt)}
                  </div>

                  <div className="flex justify-end">
                    {row.key.startsWith("storage-") ? (
                      <Button size="xs" onClick={onViewStorage}>Results</Button>
                    ) : row.retryReleaseId ? (
                      <Button size="xs" variant="secondary" onClick={() => void retryJob(row.retryReleaseId!)}>
                        <RotateCcw className="h-3 w-3" />
                        Retry
                      </Button>
                    ) : null}
                  </div>
                </div>

                {row.details && row.details.length > 0 && (
                  <div className="mx-4 mb-2.5 ml-10 rounded-md border border-line bg-panel px-3 py-1.5 text-[12px] space-y-0.5">
                    {row.details.map((d, idx) => (
                      <div key={idx} className={d.tone === "warn" ? "text-warn" : "text-ink-3"}>
                        {d.label && <span className="font-medium text-ink-2 mr-1.5">{d.label}:</span>}
                        {d.text}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
