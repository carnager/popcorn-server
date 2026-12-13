import { Activity, AlertCircle, CheckCircle2, FolderSearch, RefreshCw, RotateCcw, XCircle } from "lucide-react";
import { api } from "../lib/api";
import { cx, formatRelTime } from "../lib/format";
import type { InboxState, JobView, ScanStatus, StudioLib, UpkeepState, UpkeepTask } from "../lib/types";
import { Button, EmptyBox, ProgressBar } from "../components/ui";
import { useToast } from "../components/Toast";

function jobActive(j: JobView) {
  return j.status === "queued" || j.status === "running";
}

function formatUpkeepResult(t: UpkeepTask): string {
  if (t.error) return t.error;
  if (t.cancelled) return "Stopped";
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
  if (t.kind === "ratings") return "Ratings update";
  if (t.kind === "rescrape") return t.stage || "Batch re-scrape";
  return "Library upkeep fill";
}

function formatScanSummary(s: ScanStatus): string {
  if (s.status === "failed" && s.message) return s.message;
  const parts: string[] = [];
  if (s.itemsImported > 0) parts.push(`${s.itemsImported.toLocaleString()} imported`);
  parts.push(`${(s.mediaFound || 0).toLocaleString()} media`);
  if (s.filesSeen > 0) parts.push(`${s.filesSeen.toLocaleString()} files seen`);
  if (s.filesSkipped > 0) parts.push(`${s.filesSkipped.toLocaleString()} skipped`);
  if (s.errors > 0) parts.push(`${s.errors.toLocaleString()} error${s.errors === 1 ? "" : "s"}`);
  return parts.join(" · ");
}

