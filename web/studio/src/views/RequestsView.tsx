import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Calendar,
  Check,
  CheckCircle2,
  Clock,
  Download,
  Film,
  Loader2,
  Plus,
  Radio,
  RefreshCw,
  Search,
  Settings,
  Sparkles,
  Trash2,
  Tv,
  X,
  XCircle,
} from "lucide-react";
import { api, ApiError, q } from "../lib/api";
import { cx, formatRelTime } from "../lib/format";
import type {
  ClientCalendarResponse,
  MediaRequest,
  MediaRequestStatus,
  MonitoredShow,
  RequestSearchHit,
  StudioCatalog,
  TraktLiveEntry,
  TraktLiveList,
} from "../lib/types";
import { Button, EmptyBox, Pill, ProgressBar } from "../components/ui";
import { useToast } from "../components/Toast";

type RequestsSubTab = "queue" | "upcoming" | "monitored";
type StatusFilter = "all" | "pending" | "active" | "available" | "declined" | "failed";

const ACTIVE_STATUSES = new Set<MediaRequestStatus>([
  "pending",
  "upcoming",
  "approved",
  "searching",
  "downloading",
  "copying",
  "importing",
]);

function statusBadgeStyle(status: MediaRequestStatus): string {
  switch (status) {
    case "available":
      return "border-ok/35 bg-ok/12 text-ok";
    case "pending":
    case "upcoming":
      return "border-warn/35 bg-warn/12 text-warn";
    case "approved":
    case "searching":
    case "downloading":
    case "copying":
    case "importing":
      return "border-accent/35 bg-accent-soft text-accent";
    case "declined":
      return "border-line-strong bg-surface-2 text-ink-3";
    case "failed":
      return "border-danger/35 bg-danger/12 text-danger";
  }
}

function statusLabel(status: MediaRequestStatus, statusMessage?: string): string {
  switch (status) {
    case "pending":
      return "Pending";
    case "upcoming":
      return "Upcoming";
    case "approved":
      return "Approved";
    case "searching":
      return "Searching";
    case "downloading":
      return "Downloading";
    case "copying": {
      const m = (statusMessage || "").toLowerCase();
      if (m.includes("ocr") || m.includes("subtitle")) return "OCR subtitles";
      if (m.includes("transcod") || m.includes("analyz")) return "Transcoding";
      return "Copying";
    }
    case "importing":
      return "Importing";
    case "available":
      return "Available";
    case "declined":
      return "Declined";
    case "failed":
      return "Failed";
  }
}

function releaseTypeLabel(rt?: string): string {
  switch (rt) {
    case "digital":
      return "Digital drop";
    case "new_series":
      return "New series";
    case "premiere":
      return "Premiere";
    case "watchlist":
      return "Watchlist";
    case "anticipated":
      return "Anticipated";
    default:
      return "Upcoming";
  }
}

// Module-level stale-while-revalidate caches so switching Studio tabs
// renders Requests instantaneously without blank loading spinners.
let cachedRequests: MediaRequest[] | null = null;
let cachedMonitored: MonitoredShow[] | null = null;
let cachedCalendar: ClientCalendarResponse | null = null;
const cachedUpcomingByKind: Record<string, TraktLiveList> = {};

