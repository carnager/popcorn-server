import React, { useEffect, useRef, useState } from "react";
import {
  AlertTriangle,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronRight,
  Download,
  ExternalLink,
  Eye,
  FileCode2,
  Film,
  FolderOpen,
  Image as ImageIcon,
  Loader2,
  Music,
  Pause,
  RefreshCw,
  Play,
  Save,
  Search,
  Sparkles,
  Trash2,
  Tv,
  Upload,
  Users,
  X,
} from "lucide-react";
import { api, ApiError, studioArtworkUrl, q, tmdbPosterUrl } from "../lib/api";
import { countMissing, cx, formatBytes, formatMissingSummary, resolutionTag } from "../lib/format";
import type { Candidate, StudioNFO, StudioRescrapePreviewResult, StudioTitleDetail } from "../lib/types";
import { AssetChip, Button } from "../components/ui";
import { useToast } from "../components/Toast";
import { EpisodeDetails } from "./EpisodeDetails";
import type { StudioEpisode } from "../lib/types";
import { ArtworkPicker } from "./ArtworkPicker";
import { SubtitleRepair } from "./SubtitleRepair";

type InspectorTab = "overview" | "nfo" | "artwork" | "files";

function csvFrom(arr?: string[]): string {
  return (arr || []).join(", ");
}

