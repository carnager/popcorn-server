import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Archive,
  ArrowLeft,
  Check,
  ChevronRight,
  ChevronUp,
  Clock,
  Download,
  FileVideo,
  Film,
  Folder,
  FolderCog,
  FolderPlus,
  HardDrive,
  Inbox,
  Info,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  SkipForward,
  Sparkles,
  Star,
  Trash2,
  Tv,
  X,
  XCircle,
} from "lucide-react";
import { api, q, tmdbPosterUrl } from "../lib/api";
import { cx, formatBytes } from "../lib/format";
import type {
  BrowseResponse,
  Candidate,
  InboxState,
  InboxSummary,
  JobView,
  PlannedFile,
  ReleaseDetail,
  ReleaseInfo,
  TitlePreviewData,
} from "../lib/types";
import { Button, EmptyBox, FilterInput, Pill, ProgressBar } from "../components/ui";
import { useToast } from "../components/Toast";

const STATUS_BADGE: Record<string, { label: string; cls: string }> = {
  new: { label: "Ready", cls: "bg-ok/15 text-ok border-ok/30" },
  partial: { label: "New eps", cls: "bg-ok/15 text-ok border-ok/30" },
  review: { label: "Needs review", cls: "bg-warn/15 text-warn border-warn/35" },
  in_library: { label: "In library", cls: "bg-surface-2 text-ink-3 border-line" },
  skipped: { label: "Skipped", cls: "bg-surface-2 text-ink-3 border-line" },
  busy: { label: "Settling", cls: "bg-accent-soft text-accent border-accent/35" },
  ignored: { label: "Ignored", cls: "bg-surface-2 text-ink-3 border-line" },
};

const FILE_STATE_BADGE: Record<string, { label: string; cls: string }> = {
  new: { label: "New", cls: "bg-ok/15 text-ok border-ok/30" },
  exists: { label: "In library", cls: "bg-surface-2 text-ink-3 border-line" },
  excluded: { label: "Excluded", cls: "bg-surface-2 text-ink-3/60 border-line" },
  unresolved: { label: "Unnumbered", cls: "bg-warn/15 text-warn border-warn/35" },
};

type InboxFilter = "ready" | "review" | "busy" | "all" | "in_library" | "skipped" | "ignored";

function jobActive(j: JobView) {
  return j.status === "queued" || j.status === "running";
}

function summarizeSubtitles(subs: Array<{ language?: string; forced?: boolean }> | undefined) {
  if (!subs?.length) return [];
  const order: string[] = [];
  const grouped = new Map<string, { lang: string; forced: boolean; count: number }>();
  for (const s of subs) {
    const lang = (s.language || "?").toUpperCase();
    const forced = Boolean(s.forced);
    const key = `${lang}:${forced ? "1" : "0"}`;
    const cur = grouped.get(key);
    if (cur) {
      cur.count += 1;
    } else {
      order.push(key);
      grouped.set(key, { lang, forced, count: 1 });
    }
  }
  return order.map((k) => grouped.get(k)!);
}

const EMPTY_RELEASES: InboxSummary[] = [];