export function RequestsView({
  catalog,
  onNeedCatalog,
  onPendingCountChange,
  onRequestsChanged,
  onOpenAcquisitionSettings,
}: {
  catalog: StudioCatalog | null;
  onNeedCatalog?: () => void;
  onPendingCountChange?: (count: number) => void;
  onRequestsChanged: () => void;
  onOpenAcquisitionSettings: () => void;
}) {
  const { toast } = useToast();
  const [subTab, setSubTab] = useState<RequestsSubTab>("queue");

  // Queue state (hydrated from module cache for instant tab switches)
  const [requests, setRequests] = useState<MediaRequest[]>(() => cachedRequests || []);
  const [loadingReqs, setLoadingReqs] = useState(() => cachedRequests === null);
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("active");
  const [queueSearch, setQueueSearch] = useState("");
  const [busyId, setBusyId] = useState<number | null>(null);

  // Quick request search drawer
  const [addOpen, setAddOpen] = useState(false);
  const [addQuery, setAddQuery] = useState("");
  const [addKind, setAddKind] = useState<"all" | "movie" | "tv">("all");
  const [addHits, setAddHits] = useState<RequestSearchHit[]>([]);
  const [searchingAdd, setSearchingAdd] = useState(false);
  const [requestingKey, setRequestingKey] = useState("");

  // Upcoming recommendations & calendar state
  const [upcomingKind, setUpcomingKind] = useState<"all" | "movies" | "shows">("all");
  const [upcomingRecs, setUpcomingRecs] = useState<TraktLiveList | null>(
    () => cachedUpcomingByKind["all"] || null,
  );
  const [upcomingLoading, setUpcomingLoading] = useState(false);
  const [upcomingError, setUpcomingError] = useState("");
  const [calendar, setCalendar] = useState<ClientCalendarResponse | null>(() => cachedCalendar);

  // Monitored shows state
  const [monitored, setMonitored] = useState<MonitoredShow[]>(() => cachedMonitored || []);
  const [monitoredSearch, setMonitoredSearch] = useState("");
  const [monitoredOnly, setMonitoredOnly] = useState(false);
  const [togglingTmdb, setTogglingTmdb] = useState<number | null>(null);

  const loadRequests = useCallback(
    async (silent = false) => {
      if (!silent && cachedRequests === null) setLoadingReqs(true);
      try {
        const list = await api<MediaRequest[]>("/api/requests");
        const next = Array.isArray(list) ? list : [];
        cachedRequests = next;
        setRequests(next);
        onPendingCountChange?.(next.filter((r) => r.status === "pending").length);
      } catch (e) {
        if (!silent) toast(`Could not load requests: ${(e as Error).message}`, "error");
      } finally {
        if (!silent) setLoadingReqs(false);
      }
    },
    [toast, onPendingCountChange],
  );

  const loadMonitored = useCallback(async () => {
    try {
      const list = await api<MonitoredShow[]>("/api/requests/monitored");
      const next = Array.isArray(list) ? list : [];
      cachedMonitored = next;
      setMonitored(next);
    } catch {
      /* ignore transient */
    }
  }, []);

  const loadCalendar = useCallback(async (refresh = false) => {
    try {
      const cal = await api<ClientCalendarResponse>(
        q("/api/calendar", { days: 21, refresh: refresh ? 1 : undefined }),
      );
      if (cal) {
        cachedCalendar = cal;
        setCalendar(cal);
      }
    } catch {
      /* ignore transient */
    }
  }, []);

  const upcomingSeq = useRef(0);
  const loadUpcomingRecs = useCallback(
    async (refresh = false) => {
      const cached = !refresh ? cachedUpcomingByKind[upcomingKind] : undefined;
      const seq = ++upcomingSeq.current;
      setUpcomingRecs(cached || null);
      setUpcomingLoading(true);
      setUpcomingError("");
      try {
        const recs = await api<TraktLiveList>(
          q("/api/trakt/live/upcoming-recommendations", {
            kind: upcomingKind,
            days: 45,
            refresh: refresh ? 1 : undefined,
          }),
        );
        if (seq === upcomingSeq.current && recs) {
          cachedUpcomingByKind[upcomingKind] = recs;
          setUpcomingRecs(recs);
        }
      } catch (e) {
        if (seq !== upcomingSeq.current) return;
        if (e instanceof ApiError && e.status === 409) {
          setUpcomingError("Link your Trakt account in Cinnamon to get personalized upcoming recommendations.");
        } else {
          setUpcomingError((e as Error).message);
        }
      } finally {
        if (seq === upcomingSeq.current) setUpcomingLoading(false);
      }
    },
    [upcomingKind],
  );

  const loadUpcoming = useCallback(
    async (refresh = false) => {
      await Promise.all([loadCalendar(refresh), loadUpcomingRecs(refresh)]);
    },
    [loadCalendar, loadUpcomingRecs],
  );

  useEffect(() => {
    void loadRequests(cachedRequests !== null);
    void loadMonitored();
  }, [loadRequests, loadMonitored]);

  // Live auto-refresh on Queue sub-tab (every 4s while visible, non-overlapping)
  useEffect(() => {
    if (subTab !== "queue") return undefined;
    let alive = true;
    let timer = 0;
    let inflight = false;
    const tick = async () => {
      timer = 0;
      if (!alive || document.hidden || inflight) return;
      inflight = true;
      try {
        await loadRequests(true);
      } finally {
        inflight = false;
        if (alive && !document.hidden) {
          timer = window.setTimeout(tick, 4000);
        }
      }
    };
    const onVis = () => {
      if (document.hidden) {
        if (timer) {
          window.clearTimeout(timer);
          timer = 0;
        }
      } else if (!timer && !inflight) {
        void tick();
      }
    };
    document.addEventListener("visibilitychange", onVis);
    timer = window.setTimeout(tick, 4000);
    return () => {
      alive = false;
      document.removeEventListener("visibilitychange", onVis);
      if (timer) window.clearTimeout(timer);
    };
  }, [subTab, loadRequests]);

  useEffect(() => {
    if (subTab === "upcoming") {
      void loadCalendar(false);
    }
  }, [subTab, loadCalendar]);

  useEffect(() => {
    if (subTab === "upcoming") {
      void loadUpcomingRecs(false);
    }
  }, [subTab, loadUpcomingRecs]);

  useEffect(() => {
    if (subTab === "monitored" && !catalog) {
      onNeedCatalog?.();
    }
  }, [subTab, catalog, onNeedCatalog]);

  const counts = useMemo(() => {
    let pending = 0;
    let active = 0;
    let available = 0;
    let declined = 0;
    let failed = 0;
    for (const r of requests) {
      if (r.status === "pending") {
        pending++;
        active++;
      } else if (ACTIVE_STATUSES.has(r.status)) active++;
      else if (r.status === "available") available++;
      else if (r.status === "declined") declined++;
      else if (r.status === "failed") failed++;
    }
    return { all: requests.length, pending, active, available, declined, failed };
  }, [requests]);

  const visibleRequests = useMemo(() => {
    const query = queueSearch.trim().toLowerCase();
    return requests.filter((r) => {
      if (statusFilter === "active" && !ACTIVE_STATUSES.has(r.status)) return false;
      if (statusFilter !== "all" && statusFilter !== "active" && r.status !== statusFilter) return false;
      if (query) {
        const hay = `${r.title} ${r.year || ""} ${r.username || ""} ${r.status} ${r.statusMessage || ""}`.toLowerCase();
        if (!hay.includes(query)) return false;
      }
      return true;
    });
  }, [requests, statusFilter, queueSearch]);

  const searchTMDb = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!addQuery.trim()) return;
    setSearchingAdd(true);
    try {
      const hits = await api<RequestSearchHit[]>(
        q("/api/requests/search", { q: addQuery.trim(), kind: addKind }),
      );
      setAddHits(Array.isArray(hits) ? hits : []);
    } catch (err) {
      toast(`Search failed: ${(err as Error).message}`, "error");
    } finally {
      setSearchingAdd(false);
    }
  };

  const submitRequest = async (payload: {
    kind: "movie" | "tv";
    tmdbId: number;
    imdbId?: string;
    tvdbId?: number;
    title: string;
    year?: number;
    posterUrl?: string;
    overview?: string;
  }) => {
    const key = `${payload.kind}:${payload.tmdbId}`;
    setRequestingKey(key);
    try {
      const created = await api<MediaRequest>("/api/requests", {
        method: "POST",
        body: payload,
      });
      toast(
        created.status === "approved"
          ? `Requested & approved: ${created.title}`
          : `Requested: ${created.title}`,
        "ok",
      );
      setAddHits((prev) =>
        prev.map((h) =>
          h.kind === payload.kind && h.tmdbId === payload.tmdbId
            ? { ...h, requestStatus: created.status, requestId: created.id }
            : h,
        ),
      );
      setUpcomingRecs((prev) =>
        prev
          ? {
              ...prev,
              entries: (prev.entries || []).map((e) => {
                const ek = e.kind === "movie" ? "movie" : "tv";
                return ek === payload.kind && e.tmdbId === payload.tmdbId
                  ? { ...e, requestStatus: created.status, requestId: created.id }
                  : e;
              }),
            }
          : prev,
      );
      await loadRequests();
      onRequestsChanged();
    } catch (err) {
      toast(`Request failed: ${(err as Error).message}`, "error");
    } finally {
      setRequestingKey("");
    }
  };

  const approveReq = async (id: number) => {
    setBusyId(id);
    try {
      await api(`/api/requests/${id}/approve`, { method: "POST" });
      toast("Request approved", "ok");
      await loadRequests();
      onRequestsChanged();
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setBusyId(null);
    }
  };

  const declineReq = async (id: number) => {
    setBusyId(id);
    try {
      await api(`/api/requests/${id}/decline`, { method: "POST", body: {} });
      toast("Request declined");
      await loadRequests();
      onRequestsChanged();
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setBusyId(null);
    }
  };

  const deleteReq = async (id: number) => {
    setBusyId(id);
    try {
      await api(`/api/requests/${id}`, { method: "DELETE" });
      setRequests((prev) => {
        const next = prev.filter((r) => r.id !== id);
        cachedRequests = next;
        return next;
      });
      onRequestsChanged();
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setBusyId(null);
    }
  };

  const monitoredByTmdb = useMemo(() => {
    const map = new Map<number, MonitoredShow>();
    for (const m of monitored) {
      if (m.enabled) map.set(m.tmdbId, m);
    }
    return map;
  }, [monitored]);

  const libraryShows = useMemo(() => {
    const qLower = monitoredSearch.trim().toLowerCase();
    const list = (catalog?.titles || []).filter((t) => t.kind === "tv" && (t.tmdbId || 0) > 0);
    return list.filter((s) => {
      if (monitoredOnly && !monitoredByTmdb.has(s.tmdbId || 0)) return false;
      if (qLower) {
        const hay = `${s.title} ${s.originalTitle || ""} ${s.year || ""}`.toLowerCase();
        if (!hay.includes(qLower)) return false;
      }
      return true;
    });
  }, [catalog, monitoredSearch, monitoredOnly, monitoredByTmdb]);

  const toggleMonitorShow = async (show: {
    tmdbId: number;
    imdbId?: string;
    tvdbId?: number;
    title: string;
    year?: number;
    libraryId?: string;
  }) => {
    const isMonitored = monitoredByTmdb.has(show.tmdbId);
    setTogglingTmdb(show.tmdbId);
    try {
      if (isMonitored) {
        await api(`/api/requests/monitored/${show.tmdbId}`, { method: "DELETE" });
        toast(`Stopped monitoring ${show.title}`);
      } else {
        await api("/api/requests/monitored", {
          method: "POST",
          body: {
            tmdbId: show.tmdbId,
            imdbId: show.imdbId || "",
            tvdbId: show.tvdbId || 0,
            title: show.title,
            year: show.year || 0,
            libraryId: show.libraryId || "",
            enabled: true,
          },
        });
        toast(`Monitoring ${show.title} for new episodes`, "ok");
      }
      await loadMonitored();
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setTogglingTmdb(null);
    }
  };

  const upcomingEntries = upcomingRecs?.entries || [];
  const upcomingEpisodes = calendar?.episodes || [];

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Top workstation toolbar */}
      <div className="shrink-0 border-b border-line bg-panel px-4 py-2.5 flex flex-wrap items-center gap-2">
        <div className="inline-flex rounded-md border border-line bg-surface p-0.5">
          {(
            [
              ["queue", `Requests (${counts.all})`],
              ["upcoming", "Upcoming & Discover"],
              ["monitored", `Monitored Shows (${monitoredByTmdb.size})`],
            ] as const
          ).map(([id, label]) => (
            <button
              key={id}
              type="button"
              onClick={() => setSubTab(id)}
              className={cx(
                "h-6 rounded px-2.5 text-[12.5px] font-medium transition-colors cursor-pointer tabular-nums",
                subTab === id ? "bg-surface-2 text-ink shadow-sm" : "text-ink-3 hover:text-ink-2",
              )}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="ml-auto flex items-center gap-1.5">
          <Button size="sm" variant="primary" onClick={() => {
              setAddOpen(subTab !== "queue" || !addOpen);
              setSubTab("queue");
            }}>
              <Plus className="h-3.5 w-3.5" />
              Request title
            </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={onOpenAcquisitionSettings}
            title="Configure acquisition providers and automatic approvals"
          >
            <Settings className="h-3.5 w-3.5" />
            Acquisition settings
          </Button>
          <Button
            size="sm"
            variant="secondary"
            loading={subTab === "queue" ? loadingReqs : subTab === "upcoming" ? upcomingLoading : false}
            onClick={() => {
              if (subTab === "queue") void loadRequests();
              else if (subTab === "upcoming") void loadUpcoming(true);
              else void loadMonitored();
            }}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </Button>
        </div>
      </div>

      {/* QUEUE SUB-TAB */}
      {subTab === "queue" && (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {/* Quick TMDb request search drawer */}
          {addOpen && (
            <div className="shrink-0 border-b border-line bg-rail px-4 py-3 flex flex-col gap-2.5">
              <form onSubmit={searchTMDb} className="flex flex-wrap items-center gap-2">
                <div className="inline-flex rounded-md border border-line bg-surface p-0.5">
                  {(
                    [
                      ["all", "All"],
                      ["movie", "Movies"],
                      ["tv", "TV Shows"],
                    ] as const
                  ).map(([k, label]) => (
                    <button
                      key={k}
                      type="button"
                      onClick={() => setAddKind(k)}
                      className={cx(
                        "h-6 rounded px-2 text-[12px] font-medium cursor-pointer",
                        addKind === k ? "bg-surface-2 text-ink" : "text-ink-3 hover:text-ink-2",
                      )}
                    >
                      {label}
                    </button>
                  ))}
                </div>
                <label className="relative flex items-center flex-1 min-w-[220px] max-w-md">
                  <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
                  <input
                    type="search"
                    value={addQuery}
                    onChange={(e) => setAddQuery(e.target.value)}
                    placeholder="Search TMDb to request a movie or TV show…"
                    autoFocus
                    className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-2.5 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
                  />
                </label>
                <Button type="submit" size="sm" variant="primary" loading={searchingAdd}>
                  Search
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setAddOpen(false)}>
                  <X className="h-3.5 w-3.5" />
                </Button>
              </form>

              {addHits.length > 0 && (
                <div className="max-h-64 overflow-y-auto rounded-md border border-line bg-surface divide-y divide-line">
                  {addHits.map((hit) => {
                    const key = `${hit.kind}:${hit.tmdbId}`;
                    return (
                      <div key={key} className="flex items-center gap-3 px-3 py-2 text-xs">
                        <div className="h-11 w-7 shrink-0 overflow-hidden rounded bg-panel border border-line flex items-center justify-center">
                          {hit.posterUrl ? (
                            <img src={hit.posterUrl} alt="" className="h-full w-full object-cover" />
                          ) : hit.kind === "tv" ? (
                            <Tv className="h-3.5 w-3.5 text-ink-3" />
                          ) : (
                            <Film className="h-3.5 w-3.5 text-ink-3" />
                          )}
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <span className="truncate font-semibold text-ink">{hit.title}</span>
                            {hit.year ? (
                              <span className="text-ink-3 tabular-nums shrink-0">({hit.year})</span>
                            ) : null}
                            <span className="rounded border border-line bg-panel px-1 py-0 text-[10.5px] uppercase text-ink-3 shrink-0">
                              {hit.kind === "tv" ? "TV" : "Movie"}
                            </span>
                            {hit.rating ? (
                              <span className="text-[11px] text-ink-3 tabular-nums shrink-0">
                                ★ {hit.rating.toFixed(1)}
                              </span>
                            ) : null}
                          </div>
                          {hit.overview && (
                            <div className="truncate text-[11.5px] text-ink-3 mt-0.5">{hit.overview}</div>
                          )}
                        </div>
                        <div className="shrink-0 flex items-center gap-1.5">
                          {hit.inLibrary && (
                            <span className="inline-flex items-center gap-1 rounded border border-ok/35 bg-ok/12 px-2 py-0.5 text-[11px] font-medium text-ok">
                              <CheckCircle2 className="h-3 w-3" />
                              {hit.kind === "tv" && (hit.librarySeasons?.length || 0) > 0
                                ? `In library (${hit.librarySeasons!.length}S)`
                                : "In library"}
                            </span>
                          )}
                          {hit.requestStatus ? (
                            <span
                              className={cx(
                                "inline-flex items-center rounded border px-2 py-0.5 text-[11px] font-medium",
                                statusBadgeStyle(hit.requestStatus),
                              )}
                            >
                              {statusLabel(hit.requestStatus)}
                            </span>
                          ) : !hit.inLibrary ? (
                            <CheckRequest kind={hit.kind} tmdbId={hit.tmdbId} sending={requestingKey === key}
                              onClick={() =>
                                void submitRequest({
                                  kind: hit.kind,
                                  tmdbId: hit.tmdbId,
                                  title: hit.title,
                                  year: hit.year,
                                  posterUrl: hit.posterUrl,
                                  overview: hit.overview,
                                })
                              }
                             />
                          ) : null}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {/* Filter pills bar */}
          <div className="shrink-0 flex flex-wrap items-center gap-1.5 border-b border-line bg-rail px-4 py-2">
            <Pill active={statusFilter === "all"} count={counts.all} onClick={() => setStatusFilter("all")}>
              All
            </Pill>
            <Pill
              active={statusFilter === "pending"}
              count={counts.pending}
              tone="warn"
              onClick={() => setStatusFilter("pending")}
            >
              Pending
            </Pill>
            <Pill
              active={statusFilter === "active"}
              count={counts.active}
              onClick={() => setStatusFilter("active")}
            >
              Active
            </Pill>
            <Pill
              active={statusFilter === "available"}
              count={counts.available}
              tone="ok"
              onClick={() => setStatusFilter("available")}
            >
              Available
            </Pill>
            {counts.declined > 0 && (
              <Pill active={statusFilter === "declined"} count={counts.declined} onClick={() => setStatusFilter("declined")}>
                Declined
              </Pill>
            )}
            {counts.failed > 0 && (
              <Pill
                active={statusFilter === "failed"}
                count={counts.failed}
                tone="warn"
                onClick={() => setStatusFilter("failed")}
              >
                Failed
              </Pill>
            )}

            <label className="relative ml-auto flex items-center w-60">
              <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
              <input
                type="search"
                value={queueSearch}
                onChange={(e) => setQueueSearch(e.target.value)}
                placeholder="Filter requests…"
                className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-2.5 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
              />
            </label>
          </div>

          {/* Requests table */}
          <div className="flex-1 overflow-y-auto">
            {visibleRequests.length === 0 ? (
              <EmptyBox
                icon={<Download className="h-7 w-7" />}
                title={requests.length === 0 ? "No media requests yet" : "No matching requests"}
                subtitle={
                  requests.length === 0
                    ? "User requests from Cinnamon clients and Studio appear here. Approved requests go to the configured acquisition provider."
                    : "Try clearing the filter or search."
                }
                action={
                  requests.length === 0 ? (
                    <Button size="sm" variant="primary" onClick={() => setAddOpen(true)}>
                      <Plus className="h-3.5 w-3.5" />
                      Request a title
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <div className="divide-y divide-line">
                {visibleRequests.map((req) => {
                  const isBusy = busyId === req.id;
                  const showProgress =
                    (req.status === "downloading" || req.status === "copying") && (req.progress || 0) > 0;
                  return (
                    <div
                      key={req.id}
                      className="flex items-center gap-3.5 px-4 py-2.5 hover:bg-surface/60 transition-colors text-xs"
                    >
                      <div className="h-12 w-8 shrink-0 overflow-hidden rounded border border-line bg-panel flex items-center justify-center">
                        {req.posterUrl ? (
                          <img src={req.posterUrl} alt="" className="h-full w-full object-cover" />
                        ) : req.kind === "tv" ? (
                          <Tv className="h-4 w-4 text-ink-3" />
                        ) : (
                          <Film className="h-4 w-4 text-ink-3" />
                        )}
                      </div>

                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2 min-w-0">
                          <span className="truncate font-semibold text-ink text-[13px]">{req.title}</span>
                          {req.year ? (
                            <span className="text-ink-3 tabular-nums">({req.year})</span>
                          ) : null}
                          <span className="rounded border border-line bg-panel px-1.5 py-0 text-[10.5px] uppercase text-ink-3">
                            {req.kind === "tv" ? "TV" : "Movie"}
                          </span>
                          {(req.seasons?.length || 0) > 0 && (
                            <span className="text-[11.5px] text-ink-3 font-mono">
                              S{req.seasons!.join(", S")}{req.episode ? `E${req.episode}` : ""}
                            </span>
                          )}
                          <span className="text-[11.5px] text-ink-3">
                            · requested by <strong className="font-medium text-ink-2">{req.username || `User #${req.userId}`}</strong>
                          </span>
                          <span className="text-[11.5px] text-ink-3 tabular-nums">
                            · {formatRelTime(req.updatedAt)}
                          </span>
                        </div>

                        {showProgress ? (
                          <div className="mt-1.5 max-w-md">
                            <ProgressBar
                              label={req.statusMessage || `${statusLabel(req.status, req.statusMessage)}…`}
                              done={Math.round(req.progress || 0)}
                              total={100}
                            />
                          </div>
                        ) : req.statusMessage || req.note ? (
                          <div className="mt-0.5 truncate text-[12px] text-ink-3">
                            {req.statusMessage || req.note}
                          </div>
                        ) : null}
                      </div>

                      <div className="flex items-center gap-1.5 shrink-0">
                        <span
                          className={cx(
                            "inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[11.5px] font-medium",
                            statusBadgeStyle(req.status),
                          )}
                        >
                          {ACTIVE_STATUSES.has(req.status) && req.status !== "approved" && (
                            <Loader2 className="h-3 w-3 animate-spin" />
                          )}
                          {statusLabel(req.status, req.statusMessage)}
                        </span>

                        {(req.status === "pending" || req.status === "failed" || req.status === "declined") && (
                          <Button
                            size="xs"
                            variant="primary"
                            loading={isBusy}
                            onClick={() => void approveReq(req.id)}
                          >
                            <Check className="h-3 w-3" />
                            Approve
                          </Button>
                        )}
                        {req.status === "pending" && (
                          <Button
                            size="xs"
                            variant="ghost"
                            loading={isBusy}
                            onClick={() => void declineReq(req.id)}
                          >
                            <XCircle className="h-3 w-3" />
                            Decline
                          </Button>
                        )}
                        <button
                          type="button"
                          disabled={isBusy}
                          onClick={() => void deleteReq(req.id)}
                          title="Delete request"
                          className="inline-flex h-6 w-6 items-center justify-center rounded text-ink-3 hover:bg-danger/12 hover:text-danger transition-colors cursor-pointer disabled:opacity-40"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}

      {/* UPCOMING & DISCOVER SUB-TAB */}
      {subTab === "upcoming" && (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          <div className="shrink-0 flex flex-wrap items-center gap-2 border-b border-line bg-rail px-4 py-2">
            <div className="inline-flex rounded-md border border-line bg-surface p-0.5">
              {(
                [
                  ["all", "All"],
                  ["movies", "Movies"],
                  ["shows", "TV Shows"],
                ] as const
              ).map(([k, label]) => (
                <button
                  key={k}
                  type="button"
                  onClick={() => setUpcomingKind(k)}
                  className={cx(
                    "h-6 rounded px-2.5 text-[12px] font-medium cursor-pointer",
                    upcomingKind === k ? "bg-surface-2 text-ink" : "text-ink-3 hover:text-ink-2",
                  )}
                >
                  {label}
                </button>
              ))}
            </div>
            <span className="text-[12px] text-ink-3">
              Personalized from your Trakt watchlist, upcoming digital releases, new premieres, and watch history.
            </span>
          </div>

          <div className="flex-1 overflow-y-auto p-4 flex flex-col gap-6">
            {/* Upcoming episodes in your library */}
            {upcomingEpisodes.length > 0 && (
              <section className="flex flex-col gap-2">
                <div className="flex items-center gap-2 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                  <Calendar className="h-3.5 w-3.5 text-accent" />
                  <span>Upcoming Episodes (Your Library)</span>
                </div>
                <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-2">
                  {upcomingEpisodes.slice(0, 12).map((ep, idx) => (
                    <div
                      key={`ep-${ep.showTmdbId || ep.showTitle}-${ep.season}-${ep.episode}-${idx}`}
                      className="flex items-center gap-3 rounded-lg border border-line bg-surface p-2.5 text-xs"
                    >
                      <div className="h-12 w-8 shrink-0 overflow-hidden rounded border border-line bg-panel">
                        {ep.posterUrl && <img src={ep.posterUrl} alt="" className="h-full w-full object-cover" />}
                      </div>
                      <div className="min-w-0 flex-1">
                        <div className="truncate font-semibold text-ink">{ep.showTitle}</div>
                        <div className="truncate text-[12px] text-ink-2">
                          <span className="font-mono text-ink-3 mr-1">
                            S{String(ep.season || 0).padStart(2, "0")}E{String(ep.episode || 0).padStart(2, "0")}
                          </span>
                          {ep.title}
                        </div>
                        <div className="mt-0.5 flex items-center gap-2 text-[11px] text-ink-3 tabular-nums">
                          {ep.airedAt && (
                            <span className="inline-flex items-center gap-1">
                              <Clock className="h-2.5 w-2.5" />
                              {ep.airedAt.slice(0, 10)}
                            </span>
                          )}
                          {ep.inLibrary && <span className="text-ok font-medium">In library</span>}
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              </section>
            )}

            {/* Personalized Upcoming Recommendations */}
            <section className="flex flex-col gap-2.5">
              <div className="flex items-center justify-between gap-2">
                <span className="flex items-center gap-2 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                  <Sparkles className="h-3.5 w-3.5 text-accent" />
                  <span>Upcoming Recommendations ({upcomingEntries.length})</span>
                </span>
                {upcomingRecs?.fetchedAt && (
                  <span className="text-[11.5px] text-ink-3">
                    Updated {formatRelTime(upcomingRecs.fetchedAt)}
                  </span>
                )}
              </div>

              {upcomingLoading && upcomingEntries.length === 0 ? (
                <div className="flex items-center justify-center py-12 gap-2 text-xs text-ink-3">
                  <Loader2 className="h-4 w-4 animate-spin text-accent" />
                  Building personalized upcoming recommendations from Trakt…
                </div>
              ) : upcomingError ? (
                <div className="text-center">
                  <EmptyBox icon={<Sparkles className="h-7 w-7" />} title="Upcoming recommendations unavailable" subtitle={upcomingError} />
                  {upcomingError.startsWith("Link your Trakt") && <a className="text-accent underline" href="/settings/trakt">Open Trakt settings</a>}
                </div>
              ) : upcomingEntries.length === 0 ? (
                <EmptyBox
                  icon={<Sparkles className="h-7 w-7" />}
                  title="No upcoming recommendations found"
                  subtitle="Click Refresh to fetch the latest anticipated & upcoming digital releases from Trakt."
                />
              ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
                  {upcomingEntries.map((entry: TraktLiveEntry) => {
                    const reqKind: "movie" | "tv" = entry.kind === "movie" ? "movie" : "tv";
                    const key = `${reqKind}:${entry.tmdbId || 0}`;
                    return (
                      <div
                        key={key}
                        className="flex gap-3 rounded-lg border border-line bg-surface p-3 text-xs hover:border-line-strong transition-colors"
                      >
                        <div className="h-24 w-16 shrink-0 overflow-hidden rounded border border-line bg-panel flex items-center justify-center">
                          {entry.posterUrl ? (
                            <img src={entry.posterUrl} alt="" loading="lazy" className="h-full w-full object-cover" />
                          ) : reqKind === "tv" ? (
                            <Tv className="h-5 w-5 text-ink-3" />
                          ) : (
                            <Film className="h-5 w-5 text-ink-3" />
                          )}
                        </div>
                        <div className="min-w-0 flex-1 flex flex-col justify-between gap-1.5">
                          <div>
                            <div className="flex items-baseline justify-between gap-2">
                              <span className="truncate font-semibold text-ink text-[13px]">{entry.title}</span>
                              {entry.year ? (
                                <span className="text-[11.5px] text-ink-3 tabular-nums shrink-0">{entry.year}</span>
                              ) : null}
                            </div>
                            <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px]">
                              <span className="rounded border border-line bg-panel px-1.5 py-0 text-ink-2">
                                {releaseTypeLabel(entry.releaseType)}
                              </span>
                              {entry.releaseDate && (
                                <span className="font-mono text-ink-3">{entry.releaseDate}</span>
                              )}
                              {entry.imdbRating ? (
                                <span className="text-ink-2 tabular-nums">IMDb {entry.imdbRating.toFixed(1)}</span>
                              ) : entry.rating ? (
                                <span className="text-ink-3 tabular-nums">★ {entry.rating.toFixed(1)}</span>
                              ) : null}
                            </div>
                            {entry.reason && (
                              <div className="mt-1 truncate text-[11.5px] text-accent">{entry.reason}</div>
                            )}
                            {entry.overview && (
                              <p className="mt-1 line-clamp-2 text-[11.5px] text-ink-3 leading-snug">
                                {entry.overview}
                              </p>
                            )}
                          </div>

                          <div className="flex items-center justify-end pt-1">
                            {entry.requestStatus ? (
                              <span
                                className={cx(
                                  "inline-flex items-center rounded border px-2 py-0.5 text-[11px] font-medium",
                                  statusBadgeStyle(entry.requestStatus),
                                )}
                              >
                                {statusLabel(entry.requestStatus)}
                              </span>
                            ) : (entry.tmdbId || 0) > 0 ? (
                              <CheckRequest kind={reqKind} tmdbId={entry.tmdbId!} sending={requestingKey === key}
                              onClick={() =>
                                  void submitRequest({
                                    kind: reqKind,
                                    tmdbId: entry.tmdbId!,
                                    imdbId: entry.imdbId,
                                    tvdbId: entry.tvdbId,
                                    title: entry.title,
                                    year: entry.year,
                                    posterUrl: entry.posterUrl,
                                    overview: entry.overview,
                                  })
                                }
                               />
                            ) : null}
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </section>
          </div>
        </div>
      )}

      {/* MONITORED SHOWS SUB-TAB */}
      {subTab === "monitored" && (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          <div className="shrink-0 flex flex-wrap items-center gap-2 border-b border-line bg-rail px-4 py-2">
            <Pill active={!monitoredOnly} onClick={() => setMonitoredOnly(false)}>
              All TV shows
            </Pill>
            <Pill active={monitoredOnly} count={monitoredByTmdb.size} onClick={() => setMonitoredOnly(true)}>
              Monitored
            </Pill>
            <span className="text-[12px] text-ink-3 hidden lg:inline">
              The bridge shares enabled shows with your downloader. For Sonarr, enable monitored shows in Acquisition settings.
            </span>
            <label className="relative ml-auto flex items-center w-60">
              <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
              <input
                type="search"
                value={monitoredSearch}
                onChange={(e) => setMonitoredSearch(e.target.value)}
                placeholder="Filter TV shows…"
                className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-2.5 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
              />
            </label>
          </div>

          <div className="flex-1 overflow-y-auto">
            {libraryShows.length === 0 ? (
              <EmptyBox
                icon={<Radio className="h-7 w-7" />}
                title="No TV shows to monitor"
                subtitle="TV shows with a linked TMDb ID in your library appear here."
              />
            ) : (
              <div className="divide-y divide-line">
                {libraryShows.map((show) => {
                  const tmdbId = show.tmdbId || 0;
                  const on = monitoredByTmdb.has(tmdbId);
                  return (
                    <div
                      key={show.id}
                      className="flex items-center justify-between gap-3 px-4 py-2 hover:bg-surface/60 transition-colors text-xs"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2 min-w-0">
                          <Tv className="h-3.5 w-3.5 shrink-0 text-ink-3" />
                          <span className="truncate font-semibold text-ink">{show.title}</span>
                          {show.year ? (
                            <span className="text-ink-3 tabular-nums shrink-0">({show.year})</span>
                          ) : null}
                          <span className="text-[11.5px] text-ink-3 tabular-nums shrink-0">
                            {show.seasonCount || 0}S · {show.episodeCount || 0} ep
                          </span>
                        </div>
                        <div className="truncate font-mono text-[11px] text-ink-3 mt-0.5">
                          TMDb #{tmdbId}
                          {show.imdbId ? ` · ${show.imdbId}` : ""}
                          {show.tvdbId ? ` · TVDb #${show.tvdbId}` : ""}
                        </div>
                      </div>

                      <Button
                        size="xs"
                        variant={on ? "primary" : "secondary"}
                        loading={togglingTmdb === tmdbId}
                        onClick={() =>
                          void toggleMonitorShow({
                            tmdbId,
                            imdbId: show.imdbId,
                            tvdbId: show.tvdbId,
                            title: show.title,
                            year: show.year,
                            libraryId: show.libraryId,
                          })
                        }
                      >
                        <Radio className="h-3 w-3" />
                        {on ? "Monitoring" : "Monitor"}
                      </Button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

type Availability = { state: string; message: string };

function CheckRequest({ kind, tmdbId, sending, onClick }: {
  kind: string; tmdbId: number; sending: boolean; onClick: () => void;
}) {
  const [result, setResult] = useState<Availability>();
  const [busy, setBusy] = useState(false);
  const check = async () => {
    setBusy(true);
    try {
      setResult(await api<Availability>("/api/requests/availability", { method: "POST", body: { kind, tmdbId } }));
    } catch {
      setResult({ state: "unreachable", message: "Couldn’t check availability. You can still send a request." });
    } finally {
      setBusy(false);
    }
  };
  return <div className="flex flex-col items-start gap-1.5 text-xs">
    {result && <span role="status" className={result.state === "available" ? "text-ok" : "text-ink-2"}>{result.message}</span>}
    <div className="flex flex-wrap gap-2">
      {(!result || ["unreachable", "busy"].includes(result.state)) &&
        <Button size="xs" loading={busy} onClick={() => void check()}>
          <Search className="h-3 w-3" />{busy ? "Checking…" : result ? "Retry" : "Check availability"}
        </Button>}
      {result && <Button size="xs" variant="primary" loading={sending} disabled={busy} onClick={onClick}>
        <Plus className="h-3 w-3" />{result.state === "available" ? "Request" : ["missing", "filtered"].includes(result.state) ? "Request for later" : "Request anyway"}
      </Button>}
    </div>
  </div>;
}