export function ActivityView({
  inbox,
  upkeep,
  scans = [],
  libraries = [],
  scanningHygiene = false,
  applyingHygiene = false,
  onReload,
  onTriggerScan,
  onCancelUpkeep,
}: {
  inbox: InboxState | null;
  upkeep: UpkeepState | null;
  scans?: ScanStatus[];
  libraries?: StudioLib[];
  scanningHygiene?: boolean;
  applyingHygiene?: boolean;
  onReload: () => void;
  onTriggerScan?: () => void;
  onCancelUpkeep: () => void;
}) {
  const { toast } = useToast();
  const libName = (id: string) => libraries.find((l) => l.id === id)?.name || id;

  const jobs = inbox?.jobs || [];
  const activeJobs = jobs.filter(jobActive);
  const doneJobs = jobs.filter((j) => !jobActive(j) && j.status !== "cancelled");
  const activeUpkeep = upkeep?.task?.running ? upkeep.task : null;
  const auditRunning = Boolean(upkeep?.audit?.auditing);
  const upkeepHistory = upkeep?.history || [];
  const runningScans = scans.filter((s) => s.status === "running");
  const doneScans = scans.filter((s) => s.status !== "running" && (s.finishedAt || s.startedAt));

  const hasRunning =
    activeJobs.length > 0 ||
    Boolean(activeUpkeep) ||
    auditRunning ||
    runningScans.length > 0 ||
    scanningHygiene ||
    applyingHygiene;
  const hasHistory = doneJobs.length > 0 || upkeepHistory.length > 0 || doneScans.length > 0;

  const cancelJob = async (id: number) => {
    try {
      await api(`/api/inbox/jobs/${id}/cancel`, { method: "POST" });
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
    <div className="flex h-full flex-col overflow-y-auto p-4 gap-4 max-w-4xl">
      {/* Header actions */}
      <div className="flex items-center justify-between gap-2">
        <div>
          <h1 className="font-display text-base font-bold text-ink">Activity</h1>
          <p className="text-[12.5px] text-ink-3">Library scans, imports, upkeep fills, and audits.</p>
        </div>
        {onTriggerScan && (
          <Button size="sm" variant="secondary" disabled={runningScans.length > 0} onClick={onTriggerScan}>
            <RefreshCw className={cx("h-3.5 w-3.5", runningScans.length > 0 && "animate-spin")} />
            {runningScans.length > 0 ? "Scanning…" : "Scan libraries"}
          </Button>
        )}
      </div>

      {/* Running section */}
      {hasRunning && (
        <section className="flex flex-col gap-2">
          <h2 className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
            Running Now
          </h2>

          {runningScans.map((s) => (
            <div key={`scan-${s.libraryId}`} className="rounded-xl border border-accent/35 bg-surface p-3.5 flex items-center gap-4">
              <div className="flex-1 min-w-0">
                <div className="flex items-center gap-2 text-xs font-semibold text-ink mb-1.5">
                  <FolderSearch className="h-3.5 w-3.5 text-accent shrink-0" />
                  <span>
                    Scanning {libName(s.libraryId)}
                    {s.message === "incremental" ? " (incremental)" : ""}
                  </span>
                </div>
                <ProgressBar
                  label={
                    s.filesSeen > 0 || s.mediaFound > 0
                      ? `${s.filesSeen.toLocaleString()} files seen · ${s.mediaFound.toLocaleString()} media found · ${s.itemsImported.toLocaleString()} imported`
                      : "Walking library folders…"
                  }
                  indeterminate
                />
              </div>
            </div>
          ))}

          {auditRunning && (
            <div className="rounded-xl border border-accent/35 bg-surface p-3.5 flex items-center gap-4">
              <div className="flex-1 min-w-0">
                <div className="text-xs font-semibold text-ink mb-1.5">Library health audit</div>
                <ProgressBar label="Checking NFOs, artwork, trailers, and actor portraits…" indeterminate />
              </div>
            </div>
          )}

          {(scanningHygiene || applyingHygiene) && (
            <div className="rounded-xl border border-accent/35 bg-surface p-3.5 flex items-center gap-4">
              <div className="flex-1 min-w-0">
                <div className="text-xs font-semibold text-ink mb-1.5">
                  {applyingHygiene ? "NFO Hygiene cleanup" : "NFO Hygiene scan"}
                </div>
                <ProgressBar
                  label={
                    applyingHygiene
                      ? "Cleaning NFO files, artwork clutter, and consolidating portraits…"
                      : "Scanning library NFOs, dead thumbs, clutter, and legacy .actors/ folders…"
                  }
                  indeterminate
                />
              </div>
            </div>
          )}

          {activeUpkeep && (
            <div className="rounded-xl border border-accent/35 bg-surface p-3.5 flex items-center gap-4">
              <div className="flex-1 min-w-0">
                <div className="text-xs font-semibold text-ink mb-1.5">
                  {upkeepKindLabel(activeUpkeep)}
                </div>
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

          {activeJobs.map((j) => (
            <div key={j.id} className="rounded-xl border border-accent/35 bg-surface p-3.5 flex items-center gap-4">
              <div className="flex-1 min-w-0">
                <div className="text-xs font-semibold text-ink mb-1.5">{j.title}</div>
                <ProgressBar
                  label={j.stage || j.status}
                  done={Math.round(j.progress * 100)}
                  total={100}
                  indeterminate={j.status === "queued"}
                />
              </div>
              <Button size="xs" variant="danger" onClick={() => cancelJob(j.id)}>
                Cancel
              </Button>
            </div>
          ))}
        </section>
      )}

      {/* Completed history */}
      <section className="flex flex-col gap-2">
        <h2 className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
          Recent Activity
        </h2>

        {!hasHistory ? (
          <div className="rounded-xl border border-line bg-surface">
            <EmptyBox
              icon={<Activity className="h-7 w-7" />}
              title="No recent activity"
              subtitle="Library scans, imports, upkeep runs, and ratings updates appear here."
            />
          </div>
        ) : (
          <div className="divide-y divide-line rounded-xl border border-line bg-surface">
            {doneScans.map((s) => {
              const failed = s.status === "failed";
              return (
                <div key={`scan-done-${s.libraryId}`} className="flex items-start justify-between gap-3 px-4 py-3">
                  <div className="flex items-start gap-2 min-w-0">
                    {failed ? (
                      <AlertCircle className="mt-0.5 h-4 w-4 text-danger shrink-0" />
                    ) : s.errors > 0 ? (
                      <AlertCircle className="mt-0.5 h-4 w-4 text-warn shrink-0" />
                    ) : (
                      <CheckCircle2 className="mt-0.5 h-4 w-4 text-ok shrink-0" />
                    )}
                    <div className="min-w-0">
                      <div className="text-xs font-semibold text-ink">
                        Library scan · {libName(s.libraryId)}
                        {s.message === "incremental" ? " (incremental)" : ""}
                      </div>
                      <div className={cx("text-xs", failed ? "text-danger" : "text-ink-2")}>
                        {formatScanSummary(s)}
                      </div>
                    </div>
                  </div>
                  <span className="text-[12.5px] text-ink-3 shrink-0">
                    {formatRelTime(s.finishedAt || s.startedAt)}
                  </span>
                </div>
              );
            })}

            {upkeepHistory.map((t) => (
              <div key={`u-${t.id}`} className="flex flex-col gap-1.5 px-4 py-3">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    {t.error || t.failed > 0 ? (
                      <AlertCircle className="h-4 w-4 text-warn shrink-0" />
                    ) : (
                      <CheckCircle2 className="h-4 w-4 text-ok shrink-0" />
                    )}
                    <span className="text-xs font-semibold text-ink">
                      {upkeepKindLabel(t)}
                    </span>
                  </div>
                  <span className="text-[12.5px] text-ink-3">{formatRelTime(t.finishedAt)}</span>
                </div>
                <div className="pl-6 text-xs text-ink-2">{formatUpkeepResult(t)}</div>
                {(t.issues?.length || 0) > 0 && (
                  <div className="ml-6 mt-1 rounded-md border border-line bg-panel px-2.5 py-1.5 text-[12.5px] text-ink-3 space-y-0.5">
                    {t.issues!.map((iss, idx) => (
                      <div key={idx}>
                        <span className="text-ink-2 font-medium">{iss.title}:</span> {iss.message}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ))}

            {doneJobs.map((j) => {
              const failed = j.status === "failed";
              return (
                <div key={`j-${j.id}`} className="flex items-start justify-between gap-3 px-4 py-3">
                  <div className="flex items-start gap-2 min-w-0">
                    {failed ? (
                      <AlertCircle className="mt-0.5 h-4 w-4 text-danger shrink-0" />
                    ) : (
                      <CheckCircle2 className="mt-0.5 h-4 w-4 text-ok shrink-0" />
                    )}
                    <div className="min-w-0">
                      <div className="text-xs font-semibold text-ink">{j.title}</div>
                      <div className={cx("text-xs", failed ? "text-danger" : "text-ink-2")}>
                        {failed ? j.error || "Import failed" : `Imported (${j.filesDone} files)`}
                      </div>
                      {(j.warnings?.length || 0) > 0 && (
                        <div className="mt-1 text-[12.5px] text-warn">{j.warnings!.join(" · ")}</div>
                      )}
                    </div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <span className="text-[12.5px] text-ink-3">{formatRelTime(j.finishedAt)}</span>
                    {failed && (
                      <Button size="xs" variant="secondary" onClick={() => retryJob(j.releaseId)}>
                        <RotateCcw className="h-3 w-3" />
                        Retry
                      </Button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
}
