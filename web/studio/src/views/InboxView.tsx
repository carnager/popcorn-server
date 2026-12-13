import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Archive,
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
  Loader2,
  RefreshCw,
  Search,
  SkipForward,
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
import { Button, EmptyBox, Pill, ProgressBar } from "../components/ui";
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

function jobActive(j: JobView) {
  return j.status === "queued" || j.status === "running";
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
  const [filter, setFilter] = useState<"ready" | "review" | "busy" | "all" | "in_library" | "skipped">("ready");
  const [search, setSearch] = useState("");
  const [selectedId, setSelectedId] = useState<string>("");
  const [detail, setDetail] = useState<ReleaseDetail | null>(null);
  const [info, setInfo] = useState<ReleaseInfo | null>(null);
  const [preview, setPreview] = useState<TitlePreviewData | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);

  // Match picker
  const [editMatch, setEditMatch] = useState(false);
  const [matchQ, setMatchQ] = useState("");
  const [matchKind, setMatchKind] = useState<"movie" | "tv">("movie");
  const [matchHits, setMatchHits] = useState<Candidate[]>([]);
  const [searching, setSearching] = useState(false);

  // Watch folder settings drawer
  const [showSettings, setShowSettings] = useState(false);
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

  // Smart default filter: run once when inbox first loads so we don't fight manual pill clicks.
  const initialFilterPicked = useRef(false);
  useEffect(() => {
    if (initialFilterPicked.current || !inbox) return;
    initialFilterPicked.current = true;
    if (filter === "ready" && readyCount === 0) {
      if (reviewCount > 0) setFilter("review");
      else if (busyCount > 0) setFilter("busy");
      else if (releases.length > 0) setFilter("all");
    }
  }, [inbox, filter, readyCount, reviewCount, busyCount, releases.length]);

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return releases.filter((r) => {
      if (filter === "ready" && r.status !== "new" && r.status !== "partial") return false;
      if (filter === "review" && r.status !== "review") return false;
      if (filter === "busy" && r.status !== "busy") return false;
      if (filter === "in_library" && r.status !== "in_library") return false;
      if (filter === "skipped" && r.status !== "skipped") return false;
      if (needle) {
        const hay = `${r.title} ${r.entry} ${r.match?.title || ""} ${r.year || ""}`.toLowerCase();
        if (!hay.includes(needle)) return false;
      }
      return true;
    });
  }, [releases, filter, search]);

  useEffect(() => {
    if (rows.length > 0 && !rows.some((r) => r.id === selectedId)) {
      setSelectedId(rows[0].id);
    } else if (rows.length === 0) {
      setSelectedId("");
    }
  }, [rows, selectedId]);

  // j/k keyboard navigation
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (document.activeElement?.tagName || "").toUpperCase();
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (e.key === "j" || e.key === "ArrowDown") {
        e.preventDefault();
        const idx = rows.findIndex((r) => r.id === selectedId);
        const next = Math.min(rows.length - 1, idx + 1);
        if (next >= 0 && rows[next]) setSelectedId(rows[next].id);
      } else if (e.key === "k" || e.key === "ArrowUp") {
        e.preventDefault();
        const idx = rows.findIndex((r) => r.id === selectedId);
        const prev = Math.max(0, idx <= 0 ? 0 : idx - 1);
        if (rows[prev]) setSelectedId(rows[prev].id);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [rows, selectedId]);

  const currentSummary: InboxSummary | null = rows.find((r) => r.id === selectedId) || null;

  useEffect(() => {
    if (!currentSummary) {
      setDetail(null);
      setInfo(null);
      setPreview(null);
      return;
    }
    let live = true;
    setLoadingDetail(true);
    setEditMatch(false);
    setMatchHits([]);
    setMatchQ(currentSummary.match?.title || currentSummary.title || "");
    setMatchKind(currentSummary.match?.kind === "tv" || currentSummary.kind === "tv" ? "tv" : "movie");

    Promise.all([
      api<ReleaseDetail>(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}`),
      api<ReleaseInfo>(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}/info`).catch(() => null),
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

  const cancelJob = async (id: number) => {
    try {
      await api(`/api/inbox/jobs/${id}/cancel`, { method: "POST" });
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
      await api(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}/choice`, {
        method: "PUT",
        body: { ...(detail?.choice || {}), kind: c.kind, tmdbId: c.id, skip: false },
      });
      setEditMatch(false);
      toast(`Matched to ${c.title}`, "ok");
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
      await api("/api/inbox/settings", { method: "PUT", body: { folders } });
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
  const canImport = Boolean(
    currentSummary &&
      currentSummary.match &&
      currentSummary.status !== "in_library" &&
      currentSummary.status !== "busy" &&
      (!plan || plan.ready || plan.new > 0),
  );

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Header toolbar */}
      <div className="shrink-0 border-b border-line bg-panel px-4 py-2.5 flex flex-col gap-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <Pill active={filter === "ready"} count={readyCount} tone="ok" onClick={() => setFilter("ready")}>
              Ready
            </Pill>
            <Pill active={filter === "review"} count={reviewCount} tone="warn" onClick={() => setFilter("review")}>
              Needs review
            </Pill>
            {busyCount > 0 && (
              <Pill active={filter === "busy"} count={busyCount} onClick={() => setFilter("busy")}>
                Settling
              </Pill>
            )}
            <Pill active={filter === "all"} count={releases.length} onClick={() => setFilter("all")}>
              All
            </Pill>
            <Pill active={filter === "in_library"} count={counts.in_library || 0} onClick={() => setFilter("in_library")}>
              In library
            </Pill>
            {(counts.skipped || 0) > 0 && (
              <Pill active={filter === "skipped"} count={counts.skipped || 0} tone="muted" onClick={() => setFilter("skipped")}>
                Skipped
              </Pill>
            )}
          </div>

          <div className="ml-auto flex flex-wrap items-center gap-1.5">
            {readyCount > 0 && (
              <Button size="sm" variant="primary" onClick={importAllReady}>
                <Download className="h-3.5 w-3.5" />
                Import {readyCount} ready
              </Button>
            )}
            <Button size="sm" variant={showBrowser ? "primary" : "secondary"} onClick={openBrowser}>
              <FolderPlus className="h-3.5 w-3.5" />
              Add from disk
            </Button>
            <Button size="sm" variant="secondary" onClick={rescan} loading={Boolean(inbox?.scanning)}>
              <RefreshCw className="h-3.5 w-3.5" />
              Scan
            </Button>
            <Button size="sm" variant={showSettings ? "secondary" : "ghost"} onClick={openSettings}>
              <FolderCog className="h-3.5 w-3.5" />
              Folders
            </Button>
          </div>
        </div>

        {/* Live scanning/matching or active import jobs banner */}
        {(inbox?.scanning || inbox?.matching) && (
          <ProgressBar
            label={inbox.scanning ? "Scanning download folders…" : "Matching releases on TMDb…"}
            done={inbox.matchDone}
            total={inbox.matchTotal}
            indeterminate={inbox.scanning || !inbox.matchTotal}
          />
        )}

        {activeJobs.length > 0 && (
          <div className="flex flex-col gap-1.5">
            {activeJobs.map((j) => (
              <div
                key={j.id}
                className="flex items-center gap-3 rounded-lg border border-accent/35 bg-accent-soft/40 px-3 py-2"
              >
                <Loader2 className="h-3.5 w-3.5 animate-spin text-accent shrink-0" />
                <div className="min-w-0 flex-1">
                  <ProgressBar
                    label={`Importing ${j.title} · ${j.stage || j.status}`}
                    done={Math.round(j.progress * 100)}
                    total={100}
                    indeterminate={j.status === "queued"}
                  />
                </div>
                <Button size="xs" variant="danger" onClick={() => cancelJob(j.id)}>
                  <XCircle className="h-3 w-3" />
                  Cancel
                </Button>
              </div>
            ))}
          </div>
        )}

        {/* Server folder/file browser drawer */}
        {showBrowser && (
          <div className="rounded-xl border border-line-strong bg-surface p-3 flex flex-col gap-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <HardDrive className="h-3.5 w-3.5 text-accent shrink-0" />
                <span className="text-xs font-semibold text-ink">Pick a folder or video from the server</span>
                {browseData?.path && (
                  <span className="truncate font-mono text-[12.5px] text-ink-3">{browseData.path}</span>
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
                        : "border-line bg-panel text-ink-3 hover:text-ink",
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

            <div className="max-h-56 overflow-y-auto divide-y divide-line rounded-lg border border-line bg-panel">
              {browseData?.parent && (
                <button
                  type="button"
                  onClick={() => void browseDir(browseData.parent)}
                  className="flex w-full items-center gap-2 px-3 py-1.5 text-xs text-ink-2 hover:bg-surface cursor-pointer"
                >
                  <ChevronUp className="h-3.5 w-3.5 text-ink-3" />
                  <span>.. (parent folder)</span>
                </button>
              )}
              {browsing && !browseData ? (
                <div className="py-6 text-center text-xs text-ink-3">Loading…</div>
              ) : (browseData?.entries.length || 0) === 0 ? (
                <div className="py-6 text-center text-xs text-ink-3">No folders, videos, or archives here.</div>
              ) : (
                browseData!.entries.map((e) => (
                  <div key={e.path} className="flex items-center justify-between gap-2 px-3 py-1.5 hover:bg-surface/80">
                    <button
                      type="button"
                      onClick={() => (e.dir ? void browseDir(e.path) : void addManualPath(e.path))}
                      className="flex min-w-0 flex-1 items-center gap-2 text-left text-xs text-ink cursor-pointer"
                    >
                      {e.dir ? (
                        <Folder className="h-3.5 w-3.5 shrink-0 text-accent" />
                      ) : e.video ? (
                        <FileVideo className="h-3.5 w-3.5 shrink-0 text-sky-400" />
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

        {/* Watch folder settings drawer */}
        {showSettings && (
          <div className="rounded-xl border border-line-strong bg-surface p-3 flex flex-col gap-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-ink">Watched Download Folders (one path per line)</span>
              <button type="button" onClick={() => setShowSettings(false)} className="text-ink-3 hover:text-ink cursor-pointer">
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
            <textarea
              rows={3}
              value={foldersText}
              onChange={(e) => setFoldersText(e.target.value)}
              className="rounded-md border border-line-strong bg-panel p-2 font-mono text-xs text-ink outline-none focus:border-accent"
              placeholder="/mnt/nas/Videos/_incoming"
            />
            <div className="flex items-center justify-between">
              <span className="text-[12.5px] text-ink-3">
                {inbox?.incoming ? `Auto-watched incoming folder: ${inbox.incoming}` : "Drop movies or TV folders into any watched path."}
              </span>
              <div className="flex gap-2">
                <Button size="xs" variant="ghost" onClick={() => setShowSettings(false)}>
                  Cancel
                </Button>
                <Button size="xs" variant="primary" loading={savingSettings} onClick={saveSettings}>
                  Save & rescan
                </Button>
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Main content: full-width welcoming empty state when nothing in inbox at all */}
      {releases.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center p-8 text-center">
          <div className="flex h-14 w-14 items-center justify-center rounded-2xl border border-line-strong bg-surface text-accent mb-4 shadow-lg">
            <Inbox className="h-6 w-6" />
          </div>
          <h2 className="font-display text-xl font-bold text-ink">Inbox is all clear</h2>
          <p className="mt-1.5 max-w-md text-xs leading-relaxed text-ink-2">
            Drop movie or TV show downloads into your watched folder and Popcorn Studio will match them on TMDb, grab artwork, NFOs, trailers, and theme music automatically.
          </p>
          {(inbox?.incoming || (inbox?.folders?.length || 0) > 0) && (
            <div className="mt-4 flex flex-wrap items-center justify-center gap-1.5">
              {[inbox?.incoming, ...(inbox?.folders || [])]
                .filter((x, i, a): x is string => Boolean(x) && a.indexOf(x) === i)
                .map((dir) => (
                  <span
                    key={dir}
                    className="inline-flex items-center gap-1.5 rounded-md border border-line bg-surface px-2.5 py-1 font-mono text-[12.5px] text-ink-2"
                  >
                    <Folder className="h-3 w-3 text-accent" />
                    {dir}
                  </span>
                ))}
            </div>
          )}
          <div className="mt-5 flex flex-wrap items-center justify-center gap-2">
            <Button size="md" variant="primary" onClick={openBrowser}>
              <FolderPlus className="h-3.5 w-3.5" />
              Add folder from server
            </Button>
            <Button size="md" variant="secondary" onClick={rescan} loading={Boolean(inbox?.scanning)}>
              <RefreshCw className="h-3.5 w-3.5" />
              Scan now
            </Button>
          </div>
        </div>
      ) : (
        /* Split master–detail when releases exist */
        <div className="flex min-h-0 flex-1 overflow-hidden">
          {/* Left release queue */}
          <div className="w-[340px] xl:w-[380px] shrink-0 flex flex-col border-r border-line bg-rail overflow-hidden">
            <div className="p-2 border-b border-line">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-ink-3" />
                <input
                  type="search"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder={`Filter ${rows.length} release${rows.length === 1 ? "" : "s"}…`}
                  className="h-7 w-full rounded-md border border-line bg-surface pl-8 pr-2 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
                />
              </div>
            </div>

            <div className="flex-1 overflow-y-auto divide-y divide-line/60">
              {rows.length === 0 ? (
                <EmptyBox
                  title="Nothing in this filter"
                  subtitle="Switch filter tabs above to view other releases."
                  action={
                    <Button size="xs" variant="secondary" onClick={() => setFilter("all")}>
                      Show all ({releases.length})
                    </Button>
                  }
                />
              ) : (
                rows.map((r) => {
                  const active = r.id === selectedId;
                  const badge = STATUS_BADGE[r.status] || { label: r.status, cls: "bg-surface-2 text-ink-3 border-line" };
                  const isReady = r.status === "new" || r.status === "partial";
                  return (
                    <div
                      key={r.id}
                      onClick={() => setSelectedId(r.id)}
                      className={cx(
                        "group flex items-start gap-2.5 px-3 py-2.5 text-left transition-colors cursor-pointer",
                        active
                          ? "bg-accent-soft/80 shadow-[inset_2px_0_0_0_var(--color-accent)]"
                          : "hover:bg-surface",
                      )}
                    >
                      <div className="h-12 w-8 shrink-0 overflow-hidden rounded border border-line bg-surface flex items-center justify-center">
                        {r.match?.poster ? (
                          <img src={tmdbPosterUrl(r.match.poster, "w92")} alt="" className="h-full w-full object-cover" />
                        ) : r.kind === "tv" ? (
                          <Tv className="h-3.5 w-3.5 text-ink-3" />
                        ) : (
                          <Film className="h-3.5 w-3.5 text-ink-3" />
                        )}
                      </div>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center justify-between gap-1.5">
                          <span className="truncate text-xs font-semibold text-ink">
                            {r.match?.title || r.title}
                          </span>
                          <span className={cx("shrink-0 rounded border px-1.5 py-0 text-[11px] font-semibold", badge.cls)}>
                            {badge.label}
                          </span>
                        </div>
                        <div className="truncate font-mono text-[11.5px] text-ink-3 mt-0.5">{r.entry}</div>
                        <div className="flex items-center justify-between gap-2 text-[11.5px] text-ink-3 mt-1 tabular-nums">
                          <span className="flex items-center gap-1.5">
                            <span>{formatBytes(r.size)}</span>
                            <span>· {r.fileCount} file{r.fileCount === 1 ? "" : "s"}</span>
                            {r.archived && <span className="text-warn">· Archive</span>}
                          </span>
                          {isReady && (
                            <button
                              type="button"
                              onClick={(e) => void importOne(r.id, e)}
                              className="opacity-0 group-hover:opacity-100 rounded bg-accent px-1.5 py-0.5 text-[11.5px] font-semibold text-accent-ink hover:bg-accent-hover transition-opacity cursor-pointer"
                            >
                              Import
                            </button>
                          )}
                        </div>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </div>

          {/* Right release inspector */}
          <div className="flex-1 overflow-y-auto bg-panel p-5">
            {!currentSummary ? (
              <EmptyBox title="Select a release" subtitle="Inspect its match, video specs, and library destination." />
            ) : loadingDetail && !detail ? (
              <div className="flex items-center justify-center py-20 gap-2 text-xs text-ink-3">
                <Loader2 className="h-4 w-4 animate-spin text-accent" />
                Inspecting release…
              </div>
            ) : (
              <div className="mx-auto max-w-3xl flex flex-col gap-4">
                {/* Cinematic Hero Card */}
                <div className="rounded-xl border border-line bg-surface p-4 flex flex-col gap-3.5">
                  <div className="flex items-start gap-4">
                    <div className="h-[132px] w-[88px] shrink-0 overflow-hidden rounded-lg border border-line-strong bg-panel flex items-center justify-center shadow-lg">
                      {currentSummary.match?.poster ? (
                        <img src={tmdbPosterUrl(currentSummary.match.poster, "w342")} alt="" className="h-full w-full object-cover" />
                      ) : currentSummary.kind === "tv" ? (
                        <Tv className="h-7 w-7 text-ink-3" />
                      ) : (
                        <Film className="h-7 w-7 text-ink-3" />
                      )}
                    </div>

                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-start justify-between gap-2">
                        <div className="min-w-0">
                          <h2 className="font-display text-xl font-bold text-ink leading-tight">
                            {preview?.title || currentSummary.match?.title || currentSummary.title}
                            {(preview?.year || currentSummary.match?.year || currentSummary.year) ? (
                              <span className="ml-2 font-sans text-sm font-normal text-ink-3 tabular-nums">
                                ({preview?.year || currentSummary.match?.year || currentSummary.year})
                              </span>
                            ) : null}
                          </h2>
                          {preview?.originalTitle && preview.originalTitle !== preview.title && (
                            <div className="text-xs italic text-ink-3">{preview.originalTitle}</div>
                          )}
                        </div>
                        <span
                          className={cx(
                            "rounded-full border px-2.5 py-0.5 text-[12.5px] font-semibold",
                            (STATUS_BADGE[currentSummary.status] || STATUS_BADGE.review).cls,
                          )}
                        >
                          {currentSummary.statusText || (STATUS_BADGE[currentSummary.status] || { label: currentSummary.status }).label}
                        </span>
                      </div>

                      {/* Facts row */}
                      <div className="mt-1.5 flex flex-wrap items-center gap-2 text-xs text-ink-2 tabular-nums">
                        <span className="rounded bg-panel px-1.5 py-0.5 text-[11.5px] font-semibold uppercase text-ink-2">
                          {currentSummary.match?.kind === "tv" || currentSummary.kind === "tv" ? "TV Show" : "Movie"}
                        </span>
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
                      </div>

                      {preview?.overview && (
                        <p className="mt-2.5 text-xs leading-relaxed text-ink-2 line-clamp-3">
                          {preview.overview}
                        </p>
                      )}
                      {(preview?.directors?.length || 0) > 0 && (
                        <div className="mt-1.5 text-[12.5px] text-ink-3">
                          Directed by <span className="text-ink-2">{preview!.directors!.join(", ")}</span>
                        </div>
                      )}
                    </div>
                  </div>

                  {/* Source folder + Action bar */}
                  <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line pt-3">
                    <div className="min-w-0 flex-1 font-mono text-[12.5px] text-ink-3 truncate" title={currentSummary.entry}>
                      {currentSummary.entry} · {formatBytes(currentSummary.size)}
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                      {currentSummary.status === "busy" ? (
                        <span className="inline-flex items-center gap-1.5 rounded-md border border-accent/35 bg-accent-soft px-2.5 py-1 text-xs text-accent">
                          <Clock className="h-3.5 w-3.5" />
                          Settling (~60s) — will auto-ready
                        </span>
                      ) : canImport ? (
                        <Button size="md" variant="primary" onClick={() => void importOne(currentSummary.id)}>
                          <Download className="h-3.5 w-3.5" />
                          Import to library
                        </Button>
                      ) : null}
                      <Button size="sm" variant="secondary" onClick={() => setEditMatch((v) => !v)}>
                        <Search className="h-3.5 w-3.5" />
                        {currentSummary.match ? "Change match" : "Find match"}
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => void toggleSkip(currentSummary)}>
                        <SkipForward className="h-3.5 w-3.5" />
                        {currentSummary.status === "skipped" ? "Restore" : "Skip"}
                      </Button>
                      {currentSummary.manual && (
                        <Button size="sm" variant="ghost" onClick={() => void removeManual(currentSummary)}>
                          <Trash2 className="h-3.5 w-3.5 text-danger" />
                        </Button>
                      )}
                    </div>
                  </div>
                </div>

                {/* Blockers / Exists warning */}
                {((plan?.blockers?.length || 0) > 0 || plan?.existsAs || detail?.matchError) && (
                  <div className="rounded-xl border border-warn/35 bg-warn/10 px-3.5 py-2.5 text-xs text-warn flex flex-col gap-1">
                    {detail?.matchError && (
                      <div className="flex items-center gap-2">
                        <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                        <span>{detail.matchError}</span>
                      </div>
                    )}
                    {plan?.existsAs && (
                      <div className="flex items-center gap-2 text-ink-2">
                        <Folder className="h-3.5 w-3.5 shrink-0 text-accent" />
                        <span>
                          Already in library as <strong className="font-mono text-ink">{plan.existsAs}</strong>
                          {plan.new > 0 ? ` — ${plan.new} new file${plan.new === 1 ? "" : "s"} will be added to it.` : "."}
                        </span>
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

                {/* Match switcher (auto-shown when no match or review) */}
                {(editMatch || !currentSummary.match || currentSummary.status === "review") && (
                  <div className="rounded-xl border border-line-strong bg-surface p-3.5 flex flex-col gap-2.5">
                    <div className="flex items-center justify-between">
                      <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
                        TMDb Match
                      </span>
                      {editMatch && (
                        <button type="button" onClick={() => setEditMatch(false)} className="text-ink-3 hover:text-ink cursor-pointer">
                          <X className="h-3.5 w-3.5" />
                        </button>
                      )}
                    </div>
                    <form onSubmit={searchTMDb} className="flex flex-wrap items-center gap-2">
                      <div className="inline-flex rounded-md border border-line bg-panel p-0.5">
                        {(["movie", "tv"] as const).map((k) => (
                          <button
                            key={k}
                            type="button"
                            onClick={() => setMatchKind(k)}
                            className={cx(
                              "h-6 rounded px-2.5 text-[12.5px] font-medium cursor-pointer",
                              matchKind === k ? "bg-surface-2 text-ink" : "text-ink-3",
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
                        className="h-7 flex-1 min-w-[180px] rounded-md border border-line-strong bg-panel px-2.5 text-xs text-ink outline-none focus:border-accent"
                      />
                      <Button type="submit" size="sm" variant="primary" loading={searching}>
                        Search
                      </Button>
                    </form>

                    <div className="max-h-60 overflow-y-auto divide-y divide-line rounded-lg border border-line bg-panel">
                      {(matchHits.length ? matchHits : detail?.candidates || []).map((c) => {
                        const on = currentSummary.match?.id === c.id && currentSummary.match?.kind === c.kind;
                        return (
                          <button
                            key={`${c.kind}:${c.id}`}
                            type="button"
                            onClick={() => void pickCandidate(c)}
                            className={cx(
                              "flex w-full items-center gap-3 px-3 py-2 text-left transition-colors cursor-pointer",
                              on ? "bg-accent-soft" : "hover:bg-surface",
                            )}
                          >
                            <div className="h-11 w-7 shrink-0 overflow-hidden rounded bg-surface">
                              {c.poster && <img src={tmdbPosterUrl(c.poster, "w92")} alt="" className="h-full w-full object-cover" />}
                            </div>
                            <div className="min-w-0 flex-1">
                              <div className="text-xs font-medium text-ink">
                                {c.title} {c.year ? <span className="text-ink-3">({c.year})</span> : null}
                                <span className="ml-1.5 rounded bg-surface px-1 py-0 text-[11px] uppercase text-ink-3">
                                  {c.kind === "tv" ? "TV" : "Movie"}
                                </span>
                              </div>
                              <div className="truncate text-[12.5px] text-ink-3">{c.overview || `TMDb #${c.id}`}</div>
                            </div>
                            {on && <Check className="h-4 w-4 text-accent shrink-0" />}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                )}

                {/* Technical Specs (Mediainfo) */}
                {info?.details && (
                  <div className="rounded-xl border border-line bg-surface p-3.5 flex flex-col gap-2">
                    <div className="flex items-center justify-between">
                      <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
                        Media Info
                      </span>
                      {info.details.bitrate ? (
                        <span className="text-[12.5px] text-ink-3 tabular-nums">
                          {(info.details.bitrate / 1e6).toFixed(1)} Mbit/s
                        </span>
                      ) : null}
                    </div>
                    <div className="flex flex-wrap gap-1.5 text-xs">
                      {[info.details.resolution, info.details.codec, info.details.hdr]
                        .filter(Boolean)
                        .map((v) => (
                          <span key={v} className="rounded-md bg-panel border border-line-strong px-2 py-0.5 font-semibold text-ink">
                            {v}
                          </span>
                        ))}
                      {(info.details.audio || []).map((a, i) => (
                        <span key={i} className="rounded-md bg-panel border border-line px-2 py-0.5 text-ink-2">
                          Audio: <strong className="uppercase text-ink">{a.language || "?"}</strong> {a.codec} {a.channels}
                        </span>
                      ))}
                      {(info.details.subtitles || []).map((s, i) => (
                        <span key={i} className="rounded-md bg-panel border border-line px-2 py-0.5 text-ink-3">
                          Sub: <span className="uppercase text-ink-2">{s.language || "?"}</span>
                          {s.forced ? " forced" : ""}
                        </span>
                      ))}
                    </div>
                  </div>
                )}

                {/* Destination Plan & TV Episode Mapper */}
                {plan && (plan.files?.length || 0) > 0 && (
                  <div className="rounded-xl border border-line bg-surface overflow-hidden">
                    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-panel px-3.5 py-2.5">
                      <div className="flex items-center gap-2 text-xs">
                        <span className="font-semibold text-ink">Import Plan</span>
                        <span className="text-ink-3 tabular-nums">
                          {plan.new} new{plan.existing ? ` · ${plan.existing} already in library` : ""}
                          {plan.unresolved ? ` · ${plan.unresolved} unnumbered` : ""}
                        </span>
                      </div>
                      {plan.folder && (
                        <span className="font-mono text-[12.5px] text-accent truncate max-w-[300px]" title={plan.folder}>
                          {plan.folder}
                        </span>
                      )}
                    </div>

                    <div className="divide-y divide-line">
                      {plan.files.map((f) => {
                        const st = FILE_STATE_BADGE[f.state] || FILE_STATE_BADGE.new;
                        const isTV = plan.kind === "tv";
                        return (
                          <div key={f.source} className={cx("flex flex-col gap-1.5 px-3.5 py-2.5", f.excluded && "opacity-50")}>
                            <div className="flex flex-wrap items-center justify-between gap-2">
                              <div className="flex items-center gap-2 min-w-0 flex-1">
                                <span className={cx("shrink-0 rounded border px-1.5 py-0 text-[11px] font-semibold", st.cls)}>
                                  {st.label}
                                </span>
                                <span className="truncate font-mono text-[12.5px] text-ink-2" title={f.source}>
                                  {f.source}
                                </span>
                                {f.size ? (
                                  <span className="shrink-0 text-[11.5px] text-ink-3 tabular-nums">{formatBytes(f.size)}</span>
                                ) : null}
                              </div>

                              {(isTV || plan.files.length > 1) && (
                                <div className="flex items-center gap-1.5 shrink-0 text-[12.5px]">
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
                                          className="h-6 w-11 rounded border border-line-strong bg-panel px-1.5 text-center font-mono text-xs text-ink outline-none focus:border-accent"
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
                                          className="h-6 w-11 rounded border border-line-strong bg-panel px-1.5 text-center font-mono text-xs text-ink outline-none focus:border-accent"
                                        />
                                      </label>
                                    </>
                                  )}
                                  <button
                                    type="button"
                                    onClick={() => void updateFileChoice(f, { excluded: !f.excluded })}
                                    className="rounded border border-line bg-panel px-1.5 py-0.5 text-[11.5px] text-ink-3 hover:text-ink cursor-pointer"
                                  >
                                    {f.excluded ? "Include" : "Skip"}
                                  </button>
                                </div>
                              )}
                            </div>

                            {f.target && !f.excluded && (
                              <div className="flex items-center gap-1.5 pl-1 font-mono text-[12.5px] text-ok">
                                <ChevronRight className="h-3 w-3 shrink-0 text-ink-3" />
                                <span className="truncate">{f.target}</span>
                              </div>
                            )}
                            {f.note && <div className="text-[12.5px] text-warn pl-1">{f.note}</div>}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
