import { Activity, AlertCircle, CheckCircle2, RotateCcw, XCircle } from "lucide-react";
import { api } from "../lib/api";
import { cx, formatRelTime } from "../lib/format";
import type { InboxState, JobView, UpkeepState, UpkeepTask } from "../lib/types";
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
  const added = t.added || 0;
  const parts: string[] = [];
  parts.push(`${added.toLocaleString()} file${added === 1 ? "" : "s"} added`);
  if (t.unavailable) parts.push(`${t.unavailable.toLocaleString()} unavailable online`);
  if (t.failed) parts.push(`${t.failed.toLocaleString()} failed`);
  return parts.join(" · ");
}

export function ActivityView({
  inbox,
  upkeep,
  onReload,
  onCancelUpkeep,
}: {
  inbox: InboxState | null;
  upkeep: UpkeepState | null;
  onReload: () => void;
  onCancelUpkeep: () => void;
}) {
  const { toast } = useToast();
  const jobs = inbox?.jobs || [];
  const activeJobs = jobs.filter(jobActive);
  const doneJobs = jobs.filter((j) => !jobActive(j) && j.status !== "cancelled");
  const activeUpkeep = upkeep?.task?.running ? upkeep.task : null;
  const upkeepHistory = upkeep?.history || [];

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
      {/* Running section */}
      {(activeJobs.length > 0 || activeUpkeep) && (
        <section className="flex flex-col gap-2">
          <h2 className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
            Running Now
          </h2>
          {activeUpkeep && (
            <div className="rounded-xl border border-accent/35 bg-surface p-3.5 flex items-center gap-4">
              <div className="flex-1 min-w-0">
                <div className="text-xs font-semibold text-ink mb-1.5">
                  {activeUpkeep.kind === "ratings" ? "Ratings update" : "Library upkeep"}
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

        {doneJobs.length === 0 && upkeepHistory.length === 0 ? (
          <div className="rounded-xl border border-line bg-surface">
            <EmptyBox
              icon={<Activity className="h-7 w-7" />}
              title="No recent activity"
              subtitle="Imports, upkeep runs, and ratings updates appear here."
            />
          </div>
        ) : (
          <div className="divide-y divide-line rounded-xl border border-line bg-surface">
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
                      {t.kind === "ratings" ? "Ratings update" : "Library upkeep fill"}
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
