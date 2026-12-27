import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  Archive,
  ArrowLeft,
  ChevronUp,
  Download,
  FileVideo,
  Film,
  Folder,
  FolderCog,
  FolderPlus,
  HardDrive,
  Inbox,
  RefreshCw,
  Trash2,
  Tv,
  X,
} from "lucide-react";
import { api, q, tmdbPosterUrl } from "../lib/api";
import { cx, formatBytes } from "../lib/format";
import { activeJob, importError, isShow } from "../lib/inbox";
import type { BrowseResponse, InboxState, InboxSummary, JobView } from "../lib/types";
import { Button, EmptyBox, FilterInput, Pill } from "../components/ui";
import { useToast } from "../components/Toast";
import { InboxRelease } from "./InboxRelease";

const STATUS_LABEL: Record<string, string> = {
  new: "Ready",
  partial: "Ready",
  review: "Needs review",
  in_library: "In library",
  skipped: "Skipped",
  busy: "Downloading",
  ignored: "Ignored",
};

type InboxFilter = "ready" | "review" | "busy" | "all" | "in_library" | "skipped" | "ignored";

const EMPTY_RELEASES: InboxSummary[] = [];

export function InboxView({
  inbox,
  disconnected,
  onReload,
}: {
  inbox: InboxState | null;
  disconnected: boolean;
  onReload: () => Promise<void>;
}) {
  const { toast } = useToast();
  const [filter, setFilter] = useState<InboxFilter>("ready");
  const [search, setSearch] = useState("");
  const [selectedId, setSelectedId] = useState<string>("");
  const [inspecting, setInspecting] = useState(false);
  const selectedRow = useRef<HTMLButtonElement>(null);
  const backButton = useRef<HTMLButtonElement>(null);
  // Releases whose import was requested but is not in the job list yet
  const [starting, setStarting] = useState<string[]>([]);

  // Two-click delete confirmation for non-empty incoming items
  const [confirmDeleteId, setConfirmDeleteId] = useState<string>("");
  const [deletingId, setDeletingId] = useState<string>("");
  const [cleaningIgnored, setCleaningIgnored] = useState(false);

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
  const jobFor = (id: string): JobView | undefined =>
    activeJob(inbox, id) || (starting.includes(id) ? { id: 0, releaseId: id, title: "", status: "queued" } : undefined);
  const importing = Boolean(starting.length || inbox?.jobs.some((j) => j.status === "queued" || j.status === "running"));
  const importableIds = releases.filter((r) => (r.status === "new" || r.status === "partial") && !jobFor(r.id)).map((r) => r.id);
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
      // A running import stays in place until it is done, whatever its status turns into.
      const running = filter === "ready" && activeJob(inbox, r.id);
      if (!running && filter === "ready" && r.status !== "new" && r.status !== "partial") return false;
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
  }, [releases, inbox, filter, search]);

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

  const rescan = async () => {
    try {
      await api("/api/inbox/scan", { method: "POST" });
      toast("Scanning watched folders…");
      setTimeout(onReload, 300);
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const startImport = async (ids: string[], request: () => Promise<unknown>) => {
    setStarting((prev) => [...prev, ...ids]);
    try {
      await request();
      await onReload();
    } catch (err) {
      toast(`Could not import: ${(err as Error).message}`, "error");
    } finally {
      setStarting((prev) => prev.filter((id) => !ids.includes(id)));
    }
  };

  const importOne = (id: string) =>
    startImport([id], () => api(`/api/inbox/releases/${encodeURIComponent(id)}/import`, { method: "POST" }));

  const importAllReady = () =>
    startImport(importableIds, () => api("/api/inbox/batch", { method: "POST", body: { action: "import", ids: importableIds } }));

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

  // An import refreshes the inbox by itself; its own progress bar already covers that.
  const looking = Boolean(inbox?.scanning || inbox?.matching) && !importing;

  return (
    <div className="studio-inbox flex h-full flex-col overflow-y-auto" data-inspecting={inspecting}>
      <div className="shrink-0 flex flex-wrap items-center gap-2 border-b border-line bg-panel px-3 py-2.5 sm:px-4">
        {releases.length > 0 && (
          <FilterInput label="Filter downloads" value={search} onChange={setSearch} />
        )}
        <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
          {importableIds.length > 1 && (
            <Button variant="primary" onClick={() => void importAllReady()}>
              <Download className="h-3.5 w-3.5" />
              Import all {importableIds.length}
            </Button>
          )}
          {filter === "ignored" && cleanableIgnoredIds.length > 0 && (
            <Button loading={cleaningIgnored} onClick={cleanupIgnored} title="Delete ignored folders from the incoming folder">
              <Trash2 className="h-3.5 w-3.5" />
              Delete all {cleanableIgnoredIds.length}
            </Button>
          )}
          <Button variant="ghost" aria-expanded={showBrowser} onClick={openBrowser}>
            <FolderPlus className="h-3.5 w-3.5" />
            Add from disk
          </Button>
          <Button variant="ghost" onClick={rescan} disabled={looking}>
            <RefreshCw className={cx("h-3.5 w-3.5", looking && "animate-spin")} />
            Scan
          </Button>
          <Button variant="ghost" aria-expanded={showSettings} onClick={openSettings}>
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
              Downloading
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
                  const job = jobFor(r.id);
                  const status = job ? (job.status === "running" ? "Importing" : "Waiting to import") : STATUS_LABEL[r.status] || r.status;
                  const isReady = r.status === "new" || r.status === "partial";
                  const rowIgnored = r.status === "ignored";
                  const facts = [
                    r.match?.year || r.year,
                    r.quality,
                    r.size > 0 && formatBytes(r.size),
                    filter === "all" && !isReady && status,
                  ].filter(Boolean).join(" · ");
                  return (
                    <div
                      key={r.id}
                      className={cx(
                        "relative flex items-center gap-3 px-3 py-2.5 text-left transition-colors",
                        active
                          ? "min-[860px]:bg-accent-soft/80 min-[860px]:shadow-[inset_2px_0_0_0_var(--color-accent)]"
                          : "hover:bg-surface",
                      )}
                    >
                      <button
                        ref={active ? selectedRow : undefined}
                        type="button"
                        aria-pressed={active}
                        aria-label={`${r.match?.title || r.title || r.entry} ${r.episodeLabel || ""} · ${status}`}
                        title={r.entry}
                        onClick={() => {
                          setSelectedId(r.id);
                          setInspecting(window.matchMedia("(width < 860px)").matches);
                        }}
                        className="absolute inset-0 cursor-pointer"
                      />
                      <div className="h-12 w-8 shrink-0 overflow-hidden rounded bg-surface flex items-center justify-center">
                        {r.match?.poster ? (
                          <img src={tmdbPosterUrl(r.match.poster, "w92")} alt="" className="h-full w-full object-cover" />
                        ) : rowIgnored ? (
                          <Folder className="h-3.5 w-3.5 text-ink-3/70" />
                        ) : isShow(r) ? (
                          <Tv className="h-3.5 w-3.5 text-ink-3" />
                        ) : (
                          <Film className="h-3.5 w-3.5 text-ink-3" />
                        )}
                      </div>
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-xs font-semibold text-ink">
                          {r.match?.title || r.title || r.entry}
                          {r.episodeLabel && <span className="ml-1.5 font-normal text-ink-2">{r.episodeLabel}</span>}
                        </div>
                        <div className={cx("mt-0.5 truncate text-xs tabular-nums", job ? "text-accent" : "text-ink-3")}>
                          {job ? status : rowIgnored ? r.reason || "No video files" : facts}
                        </div>
                      </div>
                      {isReady && !job ? (
                        <Button size="xs" className="relative" onClick={() => void importOne(r.id)}>Import</Button>
                      ) : rowIgnored && r.incoming ? (
                        <Button
                          variant="ghost"
                          size="xs"
                          className="relative"
                          aria-label={`Delete ${r.entry}`}
                          title="Delete folder"
                          disabled={deletingId === r.id}
                          onClick={(e) => void deleteIncoming(r, e)}
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </Button>
                      ) : null}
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
            {currentSummary && (
              <InboxRelease
                key={currentSummary.id}
                release={currentSummary}
                job={jobFor(currentSummary.id)}
                importError={importError(inbox, currentSummary.id)}
                libraries={inbox?.libraries || []}
                disconnected={disconnected}
                confirmingDelete={confirmDeleteId === currentSummary.id}
                deleting={deletingId === currentSummary.id}
                onImport={() => void importOne(currentSummary.id)}
                onCancelJob={(id) => void cancelJob(id)}
                onToggleSkip={() => void toggleSkip(currentSummary)}
                onDelete={() => void deleteIncoming(currentSummary)}
                onRemoveManual={() => void removeManual(currentSummary)}
                onRescan={() => void rescan()}
                onReload={() => void onReload()}
              />
            )}
          </div>
        </div>
      )}
    </div>
  );
}
