import { useMemo, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  Star,
  Wrench,
  XCircle,
} from "lucide-react";
import { countMissing, cx, EXTRA_KINDS, formatBytes, formatMissingSummary, formatRelTime } from "../lib/format";
import type {
  MissingCounts,
  StudioHygieneReport,
  StudioHygieneResult,
  UpkeepState,
  UpkeepTitle,
} from "../lib/types";
import { Button, EmptyBox, Pill, ProgressBar } from "../components/ui";

const EMPTY_UPKEEP_LIST: UpkeepTitle[] = [];

type HealthTab = "extras" | "hygiene" | "ratings";

export interface HygieneApplyOptions {
  fixDeadThumbs: boolean;
  fillTmdbIds: boolean;
  removeSceneNfos: boolean;
  removeArtworkClutter: boolean;
  consolidateActors: boolean;
}

export function HealthView({
  upkeep,
  hygiene,
  scanningHygiene,
  applyingHygiene,
  hygieneResult,
  onScanHygiene,
  onApplyHygiene,
  onPostUpkeep,
  onOpenTitle,
  onOpenCookiesSettings,
}: {
  upkeep: UpkeepState | null;
  hygiene: StudioHygieneReport | null;
  scanningHygiene: boolean;
  applyingHygiene: boolean;
  hygieneResult: StudioHygieneResult | null;
  onScanHygiene: () => Promise<void>;
  onApplyHygiene: (opts: HygieneApplyOptions) => Promise<void>;
  onPostUpkeep: (action: string, body?: unknown) => Promise<void>;
  onOpenTitle: (id: string) => void;
  onOpenCookiesSettings?: () => void;
}) {
  const [tab, setTab] = useState<HealthTab>("extras");
  const [kind, setKind] = useState<string>("");
  const [showUnavail, setShowUnavail] = useState(false);
  const [search, setSearch] = useState("");
  const [hygieneSearch, setHygieneSearch] = useState("");
  const [dismissedTaskId, setDismissedTaskId] = useState<number | null>(null);

  const [hygieneOpts, setHygieneOpts] = useState<HygieneApplyOptions>({
    fixDeadThumbs: true,
    fillTmdbIds: true,
    removeSceneNfos: true,
    removeArtworkClutter: false,
    consolidateActors: false,
  });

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

  const hygieneTotalIssues = hygiene
    ? hygiene.deadThumbNfos +
      hygiene.missingTmdbNfos +
      hygiene.sceneNfoCount +
      hygiene.clutterCount +
      (hygiene.legacyActorDirs || 0)
    : 0;

  const hygieneRows = useMemo(() => {
    if (!hygiene) return [];
    const q = hygieneSearch.trim().toLowerCase();
    if (!q) return hygiene.items;
    return hygiene.items.filter(
      (it) =>
        it.title.toLowerCase().includes(q) ||
        it.relPath.toLowerCase().includes(q) ||
        it.detail.toLowerCase().includes(q),
    );
  }, [hygiene, hygieneSearch]);

  const ratingsHistory = useMemo(
    () => (upkeep?.history || []).filter((h) => h.kind === "ratings"),
    [upkeep?.history],
  );

  const scanHygiene = () => void onScanHygiene();
  const applyHygiene = () => void onApplyHygiene(hygieneOpts);

  const fillLabel = selectedKind
    ? `Fill ${titleCountFor(selectedKind as keyof MissingCounts)} (${EXTRA_KINDS.find(([k]) => k === selectedKind)?.[1].toLowerCase()})`
    : `Fill all missing (${actionableTitles.length.toLocaleString()})`;

  const dryDone = Boolean(task && !task.running && task.kind === "ratings" && task.dry && !task.error && !task.cancelled);

  const hasTaskAlert = Boolean(
    !running &&
      task &&
      task.id !== dismissedTaskId &&
      (task.error || (task.kind === "extras" && ((task.failed || 0) > 0 || (task.issues && task.issues.length > 0)))),
  );

  const anyHygieneOptEnabled =
    hygieneOpts.fixDeadThumbs ||
    hygieneOpts.fillTmdbIds ||
    hygieneOpts.removeSceneNfos ||
    hygieneOpts.removeArtworkClutter ||
    hygieneOpts.consolidateActors;

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Top workstation toolbar */}
      <div className="shrink-0 border-b border-line bg-panel px-4 py-2.5 flex flex-wrap items-center gap-2">
        <div className="inline-flex rounded-md border border-line bg-surface p-0.5">
          {(
            [
              [
                "extras",
                "Missing Extras",
                audit?.at ? actionableTitles.length : undefined,
                <Download key="i" className="h-3.5 w-3.5" />,
              ],
              [
                "hygiene",
                "NFO Hygiene",
                hygiene ? hygieneTotalIssues : undefined,
                <Wrench key="i" className="h-3.5 w-3.5" />,
              ],
              [
                "ratings",
                "Ratings",
                dryDone ? task?.changed || 0 : undefined,
                <Star key="i" className="h-3.5 w-3.5" />,
              ],
            ] as const
          ).map(([id, label, count, icon]) => (
            <button
              key={id}
              type="button"
              onClick={() => setTab(id)}
              className={cx(
                "inline-flex items-center gap-1.5 h-6 rounded px-2.5 text-[12.5px] font-medium transition-colors cursor-pointer tabular-nums",
                tab === id ? "bg-surface-2 text-ink shadow-sm" : "text-ink-3 hover:text-ink-2",
              )}
            >
              {icon}
              <span>{label}</span>
              {count !== undefined && (
                <span
                  className={cx(
                    "text-[11.5px]",
                    count > 0 ? (tab === id ? "text-warn" : "text-warn/80") : "text-ink-3",
                  )}
                >
                  {count.toLocaleString()}
                </span>
              )}
            </button>
          ))}
        </div>

        {/* Context actions */}
        <div className="ml-auto flex flex-wrap items-center gap-1.5">
          {tab === "extras" && (
            <>
              <Button
                size="sm"
                variant="secondary"
                disabled={busy}
                loading={Boolean(audit?.auditing)}
                onClick={() => onPostUpkeep("audit", {})}
              >
                <RefreshCw className="h-3.5 w-3.5" />
                {audit?.at ? "Re-check library" : "Check library"}
              </Button>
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
            </>
          )}

          {tab === "hygiene" && (
            <>
              <Button
                size="sm"
                variant={hygiene ? "secondary" : "primary"}
                loading={scanningHygiene}
                disabled={applyingHygiene}
                onClick={scanHygiene}
              >
                <ShieldCheck className="h-3.5 w-3.5" />
                {hygiene ? "Re-scan NFOs" : "Scan NFOs"}
              </Button>
              {hygiene && (hygiene.items?.length || 0) > 0 && (
                <Button
                  size="sm"
                  variant="primary"
                  loading={applyingHygiene}
                  disabled={!anyHygieneOptEnabled || scanningHygiene}
                  onClick={applyHygiene}
                >
                  <Sparkles className="h-3.5 w-3.5" />
                  Clean up (with backup)
                </Button>
              )}
            </>
          )}

          {tab === "ratings" && (
            <>
              <Button
                size="sm"
                variant="secondary"
                disabled={busy}
                onClick={() => onPostUpkeep("ratings", { dry: true })}
              >
                Check ratings
              </Button>
              <Button
                size="sm"
                variant="primary"
                disabled={busy}
                onClick={() => onPostUpkeep("ratings", { dry: false })}
              >
                <Star className="h-3.5 w-3.5" />
                Update ratings
              </Button>
            </>
          )}
        </div>
      </div>

      {/* Live background task strip */}
      {(running && task) || Boolean(audit?.auditing) || scanningHygiene || applyingHygiene ? (
        <div className="shrink-0 border-b border-accent/30 bg-accent-soft/35 px-4 py-2.5 flex items-center gap-4">
          <div className="flex-1 min-w-0">
            {running && task ? (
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
            ) : audit?.auditing ? (
              <ProgressBar
                label={`${audit.stage || "Checking library"}${audit.current ? ` · ${audit.current}` : ""}`}
                done={audit.done || 0}
                total={audit.total || 0}
                indeterminate={!audit.total}
              />
            ) : (
              <ProgressBar
                label={
                  applyingHygiene
                    ? "Cleaning NFO files, artwork clutter, and consolidating portraits…"
                    : "Scanning library NFOs, dead actor URLs, unused artwork, and legacy .actors/ folders…"
                }
                indeterminate
              />
            )}
          </div>
          {((running && task) || Boolean(audit?.auditing)) && (
            <Button size="xs" variant="danger" onClick={() => onPostUpkeep("cancel", {})}>
              <XCircle className="h-3.5 w-3.5" />
              Stop
            </Button>
          )}
        </div>
      ) : null}

      {/* Audit error strip */}
      {!audit?.auditing && audit?.error && (
        <div className="shrink-0 border-b border-danger/35 bg-danger/8 px-4 py-2.5 flex items-center gap-2 text-xs text-danger">
          <AlertTriangle className="h-4 w-4 shrink-0" />
          <span className="truncate">Health check failed: {audit.error}</span>
        </div>
      )}

      {/* Finished task error / issues strip */}
      {hasTaskAlert && task && (
        <div
          className={cx(
            "shrink-0 border-b px-4 py-2.5 flex flex-col gap-2",
            task.error ? "border-danger/35 bg-danger/8" : "border-warn/35 bg-warn/8",
          )}
        >
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div className="flex items-start gap-2 min-w-0">
              <AlertTriangle
                className={cx("h-4 w-4 shrink-0 mt-0.5", task.error ? "text-danger" : "text-warn")}
              />
              <div className="min-w-0">
                <div className={cx("text-xs font-semibold", task.error ? "text-danger" : "text-warn")}>
                  {task.error
                    ? task.error.toLowerCase().includes("cookie") || task.error.toLowerCase().includes("bot")
                      ? "YouTube cookies missing or expired"
                      : "Upkeep stopped with an error"
                    : `${(task.failed || 0).toLocaleString()} item${(task.failed || 0) === 1 ? "" : "s"} failed during last fill`}
                </div>
                {task.error && <div className="mt-0.5 text-xs text-ink">{task.error}</div>}
                {task.kind === "extras" && (
                  <div className="mt-0.5 text-[12px] text-ink-2 tabular-nums">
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
            <div className="max-h-32 overflow-y-auto divide-y divide-line rounded-md border border-line bg-panel text-xs">
              {task.issues.map((iss, idx) => (
                <div key={idx} className="flex flex-col sm:flex-row sm:items-baseline gap-1 sm:gap-2 px-3 py-1.5">
                  <span className="font-medium text-ink shrink-0">{iss.title}</span>
                  <span className="text-[12px] text-ink-2 break-words">{iss.message}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* ==================== TAB 1: MISSING EXTRAS ==================== */}
      {tab === "extras" && (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {/* Summary & filter strip */}
          <div className="shrink-0 flex flex-wrap items-center gap-1.5 border-b border-line bg-rail px-4 py-2">
            <Pill
              active={!showUnavail && !selectedKind}
              count={actionableTitles.length}
              tone={actionableTitles.length > 0 ? "warn" : "ok"}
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

            <div className="ml-auto flex flex-wrap items-center gap-2">
              {audit?.at && (
                <span className="text-[12px] text-ink-3 hidden xl:inline">
                  {countMissing(audit.totals) > 0
                    ? `${formatMissingSummary(audit.totals)} · audited ${formatRelTime(audit.at)}`
                    : `Audited ${formatRelTime(audit.at)}`}
                </span>
              )}
              {showUnavail && unavailTitles.length > 0 && (
                <Button
                  size="xs"
                  variant="secondary"
                  disabled={busy}
                  onClick={() => onPostUpkeep("recheck", { id: "", kind: "" })}
                >
                  Recheck all
                </Button>
              )}
              <label className="relative flex items-center w-52">
                <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
                <input
                  type="search"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder={`Filter ${rows.length.toLocaleString()} titles…`}
                  className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-2.5 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
                />
              </label>
            </div>
          </div>

          {/* Sticky table header */}
          {rows.length > 0 && (
            <div
              className="shrink-0 grid items-center gap-3 border-b border-line bg-panel px-4 py-2 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3 select-none"
              data-layout="health" style={{ gridTemplateColumns: "minmax(200px,1.2fr) 64px minmax(220px,2fr) 144px" }}
            >
              <div>Title</div>
              <div>Year</div>
              <div>{showUnavail ? "Unavailable Online" : "Missing Extras"}</div>
              <div className="text-right">Actions</div>
            </div>
          )}

          {/* Table rows */}
          <div className="flex-1 overflow-y-auto divide-y divide-line/60">
            {!audit?.at && audit?.auditing ? (
              <EmptyBox
                icon={<RefreshCw className="h-7 w-7 animate-spin text-accent" />}
                title={audit.stage || "Checking library…"}
                subtitle={
                  audit.total
                    ? `Inspected ${(audit.done || 0).toLocaleString()} of ${audit.total.toLocaleString()} titles${audit.current ? ` · ${audit.current}` : ""}`
                    : "Scanning for missing NFOs, posters, backdrops, logos, trailers, theme songs, and actor portraits."
                }
              />
            ) : !audit?.at && !audit?.auditing ? (
              <EmptyBox
                icon={<ShieldCheck className="h-7 w-7" />}
                title="Library not checked yet"
                subtitle="Run an on-demand audit to scan for missing NFOs, posters, backdrops, logos, trailers, theme songs, and actor portraits."
                action={
                  <Button size="sm" variant="primary" disabled={busy} onClick={() => onPostUpkeep("audit", {})}>
                    <RefreshCw className="h-3.5 w-3.5" />
                    Check library
                  </Button>
                }
              />
            ) : rows.length === 0 ? (
              <EmptyBox
                icon={<CheckCircle2 className="h-7 w-7 text-ok/80" />}
                title={showUnavail ? "No unavailable items" : "All caught up"}
                subtitle={
                  showUnavail
                    ? undefined
                    : search
                      ? "No titles match your search."
                      : "Every title in this view has its NFO and artwork."
                }
              />
            ) : (
              rows.map((t: UpkeepTitle) => (
                <div
                  key={t.id}
                  data-layout="health" style={{ gridTemplateColumns: "minmax(200px,1.2fr) 64px minmax(220px,2fr) 144px" }}
                  className="grid items-center gap-3 px-4 py-2 hover:bg-surface/70 transition-colors"
                >
                  <button
                    type="button"
                    onClick={() => onOpenTitle(t.id)}
                    className="truncate text-left text-[13px] font-medium text-ink hover:text-accent cursor-pointer"
                  >
                    {t.title}
                  </button>
                  <div className="text-[12.5px] text-ink-3 tabular-nums">{t.year || "—"}</div>
                  <div className="truncate text-[12.5px] text-ink-2">
                    {showUnavail ? formatMissingSummary(t.unavailable) : formatMissingSummary(t.missing)}
                  </div>
                  <div className="flex items-center justify-end gap-1.5">
                    {showUnavail ? (
                      <Button
                        size="xs"
                        variant="secondary"
                        disabled={busy}
                        onClick={() => onPostUpkeep("recheck", { id: t.id, kind: "" })}
                      >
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
      )}

      {/* ==================== TAB 2: NFO HYGIENE ==================== */}
      {tab === "hygiene" && (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {/* Metrics & options strip */}
          {hygiene && (
            <div className="shrink-0 border-b border-line bg-rail px-4 py-2.5 flex flex-col gap-2.5">
              <div className="flex flex-wrap items-center gap-x-5 gap-y-1 text-[12.5px] tabular-nums">
                <span className="text-ink-3">
                  Scanned <strong className="font-semibold text-ink">{hygiene.scannedNfos.toLocaleString()}</strong> NFOs
                </span>
                <span className="text-ink-3">
                  Dead thumbs <strong className={cx("font-semibold", hygiene.deadThumbCount > 0 ? "text-warn" : "text-ink")}>{hygiene.deadThumbCount.toLocaleString()}</strong>
                </span>
                <span className="text-ink-3">
                  Missing TMDb IDs <strong className={cx("font-semibold", hygiene.missingTmdbNfos > 0 ? "text-warn" : "text-ink")}>{hygiene.missingTmdbNfos.toLocaleString()}</strong>
                </span>
                <span className="text-ink-3">
                  Scene NFOs <strong className={cx("font-semibold", hygiene.sceneNfoCount > 0 ? "text-warn" : "text-ink")}>{hygiene.sceneNfoCount.toLocaleString()}</strong>
                </span>
                <span className="text-ink-3">
                  Unused art <strong className="font-semibold text-ink">{hygiene.clutterCount.toLocaleString()}</strong>
                  {hygiene.clutterBytes > 0 ? ` (${formatBytes(hygiene.clutterBytes)})` : ""}
                </span>
                {(hygiene.legacyActorDirs || 0) > 0 && (
                  <span className="text-ink-3">
                    Legacy .actors/ <strong className="font-semibold text-accent">{hygiene.legacyActorDirs.toLocaleString()}</strong>
                  </span>
                )}
              </div>

              {(hygiene.items?.length || 0) > 0 && (
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 pt-2 border-t border-line text-xs">
                  <label className="inline-flex items-center gap-1.5 cursor-pointer text-ink-2">
                    <input
                      type="checkbox"
                      checked={hygieneOpts.fixDeadThumbs}
                      onChange={(e) => setHygieneOpts((p) => ({ ...p, fixDeadThumbs: e.target.checked }))}
                      className="accent-accent"
                    />
                    Fix dead actor thumbs ({hygiene.deadThumbNfos.toLocaleString()})
                  </label>
                  <label className="inline-flex items-center gap-1.5 cursor-pointer text-ink-2">
                    <input
                      type="checkbox"
                      checked={hygieneOpts.fillTmdbIds}
                      onChange={(e) => setHygieneOpts((p) => ({ ...p, fillTmdbIds: e.target.checked }))}
                      className="accent-accent"
                    />
                    Fill missing TMDb IDs ({hygiene.missingTmdbNfos.toLocaleString()})
                  </label>
                  <label className="inline-flex items-center gap-1.5 cursor-pointer text-ink-2">
                    <input
                      type="checkbox"
                      checked={hygieneOpts.removeSceneNfos}
                      onChange={(e) => setHygieneOpts((p) => ({ ...p, removeSceneNfos: e.target.checked }))}
                      className="accent-accent"
                    />
                    Delete scene NFOs ({hygiene.sceneNfoCount.toLocaleString()})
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
                      Consolidate {hygiene.legacyActorDirs.toLocaleString()} per-folder .actors/ ({formatBytes(hygiene.legacyActorBytes)})
                    </label>
                  )}

                  <label className="relative ml-auto flex items-center w-52">
                    <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
                    <input
                      type="search"
                      value={hygieneSearch}
                      onChange={(e) => setHygieneSearch(e.target.value)}
                      placeholder={`Filter ${hygieneRows.length.toLocaleString()} findings…`}
                      className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-2.5 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
                    />
                  </label>
                </div>
              )}
            </div>
          )}

          {/* Cleanup result banner */}
          {hygieneResult && (
            <div className="shrink-0 border-b border-ok/30 bg-ok/8 px-4 py-2 text-xs text-ok flex flex-wrap items-center justify-between gap-2">
              <div>
                Done: {hygieneResult.filesModified.toLocaleString()} NFOs updated ·{" "}
                {hygieneResult.thumbsReplaced.toLocaleString()} thumbs fixed ·{" "}
                {hygieneResult.thumbsStripped.toLocaleString()} dead stripped ·{" "}
                {hygieneResult.tmdbIdsAdded.toLocaleString()} TMDb IDs added ·{" "}
                {hygieneResult.sceneNfosRemoved.toLocaleString()} scene NFOs removed
                {hygieneResult.clutterRemoved > 0 &&
                  ` · ${hygieneResult.clutterRemoved.toLocaleString()} unused artwork removed`}
                {(hygieneResult.actorDirsRemoved || 0) > 0 &&
                  ` · ${hygieneResult.actorsConsolidated.toLocaleString()} portraits consolidated, ${hygieneResult.actorDirsRemoved.toLocaleString()} legacy .actors/ removed`}
                {hygieneResult.bytesReclaimed > 0 && ` (${formatBytes(hygieneResult.bytesReclaimed)} reclaimed)`}.
              </div>
              {hygieneResult.backupPath && (
                <span className="font-mono text-[11.5px] text-ink-2">Backup: {hygieneResult.backupPath}</span>
              )}
            </div>
          )}

          {/* Sticky header */}
          {hygiene && hygieneRows.length > 0 && (
            <div
              className="shrink-0 grid items-center gap-3 border-b border-line bg-panel px-4 py-2 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3 select-none"
              data-layout="health" style={{ gridTemplateColumns: "minmax(180px,1fr) minmax(220px,1.5fr) minmax(200px,1fr)" }}
            >
              <div>Title</div>
              <div>Path</div>
              <div className="text-right">Finding</div>
            </div>
          )}

          {/* Hygiene findings rows */}
          <div className="flex-1 overflow-y-auto divide-y divide-line/60">
            {!hygiene ? (
              <EmptyBox
                icon={<Wrench className="h-7 w-7" />}
                title="NFO Hygiene not scanned"
                subtitle="Scan your libraries for dead actor image URLs, missing TMDb IDs, scene .nfo files, unused Kodi/tMM artwork clutter, and legacy per-folder .actors/ directories."
                action={
                  <Button size="sm" variant="primary" loading={scanningHygiene} onClick={scanHygiene}>
                    <ShieldCheck className="h-3.5 w-3.5" />
                    Scan NFOs
                  </Button>
                }
              />
            ) : (hygiene.items?.length || 0) === 0 ? (
              <EmptyBox
                icon={<CheckCircle2 className="h-7 w-7 text-ok/80" />}
                title="Library NFOs are spotless"
                subtitle={`Scanned ${hygiene.scannedNfos.toLocaleString()} NFO files with no issues found.`}
              />
            ) : hygieneRows.length === 0 ? (
              <EmptyBox title="No matching findings" subtitle="Try a different search term." />
            ) : (
              <>
                {hygieneRows.slice(0, 500).map((it, i) => (
                  <div
                    key={`${it.relPath}-${i}`}
                    data-layout="health" style={{ gridTemplateColumns: "minmax(180px,1fr) minmax(220px,1.5fr) minmax(200px,1fr)" }}
                    className="grid items-center gap-3 px-4 py-2 text-[12.5px] hover:bg-surface/70"
                  >
                    <div className="truncate font-medium text-ink">{it.title}</div>
                    <div className="truncate font-mono text-[12px] text-ink-3" title={it.relPath}>
                      {it.relPath}
                    </div>
                    <div className="truncate text-right text-ink-2" title={it.detail}>
                      {it.detail}
                    </div>
                  </div>
                ))}
                {hygieneRows.length > 500 && (
                  <div className="px-4 py-2.5 text-center text-xs text-ink-3 bg-panel">
                    Showing first 500 of {hygieneRows.length.toLocaleString()} findings — cleanup applies to all matching items.
                  </div>
                )}
              </>
            )}
          </div>
        </div>
      )}

      {/* ==================== TAB 3: RATINGS ==================== */}
      {tab === "ratings" && (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {/* Summary strip */}
          <div className="shrink-0 grid grid-cols-1 sm:grid-cols-3 divide-y sm:divide-y-0 sm:divide-x divide-line border-b border-line bg-rail">
            <div className="px-4 py-3">
              <div className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">Status</div>
              <div className="mt-0.5 font-display text-lg font-bold text-ink tabular-nums">
                {dryDone
                  ? (task!.changed || 0) > 0
                    ? `${(task!.changed || 0).toLocaleString()} to update`
                    : "Up to date"
                  : "Ready"}
              </div>
              <div className="mt-0.5 text-[12px] text-ink-3">
                {dryDone
                  ? `${(task!.unchanged || 0).toLocaleString()} unchanged in last dry-run check`
                  : "Run Check ratings to preview NFO changes before writing."}
              </div>
            </div>
            <div className="px-4 py-3">
              <div className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">Sources</div>
              <div className="mt-0.5 text-sm font-semibold text-ink">IMDb &amp; TMDb</div>
              <div className="mt-0.5 text-[12px] text-ink-3">
                Fetches latest scores and vote counts for matched movies and TV shows.
              </div>
            </div>
            <div className="px-4 py-3">
              <div className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">Write Scope</div>
              <div className="mt-0.5 text-sm font-semibold text-ink font-mono">&lt;ratings&gt; only</div>
              <div className="mt-0.5 text-[12px] text-ink-3">
                Patches only the ratings block inside existing NFO files without altering custom edits.
              </div>
            </div>
          </div>

          {/* Recent ratings runs table */}
          <div className="shrink-0 border-b border-line bg-panel px-4 py-2 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
            Recent Ratings Runs
          </div>
          <div className="flex-1 overflow-y-auto divide-y divide-line/60">
            {ratingsHistory.length === 0 ? (
              <EmptyBox
                icon={<Star className="h-7 w-7" />}
                title="No ratings runs yet"
                subtitle="Use Check ratings for a dry run or Update ratings to refresh IMDb and TMDb scores across your library."
                action={
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={busy}
                    onClick={() => onPostUpkeep("ratings", { dry: true })}
                  >
                    Check ratings
                  </Button>
                }
              />
            ) : (
              ratingsHistory.map((h) => (
                <div key={h.id} className="flex items-center justify-between gap-4 px-4 py-2.5 text-xs">
                  <div className="flex items-center gap-2.5 min-w-0">
                    {h.error ? (
                      <AlertTriangle className="h-4 w-4 text-danger shrink-0" />
                    ) : (
                      <CheckCircle2 className="h-4 w-4 text-ok shrink-0" />
                    )}
                    <div className="min-w-0">
                      <div className="font-medium text-ink">
                        {h.dry ? "Ratings dry-run check" : "Ratings update"}
                      </div>
                      <div className={cx("text-[12px] tabular-nums", h.error ? "text-danger" : "text-ink-2")}>
                        {h.error
                          ? h.error
                          : h.cancelled
                            ? "Stopped"
                            : `${(h.changed || 0).toLocaleString()} updated · ${(h.unchanged || 0).toLocaleString()} unchanged`}
                      </div>
                    </div>
                  </div>
                  <span className="text-[12px] text-ink-3 tabular-nums shrink-0">
                    {formatRelTime(h.finishedAt)}
                  </span>
                </div>
              ))
            )}
          </div>
        </div>
      )}
    </div>
  );
}