function toCsvList(val: string): string[] {
  return val
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

// Small LRU cache of StudioTitleDetail responses so switching back and forth
// between titles in LibraryView renders instantaneously while revalidating.
const DETAIL_CACHE_MAX = 64;
const detailCache = new Map<string, StudioTitleDetail>();

function cacheGetDetail(id: string): StudioTitleDetail | undefined {
  const hit = detailCache.get(id);
  if (!hit) return undefined;
  detailCache.delete(id);
  detailCache.set(id, hit);
  return hit;
}

function cachePutDetail(id: string, d: StudioTitleDetail) {
  detailCache.delete(id);
  detailCache.set(id, d);
  if (detailCache.size > DETAIL_CACHE_MAX) {
    const oldest = detailCache.keys().next().value;
    if (oldest !== undefined) detailCache.delete(oldest);
  }
}

export function TitleInspector({
  active = true,
  titleId,
  libraryName,
  refreshKey = 0,
  onMutated,
  onDeleted,
  onClose,
  onRescanSeason,
  scanDisabled,
  onFillOne,
  onSendToRenamer,
  onDirtyChange,
}: {
  active?: boolean;
  titleId: string;
  libraryName?: string;
  refreshKey?: number;
  onMutated: () => void;
  onDeleted?: (id: string) => void;
  onClose?: () => void;
  onRescanSeason: (id: string, season: number) => void;
  scanDisabled: boolean;
  onFillOne: (id: string, kinds?: string[]) => void;
  onSendToRenamer: (ids: string[]) => void;
  onDirtyChange?: (dirty: boolean) => void;
}) {
  const { toast } = useToast();
  const [detail, setDetail] = useState<StudioTitleDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [tab, setTab] = useState<InspectorTab>("overview");
  const [artKind, setArtKind] = useState<"poster" | "fanart" | "logo" | "season">("poster");
  const [artSeason, setArtSeason] = useState<number>(1);
  const [form, setForm] = useState<StudioNFO | null>(null);
  const [csvDraft, setCsvDraft] = useState({
    genres: "",
    studios: "",
    countries: "",
    directors: "",
    writers: "",
  });
  const [dirty, setDirty] = useState(false);
  const [stale, setStale] = useState(false);
  const editing = useRef(false);
  const previewSeq = useRef(0);
  const [moreActions, setMoreActions] = useState(false);
  const [saving, setSaving] = useState(false);
  const loadAbortRef = useRef<AbortController | null>(null);
  const loadSeqRef = useRef(0);

  const syncFormState = (nfo: StudioNFO) => {
    setForm(nfo);
    setCsvDraft({
      genres: csvFrom(nfo.genres),
      studios: csvFrom(nfo.studios),
      countries: csvFrom(nfo.countries),
      directors: csvFrom(nfo.directors),
      writers: csvFrom(nfo.writers),
    });
    setStale(false);
    editing.current = false;
    setDirty(false);
  };

  useEffect(() => {
    onDirtyChange?.(dirty);
  }, [dirty, onDirtyChange]);

  useEffect(() => {
    if (!dirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [dirty]);

  // Selective re-scrape / Identify panel
  const [showRescrape, setShowRescrape] = useState(false);
  const [sections, setSections] = useState<Record<string, boolean>>(() => {
    const defaults = { metadata: true, cast: true, ratings: true, ids: true, episodes: true };
    try {
      const saved = JSON.parse(localStorage.getItem("studio.refreshFields") || "null");
      if (saved && Object.keys(defaults).every(key => typeof saved[key] === "boolean")) {
        return Object.fromEntries(Object.keys(defaults).map(key => [key, saved[key]]));
      }
    } catch { /* Storage is optional. */ }
    return defaults;
  });
  const [rescraping, setRescraping] = useState(false);
  const [rescrapePreview, setRescrapePreview] = useState<StudioRescrapePreviewResult | null>(null);
  const [previewingRescrape, setPreviewingRescrape] = useState(false);
  const [previewError, setPreviewError] = useState("");
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchQ, setSearchQ] = useState("");
  const [searchResults, setSearchResults] = useState<Candidate[]>([]);
  const [searching, setSearching] = useState(false);

  const [episode, setEpisode] = useState<StudioEpisode | null>(null);
  const [openSeasons, setOpenSeasons] = useState<Record<number, boolean>>({ 1: true });
  const [themePlaying, setThemePlaying] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deletePermanent, setDeletePermanent] = useState(false);
  const [deleting, setDeleting] = useState(false);

  useEffect(() => {
    setDeleteOpen(false);
    setDeletePermanent(false);
    setRescrapePreview(null);
    setPreviewError("");
  }, [titleId]);
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const [fetchingActors, setFetchingActors] = useState(false);
  const [editingActor, setEditingActor] = useState<string | null>(null);
  const [actorUrlInput, setActorUrlInput] = useState("");
  const [savingActor, setSavingActor] = useState(false);
  const [actorBust, setActorBust] = useState(0);
  const actorFileRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    setEditingActor(null);
    setActorUrlInput("");
  }, [titleId]);

  useEffect(() => {
    if (audioRef.current) {
      audioRef.current.pause();
      audioRef.current = null;
    }
    setThemePlaying(false);
    return () => {
      if (audioRef.current) {
        audioRef.current.pause();
        audioRef.current = null;
      }
    };
  }, [titleId, active]);

  const toggleTheme = () => {
    if (!detail) return;
    if (themePlaying && audioRef.current) {
      audioRef.current.pause();
      setThemePlaying(false);
      return;
    }
    if (!audioRef.current) {
      const a = new Audio(
        q("/api/tv/theme", {
          libraryId: detail.title.libraryId,
          showTitle: detail.title.title,
          stream: 1,
        }),
      );
      a.onended = () => setThemePlaying(false);
      a.onerror = () => {
        setThemePlaying(false);
        toast("Could not play theme.mp3", "error");
      };
      audioRef.current = a;
    }
    void audioRef.current.play().then(() => setThemePlaying(true)).catch(() => setThemePlaying(false));
  };

  const load = async (silent = false) => {
    loadAbortRef.current?.abort();
    const ac = new AbortController();
    loadAbortRef.current = ac;
    const seq = ++loadSeqRef.current;
    const cached = !silent ? cacheGetDetail(titleId) : undefined;
    if (cached) {
      setDetail(cached);
      syncFormState(cached.nfo);
      setSearchQ(cached.title.title);
      if (cached.title.kind === "movie" && artKind === "season") {
        setArtKind("poster");
      }
      if (cached.seasons?.length) {
        setOpenSeasons({ [cached.seasons[0].number]: true });
      } else {
        setOpenSeasons({});
      }
      setLoading(false);
    } else if (!silent) {
      setLoading(true);
    }
    try {
      const d = await api<StudioTitleDetail>(q("/api/v1/studio/title", { id: titleId }), {
        signal: ac.signal,
      });
      if (seq !== loadSeqRef.current || editing.current) return;
      cachePutDetail(titleId, d);
      setDetail(d);
      syncFormState(d.nfo);
      setSearchQ(d.title.title);
      if (d.title.kind === "movie" && artKind === "season") {
        setArtKind("poster");
      }
      if (d.seasons?.length) {
        setOpenSeasons((prev) => (Object.keys(prev).length > 0 ? prev : { [d.seasons![0].number]: true }));
      } else {
        setOpenSeasons({});
      }
    } catch (e) {
      if ((e as Error).name === "AbortError" || seq !== loadSeqRef.current) return;
      if (silent && e instanceof ApiError && e.status === 404) return;
      toast(`Failed to load title: ${(e as Error).message}`, "error");
    } finally {
      if (seq === loadSeqRef.current) {
        setLoading(false);
      }
    }
  };

  useEffect(() => {
    setShowRescrape(false);
    setSearchOpen(false);
    setSearchResults([]);
    void load();
    return () => {
      loadAbortRef.current?.abort();
    };
  }, [titleId]);

  const lastRefresh = useRef(refreshKey);
  useEffect(() => {
    if (active && !dirty && refreshKey !== lastRefresh.current) {
      lastRefresh.current = refreshKey;
      void load(true);
    }
  }, [refreshKey, active, dirty]);

  // Ctrl+S / Cmd+S saves NFO when on Edit NFO tab
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (active && !saving && (e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s" && tab === "nfo" && dirty) {
        e.preventDefault();
        void saveNFO();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [active, tab, dirty, saving, form, csvDraft, detail, rescraping, stale]);

  const updateField = <K extends keyof StudioNFO>(k: K, v: StudioNFO[K]) => {
    setForm((prev) => (prev ? { ...prev, [k]: v } : prev));
    editing.current = true;
    setDirty(true);
  };

  type CsvKey = "genres" | "studios" | "countries" | "directors" | "writers";
  const updateCsv = (k: CsvKey, raw: string) => {
    setCsvDraft((prev) => ({ ...prev, [k]: raw }));
    editing.current = true;
    setDirty(true);
  };
  const commitCsv = (k: CsvKey) => {
    setForm((prev) => (prev ? { ...prev, [k]: toCsvList(csvDraft[k]) } : prev));
  };

  useEffect(() => {
    if (!active || !detail || (detail.exportState !== "pending" && !detail.seasons?.some(s => s.episodes.some(e => e.exportState === "pending")))) return;
    const id = detail.title.id;
    const timer = window.setTimeout(async () => {
      try {
        const next = await api<StudioTitleDetail>(q("/api/v1/studio/title", { id }));
        setDetail(old => old?.title.id === id && old.revision === next.revision
          ? { ...old, exportState: next.exportState, exportError: next.exportError, hasNfo: next.hasNfo, seasons: next.seasons }
          : old);
      } catch {
        // Preserve the draft during temporary disconnections.
        setDetail(old => old?.title.id === id ? { ...old } : old);
      }
    }, detail.exportError ? 15000 : 3000);
    return () => window.clearTimeout(timer);
  }, [detail, active]);

  type ExportReview = { id: string; label: string; disk: string; saved: string; fingerprint: string; revision: number };
  const [review, setReview] = useState<ExportReview | null>(null);
  useEffect(() => setReview(null), [titleId, detail?.revision]);

  const reviewExport = async (choice?: "disk" | "saved", episode?: { id: number; file: string }) => {
    if (!detail || dirty || saving) return;
    const id = choice && review ? review.id : episode ? "e:" + episode.id : detail.title.id;
    const url = q("/api/v1/studio/title/export", { id });
    setSaving(true);
    try {
      if (!choice || !review) {
        const copies = await api<ExportReview>(url);
        setReview({ ...copies, id, label: episode?.file ?? detail.title.title });
        setTab("nfo");
        return;
      }
      let updated = await api<StudioTitleDetail>(url, {
        method: "POST",
        body: { choice, revision: review.revision, fingerprint: review.fingerprint },
      });
      if (id !== detail.title.id) updated = await api<StudioTitleDetail>(q("/api/v1/studio/title", { id: detail.title.id }));
      cachePutDetail(detail.title.id, updated);
      setDetail(updated);
      syncFormState(updated.nfo);
      setReview(null);
      onMutated();
    } catch (e) {
      setReview(null);
      toast((e as Error).message, "error");
    } finally {
      setSaving(false);
    }
  };

  const saveNFO = async () => {
    if (!form || !detail || saving || rescraping || stale) return;
    const payload: StudioNFO = {
      ...form,
      genres: toCsvList(csvDraft.genres),
      studios: toCsvList(csvDraft.studios),
      countries: toCsvList(csvDraft.countries),
      directors: toCsvList(csvDraft.directors),
      writers: toCsvList(csvDraft.writers),
    };
    setSaving(true);
    try {
      const updated = await api<StudioTitleDetail>(q("/api/v1/studio/title/nfo", { id: detail.title.id, revision: detail.revision }), {
        method: "PUT",
        body: payload,
      });
      cachePutDetail(detail.title.id, updated);
      setDetail(updated);
      syncFormState(updated.nfo);
      toast(updated.exportState === "pending" ? "Metadata saved. NFO export queued." : "Metadata saved", "ok");
      onMutated();
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) setStale(true);
      else toast(`Could not save metadata: ${(e as Error).message}`, "error");
    } finally {
      setSaving(false);
    }
  };

  const loadRescrapePreview = async (nextSections?: Record<string, boolean>, overrideTmdbId?: number) => {
    if (!detail) return;
    const seq = ++previewSeq.current;
    setRescrapePreview(null);
    const active = nextSections || sections;
    const picked = Object.entries(active)
      .filter(([k, on]) => on && (k !== "episodes" || detail.title.kind === "tv"))
      .map(([k]) => k);
    if (!picked.length && !overrideTmdbId) {
      setPreviewingRescrape(false);
      setPreviewError("");
      return;
    }
    setPreviewingRescrape(true);
    setPreviewError("");
    try {
      const res = await api<StudioRescrapePreviewResult>("/api/v1/studio/title/rescrape/preview", {
        method: "POST",
        body: {
          id: detail.title.id,
          tmdbId: overrideTmdbId || 0,
          sections: overrideTmdbId
            ? detail.title.kind === "tv"
              ? ["metadata", "cast", "ratings", "ids", "episodes"]
              : ["metadata", "cast", "ratings", "ids"]
            : picked,
        },
      });
      if (seq === previewSeq.current) setRescrapePreview(res);
    } catch (e) {
      if (seq !== previewSeq.current) return;
      setRescrapePreview(null);
      setPreviewError((e as Error).message);
    } finally {
      if (seq === previewSeq.current) setPreviewingRescrape(false);
    }
  };

  const runRescrape = async (overrideTmdbId?: number) => {
    if (!detail || dirty || saving) return;
    const picked = Object.entries(sections)
      .filter(([k, on]) => on && (k !== "episodes" || detail.title.kind === "tv"))
      .map(([k]) => k);
    if (!picked.length && !overrideTmdbId) {
      toast("Select at least one section to re-scrape", "error");
      return;
    }
    setRescraping(true);
    try {
      const updated = await api<StudioTitleDetail>("/api/v1/studio/title/rescrape", {
        method: "POST",
        body: {
          id: detail.title.id,
          tmdbId: overrideTmdbId || 0,
          sections: overrideTmdbId
            ? detail.title.kind === "tv"
              ? ["metadata", "cast", "ratings", "ids", "episodes"]
              : ["metadata", "cast", "ratings", "ids"]
            : picked,
        },
      });
      cachePutDetail(detail.title.id, updated);
      setDetail(updated);
      syncFormState(updated.nfo);
      setShowRescrape(false);
      setRescrapePreview(null);
      setPreviewError("");
      setSearchOpen(false);
      toast(overrideTmdbId ? "Re-identified & updated NFO from TMDb" : `Re-scraped ${picked.join(", ")} from TMDb`, "ok");
      onMutated();
    } catch (e) {
      toast(`Re-scrape failed: ${(e as Error).message}`, "error");
    } finally {
      setRescraping(false);
    }
  };

  const searchTMDb = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!detail || !searchQ.trim()) return;
    setSearching(true);
    try {
      const list = await api<Candidate[]>(q("/api/inbox/search", { q: searchQ.trim(), kind: detail.title.kind }));
      setSearchResults(list || []);
    } catch (err) {
      toast(`TMDb search failed: ${(err as Error).message}`, "error");
    } finally {
      setSearching(false);
    }
  };

  if (loading && !detail) {
    return (
      <div className="flex h-full items-center justify-center text-ink-3 gap-2 text-xs">
        <Loader2 className="h-4 w-4 animate-spin text-accent" />
        Loading title…
      </div>
    );
  }

  if (!detail || !form) {
    return (
      <div className="flex h-full items-center justify-center text-ink-3 text-xs">
        Select a title to inspect.
      </div>
    );
  }

  const t = detail.title;
  const files = detail.files || [];
  const seasons = detail.seasons || [];
  const missingCount = countMissing(detail.missing);
  const posterSrc = detail.assets.poster?.present
    ? studioArtworkUrl(t.id, "poster", detail.assets.poster.mtime)
    : "";
  const backdropSrc = detail.assets.fanart?.present
    ? studioArtworkUrl(t.id, "fanart", detail.assets.fanart.mtime)
    : "";
  const logoSrc = detail.assets.logo?.present
    ? studioArtworkUrl(t.id, "logo", detail.assets.logo.mtime)
    : "";
  const tmdbLink = t.tmdbId ? `https://www.themoviedb.org/${t.kind === "tv" ? "tv" : "movie"}/${t.tmdbId}` : "";
  const imdbLink = t.imdbId ? `https://www.imdb.com/title/${t.imdbId}/` : "";

  const openArt = (k: "poster" | "fanart" | "logo" | "season", seasonNum = 1) => {
    setArtKind(k);
    setArtSeason(seasonNum);
    setTab("artwork");
  };

  const fetchTitleActors = async () => {
    setFetchingActors(true);
    try {
      const res = await api<{ added: number; checked: number }>("/api/studio/title/fetch-actors", {
        method: "POST",
        body: { id: t.id },
      });
      setActorBust((v) => v + 1);
      await load(true);
      onMutated();
      if (res.added > 0) {
        toast(`Found ${res.added} actor portrait${res.added === 1 ? "" : "s"} (checked ${res.checked})`, "ok");
      } else {
        toast(`Checked ${res.checked} missing cast across TMDb & Wikidata — no new portraits found`, "info");
      }
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setFetchingActors(false);
    }
  };

  const saveActorByUrl = async (actorName: string) => {
    if (!actorUrlInput.trim()) return;
    setSavingActor(true);
    try {
      await api("/api/studio/actor/portrait", {
        method: "POST",
        body: { name: actorName, titleId: t.id, url: actorUrlInput.trim() },
      });
      setActorBust((v) => v + 1);
      setEditingActor(null);
      setActorUrlInput("");
      await load(true);
      toast(`Updated portrait for ${actorName}`, "ok");
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setSavingActor(false);
    }
  };

  const saveActorByFile = async (actorName: string, file: File) => {
    setSavingActor(true);
    try {
      const form = new FormData();
      form.append("name", actorName);
      form.append("titleId", t.id);
      form.append("file", file);
      await api("/api/studio/actor/portrait", { method: "POST", body: form });
      setActorBust((v) => v + 1);
      setEditingActor(null);
      setActorUrlInput("");
      await load(true);
      toast(`Uploaded portrait for ${actorName}`, "ok");
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setSavingActor(false);
      if (actorFileRef.current) actorFileRef.current.value = "";
    }
  };

  const deleteTitle = async () => {
    setDeleting(true);
    try {
      const res = await api<{
        id: string;
        title: string;
        trashMode: "system" | "local" | "permanent";
        trashedTo?: string;
        reclaimedBytes?: number;
      }>("/api/studio/title/delete", {
        method: "POST",
        body: { id: t.id, permanent: deletePermanent },
      });
      setDeleteOpen(false);
      setDeletePermanent(false);
      setDirty(false);
      if (res.trashMode === "permanent") {
        toast(
          `Permanently deleted "${res.title}"${res.reclaimedBytes ? ` (${formatBytes(res.reclaimedBytes)} freed)` : ""}`,
          "ok",
        );
      } else if (res.trashMode === "system") {
        toast(`Moved "${res.title}" to system Trash`, "ok");
      } else {
        toast(`Moved "${res.title}" to .popcorn-trash`, "ok");
      }
      if (onDeleted) {
        onDeleted(t.id);
      } else {
        onMutated();
      }
    } catch (e) {
      toast(`Delete failed: ${(e as Error).message}`, "error");
    } finally {
      setDeleting(false);
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden bg-panel">
      {/* Compact inspector header */}
      <div className="shrink-0 border-b border-line bg-rail">
        <div className="flex items-start gap-3.5 px-4 pt-3.5 pb-3">
          <button
            type="button"
            onClick={() => openArt("poster")}
            title={posterSrc ? "Change poster" : "Add poster"}
            className="group relative h-[96px] w-[64px] shrink-0 overflow-hidden rounded-md border border-line-strong bg-surface flex items-center justify-center cursor-pointer"
          >
            {posterSrc ? (
              <img src={posterSrc} alt="" className="h-full w-full object-cover" />
            ) : t.kind === "tv" ? (
              <Tv className="h-5 w-5 text-ink-3" />
            ) : (
              <Film className="h-5 w-5 text-ink-3" />
            )}
            <span className="absolute inset-0 flex items-center justify-center bg-black/55 opacity-0 group-hover:opacity-100 transition-opacity text-[11.5px] font-medium text-white">
              {posterSrc ? "Swap" : "Add"}
            </span>
          </button>

          <div className="min-w-0 flex-1 flex flex-col justify-between gap-2">
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <h2 title={t.title} className="line-clamp-2 break-words font-display text-[17px] font-bold text-ink leading-snug">
                  {t.title}
                </h2>
                <div className="mt-0.5 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[12.5px] text-ink-2 tabular-nums">
                  <span>{t.kind === "tv" ? "TV Show" : "Movie"}</span>
                  {(libraryName || t.libraryId) && (
                    <span className="rounded border border-line bg-surface px-1.5 py-0 text-[11.5px] font-medium text-ink-2">
                      {libraryName || t.libraryId}
                    </span>
                  )}
                  {t.year ? <span className="text-ink-3">·</span> : null}
                  {t.year ? <span>{t.year}</span> : null}
                  {detail.nfo.officialRating && (
                    <span className="rounded border border-line-strong bg-surface px-1 py-0 text-[11.5px] text-ink-2">
                      {detail.nfo.officialRating}
                    </span>
                  )}
                  {resolutionTag(t.width, t.height) && (
                    <span className="rounded bg-surface-2 px-1.5 py-0 text-[11.5px] font-medium text-ink-2">
                      {resolutionTag(t.width, t.height)} {t.videoCodec?.toUpperCase()}
                    </span>
                  )}
                  {t.sizeBytes > 0 && <span className="text-ink-3">· {formatBytes(t.sizeBytes)}</span>}
                </div>
              </div>
              {onClose && (
                <button
                  type="button"
                  onClick={onClose}
                  className="rounded p-1 text-ink-3 hover:bg-surface-2 hover:text-ink cursor-pointer"
                  title="Close inspector (Esc)"
                >
                  <X className="h-4 w-4" />
                </button>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
              {tab !== "nfo" && <Button size="xs" variant="primary" onClick={() => setTab("nfo")}>
                {dirty ? "Resume draft" : "Edit metadata"}
              </Button>}
              <Button size="xs" aria-expanded={moreActions} onClick={() => {
                setMoreActions(!moreActions);
                setSearchOpen(false);
                setShowRescrape(false);
              }}>More actions</Button>
              {moreActions && <div className="flex w-full flex-wrap gap-1.5">
              {dirty && <p className="w-full text-xs text-warn">Save or revert your draft before changing this title.</p>}
              <Button disabled={dirty || saving}
                size="xs"
                variant="secondary"
                onClick={() => {
                  const opening = !showRescrape;
                  setShowRescrape(opening);
                  setSearchOpen(false);
                  if (opening) {
                    void loadRescrapePreview();
                  } else {
                    setRescrapePreview(null);
                    setPreviewError("");
                  }
                }}
              >
                <Sparkles className="h-3 w-3 text-accent" />
                Refresh from TMDb
              </Button>
              <Button disabled={dirty || saving}
                size="xs"
                variant="secondary"
                onClick={() => {
                  setSearchOpen((v) => !v);
                  setShowRescrape(false);
                }}
              >
                <Search className="h-3 w-3" />
                Change match
              </Button>
              <Button disabled={dirty || saving} size="xs" variant="secondary" onClick={() => onSendToRenamer([t.id])}>
                Rename
              </Button>
              <Button disabled={dirty || saving}
                size="xs"
                variant="ghost"
                onClick={() => {
                  setDeletePermanent(false);
                  setDeleteOpen(true);
                }}
                title="Delete from library…"
                className="text-ink-3 hover:text-danger hover:bg-danger/10"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
              </div>}
              {(tmdbLink || imdbLink) && (
                <div className="ml-auto flex items-center gap-2 text-[12.5px] text-ink-3">
                  {tmdbLink && (
                    <a
                      href={tmdbLink}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-0.5 hover:text-ink transition-colors"
                    >
                      TMDb <ExternalLink className="h-2.5 w-2.5" />
                    </a>
                  )}
                  {imdbLink && (
                    <a
                      href={imdbLink}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-0.5 hover:text-ink transition-colors"
                    >
                      IMDb <ExternalLink className="h-2.5 w-2.5" />
                    </a>
                  )}
                </div>
              )}
            </div>
          </div>
        </div>

        {/* Inline selective re-scrape drawer with live diff preview */}
        {showRescrape && (
          <div className="border-t border-line bg-surface flex flex-col">
            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2">
              <details className="w-full text-xs text-ink-2">
                <summary>Fine-tune fields · {Object.entries(sections).filter(([key, enabled]) => enabled && (key !== "episodes" || t.kind === "tv")).map(([key]) => key === "ids" ? "IDs" : key).join(", ") || "none selected"}</summary>
                <div className="flex flex-wrap gap-3">
                {(t.kind === "tv"
                  ? (["metadata", "episodes", "cast", "ratings", "ids"] as const)
                  : (["metadata", "cast", "ratings", "ids"] as const)
                ).map((sec) => (
                  <label key={sec} className="inline-flex items-center gap-1.5 cursor-pointer text-ink">
                    <input
                      type="checkbox"
                      checked={Boolean(sections[sec])}
                      onChange={(e) => {
                        const next = { ...sections, [sec]: e.target.checked };
                        setSections(next);
                        try { localStorage.setItem("studio.refreshFields", JSON.stringify(next)); } catch { /* Session only. */ }
                        void loadRescrapePreview(next);
                      }}
                      className="accent-accent rounded"
                    />
                    <span className="capitalize">{sec}</span>
                  </label>
                ))}
                </div>
              </details>
              <div className="flex items-center gap-1.5">
                <Button
                  size="xs"
                  variant="ghost"
                  loading={previewingRescrape}
                  onClick={() => void loadRescrapePreview()}
                  title="Refresh preview"
                >
                  <Eye className="h-3 w-3" />
                  Preview
                </Button>
                <Button
                  size="xs"
                  variant="primary"
                  loading={rescraping}
                  disabled={dirty || previewingRescrape || !rescrapePreview?.totalChanges}
                  onClick={() => void runRescrape()}
                >
                  {rescrapePreview
                    ? rescrapePreview.totalChanges > 0
                      ? `Apply ${rescrapePreview.totalChanges} change${rescrapePreview.totalChanges === 1 ? "" : "s"}`
                      : "Up to date"
                    : "Apply"}
                </Button>
                <Button
                  size="xs"
                  variant="ghost"
                  onClick={() => {
                    setShowRescrape(false);
                    setRescrapePreview(null);
                    setPreviewError("");
                  }}
                >
                  Cancel
                </Button>
              </div>
            </div>

            {/* Diff preview panel */}
            <div className="border-t border-line bg-panel px-3.5 py-2.5 text-xs">
              {previewingRescrape ? (
                <div className="flex items-center gap-2 text-ink-3 py-1">
                  <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />
                  Comparing saved metadata with TMDb…
                </div>
              ) : previewError ? (
                <div className="flex items-center gap-2 text-danger py-1">
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                  <span>{previewError}</span>
                </div>
              ) : !rescrapePreview ? (
                <div className="text-ink-3 py-1">Select at least one section above to preview changes.</div>
              ) : rescrapePreview.totalChanges === 0 ? (
                <div className="flex items-center gap-2 text-ok py-1">
                  <Check className="h-3.5 w-3.5 shrink-0" />
                  <span>
                    Already matches TMDb #{rescrapePreview.tmdbId} ({rescrapePreview.matchedTitle}
                    {rescrapePreview.matchedYear ? ` · ${rescrapePreview.matchedYear}` : ""}) — no changes needed.
                  </span>
                </div>
              ) : (
                <div className="flex flex-col gap-2">
                  <div className="flex flex-wrap items-center justify-between gap-2 text-[11.5px] text-ink-3">
                    <span>
                      Matched{" "}
                      <strong className="font-semibold text-ink">
                        {rescrapePreview.matchedTitle}
                        {rescrapePreview.matchedYear ? ` (${rescrapePreview.matchedYear})` : ""}
                      </strong>{" "}
                      <span className="font-mono">TMDb #{rescrapePreview.tmdbId}</span>
                    </span>
                    <span className="tabular-nums">
                      {rescrapePreview.totalChanges} field{rescrapePreview.totalChanges === 1 ? "" : "s"} will change
                      {rescrapePreview.unchangedEpisodes
                        ? ` · ${rescrapePreview.unchangedEpisodes} ep${rescrapePreview.unchangedEpisodes === 1 ? "" : "s"} unchanged`
                        : ""}
                    </span>
                  </div>

                  <div className="max-h-60 overflow-y-auto rounded-md border border-line bg-surface divide-y divide-line/60">
                    {(rescrapePreview.showChanges || []).map((ch, idx) => (
                      <div key={`show-${idx}`} className="px-2.5 py-1.5 flex flex-col gap-0.5">
                        <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-ink-3">
                          <span>{ch.field}</span>
                          {ch.action === "add" || ch.action === "create" ? (
                            <span className="rounded bg-ok/12 px-1 text-[10px] text-ok">{ch.action}</span>
                          ) : null}
                        </div>
                        <div className="flex items-baseline gap-1.5 text-[12px] min-w-0">
                          {ch.before ? (
                            <>
                              <span className="text-ink-3 line-clamp-2 break-words">{ch.before}</span>
                              <ArrowRight className="h-3 w-3 shrink-0 text-ink-3 self-center" />
                            </>
                          ) : null}
                          <span className="text-ok line-clamp-2 break-words">{ch.after}</span>
                        </div>
                      </div>
                    ))}

                    {(rescrapePreview.episodeChanges || []).map((ep) => (
                      <div key={`ep-${ep.season}-${ep.episode}`} className="px-2.5 py-1.5 flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-mono text-[11.5px] font-semibold text-ink">
                            S{String(ep.season).padStart(2, "0")}E{String(ep.episode).padStart(2, "0")}
                          </span>
                          <span className="truncate font-mono text-[11px] text-ink-3">{ep.file}</span>
                          {ep.newNfo && (
                            <span className="shrink-0 rounded bg-ok/12 px-1.5 py-0 text-[10.5px] font-semibold text-ok">
                              New NFO
                            </span>
                          )}
                        </div>
                        <div className="flex flex-col gap-0.5 pl-2 border-l border-line">
                          {(ep.changes || []).map((ch, cidx) => (
                            <div key={cidx} className="flex flex-wrap items-baseline gap-1.5 text-[12px]">
                              <span className="text-[11px] font-medium uppercase text-ink-3 shrink-0">{ch.field}:</span>
                              {ch.before ? (
                                <>
                                  <span className="text-ink-3 truncate max-w-[200px]" title={ch.before}>
                                    {ch.before}
                                  </span>
                                  <ArrowRight className="h-3 w-3 shrink-0 text-ink-3 self-center" />
                                </>
                              ) : null}
                              <span className="text-ok line-clamp-1 break-words" title={ch.after}>
                                {ch.after}
                              </span>
                            </div>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          </div>
        )}

        {/* Inline TMDb Identify search drawer */}
        {searchOpen && (
          <div className="border-t border-line bg-surface px-3.5 py-2.5 flex flex-col gap-2">
            <form onSubmit={searchTMDb} className="flex items-center gap-2">
              <input
                type="text"
                value={searchQ}
                onChange={(e) => setSearchQ(e.target.value)}
                placeholder="Search TMDb by title or ID…"
                className="h-7 flex-1 rounded-md border border-line-strong bg-panel px-2.5 text-xs text-ink outline-none focus:border-accent"
              />
              <Button type="submit" size="xs" variant="primary" loading={searching}>
                Search
              </Button>
              <Button size="xs" variant="ghost" onClick={() => setSearchOpen(false)}>
                Close
              </Button>
            </form>
            {searchResults.length > 0 && (
              <div className="max-h-52 overflow-y-auto divide-y divide-line rounded-md border border-line bg-panel">
                {searchResults.map((c) => (
                  <button
                    key={`${c.kind}:${c.id}`}
                    type="button"
                    disabled={rescraping}
                    onClick={() => { if (window.confirm("Change the match and replace existing metadata with this title?")) void runRescrape(c.id); }}
                    className="flex w-full items-center gap-2.5 px-2.5 py-2 text-left hover:bg-surface-2 transition-colors cursor-pointer"
                  >
                    <div className="h-10 w-7 shrink-0 overflow-hidden rounded bg-surface">
                      {c.poster && <img src={tmdbPosterUrl(c.poster, "w92")} alt="" className="h-full w-full object-cover" />}
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-xs font-medium text-ink">
                        {c.title} {c.year ? <span className="text-ink-3">({c.year})</span> : null}
                      </div>
                      <div className="truncate text-[12.5px] text-ink-3">{c.overview || `TMDb #${c.id}`}</div>
                    </div>
                    <span className="text-[11.5px] font-mono text-ink-3 shrink-0">#{c.id}</span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}

        {/* Inspector tabs */}
        {detail.exportState && detail.exportState !== "synced" && tab !== "nfo" && (
          <button className="w-full px-4 py-2 text-left text-xs text-warn" onClick={() => setTab("nfo")}>
            {detail.exportState === "conflict" ? "NFO conflict · Review changes" : detail.exportState === "paused" ? "NFO exports paused" : detail.exportError ? "NFO export will retry · Details" : "NFO export pending"}
          </button>
        )}
        <div className="flex items-center gap-1 overflow-x-auto whitespace-nowrap border-t border-line px-3 pt-1">
          {(
            [
              ["overview", "Overview"],
              ["nfo", dirty ? "Metadata •" : "Metadata"],
              ["artwork", "Artwork"],
              ["files", t.kind === "tv" ? `Episodes (${t.episodeCount || 0})` : `Files (${files.length})`],
            ] as Array<[InspectorTab, string]>
          ).map(([k, label]) => (
            <button
              key={k}
              type="button"
              onClick={() => setTab(k)}
              className={cx(
                "px-2.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer",
                tab === k
                  ? "border-accent text-ink"
                  : "border-transparent text-ink-3 hover:text-ink-2",
              )}
            >
              {label}
            </button>
          ))}
        </div>
      </div>

      {/* Inspector body */}
      <div className="flex-1 overflow-y-auto p-4">
        {tab === "overview" && (
          <div className="flex flex-col gap-4">
            {/* Missing notice */}
            {missingCount > 0 && (
              <div className="flex items-center justify-between gap-2 rounded-lg border border-warn/35 bg-warn/10 px-3 py-2 text-xs">
                <span className="text-warn">Missing: {formatMissingSummary(detail.missing)}</span>
                <Button size="xs" variant="primary" onClick={() => onFillOne(t.id)}>
                  Fill missing
                </Button>
              </div>
            )}

            {/* Artwork previews: Backdrop & Clearlogo (Poster is already in the header) */}
            <section className="flex flex-col gap-2">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
                  Artwork
                </span>
                <span className="font-mono text-[11.5px] text-ink-3 truncate max-w-[260px]" title={t.dir}>
                  {t.relDir}
                </span>
              </div>

              <div className="grid grid-cols-2 gap-2">
                <button
                  type="button"
                  onClick={() => openArt("fanart")}
                  className="group flex flex-col overflow-hidden rounded-lg border border-line bg-surface text-left hover:border-accent/60 transition-colors cursor-pointer"
                >
                  <div className="relative aspect-[16/9] w-full bg-surface-2 flex items-center justify-center overflow-hidden">
                    {backdropSrc ? (
                      <img src={backdropSrc} alt="" className="h-full w-full object-cover" />
                    ) : (
                      <ImageIcon className="h-5 w-5 text-ink-3/40" />
                    )}
                  </div>
                  <div className="flex items-center justify-between gap-2 px-2.5 py-1.5 border-t border-line">
                    <span className="text-[12.5px] font-medium text-ink">Backdrop</span>
                    <span className="truncate font-mono text-[11.5px] text-ink-3">
                      {detail.assets.fanart?.present
                        ? formatBytes(detail.assets.fanart.size)
                        : detail.unavailable.fanart ? "Unavailable" : "Missing"}
                    </span>
                  </div>
                </button>

                <button
                  type="button"
                  disabled={t.flat}
                  onClick={() => openArt("logo")}
                  className="group flex flex-col overflow-hidden rounded-lg border border-line bg-surface text-left hover:border-accent/60 transition-colors cursor-pointer disabled:opacity-50"
                >
                  <div className="relative aspect-[16/9] w-full checkerboard p-3 flex items-center justify-center overflow-hidden">
                    {logoSrc ? (
                      <img src={logoSrc} alt="" className="max-h-full max-w-full object-contain" />
                    ) : (
                      <ImageIcon className="h-5 w-5 text-ink-3/40" />
                    )}
                  </div>
                  <div className="flex items-center justify-between gap-2 px-2.5 py-1.5 border-t border-line">
                    <span className="text-[12.5px] font-medium text-ink">Clearlogo</span>
                    <span className="truncate font-mono text-[11.5px] text-ink-3">
                      {t.flat
                        ? "N/A"
                        : detail.assets.logo?.present
                          ? formatBytes(detail.assets.logo.size)
                          : detail.unavailable.logo ? "Unavailable" : "Missing"}
                    </span>
                  </div>
                </button>
              </div>
            </section>

            {/* Unified Assets & Metadata Status List */}
            <section className="flex flex-col gap-2">
              <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
                Local Assets
              </span>
              <div className="rounded-lg border border-line bg-surface divide-y divide-line text-xs">
                <button
                  type="button"
                  onClick={() => openArt("poster")}
                  className="flex w-full items-center justify-between gap-3 px-3 py-2 text-left hover:bg-surface-2/60 transition-colors cursor-pointer"
                >
                  <span className="flex items-center gap-2 min-w-0">
                    <span className={cx("h-2 w-2 shrink-0 rounded-full", detail.assets.poster?.present ? "bg-ok" : "bg-warn")} />
                    <span className="font-medium text-ink">Poster</span>
                  </span>
                  <span className="truncate font-mono text-[12.5px] text-ink-3">
                    {detail.assets.poster?.present
                      ? `${detail.assets.poster.file} · ${formatBytes(detail.assets.poster.size)}`
                      : detail.unavailable.poster ? "Unavailable online" : "Missing"}
                  </span>
                </button>

                <button
                  type="button"
                  onClick={() => setTab("nfo")}
                  className="flex w-full items-center justify-between gap-3 px-3 py-2 text-left hover:bg-surface-2/60 transition-colors cursor-pointer"
                >
                  <span className="flex items-center gap-2 min-w-0">
                    <span className={cx("h-2 w-2 shrink-0 rounded-full", detail.hasNfo ? "bg-ok" : "bg-warn")} />
                    <span className="font-medium text-ink">NFO file</span>
                  </span>
                  <span className="truncate text-[12.5px] text-ink-3">
                    {detail.exportState === "conflict" ? "Review conflict" : detail.exportState === "paused" ? "Export paused" : detail.exportState === "pending" ? "Pending" : detail.hasNfo ? "Present · Edit metadata →" : "Missing"}
                  </span>
                </button>

                <div className="flex items-center justify-between gap-3 px-3 py-2">
                  <span className="flex items-center gap-2 min-w-0">
                    <span className={cx("h-2 w-2 shrink-0 rounded-full", (detail.missing.actors || 0) === 0 ? "bg-ok" : "bg-warn")} />
                    <span className="font-medium text-ink">Actor Portraits</span>
                  </span>
                  <span className="flex items-center gap-2 shrink-0">
                    {(() => {
                      const list = detail.nfo.actors || [];
                      const local = list.filter((a) => a.hasLocal).length;
                      return (
                        <>
                          <span className="font-mono text-[12.5px] text-ink-3 tabular-nums">
                            {list.length > 0 ? `${local}/${list.length}` : "None"}
                          </span>
                          {list.length > local && (
                            <Button
                              size="xs"
                              variant="secondary"
                              loading={fetchingActors}
                              onClick={() => void fetchTitleActors()}
                              title="Search TMDb credits and Wikidata/Wikimedia Commons for missing portraits"
                            >
                              <Download className="h-3 w-3" />
                              Find photos
                            </Button>
                          )}
                        </>
                      );
                    })()}
                  </span>
                </div>

                {t.kind === "movie" && !t.flat && (
                  <div className="flex items-center justify-between gap-3 px-3 py-2">
                    <span className="flex items-center gap-2 min-w-0">
                      <span
                        className={cx(
                          "h-2 w-2 shrink-0 rounded-full",
                          detail.assets.trailer?.present ? "bg-ok" : detail.unavailable.trailer ? "bg-ink-3/40" : "bg-warn",
                        )}
                      />
                      <span className="font-medium text-ink">Trailer</span>
                    </span>
                    <span className="flex items-center gap-2 shrink-0">
                      <span className="font-mono text-[12.5px] text-ink-3">
                        {detail.assets.trailer?.present
                          ? `${detail.assets.trailer.file} · ${formatBytes(detail.assets.trailer.size)}`
                          : detail.unavailable.trailer ? "Unavailable" : "Missing"}
                      </span>
                      {detail.assets.trailer?.present ? (
                        <a
                          href={`/watch/${encodeURIComponent(t.itemId)}/trailer`}
                          target="_blank"
                          rel="noreferrer"
                          className="inline-flex items-center gap-1 rounded border border-line-strong bg-panel px-2 py-0.5 text-[12.5px] font-medium text-ink hover:border-accent"
                        >
                          <Play className="h-2.5 w-2.5 text-accent" />
                          Watch
                        </a>
                      ) : (
                        <Button size="xs" variant="secondary" onClick={() => onFillOne(t.id, ["trailer"])}>
                          <Download className="h-3 w-3" />
                          Fetch
                        </Button>
                      )}
                    </span>
                  </div>
                )}

                {t.kind === "tv" && (
                  <div className="flex items-center justify-between gap-3 px-3 py-2">
                    <span className="flex items-center gap-2 min-w-0">
                      <span
                        className={cx(
                          "h-2 w-2 shrink-0 rounded-full",
                          detail.assets.theme?.present ? "bg-ok" : detail.unavailable.theme ? "bg-ink-3/40" : "bg-warn",
                        )}
                      />
                      <span className="font-medium text-ink flex items-center gap-1.5">
                        <Music className="h-3 w-3 text-ink-3" /> Theme Music
                      </span>
                    </span>
                    <span className="flex items-center gap-2 shrink-0">
                      <span className="font-mono text-[12.5px] text-ink-3">
                        {detail.assets.theme?.present
                          ? formatBytes(detail.assets.theme.size)
                          : detail.unavailable.theme ? "Unavailable" : "Missing"}
                      </span>
                      {detail.assets.theme?.present ? (
                        <button
                          type="button"
                          onClick={toggleTheme}
                          title={themePlaying ? "Pause theme" : "Preview theme.mp3"}
                          className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-accent text-accent-ink hover:bg-accent-hover cursor-pointer"
                        >
                          {themePlaying ? <Pause className="h-3 w-3" /> : <Play className="h-3 w-3 ml-0.5" />}
                        </button>
                      ) : (
                        <Button size="xs" variant="secondary" onClick={() => onFillOne(t.id, ["theme"])}>
                          <Download className="h-3 w-3" />
                          Fetch
                        </Button>
                      )}
                    </span>
                  </div>
                )}

                {t.kind === "tv" && (
                  <button
                    type="button"
                    onClick={() => setTab("files")}
                    className="flex w-full items-center justify-between gap-3 px-3 py-2 text-left hover:bg-surface-2/60 transition-colors cursor-pointer"
                  >
                    <span className="flex items-center gap-2 min-w-0">
                      <span
                        className={cx(
                          "h-2 w-2 shrink-0 rounded-full",
                          (detail.missing.seasons || 0) === 0 && (detail.missing.stills || 0) === 0 ? "bg-ok" : "bg-warn",
                        )}
                      />
                      <span className="font-medium text-ink">Seasons &amp; Episodes</span>
                    </span>
                    <span className="font-mono text-[12.5px] text-ink-3 tabular-nums">
                      {(() => {
                        const sp = seasons.filter((s) => s.hasPoster).length;
                        const eps = seasons.flatMap((s) => s.episodes || []);
                        const st = eps.filter((e) => e.hasThumb).length;
                        return `${sp}/${seasons.length} seasons · ${st}/${eps.length} stills`;
                      })()}
                    </span>
                  </button>
                )}
              </div>
            </section>

            {/* Unified Details card: Ratings, Synopsis, Genres */}
            {((detail.nfo.ratings?.length || 0) > 0 || detail.nfo.tagline || detail.nfo.plot || (detail.nfo.genres?.length || 0) > 0) && (
              <section className="flex flex-col gap-2">
                <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
                  Details
                </span>
                <div className="rounded-lg border border-line bg-surface divide-y divide-line">
                  {(detail.nfo.ratings?.length || 0) > 0 && (
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2 tabular-nums">
                      {detail.nfo.ratings!.map((r, i) => (
                        <div key={`${r.name}-${i}`} className="flex items-baseline gap-1.5">
                          <span className="text-[11.5px] font-semibold uppercase tracking-wide text-ink-3">{r.name}</span>
                          <span className="text-xs font-semibold text-ink">
                            {r.max === 100 ? `${Math.round(r.value)}%` : r.value.toFixed(1)}
                          </span>
                          {(r.votes || 0) > 0 && (
                            <span className="text-[11.5px] text-ink-3">({(r.votes || 0).toLocaleString()})</span>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                  {(detail.nfo.tagline || detail.nfo.plot || (detail.nfo.genres?.length || 0) > 0) && (
                    <div className="p-3">
                      {detail.nfo.tagline && (
                        <p className="mb-1 text-xs italic text-ink-2">“{detail.nfo.tagline}”</p>
                      )}
                      {detail.nfo.plot && (
                        <p className="text-xs leading-relaxed text-ink-2">{detail.nfo.plot}</p>
                      )}
                      {(detail.nfo.genres?.length || 0) > 0 && (
                        <div className="mt-2.5 flex flex-wrap gap-1">
                          {detail.nfo.genres.map((g) => (
                            <span
                              key={g}
                              className="rounded border border-line bg-panel px-1.5 py-0.5 text-[11.5px] text-ink-2"
                            >
                              {g}
                            </span>
                          ))}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              </section>
            )}

            {/* Cast list */}
            {(detail.nfo.actors?.length || 0) > 0 && (
              <section className="flex flex-col gap-2">
                <div className="flex items-center justify-between">
                  <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3 flex items-center gap-1.5">
                    <Users className="h-3 w-3" />
                    Cast ({detail.nfo.actors!.length})
                  </span>
                  <span className="text-[11.5px] text-ink-3">Click Set to upload or paste a portrait</span>
                </div>
                <input
                  ref={actorFileRef}
                  type="file"
                  accept="image/jpeg,image/png,image/webp"
                  className="hidden"
                  onChange={(e) => {
                    const f = e.target.files?.[0];
                    if (f && editingActor) void saveActorByFile(editingActor, f);
                  }}
                />
                <div className="rounded-lg border border-line bg-surface divide-y divide-line max-h-72 overflow-y-auto">
                  {detail.nfo.actors!.slice(0, 40).map((a, i) => {
                    const isEditing = editingActor === a.name;
                    const imgSrc = a.hasLocal
                      ? q("/api/actors/image", {
                          name: a.name,
                          itemId: t.itemId || undefined,
                          v: actorBust || undefined,
                        })
                      : "";
                    return (
                      <div key={`${a.name}-${i}`} className="flex flex-col">
                        <div className="group flex items-center justify-between gap-2 px-3 py-1.5 text-xs">
                          <span className="flex items-center gap-2 min-w-0">
                            {imgSrc ? (
                              <img
                                src={imgSrc}
                                alt=""
                                loading="lazy"
                                className="h-6 w-6 shrink-0 rounded-full object-cover border border-line"
                              />
                            ) : (
                              <span
                                title={a.thumb ? "Portrait URL in NFO (not downloaded)" : "No portrait"}
                                className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-surface-2 text-[11.5px] font-medium text-ink-3 border border-line"
                              >
                                {a.name.slice(0, 1).toUpperCase()}
                              </span>
                            )}
                            <span className="min-w-0">
                              <span className="block truncate font-medium text-ink leading-tight">{a.name}</span>
                              {a.role && <span className="block truncate text-[11.5px] text-ink-3 leading-tight">{a.role}</span>}
                            </span>
                          </span>
                          <button
                            type="button"
                            onClick={() => {
                              setEditingActor(isEditing ? null : a.name);
                              setActorUrlInput("");
                            }}
                            className={cx(
                              "shrink-0 rounded border px-1.5 py-0.5 text-[11.5px] transition-colors cursor-pointer",
                              isEditing
                                ? "border-accent bg-accent-soft text-accent"
                                : "border-line text-ink-3 opacity-0 group-hover:opacity-100 focus:opacity-100 hover:border-line-strong hover:text-ink",
                            )}
                          >
                            {isEditing ? "Cancel" : a.hasLocal ? "Change" : "Set"}
                          </button>
                        </div>
                        {isEditing && (
                          <div className="flex flex-wrap items-center gap-1.5 border-t border-line bg-panel px-3 py-2">
                            <input
                              type="url"
                              value={actorUrlInput}
                              onChange={(e) => setActorUrlInput(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === "Enter") {
                                  e.preventDefault();
                                  void saveActorByUrl(a.name);
                                }
                              }}
                              placeholder="Paste image URL (https://…)"
                              className="h-6 flex-1 min-w-[160px] rounded border border-line-strong bg-surface px-2 text-[12.5px] text-ink outline-none focus:border-accent"
                            />
                            <Button
                              size="xs"
                              variant="primary"
                              loading={savingActor}
                              disabled={!actorUrlInput.trim()}
                              onClick={() => void saveActorByUrl(a.name)}
                            >
                              Save URL
                            </Button>
                            <Button
                              size="xs"
                              variant="secondary"
                              disabled={savingActor}
                              onClick={() => actorFileRef.current?.click()}
                            >
                              <Upload className="h-3 w-3" />
                              Upload
                            </Button>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              </section>
            )}
          </div>
        )}

        {tab === "nfo" && (
          <div className="flex flex-col gap-3">
            <div className="sticky top-0 z-10 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-line bg-surface px-3 py-2">
              <div className="min-w-0">
                <div className="text-xs font-medium text-ink flex items-center gap-1.5">
                  <FileCode2 className="h-3.5 w-3.5 text-accent" />
                  {dirty ? "Unsaved changes" : "Saved in popcornd"}
                </div>
                <div className="truncate font-mono text-[11.5px] text-ink-3" title={detail.nfoPath}>
                  {detail.nfoPath}
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                {dirty && !stale && (
                  <Button
                    size="xs"
                    variant="ghost"
                    onClick={() => {
                      syncFormState(detail.nfo);
                    }}
                  >
                    Revert
                  </Button>
                )}
                {detail.exportState === "conflict" && <Button size="xs" disabled={dirty || saving} onClick={() => void reviewExport()}>Review NFO conflict</Button>}
                {detail.exportState === "paused" && <span role="status">Saved in popcornd. NFO exports paused.</span>}
                {detail.exportState === "pending" && <span role="status">{detail.exportError ? "NFO export will retry" : "NFO export pending"}</span>}
                <Button size="sm" variant="primary" loading={saving} disabled={stale || rescraping || (!dirty && detail.hasNfo)} onClick={saveNFO}>
                  <Save className="h-3.5 w-3.5" />
                  Save metadata
                </Button>
              </div>
            </div>

            {stale && <div role="alert" className="space-y-2 rounded-md border border-warn/40 p-3 text-xs text-warn">
              <p>This title changed elsewhere. Your draft is still here. Copy any edits you want to keep before reloading.</p>
              <Button size="xs" onClick={async () => {
                if (!window.confirm("Discard your draft and load the latest metadata?")) return;
                setSaving(true);
                try {
                  const next = await api<StudioTitleDetail>(q("/api/v1/studio/title", { id: titleId }));
                  cachePutDetail(titleId, next);
                  setDetail(next);
                  syncFormState(next.nfo);
                } catch (e) {
                  toast((e as Error).message, "error");
                } finally { setSaving(false); }
              }} disabled={saving}>Discard draft and reload</Button>
            </div>}
            {detail.exportError && <p role="status" className="break-words text-xs text-warn">{detail.exportError}</p>}
            {review && (
              <section className="rounded-lg border border-line bg-surface p-3 text-xs">
                <p role="alert">Export paused for {review.label}. Choose which version to keep. This replaces the other version.</p>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 mt-2">
                  {(["saved", "disk"] as const).map(choice => (
                    <div key={choice} className="min-w-0">
                      <strong>{choice === "saved" ? "Saved in popcornd" : "On disk"}</strong>
                      <pre className="max-h-64 overflow-auto my-2">{review[choice] || "File missing"}</pre>
                      <Button size="xs" disabled={dirty || saving || !review[choice]} onClick={() => void reviewExport(choice)}>
                        {choice === "saved" ? "Replace file with saved version" : "Import file into database"}
                      </Button>
                    </div>
                  ))}
                </div>
              </section>
            )}
            <fieldset disabled={saving || rescraping} className="flex min-w-0 flex-col gap-3">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <Field label="Title">
                <input
                  value={form.title}
                  onChange={(e) => updateField("title", e.target.value)}
                  className={inputCls}
                />
              </Field>
              <Field label="Original Title">
                <input
                  value={form.originalTitle}
                  onChange={(e) => updateField("originalTitle", e.target.value)}
                  className={inputCls}
                />
              </Field>
              <Field label="Sort Title">
                <input
                  value={form.sortTitle}
                  onChange={(e) => updateField("sortTitle", e.target.value)}
                  placeholder="Optional sort override"
                  className={inputCls}
                />
              </Field>
              <div className="grid grid-cols-3 gap-2">
                <Field label="Year">
                  <input
                    type="number"
                    value={form.year || ""}
                    onChange={(e) => updateField("year", Number(e.target.value) || 0)}
                    className={inputCls}
                  />
                </Field>
                <Field label="Runtime (m)">
                  <input
                    type="number"
                    value={form.runtime || ""}
                    onChange={(e) => updateField("runtime", Number(e.target.value) || 0)}
                    className={inputCls}
                  />
                </Field>
                <Field label="Rating / FSK">
                  <input
                    value={form.officialRating}
                    onChange={(e) => updateField("officialRating", e.target.value)}
                    placeholder="FSK 12"
                    className={inputCls}
                  />
                </Field>
              </div>
              <Field label="Premiered">
                <input
                  value={form.premiered}
                  onChange={(e) => updateField("premiered", e.target.value)}
                  placeholder="YYYY-MM-DD"
                  className={inputCls}
                />
              </Field>
              {t.kind === "movie" ? (
                <Field label="Collection / Set">
                  <input
                    value={form.set}
                    onChange={(e) => updateField("set", e.target.value)}
                    placeholder="e.g. The Matrix Collection"
                    className={inputCls}
                  />
                </Field>
              ) : (
                <Field label="Status">
                  <input
                    value={form.status || ""}
                    onChange={(e) => updateField("status", e.target.value)}
                    placeholder="Ended / Returning Series"
                    className={inputCls}
                  />
                </Field>
              )}
            </div>

            <Field label="Tagline">
              <input
                value={form.tagline}
                onChange={(e) => updateField("tagline", e.target.value)}
                className={inputCls}
              />
            </Field>

            <Field label="Plot">
              <textarea
                rows={6}
                value={form.plot}
                onChange={(e) => updateField("plot", e.target.value)}
                className={textareaCls}
              />
            </Field>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <Field label="Genres (comma-separated)">
                <input
                  value={csvDraft.genres}
                  onChange={(e) => updateCsv("genres", e.target.value)}
                  onBlur={() => commitCsv("genres")}
                  className={inputCls}
                />
              </Field>
              <Field label="Studios / Networks">
                <input
                  value={csvDraft.studios}
                  onChange={(e) => updateCsv("studios", e.target.value)}
                  onBlur={() => commitCsv("studios")}
                  className={inputCls}
                />
              </Field>
              <Field label="Countries">
                <input
                  value={csvDraft.countries}
                  onChange={(e) => updateCsv("countries", e.target.value)}
                  onBlur={() => commitCsv("countries")}
                  className={inputCls}
                />
              </Field>
              {t.kind === "movie" && (
                <>
                  <Field label="Directors">
                    <input
                      value={csvDraft.directors}
                      onChange={(e) => updateCsv("directors", e.target.value)}
                      onBlur={() => commitCsv("directors")}
                      className={inputCls}
                    />
                  </Field>
                  <Field label="Writers">
                    <input
                      value={csvDraft.writers}
                      onChange={(e) => updateCsv("writers", e.target.value)}
                      onBlur={() => commitCsv("writers")}
                      className={inputCls}
                    />
                  </Field>
                </>
              )}
            </div>

            <details className="border-t border-line pt-3 text-xs text-ink-2">
              <summary>Provider identifiers</summary>
              <div className="grid grid-cols-3 gap-2.5">
              <Field label="TMDb ID">
                <input
                  value={form.tmdbId}
                  onChange={(e) => updateField("tmdbId", e.target.value)}
                  className={cx(inputCls, "font-mono")}
                />
              </Field>
              <Field label="IMDb ID">
                <input
                  value={form.imdbId}
                  onChange={(e) => updateField("imdbId", e.target.value)}
                  placeholder="tt..."
                  className={cx(inputCls, "font-mono")}
                />
              </Field>
              {t.kind === "tv" && (
                <Field label="TVDb ID">
                  <input
                    value={form.tvdbId || ""}
                    onChange={(e) => updateField("tvdbId", e.target.value)}
                    className={cx(inputCls, "font-mono")}
                  />
                </Field>
              )}
              </div>
            </details>
            </fieldset>
          </div>
        )}

        {tab === "artwork" && (
          <ArtworkPicker
            detail={detail}
            initialKind={artKind}
            initialSeason={artSeason}
            onApplied={() => {
              void load(true);
              onMutated();
            }}
          />
        )}

        {tab === "files" && (
          <div className="flex flex-col gap-4">
            {t.kind === "movie" && t.itemId > 0 && (
              <SubtitleRepair key={t.itemId} itemId={t.itemId} onChanged={() => void load(true)} />
            )}
            {t.kind === "tv" && seasons.length > 0 && (
              <div className="flex flex-col gap-2">
                <div className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3">
                  Seasons & Episodes
                </div>
                {episode && <EpisodeDetails key={episode.id} show={t.title} episode={episode}
                  onClose={() => setEpisode(null)}
                  onSaved={() => { setEpisode(null); void load(true); onMutated(); }} />}
                {seasons.map((sec) => {
                  const open = Boolean(openSeasons[sec.number]);
                  const secEps = sec.episodes || [];
                  return (
                    <div key={sec.number} className="overflow-hidden rounded-lg border border-line bg-surface">
                      <div className="flex flex-wrap items-center gap-2 px-2.5 py-2 hover:bg-surface-2">
                        <button
                          type="button"
                          onClick={() => setOpenSeasons((p) => ({ ...p, [sec.number]: !p[sec.number] }))}
                          className="flex min-w-0 flex-auto flex-wrap items-center gap-2 text-left cursor-pointer"
                        >
                          {open ? (
                            <ChevronDown className="h-3.5 w-3.5 text-ink-3" />
                          ) : (
                            <ChevronRight className="h-3.5 w-3.5 text-ink-3" />
                          )}
                          <span className="text-xs font-semibold text-ink">
                            {sec.number === 0 ? "Specials" : `Season ${sec.number}`}
                          </span>
                          <span className="text-[12.5px] text-ink-3 tabular-nums">
                            {secEps.length} ep · {sec.folder || "root"}
                          </span>
                        </button>
                        <Button size="xs" disabled={scanDisabled || dirty || saving}
                          title={sec.folder ? "Check this season for new and changed files" : "Check the indexed files for this season"}
                          onClick={() => onRescanSeason(t.id, sec.number)}>
                          <RefreshCw size={12} /> Rescan season
                        </Button>
                        <button
                          type="button"
                          onClick={() => openArt("season", sec.number)}
                          className="inline-flex items-center gap-1 rounded border border-line-strong bg-panel px-2 py-0.5 text-[11.5px] text-ink-2 hover:text-ink cursor-pointer"
                        >
                          <ImageIcon className="h-2.5 w-2.5" />
                          {sec.hasPoster ? "Change poster" : "Pick poster"}
                        </button>
                      </div>
                      {open && (
                        <div className="divide-y divide-line border-t border-line bg-panel">
                          {secEps.map((ep) => (
                            <div key={ep.id} className="flex flex-wrap items-center gap-2 px-3 py-2 text-xs">
                              <span className="w-14 shrink-0 font-mono text-[12.5px] text-ink-3">
                                S{String(ep.season).padStart(2, "0")}E{String(ep.episode).padStart(2, "0")}
                              </span>
                              <div className="min-w-0 flex-1 basis-36">
                                <button type="button" className="block w-full truncate text-left font-medium text-accent hover:underline cursor-pointer"
                                  disabled={dirty || saving} onClick={() => setEpisode(ep)}>{ep.title || ep.file}</button>
                                {ep.exportState === "paused" && <span>NFO exports paused</span>}
                                {ep.exportState === "pending" && <span role="status">{ep.exportError ? "NFO export will retry" : "NFO export pending"}</span>}
                                {ep.exportState === "conflict" && <Button size="xs" disabled={dirty || saving} onClick={() => void reviewExport(undefined, ep)}>Review NFO conflict</Button>}
                                <div className="truncate font-mono text-[11.5px] text-ink-3">{ep.file}</div>
                              </div>
                              <div className="flex items-center gap-1 shrink-0">
                                <span className="text-ink-2">{[resolutionTag(ep.width, ep.height), ep.videoCodec?.toUpperCase()].filter(Boolean).join(" ")}</span>
                                <AssetChip label="NFO" present={ep.hasNfo} title="Episode NFO" />
                                <AssetChip label="IMG" present={ep.hasThumb} title="Episode still" />
                                <span className="ml-1 w-14 text-right text-[11.5px] text-ink-3 tabular-nums">
                                  {formatBytes(ep.sizeBytes)}
                                </span>
                                <Button size="xs" disabled={dirty || saving} onClick={() => setEpisode(ep)}>Details &amp; edit</Button>
                              </div>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}

            <div>
              <div className="mb-2 flex items-center justify-between">
                <span className="text-[12.5px] font-semibold uppercase tracking-wider text-ink-3 flex items-center gap-1.5">
                  <FolderOpen className="h-3 w-3" />
                  Folder Files ({files.length})
                </span>
                <span className="font-mono text-[11.5px] text-ink-3 truncate max-w-[260px]" title={t.dir}>
                  {t.dir}
                </span>
              </div>
              <div className="divide-y divide-line rounded-lg border border-line bg-surface">
                {files.map((f) => (
                  <div key={f.relPath} className="flex items-center gap-2 px-3 py-1.5 text-xs">
                    <span className="w-12 shrink-0 rounded bg-panel px-1.5 py-0.5 text-center font-mono text-[11px] uppercase text-ink-3">
                      {f.kind}
                    </span>
                    <span className="min-w-0 flex-1 truncate font-mono text-[12.5px] text-ink-2">
                      {f.name}
                    </span>
                    <span className="shrink-0 text-[12.5px] text-ink-3 tabular-nums">
                      {formatBytes(f.size)}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Delete confirmation modal */}
      {deleteOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-4"
          onClick={() => !deleting && setDeleteOpen(false)}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="studio-delete-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-md rounded-lg border border-line-strong bg-surface shadow-2xl overflow-hidden"
          >
            <div className="flex items-center justify-between border-b border-line bg-rail px-4 py-3">
              <div className="flex items-center gap-2">
                <AlertTriangle className={cx("h-4 w-4 shrink-0", deletePermanent ? "text-danger" : "text-warn")} />
                <h3 id="studio-delete-title" className="text-sm font-semibold text-ink">
                  {deletePermanent ? "Delete permanently?" : "Move to Trash?"}
                </h3>
              </div>
              <button
                type="button"
                disabled={deleting}
                onClick={() => setDeleteOpen(false)}
                className="rounded p-1 text-ink-3 hover:bg-surface-2 hover:text-ink cursor-pointer disabled:opacity-40"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="p-4 flex flex-col gap-3 text-xs">
              <div>
                <div className="font-semibold text-sm text-ink">
                  {t.title}
                  {t.year ? <span className="ml-1.5 font-normal text-ink-3 tabular-nums">({t.year})</span> : null}
                </div>
                <div className="mt-0.5 text-[12px] text-ink-3 tabular-nums">
                  {t.kind === "tv" ? "TV Show" : "Movie"}
                  {libraryName ? ` · ${libraryName}` : ""}
                  {t.sizeBytes > 0 ? ` · ${formatBytes(t.sizeBytes)}` : ""}
                  {!t.flat && files.length > 0 ? ` · ${files.length} files` : ""}
                </div>
              </div>

              <div className="rounded-md border border-line bg-panel px-3 py-2 flex flex-col gap-1">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-ink-3">
                  {t.flat ? "Video & matching sidecars" : "Folder on disk"}
                </span>
                <span className="font-mono text-[12px] text-ink-2 break-all">
                  {t.flat
                    ? (() => {
                        const vid = files.find((f) => f.kind === "video")?.name;
                        return vid ? `${t.dir}/${vid}` : t.dir;
                      })()
                    : t.dir}
                </span>
              </div>

              <label className="flex items-start gap-2 rounded-md border border-line bg-panel/60 px-3 py-2.5 cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={deletePermanent}
                  disabled={deleting}
                  onChange={(e) => setDeletePermanent(e.target.checked)}
                  className="mt-0.5 accent-danger"
                />
                <span className="flex flex-col gap-0.5">
                  <span className="font-medium text-ink">Delete permanently (skip trash)</span>
                  <span className="text-[12px] text-ink-3">
                    {deletePermanent
                      ? "Files will be erased from disk immediately and cannot be recovered."
                      : "Unchecked: moves to system Trash when on the same disk, or .popcorn-trash/ on the same mount for NAS/external drives."}
                  </span>
                </span>
              </label>
            </div>

            <div className="flex items-center justify-end gap-2 border-t border-line bg-panel px-4 py-3">
              <Button size="sm" variant="ghost" disabled={deleting} onClick={() => setDeleteOpen(false)}>
                Cancel
              </Button>
              <Button
                size="sm"
                variant={deletePermanent ? "danger" : "primary"}
                loading={deleting}
                onClick={() => void deleteTitle()}
              >
                <Trash2 className="h-3.5 w-3.5" />
                {deletePermanent ? "Delete permanently" : "Move to Trash"}
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

const inputCls =
  "h-7 w-full rounded-md border border-line-strong bg-surface px-2.5 text-xs text-ink outline-none focus:border-accent transition-colors";

const textareaCls =
  "min-h-[116px] w-full rounded-md border border-line-strong bg-surface px-2.5 py-2 text-xs text-ink leading-relaxed outline-none focus:border-accent transition-colors resize-y [field-sizing:content]";

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="flex flex-col gap-1">
      <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">{label}</span>
      {children}
    </label>
  );
}
