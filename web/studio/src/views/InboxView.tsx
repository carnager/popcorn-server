import React, { useEffect, useMemo, useState } from "react";
import {
  Check,
  Download,
  Film,
  FolderCog,
  Inbox,
  Loader2,
  RefreshCw,
  Search,
  SkipForward,
  Tv,
  X,
} from "lucide-react";
import { api, q, tmdbPosterUrl } from "../lib/api";
import { cx, formatBytes } from "../lib/format";
import type {
  Candidate,
  InboxState,
  InboxSummary,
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

export function InboxView({
  inbox,
  onReload,
}: {
  inbox: InboxState | null;
  onReload: () => void;
}) {
  const { toast } = useToast();
  const [filter, setFilter] = useState<"ready" | "review" | "all" | "in_library" | "skipped">("ready");
  const [search, setSearch] = useState("");
  const [selectedId, setSelectedId] = useState<string>("");
  const [detail, setDetail] = useState<ReleaseDetail | null>(null);
  const [info, setInfo] = useState<ReleaseInfo | null>(null);
  const [preview, setPreview] = useState<TitlePreviewData | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);

  // Match editor
  const [editMatch, setEditMatch] = useState(false);
  const [matchQ, setMatchQ] = useState("");
  const [matchKind, setMatchKind] = useState<"movie" | "tv">("movie");
  const [matchHits, setMatchHits] = useState<Candidate[]>([]);
  const [searching, setSearching] = useState(false);

  // Folder settings drawer
  const [showSettings, setShowSettings] = useState(false);
  const [foldersText, setFoldersText] = useState("");
  const [savingSettings, setSavingSettings] = useState(false);

  const releases = inbox?.releases || [];
  const counts = inbox?.counts || {};
  const readyCount = (counts.new || 0) + (counts.partial || 0);
  const reviewCount = counts.review || 0;

  // Auto-switch away from ready tab if empty and review has items
  useEffect(() => {
    if (filter === "ready" && readyCount === 0 && reviewCount > 0) {
      setFilter("review");
    }
  }, [readyCount, reviewCount]);

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return releases.filter((r) => {
      if (filter === "ready" && r.status !== "new" && r.status !== "partial") return false;
      if (filter === "review" && r.status !== "review") return false;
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
    }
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
    setMatchQ(currentSummary.title || "");
    setMatchKind(currentSummary.match?.kind === "tv" || currentSummary.kind === "tv" ? "tv" : "movie");

    Promise.all([
      api<ReleaseDetail>(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}`),
      api<ReleaseInfo>(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}/info`).catch(() => null),
    ])
      .then(([d, i]) => {
        if (!live) return;
        setDetail(d);
        setInfo(i);
        const m = d.summary.match;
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
      toast("Scanning download folders…");
      setTimeout(onReload, 300);
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const importOne = async (id: string) => {
    try {
      await api(`/api/inbox/releases/${encodeURIComponent(id)}/import`, { method: "POST" });
      toast("Import queued", "ok");
      onReload();
    } catch (e) {
      toast(`Could not import: ${(e as Error).message}`, "error");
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

  const pickCandidate = async (c: Candidate) => {
    if (!currentSummary) return;
    try {
      await api(`/api/inbox/releases/${encodeURIComponent(currentSummary.id)}/choice`, {
        method: "PUT",
        body: { kind: c.kind, tmdbId: c.id },
      });
      setEditMatch(false);
      toast(`Matched to ${c.title}`, "ok");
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

  const openSettings = () => {
    setFoldersText((inbox?.folders || []).join("\n"));
    setShowSettings((v) => !v);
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

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Header toolbar */}
      <div className="shrink-0 border-b border-line bg-panel px-4 py-2.5 flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <Pill active={filter === "ready"} count={readyCount} tone="ok" onClick={() => setFilter("ready")}>
              Ready
            </Pill>
            <Pill active={filter === "review"} count={reviewCount} tone="warn" onClick={() => setFilter("review")}>
              Needs review
            </Pill>
            <Pill active={filter === "all"} count={releases.length} onClick={() => setFilter("all")}>
              All
            </Pill>
            <Pill active={filter === "in_library"} count={counts.in_library || 0} onClick={() => setFilter("in_library")}>
              In library
            </Pill>
            <Pill active={filter === "skipped"} count={counts.skipped || 0} tone="muted" onClick={() => setFilter("skipped")}>
              Skipped
            </Pill>
          </div>

          <div className="ml-auto flex items-center gap-1.5">
            {readyCount > 0 && (
              <Button size="sm" variant="primary" onClick={importAllReady}>
                <Download className="h-3.5 w-3.5" />
                Import {readyCount} ready
              </Button>
            )}
            <Button size="sm" variant="secondary" onClick={rescan} loading={Boolean(inbox?.scanning)}>
              <RefreshCw className="h-3.5 w-3.5" />
              Scan folders
            </Button>
            <Button size="sm" variant="ghost" onClick={openSettings}>
              <FolderCog className="h-3.5 w-3.5" />
              Folders
            </Button>
          </div>
        </div>

        {(inbox?.scanning || inbox?.matching) && (
          <ProgressBar
            label={inbox.scanning ? "Scanning download folders…" : "Matching releases on TMDb…"}
            done={inbox.matchDone}
            total={inbox.matchTotal}
            indeterminate={inbox.scanning || !inbox.matchTotal}
          />
        )}

        {showSettings && (
          <div className="rounded-lg border border-line-strong bg-surface p-3 flex flex-col gap-2">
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
              placeholder="/mnt/nas/Downloads"
            />
            <div className="flex justify-end gap-2">
              <Button size="xs" variant="ghost" onClick={() => setShowSettings(false)}>
                Cancel
              </Button>
              <Button size="xs" variant="primary" loading={savingSettings} onClick={saveSettings}>
                Save & rescan
              </Button>
            </div>
          </div>
        )}
      </div>

      {/* Master-detail split */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Left release queue */}
        <div className="w-[360px] shrink-0 flex flex-col border-r border-line bg-rail overflow-hidden">
          <div className="p-2 border-b border-line">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-ink-3" />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={`Filter ${rows.length} releases…`}
                className="h-7 w-full rounded-md border border-line bg-surface pl-8 pr-2 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
              />
            </div>
          </div>

          <div className="flex-1 overflow-y-auto divide-y divide-line/60">
            {rows.length === 0 ? (
              <EmptyBox
                icon={<Inbox className="h-7 w-7" />}
                title="Inbox clear"
                subtitle="Drop downloads into a watched folder or click Scan folders."
              />
            ) : (
              rows.map((r) => {
                const active = r.id === selectedId;
                const badge = STATUS_BADGE[r.status] || { label: r.status, cls: "bg-surface-2 text-ink-3 border-line" };
                return (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => setSelectedId(r.id)}
                    className={cx(
                      "flex w-full items-start gap-2.5 px-3 py-2.5 text-left transition-colors cursor-pointer",
                      active
                        ? "bg-accent-soft/80 shadow-[inset_2px_0_0_0_var(--color-accent)]"
                        : "hover:bg-surface",
                    )}
                  >
                    <div className="h-11 w-7 shrink-0 overflow-hidden rounded border border-line bg-surface flex items-center justify-center">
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
                        <span className="truncate text-xs font-medium text-ink">
                          {r.match?.title || r.title}
                        </span>
                        <span className={cx("shrink-0 rounded border px-1.5 py-0 text-[9px] font-semibold", badge.cls)}>
                          {badge.label}
                        </span>
                      </div>
                      <div className="truncate font-mono text-[10px] text-ink-3 mt-0.5">{r.entry}</div>
                      <div className="flex items-center gap-2 text-[10px] text-ink-3 mt-1 tabular-nums">
                        <span>{formatBytes(r.size)}</span>
                        <span>· {r.fileCount} file{r.fileCount === 1 ? "" : "s"}</span>
                        {r.archived && <span className="text-warn">· Archive</span>}
                      </div>
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </div>

        {/* Right release inspector */}
        <div className="flex-1 overflow-y-auto bg-panel p-4">
          {!currentSummary ? (
            <EmptyBox title="Select a release" subtitle="Inspect match details, mediainfo, and destination paths." />
          ) : loadingDetail && !detail ? (
            <div className="flex items-center justify-center py-16 gap-2 text-xs text-ink-3">
              <Loader2 className="h-4 w-4 animate-spin text-accent" />
              Loading release…
            </div>
          ) : (
            <div className="mx-auto max-w-3xl flex flex-col gap-4">
              {/* Header */}
              <div className="flex flex-wrap items-start justify-between gap-3 rounded-xl border border-line bg-surface p-4">
                <div className="flex items-start gap-3.5 min-w-0 flex-1">
                  <div className="h-24 w-16 shrink-0 overflow-hidden rounded-md border border-line-strong bg-panel flex items-center justify-center">
                    {currentSummary.match?.poster ? (
                      <img src={tmdbPosterUrl(currentSummary.match.poster, "w185")} alt="" className="h-full w-full object-cover" />
                    ) : (
                      <Film className="h-5 w-5 text-ink-3" />
                    )}
                  </div>
                  <div className="min-w-0 flex-1">
                    <h2 className="font-display text-lg font-bold text-ink leading-tight">
                      {currentSummary.match?.title || currentSummary.title}
                      {(currentSummary.match?.year || currentSummary.year) ? (
                        <span className="ml-2 font-sans text-sm font-normal text-ink-3">
                          ({currentSummary.match?.year || currentSummary.year})
                        </span>
                      ) : null}
                    </h2>
                    <div className="mt-1 font-mono text-[11px] text-ink-3 break-all">{currentSummary.entry}</div>
                    {currentSummary.statusText && (
                      <div className="mt-1.5 text-xs text-ink-2">{currentSummary.statusText}</div>
                    )}
                    {preview?.overview && (
                      <p className="mt-2 line-clamp-3 text-xs leading-relaxed text-ink-2">{preview.overview}</p>
                    )}
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-2 shrink-0">
                  {currentSummary.match && currentSummary.status !== "in_library" && currentSummary.status !== "busy" && (
                    <Button size="md" variant="primary" onClick={() => importOne(currentSummary.id)}>
                      <Download className="h-3.5 w-3.5" />
                      Import to library
                    </Button>
                  )}
                  <Button size="sm" variant="secondary" onClick={() => setEditMatch((v) => !v)}>
                    <Search className="h-3.5 w-3.5" />
                    {currentSummary.match ? "Change match" : "Find match"}
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => toggleSkip(currentSummary)}>
                    <SkipForward className="h-3.5 w-3.5" />
                    {currentSummary.status === "skipped" ? "Restore" : "Skip"}
                  </Button>
                </div>
              </div>

              {/* Match picker */}
              {(editMatch || !currentSummary.match) && (
                <div className="rounded-xl border border-line-strong bg-surface p-3.5 flex flex-col gap-3">
                  <form onSubmit={searchTMDb} className="flex flex-wrap items-center gap-2">
                    <div className="inline-flex rounded-md border border-line bg-panel p-0.5">
                      {(["movie", "tv"] as const).map((k) => (
                        <button
                          key={k}
                          type="button"
                          onClick={() => setMatchKind(k)}
                          className={cx(
                            "h-6 rounded px-2.5 text-[11px] font-medium cursor-pointer",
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
                      placeholder="Search TMDb…"
                      className="h-7 flex-1 min-w-[180px] rounded-md border border-line-strong bg-panel px-2.5 text-xs text-ink outline-none focus:border-accent"
                    />
                    <Button type="submit" size="sm" variant="primary" loading={searching}>
                      Search
                    </Button>
                  </form>

                  <div className="max-h-64 overflow-y-auto divide-y divide-line rounded-lg border border-line bg-panel">
                    {(matchHits.length ? matchHits : detail?.candidates || []).map((c) => {
                      const on = currentSummary.match?.id === c.id && currentSummary.match?.kind === c.kind;
                      return (
                        <button
                          key={`${c.kind}:${c.id}`}
                          type="button"
                          onClick={() => pickCandidate(c)}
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
                            </div>
                            <div className="truncate text-[11px] text-ink-3">{c.overview}</div>
                          </div>
                          {on && <Check className="h-4 w-4 text-accent shrink-0" />}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              {/* Mediainfo */}
              {info?.details && (
                <div className="rounded-xl border border-line bg-surface p-3.5">
                  <div className="text-[11px] font-semibold uppercase tracking-wider text-ink-3 mb-2">
                    Technical Details
                  </div>
                  <div className="flex flex-wrap gap-1.5 text-xs">
                    {[info.details.resolution, info.details.codec, info.details.hdr]
                      .filter(Boolean)
                      .map((v) => (
                        <span key={v} className="rounded bg-panel border border-line px-2 py-0.5 font-medium text-ink">
                          {v}
                        </span>
                      ))}
                    {(info.details.audio || []).map((a, i) => (
                      <span key={i} className="rounded bg-panel border border-line px-2 py-0.5 text-ink-2">
                        Audio: {a.language || "?"} {a.codec} {a.channels}
                      </span>
                    ))}
                    {(info.details.subtitles || []).map((s, i) => (
                      <span key={i} className="rounded bg-panel border border-line px-2 py-0.5 text-ink-3">
                        Sub: {s.language || "?"}{s.forced ? " forced" : ""}
                      </span>
                    ))}
                  </div>
                </div>
              )}

              {/* Import Plan */}
              {(detail?.plan?.length || 0) > 0 && (
                <div className="rounded-xl border border-line bg-surface p-3.5">
                  <div className="text-[11px] font-semibold uppercase tracking-wider text-ink-3 mb-2">
                    Destination Plan ({detail!.plan!.length})
                  </div>
                  <div className="divide-y divide-line rounded-lg border border-line bg-panel font-mono text-[11px]">
                    {detail!.plan!.map((p, i) => (
                      <div key={i} className="flex flex-col gap-0.5 px-3 py-2">
                        <span className="truncate text-ink-3">{p.from}</span>
                        <span className={cx("truncate", p.existing ? "text-warn" : "text-ok")}>
                          → {p.to} {p.existing ? "(already exists)" : ""}
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
