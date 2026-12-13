import { useMemo, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Star,
  Wrench,
  XCircle,
} from "lucide-react";
import { api } from "../lib/api";
import { countMissing, EXTRA_KINDS, formatBytes, formatMissingSummary, formatRelTime } from "../lib/format";
import type {
  MissingCounts,
  StudioHygieneReport,
  StudioHygieneResult,
  UpkeepState,
  UpkeepTitle,
} from "../lib/types";
import { Button, EmptyBox, Pill, ProgressBar } from "../components/ui";
import { useToast } from "../components/Toast";

const EMPTY_UPKEEP_LIST: UpkeepTitle[] = [];

export function HealthView({
  upkeep,
  onPostUpkeep,
  onOpenTitle,
  onOpenCookiesSettings,
}: {
  upkeep: UpkeepState | null;
  onPostUpkeep: (action: string, body?: unknown) => Promise<void>;
  onOpenTitle: (id: string) => void;
  onOpenCookiesSettings?: () => void;
}) {
  const { toast } = useToast();
  const [kind, setKind] = useState<string>("");
  const [showUnavail, setShowUnavail] = useState(false);
  const [search, setSearch] = useState("");
  const [dismissedTaskId, setDismissedTaskId] = useState<number | null>(null);

  // Hygiene scanner state
  const [hygiene, setHygiene] = useState<StudioHygieneReport | null>(null);
  const [scanningHygiene, setScanningHygiene] = useState(false);
  const [applyingHygiene, setApplyingHygiene] = useState(false);
  const [hygieneOpts, setHygieneOpts] = useState({
    fixDeadThumbs: true,
    fillTmdbIds: true,
    removeSceneNfos: true,
    removeArtworkClutter: false,
    consolidateActors: false,
  });
  const [hygieneResult, setHygieneResult] = useState<StudioHygieneResult | null>(null);

  const audit = upkeep?.audit;
  const task = upkeep?.task;
  const running = Boolean(task?.running);
  const busy = running || Boolean(audit?.auditing);

  const list = audit?.list || EMPTY_UPKEEP_LIST;
  const actionableTitles = useMemo(() => list.filter((t) => countMissing(t.missing) > 0), [list]);
  const unavailTitles = useMemo(() => list.filter((t) => countMissing(t.unavailable) > 0), [list]);

  const titleCountFor = (k: keyof MissingCounts) => list.filter((t) => (t.missing?.[k] || 0) > 0).length;
  const activeKinds = EXTRA_KINDS.filter(([k]) => titleCountFor(k) > 0);
  const selectedKind = !showUnavail && kind && titleCountFor(kind as keyof MissingCounts) > 0 ? kind : "";

  const rows = useMemo(() => {
    const q = search.trim().toLowerCase();
    return list.filter((t) => {
      if (q && !t.title.toLowerCase().includes(q)) return false;
      if (showUnavail) return countMissing(t.unavailable) > 0;
      if (selectedKind) return (t.missing?.[selectedKind as keyof MissingCounts] || 0) > 0;
      return countMissing(t.missing) > 0;
    });
  }, [list, search, showUnavail, selectedKind]);

  const scanHygiene = async () => {
    setScanningHygiene(true);
    setHygieneResult(null);
    try {
      const rep = await api<StudioHygieneReport>("/api/studio/hygiene/scan", { method: "POST" });
      setHygiene(rep);
    } catch (e) {
      toast(`Hygiene scan failed: ${(e as Error).message}`, "error");
    } finally {
      setScanningHygiene(false);
    }
  };

  const applyHygiene = async () => {
    setApplyingHygiene(true);
    try {
      const res = await api<StudioHygieneResult>("/api/studio/hygiene/apply", {
        method: "POST",
        body: hygieneOpts,
      });
      setHygieneResult(res);
      toast(
        `Cleaned ${res.filesModified} NFOs · ${res.thumbsReplaced} thumbs fixed, ${res.sceneNfosRemoved} scene NFOs removed${res.clutterRemoved ? `, ${res.clutterRemoved} clutter files removed` : ""}${res.actorDirsRemoved ? `, ${res.actorsConsolidated} portraits consolidated (${res.actorDirsRemoved} folders removed)` : ""}${res.bytesReclaimed ? ` (${formatBytes(res.bytesReclaimed)} reclaimed)` : ""}`,
        "ok",
      );
      await scanHygiene();
      await onPostUpkeep("audit", {});
    } catch (e) {
      toast(`Hygiene cleanup failed: ${(e as Error).message}`, "error");
    } finally {
      setApplyingHygiene(false);
    }
  };

  const fillLabel = selectedKind
    ? `Fill ${titleCountFor(selectedKind as keyof MissingCounts)} titles (${EXTRA_KINDS.find(([k]) => k === selectedKind)?.[1].toLowerCase()})`
    : "Fill in all missing";

  const dryDone = Boolean(task && !task.running && task.kind === "ratings" && task.dry && !task.error && !task.cancelled);

  return (
    <div className="flex h-full flex-col overflow-y-auto p-4 gap-4">
      {/* Top 3 cards */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
        {/* Missing Extras */}
        <div className="rounded-xl border border-line bg-surface p-4 flex flex-col justify-between gap-3">
          <div>
            <div className="flex items-center justify-between">
              <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">Missing Extras</span>
              {audit?.at && <span className="text-[11.5px] text-ink-3">Audited {formatRelTime(audit.at)}</span>}
            </div>
            <div className="mt-1 font-display text-2xl font-bold text-ink tabular-nums">
              {audit?.auditing && !audit.at
                ? "Checking…"
                : !audit?.at
                  ? "Not checked"
                  : actionableTitles.length > 0
                    ? `${actionableTitles.length.toLocaleString()} ${actionableTitles.length === 1 ? "title" : "titles"}`
                    : "All caught up"}
            </div>
            <div className="mt-1 text-xs text-ink-3">
              {!audit?.at && !audit?.auditing
                ? "Run a library check on demand to scan for missing NFOs, artwork, trailers, and themes."
                : countMissing(audit?.totals) > 0
                  ? formatMissingSummary(audit?.totals)
                  : unavailTitles.length > 0
                    ? `${unavailTitles.length.toLocaleString()} titles checked & unavailable online`
                    : "Every title has its NFO and artwork."}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {actionableTitles.length > 0 && (
              <Button
                size="sm"
                variant="primary"
                disabled={busy}
                onClick={() =>
                  onPostUpkeep("extras", {
                    all: true,
                    ...(selectedKind ? { kinds: [selectedKind] } : {}),
                  })
                }
              >
                <Download className="h-3.5 w-3.5" />
                {fillLabel}
              </Button>
            )}
            <Button size="sm" variant="secondary" disabled={busy} loading={Boolean(audit?.auditing)} onClick={() => onPostUpkeep("audit", {})}>
              <RefreshCw className="h-3.5 w-3.5" />
              {audit?.at ? "Re-check" : "Check library"}
            </Button>
          </div>
        </div>

        {/* NFO Hygiene */}
        <div className="rounded-xl border border-line bg-surface p-4 flex flex-col justify-between gap-3">
          <div>
            <div className="flex items-center justify-between">
              <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3 flex items-center gap-1.5">
                <Wrench className="h-3 w-3 text-accent" />
                NFO Hygiene
              </span>
              {hygiene && <span className="text-[11.5px] text-ink-3">{hygiene.scannedNfos.toLocaleString()} NFOs</span>}
            </div>
            <div className="mt-1 font-display text-2xl font-bold text-ink tabular-nums">
              {!hygiene
                ? "Not scanned"
                : hygiene.deadThumbNfos + hygiene.missingTmdbNfos + hygiene.sceneNfoCount + hygiene.clutterCount + (hygiene.legacyActorDirs || 0) === 0
                  ? "Spotless"
                  : `${(hygiene.deadThumbNfos + hygiene.missingTmdbNfos + hygiene.sceneNfoCount + hygiene.clutterCount + (hygiene.legacyActorDirs || 0)).toLocaleString()} items`}
            </div>
            <div className="mt-1 text-xs text-ink-3">
              {!hygiene
                ? "Scan for dead actor URLs, missing TMDb IDs, scene .nfo files, unused artwork, and per-folder .actors/ dirs."
                : `${hygiene.deadThumbCount} dead thumbs · ${hygiene.missingTmdbNfos} missing IDs · ${hygiene.sceneNfoCount} scene NFOs · ${hygiene.clutterCount.toLocaleString()} unused art${(hygiene.legacyActorDirs || 0) > 0 ? ` · ${hygiene.legacyActorDirs.toLocaleString()} legacy .actors/ dirs` : ""}`}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="secondary" loading={scanningHygiene} onClick={scanHygiene}>
              <ShieldCheck className="h-3.5 w-3.5" />
              Scan NFOs
            </Button>
            {hygiene && hygiene.items.length > 0 && (
              <Button
                size="sm"
                variant="primary"
                loading={applyingHygiene}
                disabled={
                  !hygieneOpts.fixDeadThumbs &&
                  !hygieneOpts.fillTmdbIds &&
                  !hygieneOpts.removeSceneNfos &&
                  !hygieneOpts.removeArtworkClutter &&
                  !hygieneOpts.consolidateActors
                }
                onClick={applyHygiene}
              >
                <Sparkles className="h-3.5 w-3.5" />
                Clean up (with backup)
              </Button>
            )}
          </div>
        </div>

        {/* Ratings */}
        <div className="rounded-xl border border-line bg-surface p-4 flex flex-col justify-between gap-3">
          <div>
            <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3 flex items-center gap-1.5">
              <Star className="h-3 w-3 text-accent" />
              IMDb & TMDb Ratings
            </span>
            <div className="mt-1 font-display text-2xl font-bold text-ink tabular-nums">
              {dryDone
                ? (task!.changed || 0) > 0
                  ? `${(task!.changed || 0).toLocaleString()} to update`
                  : "Up to date"
                : "Keep fresh"}
            </div>
            <div className="mt-1 text-xs text-ink-3">
              {dryDone
                ? `${(task!.unchanged || 0).toLocaleString()} unchanged — patches only <ratings> inside existing NFOs.`
                : "Check first to preview how many NFOs would change before writing."}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="secondary" disabled={busy} onClick={() => onPostUpkeep("ratings", { dry: true })}>
              Check ratings
            </Button>
            <Button size="sm" variant="primary" disabled={busy} onClick={() => onPostUpkeep("ratings", { dry: false })}>
              Update ratings
            </Button>
          </div>
        </div>
      </div>

      {/* Live task banner */}
      {running && task && (
        <div className="rounded-xl border border-accent/35 bg-surface p-3.5 flex items-center gap-4">
          <div className="flex-1 min-w-0">
            <ProgressBar
              label={`${task.stage || "Working"}${task.current ? ` · ${task.current}` : ""}${
                task.kind === "extras" && ((task.added || 0) > 0 || (task.failed || 0) > 0)
                  ? ` (${(task.added || 0).toLocaleString()} added${(task.failed || 0) > 0 ? `, ${(task.failed || 0).toLocaleString()} failed` : ""})`
                  : ""
              }`}
              done={task.done || 0}
              total={task.total || 0}
              indeterminate={!task.total}
            />
          </div>
          <Button size="xs" variant="danger" onClick={() => onPostUpkeep("cancel", {})}>
            <XCircle className="h-3.5 w-3.5" />
            Stop
          </Button>
        </div>
      )}

      {/* Finished task error / issues banner */}
      {!running &&
        task &&
        task.id !== dismissedTaskId &&
        (task.error || (task.kind === "extras" && ((task.failed || 0) > 0 || (task.issues && task.issues.length > 0)))) && (
          <div
            className={`rounded-xl border p-3.5 flex flex-col gap-2.5 ${
              task.error ? "border-danger/45 bg-danger/10" : "border-warn/40 bg-warn/10"
            }`}
          >
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div className="flex items-start gap-2 min-w-0">
                <AlertTriangle
                  className={`h-4 w-4 shrink-0 mt-0.5 ${task.error ? "text-danger" : "text-warn"}`}
                />
                <div className="min-w-0">
                  <div className={`text-xs font-semibold ${task.error ? "text-danger" : "text-warn"}`}>
                    {task.error
                      ? task.error.toLowerCase().includes("cookie") || task.error.toLowerCase().includes("bot")
                        ? "YouTube cookies missing or expired"
                        : "Upkeep stopped with an error"
                      : `${(task.failed || 0).toLocaleString()} item${(task.failed || 0) === 1 ? "" : "s"} failed during last fill`}
                  </div>
                  {task.error && <div className="mt-0.5 text-xs text-ink">{task.error}</div>}
                  {task.kind === "extras" && (
                    <div className="mt-0.5 text-[12.5px] text-ink-2">
                      {(task.added || 0).toLocaleString()} added
                      {(task.unavailable || 0) > 0 ? ` · ${(task.unavailable || 0).toLocaleString()} unavailable` : ""}
                      {(task.failed || 0) > 0 ? ` · ${(task.failed || 0).toLocaleString()} failed` : ""}
                    </div>
                  )}
                </div>
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                {onOpenCookiesSettings &&
                  (task.error?.toLowerCase().includes("cookie") ||
                    task.error?.toLowerCase().includes("bot") ||
                    task.issues?.some(
                      (i) =>
                        i.message.toLowerCase().includes("not a bot") ||
                        i.message.toLowerCase().includes("cookies") ||
                        i.message.toLowerCase().includes("confirm your age"),
                    )) && (
                    <Button size="xs" variant="primary" onClick={onOpenCookiesSettings}>
                      Update YouTube cookies
                    </Button>
                  )}
                <Button size="xs" variant="ghost" onClick={() => setDismissedTaskId(task.id)}>
                  Dismiss
                </Button>
              </div>
            </div>
            {task.issues && task.issues.length > 0 && (
              <div className="max-h-40 overflow-y-auto divide-y divide-line rounded-lg border border-line bg-panel text-xs">
                {task.issues.map((iss, idx) => (
                  <div key={idx} className="flex flex-col sm:flex-row sm:items-baseline gap-1 sm:gap-2 px-3 py-1.5">
                    <span className="font-medium text-ink shrink-0">{iss.title}</span>
                    <span className="text-[12.5px] text-ink-2 break-words">{iss.message}</span>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}

      {/* Hygiene details drawer when issues or results exist */}
      {(hygiene && hygiene.items.length > 0) || hygieneResult ? (
        <div className="rounded-xl border border-line bg-surface p-3.5 flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="text-xs font-semibold text-ink">NFO Hygiene Details</div>
            {hygiene && hygiene.items.length > 0 && (
              <div className="flex flex-wrap items-center gap-3 text-xs">
                <label className="inline-flex items-center gap-1.5 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={hygieneOpts.fixDeadThumbs}
                    onChange={(e) => setHygieneOpts((p) => ({ ...p, fixDeadThumbs: e.target.checked }))}
                    className="accent-accent"
                  />
                  Fix dead actor thumbs ({hygiene.deadThumbNfos})
                </label>
                <label className="inline-flex items-center gap-1.5 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={hygieneOpts.fillTmdbIds}
                    onChange={(e) => setHygieneOpts((p) => ({ ...p, fillTmdbIds: e.target.checked }))}
                    className="accent-accent"
                  />
                  Fill missing TMDb IDs ({hygiene.missingTmdbNfos})
                </label>
                <label className="inline-flex items-center gap-1.5 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={hygieneOpts.removeSceneNfos}
                    onChange={(e) => setHygieneOpts((p) => ({ ...p, removeSceneNfos: e.target.checked }))}
                    className="accent-accent"
                  />
                  Delete scene NFOs ({hygiene.sceneNfoCount})
                </label>
                {hygiene.clutterCount > 0 && (
                  <label className="inline-flex items-center gap-1.5 cursor-pointer text-warn">
                    <input
                      type="checkbox"
                      checked={hygieneOpts.removeArtworkClutter}
                      onChange={(e) => setHygieneOpts((p) => ({ ...p, removeArtworkClutter: e.target.checked }))}
                      className="accent-accent"
                    />
                    Remove unused Kodi/tMM artwork ({hygiene.clutterCount.toLocaleString()} · {formatBytes(hygiene.clutterBytes)})
                  </label>
                )}
                {(hygiene.legacyActorDirs || 0) > 0 && (
                  <label className="inline-flex items-center gap-1.5 cursor-pointer text-accent">
                    <input
                      type="checkbox"
                      checked={hygieneOpts.consolidateActors}
                      onChange={(e) => setHygieneOpts((p) => ({ ...p, consolidateActors: e.target.checked }))}
                      className="accent-accent"
                    />
                    Consolidate {hygiene.legacyActorDirs.toLocaleString()} per-folder .actors/ ({hygiene.legacyActorFiles.toLocaleString()} files · {formatBytes(hygiene.legacyActorBytes)}) into shared folder
                  </label>
                )}
              </div>
            )}
          </div>
          {hygieneResult && (
            <div className="rounded-md border border-ok/35 bg-ok/10 px-3 py-2 text-xs text-ok">
              Done: {hygieneResult.filesModified} NFOs updated · {hygieneResult.thumbsReplaced} thumbs fixed ·{" "}
              {hygieneResult.thumbsStripped} dead stripped · {hygieneResult.tmdbIdsAdded} TMDb IDs added ·{" "}
              {hygieneResult.sceneNfosRemoved} scene NFOs removed
              {hygieneResult.clutterRemoved > 0 && ` · ${hygieneResult.clutterRemoved.toLocaleString()} unused artwork files removed`}
              {(hygieneResult.actorDirsRemoved || 0) > 0 &&
                ` · ${hygieneResult.actorsConsolidated.toLocaleString()} portraits consolidated, ${hygieneResult.actorDirsRemoved.toLocaleString()} legacy .actors/ folders removed`}
              {hygieneResult.bytesReclaimed > 0 && ` (${formatBytes(hygieneResult.bytesReclaimed)} reclaimed)`}.
              {hygieneResult.backupPath && (
                <div className="mt-0.5 font-mono text-[11.5px] text-ink-2">Backup: {hygieneResult.backupPath}</div>
              )}
            </div>
          )}
          {hygiene && hygiene.items.length > 0 && (
            <div className="max-h-52 overflow-y-auto divide-y divide-line rounded-lg border border-line bg-panel text-xs">
              {hygiene.items.slice(0, 100).map((it, i) => (
                <div key={i} className="flex items-center justify-between gap-2 px-3 py-1.5">
                  <div className="min-w-0">
                    <span className="font-medium text-ink">{it.title}</span>
                    <span className="ml-2 font-mono text-[11.5px] text-ink-3">{it.relPath}</span>
                  </div>
                  <span className="shrink-0 text-[12.5px] text-ink-2">{it.detail}</span>
                </div>
              ))}
              {hygiene.items.length > 100 && (
                <div className="px-3 py-2 text-center text-[12.5px] text-ink-3">
                  Showing first 100 of {hygiene.items.length.toLocaleString()} items — cleanup applies to all matching items.
                </div>
              )}
            </div>
          )}
        </div>
      ) : null}

      {/* Filter pills + titles table */}
      <div className="flex flex-1 flex-col rounded-xl border border-line bg-surface overflow-hidden min-h-[340px]">
        <div className="flex flex-wrap items-center gap-1.5 border-b border-line bg-panel px-3 py-2.5">
          <Pill
            active={!showUnavail && !selectedKind}
            count={actionableTitles.length}
            onClick={() => {
              setShowUnavail(false);
              setKind("");
            }}
          >
            Actionable
          </Pill>
          {activeKinds.map(([k, plural]) => (
            <Pill
              key={k}
              active={!showUnavail && selectedKind === k}
              count={titleCountFor(k)}
              onClick={() => {
                setShowUnavail(false);
                setKind(selectedKind === k ? "" : k);
              }}
            >
              {plural}
            </Pill>
          ))}
          {unavailTitles.length > 0 && (
            <Pill
              active={showUnavail}
              count={unavailTitles.length}
              tone="muted"
              onClick={() => {
                setShowUnavail((v) => !v);
                setKind("");
              }}
            >
              Unavailable online
            </Pill>
          )}
          <div className="ml-auto flex items-center gap-2">
            {showUnavail && unavailTitles.length > 0 && (
              <Button size="xs" variant="secondary" disabled={busy} onClick={() => onPostUpkeep("recheck", { id: "", kind: "" })}>
                Recheck all unavailable
              </Button>
            )}
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={`Filter ${rows.length} titles…`}
              className="h-7 w-48 rounded-md border border-line-strong bg-surface px-2.5 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
            />
          </div>
        </div>

        <div className="flex-1 overflow-y-auto divide-y divide-line/60">
          {rows.length === 0 ? (
            <EmptyBox
              icon={<CheckCircle2 className="h-7 w-7 text-ok/70" />}
              title={showUnavail ? "No unavailable items" : "All caught up"}
              subtitle={showUnavail ? undefined : "Every title in this view has its NFO and artwork."}
            />
          ) : (
            rows.map((t: UpkeepTitle) => (
              <div key={t.id} className="flex items-center justify-between gap-3 px-3.5 py-2 hover:bg-surface-2/60">
                <button
                  type="button"
                  onClick={() => onOpenTitle(t.id)}
                  className="min-w-0 flex-1 text-left cursor-pointer"
                >
                  <div className="flex items-center gap-2">
                    <span className="truncate text-xs font-medium text-ink hover:text-accent">{t.title}</span>
                    {t.year ? <span className="text-[12.5px] text-ink-3 tabular-nums">({t.year})</span> : null}
                  </div>
                  <div className="truncate text-[12.5px] text-ink-3">
                    {showUnavail ? formatMissingSummary(t.unavailable) : formatMissingSummary(t.missing)}
                  </div>
                </button>
                <div className="flex items-center gap-1.5 shrink-0">
                  {showUnavail ? (
                    <Button size="xs" variant="secondary" disabled={busy} onClick={() => onPostUpkeep("recheck", { id: t.id, kind: "" })}>
                      Recheck
                    </Button>
                  ) : (
                    <Button
                      size="xs"
                      variant="primary"
                      disabled={busy}
                      onClick={() =>
                        onPostUpkeep("extras", {
                          ids: [t.id],
                          ...(selectedKind ? { kinds: [selectedKind] } : {}),
                        })
                      }
                    >
                      Fill
                    </Button>
                  )}
                  <Button size="xs" variant="ghost" onClick={() => onOpenTitle(t.id)}>
                    Inspect
                  </Button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