export function InboxView({
  inbox,
  onReload,
}: {
  inbox: InboxState | null;
  onReload: () => void;
}) {
  const { toast } = useToast();
  const [filter, setFilter] = useState<InboxFilter>("ready");
  const [search, setSearch] = useState("");
  const [selectedId, setSelectedId] = useState<string>("");
  const [inspecting, setInspecting] = useState(false);
  const selectedRow = useRef<HTMLButtonElement>(null);
  const backButton = useRef<HTMLButtonElement>(null);
  const [detail, setDetail] = useState<ReleaseDetail | null>(null);
  const [info, setInfo] = useState<ReleaseInfo | null>(null);
  const [preview, setPreview] = useState<TitlePreviewData | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);

  // Two-click delete confirmation for non-empty incoming items
  const [confirmDeleteId, setConfirmDeleteId] = useState<string>("");
  const [deletingId, setDeletingId] = useState<string>("");
  const [cleaningIgnored, setCleaningIgnored] = useState(false);

  // Match picker
  const [editMatch, setEditMatch] = useState(false);
  const [matchQ, setMatchQ] = useState("");
  const [matchKind, setMatchKind] = useState<"movie" | "tv">("movie");
  const [matchHits, setMatchHits] = useState<Candidate[]>([]);
  const [searching, setSearching] = useState(false);

  // Watch folder settings drawer
  const [showSettings, setShowSettings] = useState(false);
  const [incomingText, setIncomingText] = useState("");
  const [resetIncoming, setResetIncoming] = useState(false);
  const [foldersText, setFoldersText] = useState("");
  const [savingSettings, setSavingSettings] = useState(false);

  // Server disk browser (Add manual)
  const [showBrowser, setShowBrowser] = useState(false);
  const [browseData, setBrowseData] = useState<BrowseResponse | null>(null);
  const [browsing, setBrowsing] = useState(false);
  const [addingPath, setAddingPath] = useState("");

  const releases = inbox?.releases || EMPTY_RELEASES;
  const counts = inbox?.counts || {};
  const activeJobs = (inbox?.jobs || []).filter(jobActive);
  const readyCount = (counts.new || 0) + (counts.partial || 0);
  const reviewCount = counts.review || 0;
  const busyCount = counts.busy || 0;
  const inLibraryCount = counts.in_library || 0;
  const skippedCount = counts.skipped || 0;
  const ignoredCount = counts.ignored || 0;
  const nonIgnoredCount = Math.max(0, releases.length - ignoredCount);

  const cleanableIgnoredIds = useMemo(
    () => releases.filter((r) => r.status === "ignored" && r.incoming).map((r) => r.id),
    [releases],
  );

  // Smart default filter: run once when inbox first loads so we don't fight manual pill clicks.
  const initialFilterPicked = useRef(false);
  useEffect(() => {
    if (initialFilterPicked.current || !inbox) return;
    initialFilterPicked.current = true;
    if (filter === "ready" && readyCount === 0) {
      if (reviewCount > 0) setFilter("review");
      else if (busyCount > 0) setFilter("busy");
      else if (nonIgnoredCount > 0) setFilter("all");
      else if (ignoredCount > 0) setFilter("ignored");
    }
  }, [inbox, filter, readyCount, reviewCount, busyCount, nonIgnoredCount, ignoredCount]);

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return releases.filter((r) => {
      if (filter === "ready" && r.status !== "new" && r.status !== "partial") return false;
      if (filter === "review" && r.status !== "review") return false;
      if (filter === "busy" && r.status !== "busy") return false;
      if (filter === "all" && r.status === "ignored") return false;
      if (filter === "in_library" && r.status !== "in_library") return false;
      if (filter === "skipped" && r.status !== "skipped") return false;
      if (filter === "ignored" && r.status !== "ignored") return false;
      if (needle) {
        const hay = `${r.title} ${r.entry} ${r.match?.title || ""} ${r.episodeLabel || ""} ${r.quality || ""} ${r.year || ""}`.toLowerCase();
        if (!hay.includes(needle)) return false;
      }
      return true;
    });
  }, [releases, filter, search]);

  useEffect(() => {
    if (rows.length > 0 && !rows.some((r) => r.id === selectedId)) {
      setInspecting(false);
      setSelectedId(rows[0].id);
    } else if (rows.length === 0) {
      setInspecting(false);
      setSelectedId("");
    }
  }, [rows, selectedId]);

  useEffect(() => {
    setConfirmDeleteId("");
  }, [selectedId]);

  useEffect(() => {
    if (inspecting) backButton.current?.focus();
  }, [inspecting]);

  const returnToList = () => {
    setInspecting(false);
    requestAnimationFrame(() => selectedRow.current?.focus());
  };

  // j/k keyboard navigation
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey || e.ctrlKey || e.metaKey || e.defaultPrevented) return;
      if (e.key === "Escape" && inspecting && backButton.current?.offsetWidth) {
        returnToList();
        return;
      }
      const tag = (document.activeElement?.tagName || "").toUpperCase();
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      const down = e.key === "j" || e.key === "ArrowDown";
      const up = e.key === "k" || e.key === "ArrowUp";
      if ((!down && !up) || !rows.length) return;
      e.preventDefault();
      const idx = rows.findIndex((r) => r.id === selectedId);
      const next = Math.max(0, Math.min(rows.length - 1, idx + (down ? 1 : -1)));
      setSelectedId(rows[next].id);
      requestAnimationFrame(() => selectedRow.current?.focus());
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [rows, selectedId, inspecting]);

  const currentSummary: InboxSummary | null = rows.find((r) => r.id === selectedId) || null;

  useEffect(() => {
    setDetail(null);
    setInfo(null);
    setPreview(null);
    if (!currentSummary) return;
    let live = true;
    setLoadingDetail(true);
    setEditMatch(false);
    setMatchHits([]);
    setMatchQ(currentSummary.match?.title || currentSummary.title || "");
    setMatchKind(currentSummary.match?.kind === "tv" || currentSummary.kind === "tv" ? "tv" : "movie");

    const infoReq =
      currentSummary.status === "ignored" || currentSummary.fileCount === 0
        ? Promise.resolve(null)
        : api<ReleaseInfo>(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}/info`).catch(() => null);

    Promise.all([
      api<ReleaseDetail>(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}`),
      infoReq,
    ])
      .then(([d, i]) => {
        if (!live) return;
        setDetail(d);
        setInfo(i);
        const m = d.match;
        if (m) {
          api<TitlePreviewData>(q("/api/inbox/preview", { kind: m.kind, id: m.id }))
            .then((p) => live && setPreview(p))
            .catch(() => live && setPreview(null));
        } else {
          setPreview(null);
        }
      })
      .catch(() => {})
      .finally(() => live && setLoadingDetail(false));

    return () => {
      live = false;
    };
  }, [currentSummary?.id, currentSummary?.status, currentSummary?.match?.id]);

  const rescan = async () => {
    try {
      await api("/api/inbox/scan", { method: "POST" });
      toast("Scanning watched folders…");
      setTimeout(onReload, 300);
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const importOne = async (id: string, e?: React.MouseEvent) => {
    e?.stopPropagation();
    try {
      await api(`/api/inbox/releases/${encodeURIComponent(id)}/import`, { method: "POST" });
      toast("Import queued", "ok");
      onReload();
    } catch (err) {
      toast(`Could not import: ${(err as Error).message}`, "error");
    }
  };

  const importAllReady = async () => {
    const ids = releases.filter((r) => r.status === "new" || r.status === "partial").map((r) => r.id);
    if (!ids.length) return;
    try {
      await api("/api/inbox/batch", { method: "POST", body: { action: "import", ids } });
      toast(`Queued ${ids.length} release${ids.length === 1 ? "" : "s"} for import`, "ok");
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const deleteIncoming = async (r: InboxSummary, e?: React.MouseEvent) => {
    e?.stopPropagation();
    // 0-file ignored folders can be deleted in one click; non-empty releases use a 2-click inline confirm.
    if ((r.fileCount > 0 || r.status !== "ignored") && confirmDeleteId !== r.id) {
      setConfirmDeleteId(r.id);
      return;
    }
    setDeletingId(r.id);
    try {
      await api(`/api/inbox/releases/${encodeURIComponent(r.id)}`, { method: "DELETE" });
      setConfirmDeleteId("");
      toast(`Deleted ${r.entry} from inbox`, "ok");
      onReload();
    } catch (err) {
      toast(`Could not delete: ${(err as Error).message}`, "error");
    } finally {
      setDeletingId("");
    }
  };

  const cleanupIgnored = async () => {
    if (!cleanableIgnoredIds.length) return;
    setCleaningIgnored(true);
    try {
      const res = await api<{ done: number; failed?: Array<{ title: string; error: string }> }>("/api/inbox/batch", {
        method: "POST",
        body: { action: "delete", ids: cleanableIgnoredIds },
      });
      const failedCount = res.failed?.length || 0;
      toast(
        failedCount > 0
          ? `Cleaned ${res.done} folder${res.done === 1 ? "" : "s"} (${failedCount} failed)`
          : `Cleaned up ${res.done} empty/ignored folder${res.done === 1 ? "" : "s"}`,
        failedCount > 0 ? "error" : "ok",
      );
      if (filter === "ignored" && res.done >= ignoredCount) {
        setFilter(readyCount > 0 ? "ready" : "all");
      }
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setCleaningIgnored(false);
    }
  };

  const cancelJob = async (id: number) => {
    try {
      await api(`/api/v1/inbox/jobs/${id}/cancel`, { method: "POST" });
      toast("Import cancelled");
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const toggleSkip = async (r: InboxSummary) => {
    try {
      if (r.status === "skipped") {
        await api(`/api/inbox/releases/${encodeURIComponent(r.id)}/choice`, { method: "DELETE" });
        toast("Restored to inbox", "ok");
      } else {
        await api(`/api/inbox/releases/${encodeURIComponent(r.id)}/choice`, {
          method: "PUT",
          body: { skip: true },
        });
        toast("Marked as skipped");
      }
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const removeManual = async (r: InboxSummary) => {
    try {
      await api(`/api/inbox/releases/${encodeURIComponent(r.id)}/manual`, { method: "DELETE" });
      toast("Removed from inbox");
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const pickCandidate = async (c: Candidate) => {
    if (!currentSummary) return;
    try {
      const prevKind = detail?.choice?.kind || currentSummary.match?.kind;
      const keepLib = prevKind === c.kind ? detail?.choice?.libraryId : undefined;
      await api(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}/choice`, {
        method: "PUT",
        body: { ...(detail?.choice || {}), kind: c.kind, tmdbId: c.id, libraryId: keepLib, skip: false },
      });
      setEditMatch(false);
      toast(`Matched to ${c.title}`, "ok");
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const updateTargetLibrary = async (libraryId: string) => {
    if (!detail) return;
    try {
      await api(`/api/inbox/releases/${encodeURIComponent(detail.id)}/choice`, {
        method: "PUT",
        body: {
          ...(detail.choice || {}),
          libraryId,
          skip: false,
        },
      });
      const refreshed = await api<ReleaseDetail>(`/api/inbox/releases/${encodeURIComponent(detail.id)}`);
      setDetail(refreshed);
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const updateFileChoice = async (
    f: PlannedFile,
    patch: { season?: number; episode?: number; excluded?: boolean },
  ) => {
    if (!detail) return;
    const files = { ...(detail.choice?.files || {}) };
    const prev = files[f.source] || {
      season: f.numbered ? f.season : undefined,
      episode: f.numbered ? f.episode : undefined,
      excluded: f.excluded,
    };
    files[f.source] = { ...prev, ...patch };
    try {
      await api(`/api/inbox/releases/${encodeURIComponent(detail.id)}/choice`, {
        method: "PUT",
        body: {
          kind: detail.choice?.kind || detail.match?.kind,
          tmdbId: detail.choice?.tmdbId || detail.match?.id,
          libraryId: detail.choice?.libraryId,
          files,
        },
      });
      const refreshed = await api<ReleaseDetail>(`/api/inbox/releases/${encodeURIComponent(detail.id)}`);
      setDetail(refreshed);
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const searchTMDb = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!matchQ.trim()) return;
    setSearching(true);
    try {
      const hits = await api<Candidate[]>(q("/api/inbox/search", { q: matchQ.trim(), kind: matchKind }));
      setMatchHits(hits || []);
    } catch (err) {
      toast((err as Error).message, "error");
    } finally {
      setSearching(false);
    }
  };

  const browseDir = async (dirPath = "") => {
    setBrowsing(true);
    try {
      const res = await api<BrowseResponse>(q("/api/inbox/browse", { path: dirPath }));
      setBrowseData(res);
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setBrowsing(false);
    }
  };

  const openBrowser = () => {
    const next = !showBrowser;
    setShowBrowser(next);
    setShowSettings(false);
    if (next && !browseData) {
      void browseDir("");
    }
  };

  const addManualPath = async (p: string) => {
    setAddingPath(p);
    try {
      const res = await api<{ id: string }>("/api/inbox/manual", { method: "POST", body: { path: p } });
      setShowBrowser(false);
      setFilter("all");
      if (res?.id) setSelectedId(res.id);
      toast("Added to inbox", "ok");
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setAddingPath("");
    }
  };

  const openSettings = () => {
    setIncomingText(inbox?.incoming || "");
    setResetIncoming(false);
    setFoldersText((inbox?.folders || []).join("\n"));
    setShowSettings((v) => !v);
    setShowBrowser(false);
  };

  const saveSettings = async () => {
    setSavingSettings(true);
    try {
      const folders = foldersText
        .split("\n")
        .map((s) => s.trim())
        .filter(Boolean);
      const trimmedIncoming = incomingText.trim();
      const body: { folders: string[]; incoming?: string; resetIncoming?: boolean } = { folders };
      if (resetIncoming) {
        body.resetIncoming = true;
      } else if (trimmedIncoming !== (inbox?.incoming || "")) {
        body.incoming = trimmedIncoming;
      }
      await api("/api/inbox/settings", { method: "PUT", body });
      setShowSettings(false);
      toast("Watch folders saved", "ok");
      onReload();
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setSavingSettings(false);
    }
  };

  const plan = detail?.plan;
  const targetKind = plan?.kind || currentSummary?.match?.kind || currentSummary?.kind || "movie";
  const targetLibType = targetKind === "tv" ? "tv" : "movies";
  const matchingLibs = useMemo(
    () => (inbox?.libraries || []).filter((l) => l.type === targetLibType),
    [inbox?.libraries, targetLibType],
  );
  const selectedLibraryId = plan?.libraryId || detail?.choice?.libraryId || matchingLibs[0]?.id || "";
  const selectedLibraryName =
    matchingLibs.find((l) => l.id === selectedLibraryId)?.name ||
    (inbox?.libraries || []).find((l) => l.id === selectedLibraryId)?.name ||
    selectedLibraryId;
  const canPickLibrary = Boolean(detail && matchingLibs.length > 1 && !plan?.existsAs && currentSummary?.status !== "ignored");
  const isIgnored = currentSummary?.status === "ignored";
  const isSkipped = currentSummary?.status === "skipped";
  const canImport = Boolean(
    currentSummary &&
      !isIgnored &&
      currentSummary.match &&
      currentSummary.status !== "in_library" &&
      currentSummary.status !== "busy" &&
      (!plan || plan.ready || plan.new > 0),
  );
  const groupedSubs = useMemo(() => summarizeSubtitles(info?.details?.subtitles), [info?.details?.subtitles]);

  return (
    <div className="studio-inbox flex h-full flex-col overflow-y-auto" data-inspecting={inspecting}>
      <div className="shrink-0 flex flex-wrap items-center gap-2 border-b border-line bg-panel px-3 py-2.5 sm:px-4">
        {releases.length > 0 && (
          <FilterInput label="Filter downloads" value={search} onChange={setSearch} />
        )}
        <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
          {readyCount > 0 && (
            <Button size="sm" variant="primary" onClick={importAllReady}>
              <Download className="h-3.5 w-3.5" />
              Import {readyCount} ready
            </Button>
          )}
          {cleanableIgnoredIds.length > 0 && (
            <Button
              size="sm"
              variant="secondary"
              loading={cleaningIgnored}
              onClick={cleanupIgnored}
              title="Delete empty/0-file ignored folders from _incoming"
            >
              <Sparkles className="h-3.5 w-3.5 text-ink-3" />
              Clean {cleanableIgnoredIds.length} ignored
            </Button>
          )}
          <Button size="sm" aria-expanded={showBrowser} onClick={openBrowser}>
            <FolderPlus className="h-3.5 w-3.5" />
            Add from disk
          </Button>
          <Button size="sm" variant="secondary" onClick={rescan} loading={Boolean(inbox?.scanning)}>
            <RefreshCw className="h-3.5 w-3.5" />
            Scan
          </Button>
          <Button size="sm" aria-expanded={showSettings} onClick={openSettings}>
            <FolderCog className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">Watch folders</span>
            <span className="sm:hidden">Folders</span>
          </Button>
        </div>
      </div>
      {releases.length > 0 && (
        <div role="group" aria-label="Download status" className="shrink-0 flex flex-wrap items-center gap-1.5 border-b border-line bg-rail px-4 py-2">
          <Pill active={filter === "ready"} count={readyCount} tone="ok" onClick={() => setFilter("ready")}>
            Ready
          </Pill>
          <Pill active={filter === "review"} count={reviewCount} tone="warn" onClick={() => setFilter("review")}>
            Needs review
          </Pill>
          {(busyCount > 0 || filter === "busy") && (
            <Pill active={filter === "busy"} count={busyCount} onClick={() => setFilter("busy")}>
              Settling
            </Pill>
          )}
          <Pill active={filter === "all"} count={nonIgnoredCount} onClick={() => setFilter("all")}>
            All
          </Pill>
          {(inLibraryCount > 0 || filter === "in_library") && (
            <Pill active={filter === "in_library"} count={inLibraryCount} onClick={() => setFilter("in_library")}>
              In library
            </Pill>
          )}
          {(skippedCount > 0 || filter === "skipped") && (
            <Pill active={filter === "skipped"} count={skippedCount} tone="muted" onClick={() => setFilter("skipped")}>
              Skipped
            </Pill>
          )}
          {(ignoredCount > 0 || filter === "ignored") && (
            <Pill active={filter === "ignored"} count={ignoredCount} tone="muted" onClick={() => setFilter("ignored")}>
              Ignored
            </Pill>
          )}
        </div>
      )}

      {/* Live scanning/matching strip */}
      {(inbox?.scanning || inbox?.matching) && (
        <div className="shrink-0 border-b border-accent/30 bg-accent-soft/35 px-4 py-2">
          <ProgressBar
            label={inbox.scanning ? "Scanning download folders…" : "Matching releases on TMDb…"}
            done={inbox.matchDone}
            total={inbox.matchTotal}
            indeterminate={inbox.scanning || !inbox.matchTotal}
          />
        </div>
      )}

      {/* Active import jobs strip */}
      {activeJobs.length > 0 && (
        <div className="shrink-0 border-b border-line bg-rail divide-y divide-line">
          {activeJobs.map((j) => {
            const hasTotal = (j.total || 0) > 0;
            const pct = hasTotal ? Math.min(100, Math.round(((j.done || 0) / (j.total || 1)) * 100)) : 0;
            return (
              <div key={j.id} className="flex items-center gap-3 px-4 py-2">
                <Loader2 className="h-3.5 w-3.5 animate-spin text-accent shrink-0" />
                <div className="min-w-0 flex-1">
                  <ProgressBar
                    label={`Importing ${j.title} · ${j.stage || j.status}`}
                    done={pct}
                    total={100}
                    indeterminate={j.status === "queued" || !hasTotal}
                  />
                </div>
                <Button size="xs" variant="danger" onClick={() => cancelJob(j.id)}>
                  <XCircle className="h-3 w-3" />
                  Cancel
                </Button>
              </div>
            );
          })}
        </div>
      )}

      {/* Server folder/file browser panel */}
      {showBrowser && (
        <div className="shrink-0 border-b border-line bg-rail px-4 py-3 flex flex-col gap-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <HardDrive className="h-3.5 w-3.5 text-accent shrink-0" />
              <span className="text-xs font-semibold text-ink">Add folder or video from server</span>
              {browseData?.path && (
                <span className="truncate font-mono text-[12px] text-ink-3">{browseData.path}</span>
              )}
            </div>
            <div className="flex items-center gap-1.5">
              {browseData?.roots.map((r) => (
                <button
                  key={r}
                  type="button"
                  onClick={() => void browseDir(r)}
                  className={cx(
                    "rounded border px-2 py-0.5 font-mono text-[11.5px] cursor-pointer",
                    browseData.path === r
                      ? "border-accent/50 bg-accent-soft text-accent"
                      : "border-line bg-surface text-ink-3 hover:text-ink",
                  )}
                >
                  {r}
                </button>
              ))}
              <button type="button" onClick={() => setShowBrowser(false)} className="text-ink-3 hover:text-ink cursor-pointer ml-1">
                <X className="h-4 w-4" />
              </button>
            </div>
          </div>

          <div className="max-h-56 overflow-y-auto divide-y divide-line rounded-md border border-line bg-surface">
            {browseData?.parent && (
              <button
                type="button"
                onClick={() => void browseDir(browseData.parent)}
                className="flex w-full items-center gap-2 px-3 py-1.5 text-xs text-ink-2 hover:bg-surface-2 cursor-pointer"
              >
                <ChevronUp className="h-3.5 w-3.5 text-ink-3" />
                <span>.. (parent folder)</span>
              </button>
            )}
            {browsing && !browseData ? (
              <div className="py-6 text-center text-xs text-ink-3">Loading…</div>
            ) : (browseData?.entries?.length || 0) === 0 ? (
              <div className="py-6 text-center text-xs text-ink-3">No folders, videos, or archives here.</div>
            ) : (
              browseData!.entries.map((e) => (
                <div key={e.path} className="flex items-center justify-between gap-2 px-3 py-1.5 hover:bg-surface-2/60">
                  <button
                    type="button"
                    onClick={() => (e.dir ? void browseDir(e.path) : void addManualPath(e.path))}
                    className="flex min-w-0 flex-1 items-center gap-2 text-left text-xs text-ink cursor-pointer"
                  >
                    {e.dir ? (
                      <Folder className="h-3.5 w-3.5 shrink-0 text-accent" />
                    ) : e.video ? (
                      <FileVideo className="h-3.5 w-3.5 shrink-0 text-ink-2" />
                    ) : (
                      <Archive className="h-3.5 w-3.5 shrink-0 text-warn" />
                    )}
                    <span className="truncate">{e.name}</span>
                    {e.size ? <span className="text-[11.5px] text-ink-3 tabular-nums shrink-0">{formatBytes(e.size)}</span> : null}
                  </button>
                  <Button
                    size="xs"
                    variant="secondary"
                    loading={addingPath === e.path}
                    onClick={() => void addManualPath(e.path)}
                  >
                    Add
                  </Button>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {/* Watch folder settings panel */}
      {showSettings && (
        <div className="shrink-0 border-b border-line bg-rail px-4 py-3 flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold text-ink">Inbox &amp; Watched Folders</span>
            <button type="button" onClick={() => setShowSettings(false)} className="text-ink-3 hover:text-ink cursor-pointer">
              <X className="h-3.5 w-3.5" />
            </button>
          </div>

          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                Incoming folder (files leave after import)
              </span>
              <div className="flex items-center gap-1.5">
                {inbox?.defaultIncoming && (incomingText.trim() !== inbox.defaultIncoming || inbox.incomingCustom) && (
                  <button
                    type="button"
                    onClick={() => {
                      setIncomingText(inbox.defaultIncoming || "");
                      setResetIncoming(true);
                    }}
                    className="text-[11.5px] text-accent hover:underline cursor-pointer"
                  >
                    Use default ({inbox.defaultIncoming})
                  </button>
                )}
                {incomingText.trim() !== "" && (
                  <button
                    type="button"
                    onClick={() => {
                      setIncomingText("");
                      setResetIncoming(false);
                    }}
                    className="text-[11.5px] text-danger hover:underline cursor-pointer"
                  >
                    Disable
                  </button>
                )}
              </div>
            </div>
            <input
              type="text"
              value={incomingText}
              onChange={(e) => {
                setIncomingText(e.target.value);
                setResetIncoming(false);
              }}
              className="h-8 rounded-md border border-line-strong bg-surface px-2.5 font-mono text-xs text-ink outline-none focus:border-accent"
              placeholder={inbox?.defaultIncoming ? `Disabled (default: ${inbox.defaultIncoming})` : "Disabled — leave empty or enter an absolute path"}
            />
          </div>

          <div className="flex flex-col gap-1">
            <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
              Additional watched folders (read-only, one path per line)
            </span>
            <textarea
              rows={3}
              value={foldersText}
              onChange={(e) => setFoldersText(e.target.value)}
              className="rounded-md border border-line-strong bg-surface p-2 font-mono text-xs text-ink outline-none focus:border-accent"
              placeholder="/Volumes/media/Downloads"
            />
          </div>

          <div className="flex items-center justify-between gap-2">
            <span className="text-[12px] text-ink-3">
              Leave Incoming empty to disable auto-watching <span className="font-mono">_incoming</span>.
            </span>
            <div className="flex gap-1.5">
              <Button size="xs" variant="ghost" onClick={() => setShowSettings(false)}>
                Cancel
              </Button>
              <Button size="xs" variant="primary" loading={savingSettings} onClick={saveSettings}>
                Save &amp; rescan
              </Button>
            </div>
          </div>
        </div>
      )}

      {/* Main content: clean empty state when nothing in inbox */}
      {releases.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center-safe overflow-auto p-8 text-center">
          <div className="flex h-11 w-11 items-center justify-center rounded-lg border border-line bg-surface text-ink-2 mb-3">
            <Inbox className="h-5 w-5" />
          </div>
          <h2 className="font-display text-base font-bold text-ink">Inbox is clear</h2>
          <p className="mt-1 max-w-md text-xs leading-relaxed text-ink-3">
            Drop movie or TV show downloads into a watched folder to match on TMDb and import with artwork, NFOs, trailers, and theme music.
          </p>
          {(inbox?.incoming || (inbox?.folders?.length || 0) > 0) && (
            <div className="mt-4 flex flex-wrap items-center justify-center gap-1.5">
              {[inbox?.incoming, ...(inbox?.folders || [])]
                .filter((x, i, a): x is string => Boolean(x) && a.indexOf(x) === i)
                .map((dir) => (
                  <span
                    key={dir}
                    className="inline-flex items-center gap-1.5 rounded-md border border-line bg-surface px-2.5 py-1 font-mono text-[12px] text-ink-2"
                  >
                    <Folder className="h-3 w-3 text-ink-3" />
                    {dir}
                  </span>
                ))}
            </div>
          )}
          <div className="mt-5 flex flex-wrap items-center justify-center gap-2">
            <Button size="sm" variant="primary" onClick={openBrowser}>
              <FolderPlus className="h-3.5 w-3.5" />
              Add from server
            </Button>
            <Button size="sm" variant="secondary" onClick={rescan} loading={Boolean(inbox?.scanning)}>
              <RefreshCw className="h-3.5 w-3.5" />
              Scan now
            </Button>
          </div>
        </div>
      ) : (
        /* Split master–detail matching LibraryView + TitleInspector */
        <div className="flex min-h-48 flex-1 overflow-hidden">
          {/* Left release queue */}
          <div className="studio-downloads w-[360px] xl:w-[400px] shrink-0 flex flex-col border-r border-line bg-rail overflow-hidden">
            <div className="flex-1 overflow-y-auto divide-y divide-line/60">
              {rows.length === 0 ? (
                <EmptyBox
                  title={search ? "No matching downloads" : "Nothing in this filter"}
                  subtitle={
                    search
                      ? "Try a different title or clear your search."
                      : !nonIgnoredCount && ignoredCount > 0
                        ? `${ignoredCount} empty or non-video folder${ignoredCount === 1 ? "" : "s"} hidden under Ignored.`
                        : "Switch filter tabs above to view other releases."
                  }
                  action={
                    search ? (
                      <Button onClick={() => setSearch("")}>Clear search</Button>
                    ) : nonIgnoredCount > 0 ? (
                      <Button size="xs" variant="secondary" onClick={() => setFilter("all")}>
                        Show all ({nonIgnoredCount})
                      </Button>
                    ) : ignoredCount > 0 ? (
                      <Button size="xs" variant="secondary" onClick={() => setFilter("ignored")}>
                        View ignored ({ignoredCount})
                      </Button>
                    ) : undefined
                  }
                />
              ) : (
                rows.map((r) => {
                  const active = r.id === selectedId;
                  const badge = STATUS_BADGE[r.status] || { label: r.status, cls: "bg-surface-2 text-ink-3 border-line" };
                  const isReady = r.status === "new" || r.status === "partial";
                  const rowIgnored = r.status === "ignored";
                  return (
                    <div
                      key={r.id}
                      className={cx(
                        "relative flex items-start gap-2.5 px-3 py-2.5 text-left transition-colors",
                        active
                          ? "min-[860px]:bg-accent-soft/80 min-[860px]:shadow-[inset_2px_0_0_0_var(--color-accent)]"
                          : "hover:bg-surface",
                      )}
                    >
                      <button
                        ref={active ? selectedRow : undefined}
                        type="button"
                        aria-pressed={active}
                        aria-label={`${r.match?.title || r.title || r.entry} ${r.episodeLabel || ""} · ${badge.label}`}
                        title={r.entry}
                        onClick={() => {
                          setSelectedId(r.id);
                          setInspecting(window.matchMedia("(width < 860px)").matches);
                        }}
                        className="absolute inset-0 cursor-pointer"
                      />
                      <div className="mt-0.5 h-11 w-[30px] shrink-0 overflow-hidden rounded border border-line bg-surface flex items-center justify-center">
                        {r.match?.poster ? (
                          <img src={tmdbPosterUrl(r.match.poster, "w92")} alt="" className="h-full w-full object-cover" />
                        ) : rowIgnored ? (
                          <Folder className="h-3.5 w-3.5 text-ink-3/70" />
                        ) : r.kind === "tv" || r.kind === "episode" || r.kind === "season" || r.kind === "series" ? (
                          <Tv className="h-3.5 w-3.5 text-ink-3" />
                        ) : (
                          <Film className="h-3.5 w-3.5 text-ink-3" />
                        )}
                      </div>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center justify-between gap-1.5">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <span className="truncate text-xs font-semibold text-ink">
                              {r.match?.title || r.title || r.entry}
                            </span>
                            {r.episodeLabel && (
                              <span className="shrink-0 rounded bg-accent-soft border border-accent/25 px-1.5 py-0 font-mono text-[10.5px] font-semibold text-accent">
                                {r.episodeLabel}
                              </span>
                            )}
                          </div>
                          <span className={cx("shrink-0 rounded border px-1.5 py-0 text-[10.5px] font-semibold", badge.cls)}>
                            {badge.label}
                          </span>
                        </div>

                        <div className="flex items-center justify-between gap-2 text-[11.5px] text-ink-3 mt-1 tabular-nums">
                          <span className="flex items-center gap-1.5 min-w-0 truncate">
                            {r.quality && (
                              <span className="shrink-0 rounded bg-surface-2 border border-line px-1 py-0 text-[10.5px] font-semibold text-ink-2">
                                {r.quality}
                              </span>
                            )}
                            <span>{formatBytes(r.size)}</span>
                            {rowIgnored ? (
                              <span className="truncate">· {r.reason || "No video files"}</span>
                            ) : (
                              <span>· {r.fileCount} file{r.fileCount === 1 ? "" : "s"}</span>
                            )}
                            {r.archived && <span className="text-warn">· Archive</span>}
                          </span>
                          {isReady ? (
                            <button
                              type="button"
                              onClick={(e) => void importOne(r.id, e)}
                              className="relative h-7 rounded-md border border-line-strong bg-surface px-2.5 text-xs font-medium text-ink hover:bg-surface-hover cursor-pointer shrink-0"
                            >
                              Import
                            </button>
                          ) : rowIgnored && r.incoming ? (
                            <button
                              type="button"
                              title="Delete empty folder from _incoming"
                              disabled={deletingId === r.id}
                              onClick={(e) => void deleteIncoming(r, e)}
                              className="relative flex h-7 w-7 items-center justify-center rounded-md border border-line-strong text-ink-2 hover:bg-danger/20 hover:text-danger cursor-pointer shrink-0"
                            >
                              <Trash2 className="h-3 w-3" />
                            </button>
                          ) : null}
                        </div>

                        <div className="truncate font-mono text-[11px] text-ink-3/75 mt-0.5" title={r.entry}>
                          {r.entry}
                        </div>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </div>

          <div className="studio-release flex-1 flex flex-col min-w-0 overflow-y-auto bg-panel">
            <button type="button" ref={backButton} className="studio-back gap-2" onClick={returnToList}>
              <ArrowLeft size={16} /> Back to downloads
            </button>
            {!currentSummary ? (
              <EmptyBox title="Select a release" subtitle="Inspect its match, video specs, and library destination." />
            ) : loadingDetail && !detail ? (
              <div className="flex items-center justify-center py-20 gap-2 text-xs text-ink-3">
                <Loader2 className="h-4 w-4 animate-spin text-accent" />
                Inspecting release…
              </div>
            ) : (
              <>
                {/* Compact inspector header */}
                <div className="shrink-0 border-b border-line bg-rail px-6 py-4">
                  <div className="max-w-4xl flex items-start gap-4">
                    <div className="h-[96px] w-[64px] shrink-0 overflow-hidden rounded-md border border-line-strong bg-surface flex items-center justify-center">
                      {currentSummary.match?.poster ? (
                        <img src={tmdbPosterUrl(currentSummary.match.poster, "w342")} alt="" className="h-full w-full object-cover" />
                      ) : isIgnored ? (
                        <Folder className="h-5 w-5 text-ink-3" />
                      ) : currentSummary.kind === "tv" || currentSummary.kind === "episode" || currentSummary.kind === "season" || currentSummary.kind === "series" ? (
                        <Tv className="h-5 w-5 text-ink-3" />
                      ) : (
                        <Film className="h-5 w-5 text-ink-3" />
                      )}
                    </div>

                    <div className="min-w-0 flex-1 flex flex-col gap-1.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <h2 className="font-display text-[17px] font-bold text-ink leading-snug wrap-anywhere">
                          {preview?.title || currentSummary.match?.title || currentSummary.title}
                          {(preview?.year || currentSummary.match?.year || currentSummary.year) ? (
                            <span className="ml-1.5 font-sans text-sm font-normal text-ink-3 tabular-nums">
                              ({preview?.year || currentSummary.match?.year || currentSummary.year})
                            </span>
                          ) : null}
                        </h2>
                        <span
                          className={cx(
                            "rounded border px-2 py-0.5 text-[11px] font-semibold shrink-0",
                            (STATUS_BADGE[currentSummary.status] || STATUS_BADGE.review).cls,
                          )}
                        >
                          {currentSummary.statusText || (STATUS_BADGE[currentSummary.status] || { label: currentSummary.status }).label}
                        </span>
                      </div>
                      {preview?.originalTitle && preview.originalTitle !== preview.title && (
                        <div className="text-[12px] italic text-ink-3 -mt-1">{preview.originalTitle}</div>
                      )}

                      {/* Metadata facts line */}
                      {!isIgnored && (
                        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-[12px] text-ink-2 tabular-nums">
                          <span className="rounded border border-line bg-surface px-1.5 py-0 text-[10.5px] font-semibold uppercase text-ink-2">
                            {currentSummary.match?.kind === "tv" ||
                            currentSummary.kind === "tv" ||
                            currentSummary.kind === "episode" ||
                            currentSummary.kind === "season" ||
                            currentSummary.kind === "series"
                              ? "TV Show"
                              : "Movie"}
                          </span>
                          {currentSummary.episodeLabel && (
                            <span className="rounded bg-accent-soft border border-accent/25 px-1.5 py-0 font-mono text-[11px] font-semibold text-accent">
                              {currentSummary.episodeLabel}
                            </span>
                          )}
                          {currentSummary.quality && (
                            <span className="rounded border border-line bg-surface px-1.5 py-0 text-[11px] font-semibold text-ink-2">
                              {currentSummary.quality}
                            </span>
                          )}
                          {preview?.rating ? (
                            <span className="inline-flex items-center gap-1 text-warn font-medium">
                              <Star className="h-3 w-3 fill-warn" />
                              {preview.rating.toFixed(1)}
                            </span>
                          ) : null}
                          {preview?.runtime ? <span>{preview.runtime} min</span> : null}
                          {(preview?.genres?.length || 0) > 0 && (
                            <span className="text-ink-3">{preview!.genres!.join(" · ")}</span>
                          )}
                          {(preview?.directors?.length || 0) > 0 && (
                            <span className="text-ink-3">· Dir. {preview!.directors!.join(", ")}</span>
                          )}
                        </div>
                      )}

                      <div className="truncate font-mono text-[12px] text-ink-3" title={currentSummary.entry}>
                        {currentSummary.entry} · {formatBytes(currentSummary.size)}
                      </div>

                      {/* Primary & secondary actions */}
                      <div className="mt-1 flex flex-wrap items-center gap-1.5">
                        {isIgnored ? (
                          <>
                            {currentSummary.incoming && (
                              <Button
                                size="xs"
                                variant="danger"
                                loading={deletingId === currentSummary.id}
                                onClick={() => void deleteIncoming(currentSummary)}
                              >
                                <Trash2 className="h-3 w-3" />
                                {confirmDeleteId === currentSummary.id ? "Confirm delete?" : "Delete folder"}
                              </Button>
                            )}
                            {currentSummary.manual && (
                              <Button size="xs" variant="secondary" onClick={() => void removeManual(currentSummary)}>
                                <Trash2 className="h-3 w-3 text-danger" />
                                Remove from inbox
                              </Button>
                            )}
                          </>
                        ) : (
                          <>
                            {canPickLibrary && (
                              <label className="inline-flex items-center gap-1.5 text-[12px] text-ink-3 mr-1">
                                <span>Library</span>
                                <select
                                  aria-label="Destination library"
                                  value={selectedLibraryId}
                                  onChange={(e) => void updateTargetLibrary(e.target.value)}
                                  className="h-7 rounded-md border border-line-strong bg-surface px-2 text-[12.5px] font-medium text-ink outline-none focus:border-accent cursor-pointer"
                                >
                                  {matchingLibs.map((l) => (
                                    <option key={l.id} value={l.id}>
                                      {l.name || l.id}
                                    </option>
                                  ))}
                                </select>
                              </label>
                            )}

                            {isSkipped ? (
                              <>
                                <Button size="xs" variant="primary" onClick={() => void toggleSkip(currentSummary)}>
                                  <RotateCcw className="h-3 w-3" />
                                  Restore
                                </Button>
                                {canImport && (
                                  <Button size="xs" variant="secondary" onClick={() => void importOne(currentSummary.id)}>
                                    <Download className="h-3 w-3" />
                                    Import anyway
                                  </Button>
                                )}
                              </>
                            ) : currentSummary.status === "busy" ? (
                              <>
                                <span
                                  className="inline-flex items-center gap-1.5 rounded-md border border-accent/35 bg-accent-soft px-2.5 h-7 text-xs text-accent"
                                  title="Popcorn waits briefly after a file changes so it doesn't import a half-copied file."
                                >
                                  <Clock className="h-3.5 w-3.5" />
                                  Waiting for file copy to finish…
                                </span>
                                <Button size="xs" variant="secondary" onClick={rescan} loading={Boolean(inbox?.scanning)}>
                                  <RefreshCw className="h-3 w-3" />
                                  Check now
                                </Button>
                              </>
                            ) : canImport ? (
                              <Button size="xs" variant="primary" onClick={() => void importOne(currentSummary.id)}>
                                <Download className="h-3 w-3" />
                                Import to library
                              </Button>
                            ) : null}

                            <Button size="xs" variant="secondary" onClick={() => setEditMatch((v) => !v)}>
                              <Search className="h-3 w-3" />
                              {currentSummary.match ? "Change match" : "Find match"}
                            </Button>

                            {!isSkipped && currentSummary.status !== "in_library" && (
                              <Button size="xs" variant="ghost" onClick={() => void toggleSkip(currentSummary)}>
                                <SkipForward className="h-3 w-3" />
                                Skip
                              </Button>
                            )}

                            {currentSummary.incoming && (
                              <Button
                                size="xs"
                                variant={confirmDeleteId === currentSummary.id ? "danger" : "ghost"}
                                loading={deletingId === currentSummary.id}
                                onClick={() => void deleteIncoming(currentSummary)}
                                title="Permanently delete from _incoming"
                              >
                                <Trash2 className={cx("h-3 w-3", confirmDeleteId !== currentSummary.id && "text-ink-3")} />
                                {confirmDeleteId === currentSummary.id ? "Confirm delete?" : "Delete"}
                              </Button>
                            )}

                            {currentSummary.manual && (
                              <Button
                                size="xs"
                                variant="ghost"
                                onClick={() => void removeManual(currentSummary)}
                                title="Remove manual entry (keeps files on disk)"
                              >
                                <Trash2 className="h-3 w-3 text-danger" />
                                Remove
                              </Button>
                            )}
                          </>
                        )}
                      </div>
                    </div>
                  </div>
                </div>

                {/* Scrollable inspector body — triage-first hierarchy */}
                <div className="flex-1 px-6 py-4 min-[860px]:min-h-32 min-[860px]:overflow-y-auto max-[860px]:flex-none">
                  <div className="max-w-4xl flex flex-col gap-4">
                    {/* Ignored explanation */}
                    {isIgnored && (
                      <div className="rounded-lg border border-line bg-rail px-4 py-3.5 flex items-start gap-2.5 text-xs text-ink-2">
                        <Info className="h-4 w-4 shrink-0 text-ink-3 mt-0.5" />
                        <div className="flex flex-col gap-1">
                          <div className="font-medium text-ink">
                            {currentSummary.reason || "No playable video files found in this folder."}
                          </div>
                          <div className="text-ink-3">
                            {currentSummary.incoming
                              ? "This is usually leftover metadata (.nfo, .sfv, or empty folders) after an import. You can safely delete it from _incoming."
                              : "This folder lives in an external watched directory and has no video files to import."}
                          </div>
                        </div>
                      </div>
                    )}

                    {/* Real blockers / match errors (warn styling) */}
                    {!isIgnored && ((plan?.blockers?.length || 0) > 0 || detail?.matchError) && (
                      <div className="rounded-lg border border-warn/35 bg-warn/8 px-4 py-3 text-xs text-warn flex flex-col gap-1.5">
                        {detail?.matchError && (
                          <div className="flex items-center gap-2">
                            <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                            <span>{detail.matchError}</span>
                          </div>
                        )}
                        {(plan?.blockers || []).map((b, i) => (
                          <div key={i} className="flex items-center gap-2">
                            <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                            <span>{b}</span>
                          </div>
                        ))}
                      </div>
                    )}

                    {/* Informational library match notice (accent/info styling, not warning yellow) */}
                    {!isIgnored && plan?.existsAs && (
                      <div className="rounded-lg border border-accent/25 bg-accent-soft/35 px-4 py-2.5 text-xs text-ink-2 flex items-center gap-2">
                        <Folder className="h-3.5 w-3.5 shrink-0 text-accent" />
                        <span className="min-w-0 break-words">
                          Already in library as <strong className="font-mono text-ink">{plan.existsAs}</strong>
                          {plan.new > 0 ? ` — ${plan.new} new file${plan.new === 1 ? "" : "s"} will be added.` : "."}
                        </span>
                      </div>
                    )}

                    {/* Match switcher (auto-shown when no match or review) */}
                    {!isIgnored && (editMatch || !currentSummary.match || currentSummary.status === "review") && (
                      <div className="rounded-lg border border-line bg-rail p-4 flex flex-col gap-2.5">
                        <div className="flex items-center justify-between">
                          <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                            TMDb Match
                          </span>
                          {editMatch && (
                            <button type="button" onClick={() => setEditMatch(false)} className="text-ink-3 hover:text-ink cursor-pointer">
                              <X className="h-3.5 w-3.5" />
                            </button>
                          )}
                        </div>
                        <form onSubmit={searchTMDb} className="flex flex-wrap items-center gap-2">
                          <div className="inline-flex rounded-md border border-line bg-surface p-0.5">
                            {(["movie", "tv"] as const).map((k) => (
                              <button
                                key={k}
                                type="button"
                                onClick={() => setMatchKind(k)}
                                className={cx(
                                  "h-6 rounded px-2.5 text-[12px] font-medium cursor-pointer",
                                  matchKind === k ? "bg-surface-2 text-ink" : "text-ink-3 hover:text-ink-2",
                                )}
                              >
                                {k === "movie" ? "Movie" : "TV Show"}
                              </button>
                            ))}
                          </div>
                          <input
                            value={matchQ}
                            onChange={(e) => setMatchQ(e.target.value)}
                            placeholder="Search TMDb by title or ID…"
                            className="h-7 flex-1 min-w-[180px] rounded-md border border-line-strong bg-surface px-2.5 text-xs text-ink outline-none focus:border-accent"
                          />
                          <Button type="submit" size="xs" variant="primary" loading={searching}>
                            Search
                          </Button>
                        </form>

                        <div className="max-h-56 overflow-y-auto divide-y divide-line rounded-md border border-line bg-surface">
                          {(matchHits.length ? matchHits : detail?.candidates || []).map((c) => {
                            const on = currentSummary.match?.id === c.id && currentSummary.match?.kind === c.kind;
                            return (
                              <button
                                key={`${c.kind}:${c.id}`}
                                type="button"
                                onClick={() => void pickCandidate(c)}
                                className={cx(
                                  "flex w-full items-center gap-3 px-3 py-2 text-left transition-colors cursor-pointer",
                                  on ? "bg-accent-soft" : "hover:bg-surface-2/70",
                                )}
                              >
                                <div className="h-10 w-7 shrink-0 overflow-hidden rounded bg-panel border border-line">
                                  {c.poster && <img src={tmdbPosterUrl(c.poster, "w92")} alt="" className="h-full w-full object-cover" />}
                                </div>
                                <div className="min-w-0 flex-1">
                                  <div className="text-xs font-medium text-ink">
                                    {c.title} {c.year ? <span className="text-ink-3">({c.year})</span> : null}
                                    <span className="ml-1.5 rounded bg-panel border border-line px-1 py-0 text-[10.5px] uppercase text-ink-3">
                                      {c.kind === "tv" ? "TV" : "Movie"}
                                    </span>
                                  </div>
                                  <div className="truncate text-[12px] text-ink-3">{c.overview || `TMDb #${c.id}`}</div>
                                </div>
                                {on && <Check className="h-4 w-4 text-accent shrink-0" />}
                              </button>
                            );
                          })}
                        </div>
                      </div>
                    )}

                    {/* Destination Plan & TV Episode Mapper — front and center */}
                    {!isIgnored && plan && (plan.files?.length || 0) > 0 && (
                      <div className="rounded-lg border border-line overflow-hidden bg-rail">
                        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-surface/60 px-4 py-2">
                          <div className="flex items-center gap-2 text-[11.5px]">
                            <span className="font-semibold uppercase tracking-wider text-ink-3">Import Plan</span>
                            <span className="text-ink-2 tabular-nums">
                              {plan.new} new{plan.existing ? ` · ${plan.existing} already in library` : ""}
                              {plan.unresolved ? ` · ${plan.unresolved} unnumbered` : ""}
                            </span>
                          </div>
                          {plan.folder && (
                            <div className="flex items-center gap-1.5 min-w-0">
                              {selectedLibraryName && (
                                <span className="rounded border border-line bg-surface px-1.5 py-0 text-[11px] font-medium text-ink-2 shrink-0">
                                  {selectedLibraryName}
                                </span>
                              )}
                              <span
                                className="font-mono text-[12px] text-accent truncate max-w-[340px]"
                                title={plan.root ? `${plan.root}/${plan.folder}` : plan.folder}
                              >
                                {plan.folder}
                              </span>
                            </div>
                          )}
                        </div>

                        <div className="divide-y divide-line/60">
                          {plan.files.map((f) => {
                            const st = FILE_STATE_BADGE[f.state] || FILE_STATE_BADGE.new;
                            const isTV = plan.kind === "tv";
                            const showPerFileSkip = plan.files.length > 1 || Boolean(f.excluded);
                            return (
                              <div key={f.source} className={cx("flex flex-col gap-1.5 px-4 py-3", f.excluded && "opacity-50")}>
                                <div className="flex flex-wrap items-center justify-between gap-3">
                                  <div className="flex items-center gap-2 min-w-0 flex-1">
                                    <span className={cx("shrink-0 rounded border px-1.5 py-0 text-[10.5px] font-semibold", st.cls)}>
                                      {st.label}
                                    </span>
                                    <span className="truncate font-mono text-[12px] text-ink-2" title={f.source}>
                                      {f.source}
                                    </span>
                                    {f.size ? (
                                      <span className="shrink-0 text-[11.5px] text-ink-3 tabular-nums">{formatBytes(f.size)}</span>
                                    ) : null}
                                  </div>

                                  {(isTV || showPerFileSkip) && (
                                    <div className="flex items-center gap-1.5 shrink-0 text-[12px]">
                                      {isTV && (
                                        <>
                                          <label className="inline-flex items-center gap-1 text-ink-3">
                                            S
                                            <input
                                              key={`${detail.id}:${f.source}:s:${f.numbered ? f.season : ""}`}
                                              type="number"
                                              min={0}
                                              defaultValue={f.numbered ? f.season : ""}
                                              onBlur={(e) => {
                                                const v = parseInt(e.target.value, 10);
                                                if (!Number.isNaN(v) && v !== f.season) {
                                                  void updateFileChoice(f, { season: v, episode: f.episode || 1 });
                                                }
                                              }}
                                              className="h-6 w-11 rounded border border-line-strong bg-surface px-1.5 text-center font-mono text-xs text-ink outline-none focus:border-accent"
                                            />
                                          </label>
                                          <label className="inline-flex items-center gap-1 text-ink-3">
                                            E
                                            <input
                                              key={`${detail.id}:${f.source}:e:${f.numbered ? f.episode : ""}`}
                                              type="number"
                                              min={0}
                                              defaultValue={f.numbered ? f.episode : ""}
                                              onBlur={(e) => {
                                                const v = parseInt(e.target.value, 10);
                                                if (!Number.isNaN(v) && v !== f.episode) {
                                                  void updateFileChoice(f, { season: f.season || 1, episode: v });
                                                }
                                              }}
                                              className="h-6 w-11 rounded border border-line-strong bg-surface px-1.5 text-center font-mono text-xs text-ink outline-none focus:border-accent"
                                            />
                                          </label>
                                        </>
                                      )}
                                      {showPerFileSkip && (
                                        <button
                                          type="button"
                                          onClick={() => void updateFileChoice(f, { excluded: !f.excluded })}
                                          className="rounded border border-line bg-surface px-2 py-0.5 text-[11.5px] text-ink-3 hover:text-ink cursor-pointer"
                                        >
                                          {f.excluded ? "Include" : "Skip"}
                                        </button>
                                      )}
                                    </div>
                                  )}
                                </div>

                                {f.target && !f.excluded && (
                                  <div className="flex items-center gap-1.5 pl-1 font-mono text-[12px] text-ok">
                                    <ChevronRight className="h-3 w-3 shrink-0 text-ink-3" />
                                    <span className="truncate" title={f.target}>
                                      {f.target}
                                    </span>
                                  </div>
                                )}
                                {f.note && <div className="text-[12px] text-warn pl-1">{f.note}</div>}
                              </div>
                            );
                          })}
                        </div>
                      </div>
                    )}

                    {/* Media Specs — compact card with collapsed subtitle tracks */}
                    {!isIgnored && info?.details && (
                      <div className="rounded-lg border border-line bg-rail px-4 py-3 flex flex-col gap-2">
                        <div className="flex items-center gap-2 text-[11.5px]">
                          <span className="font-semibold uppercase tracking-wider text-ink-3">Media Specs</span>
                          {info.details.bitrate ? (
                            <span className="text-ink-3 tabular-nums">
                              · {(info.details.bitrate / 1e6).toFixed(1)} Mbit/s
                            </span>
                          ) : null}
                        </div>
                        <div className="flex flex-wrap gap-1.5 text-[12px]">
                          {[info.details.resolution, info.details.codec, info.details.hdr]
                            .filter(Boolean)
                            .map((v) => (
                              <span key={v} className="rounded bg-surface border border-line-strong px-2 py-0.5 font-semibold text-ink">
                                {v}
                              </span>
                            ))}
                          {(info.details.audio || []).map((a, i) => (
                            <span key={i} className="rounded bg-surface border border-line px-2 py-0.5 text-ink-2">
                              Audio: <strong className="uppercase text-ink">{a.language || "?"}</strong> {a.codec} {a.channels}
                            </span>
                          ))}
                          {groupedSubs.map((s) => (
                            <span
                              key={`${s.lang}:${s.forced}`}
                              className="rounded bg-surface border border-line px-2 py-0.5 text-ink-3"
                            >
                              Sub: <span className="uppercase text-ink-2">{s.lang}</span>
                              {s.forced ? " forced" : ""}
                              {s.count > 1 ? ` ×${s.count}` : ""}
                            </span>
                          ))}
                        </div>
                      </div>
                    )}

                    {/* Synopsis — tucked cleanly below the triage essentials */}
                    {!isIgnored && preview?.overview && (
                      <div className="rounded-lg border border-line/70 bg-rail/50 px-4 py-3 flex flex-col gap-1">
                        <span className="text-[11px] font-semibold uppercase tracking-wider text-ink-3">Overview</span>
                        <p className="text-xs leading-relaxed text-ink-2">{preview.overview}</p>
                      </div>
                    )}
                  </div>
                </div>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
