import React, { useEffect, useRef, useState } from "react";
import {
  Check,
  ChevronDown,
  ChevronRight,
  Download,
  ExternalLink,
  FileCode2,
  Film,
  FolderOpen,
  Image as ImageIcon,
  Loader2,
  Music,
  Pause,
  Play,
  Save,
  Search,
  Sparkles,
  Tv,
  Users,
  X,
} from "lucide-react";
import { api, itemImageUrl, q, tmdbPosterUrl } from "../lib/api";
import { countMissing, cx, formatBytes, formatMissingSummary, resolutionTag } from "../lib/format";
import type { Candidate, StudioNFO, StudioTitleDetail } from "../lib/types";
import { AssetChip, Button } from "../components/ui";
import { useToast } from "../components/Toast";
import { ArtworkPicker } from "./ArtworkPicker";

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

export function TitleInspector({
  titleId,
  onMutated,
  onClose,
  onFillOne,
  onSendToRenamer,
  onDirtyChange,
}: {
  titleId: string;
  onMutated: () => void;
  onClose?: () => void;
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
  const [sections, setSections] = useState<Record<string, boolean>>({
    metadata: true,
    cast: true,
    ratings: true,
    ids: true,
  });
  const [rescraping, setRescraping] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchQ, setSearchQ] = useState("");
  const [searchResults, setSearchResults] = useState<Candidate[]>([]);
  const [searching, setSearching] = useState(false);

  const [openSeasons, setOpenSeasons] = useState<Record<number, boolean>>({ 1: true });
  const [themePlaying, setThemePlaying] = useState(false);
  const audioRef = useRef<HTMLAudioElement | null>(null);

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
  }, [titleId]);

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
    if (!silent) setLoading(true);
    try {
      const d = await api<StudioTitleDetail>(q("/api/studio/title", { id: titleId }), {
        signal: ac.signal,
      });
      if (seq !== loadSeqRef.current) return;
      setDetail(d);
      syncFormState(d.nfo);
      setSearchQ(d.title.title);
      if (d.title.kind === "movie" && artKind === "season") {
        setArtKind("poster");
      }
      if (d.seasons?.length) {
        setOpenSeasons({ [d.seasons[0].number]: true });
      } else {
        setOpenSeasons({});
      }
    } catch (e) {
      if ((e as Error).name === "AbortError" || seq !== loadSeqRef.current) return;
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

  // Ctrl+S / Cmd+S saves NFO when on Edit NFO tab
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s" && tab === "nfo" && dirty) {
        e.preventDefault();
        void saveNFO();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [tab, dirty, form]);

  const updateField = <K extends keyof StudioNFO>(k: K, v: StudioNFO[K]) => {
    setForm((prev) => (prev ? { ...prev, [k]: v } : prev));
    setDirty(true);
  };

  type CsvKey = "genres" | "studios" | "countries" | "directors" | "writers";
  const updateCsv = (k: CsvKey, raw: string) => {
    setCsvDraft((prev) => ({ ...prev, [k]: raw }));
    setDirty(true);
  };
  const commitCsv = (k: CsvKey) => {
    setForm((prev) => (prev ? { ...prev, [k]: toCsvList(csvDraft[k]) } : prev));
  };

  const saveNFO = async () => {
    if (!form || !detail) return;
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
      const updated = await api<StudioTitleDetail>(q("/api/studio/title/nfo", { id: detail.title.id }), {
        method: "PUT",
        body: payload,
      });
      setDetail(updated);
      syncFormState(updated.nfo);
      toast("NFO saved cleanly", "ok");
      onMutated();
    } catch (e) {
      toast(`Could not save NFO: ${(e as Error).message}`, "error");
    } finally {
      setSaving(false);
    }
  };

  const runRescrape = async (overrideTmdbId?: number) => {
    if (!detail) return;
    const picked = Object.entries(sections)
      .filter(([, on]) => on)
      .map(([k]) => k);
    if (!picked.length && !overrideTmdbId) {
      toast("Select at least one section to re-scrape", "error");
      return;
    }
    setRescraping(true);
    try {
      const updated = await api<StudioTitleDetail>("/api/studio/title/rescrape", {
        method: "POST",
        body: {
          id: detail.title.id,
          tmdbId: overrideTmdbId || 0,
          sections: overrideTmdbId ? ["metadata", "cast", "ratings", "ids"] : picked,
        },
      });
      setDetail(updated);
      syncFormState(updated.nfo);
      setShowRescrape(false);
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
  const missingCount = countMissing(detail.missing);
  const posterSrc = detail.assets.poster?.present
    ? itemImageUrl(t.itemId, "poster", detail.assets.poster.mtime)
    : "";
  const backdropSrc = detail.assets.fanart?.present
    ? itemImageUrl(t.itemId, "backdrop", detail.assets.fanart.mtime)
    : "";
  const logoSrc = detail.assets.logo?.present
    ? itemImageUrl(t.itemId, "clearlogo", detail.assets.logo.mtime)
    : "";
  const tmdbLink = t.tmdbId ? `https://www.themoviedb.org/${t.kind === "tv" ? "tv" : "movie"}/${t.tmdbId}` : "";
  const imdbLink = t.imdbId ? `https://www.imdb.com/title/${t.imdbId}/` : "";

  const openArt = (k: "poster" | "fanart" | "logo" | "season", seasonNum = 1) => {
    setArtKind(k);
    setArtSeason(seasonNum);
    setTab("artwork");
  };

  return (
    <div className="flex h-full flex-col overflow-hidden bg-panel">
      {/* Compact hero header with backdrop peek */}
      <div className="relative shrink-0 border-b border-line bg-rail">
        {backdropSrc && (
          <div className="pointer-events-none absolute inset-0 overflow-hidden opacity-22">
            <img src={backdropSrc} alt="" className="h-full w-full object-cover object-center" />
            <div className="absolute inset-0 bg-gradient-to-t from-panel via-panel/80 to-transparent" />
          </div>
        )}
        <div className="relative flex items-start gap-3 p-3.5">
          <button
            type="button"
            onClick={() => openArt("poster")}
            title="Click to change poster"
            className="group relative h-[112px] w-[76px] shrink-0 overflow-hidden rounded-md border border-line-strong bg-surface flex items-center justify-center cursor-pointer shadow-lg"
          >
            {posterSrc ? (
              <img src={posterSrc} alt="" className="h-full w-full object-cover" />
            ) : t.kind === "tv" ? (
              <Tv className="h-5 w-5 text-ink-3" />
            ) : (
              <Film className="h-5 w-5 text-ink-3" />
            )}
            <span className="absolute inset-0 flex items-center justify-center bg-black/55 opacity-0 group-hover:opacity-100 transition-opacity text-[10px] font-medium text-ink">
              Swap
            </span>
          </button>

          <div className="min-w-0 flex-1">
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <h2 className="truncate font-display text-base font-bold text-ink leading-tight">
                  {t.title}
                </h2>
                <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px] text-ink-2 tabular-nums">
                  <span>{t.kind === "tv" ? "TV Show" : "Movie"}</span>
                  {t.year ? <span>· {t.year}</span> : null}
                  {detail.nfo.officialRating && (
                    <span className="rounded border border-line-strong px-1 py-0 text-[10px] text-ink-2">
                      {detail.nfo.officialRating}
                    </span>
                  )}
                  {resolutionTag(t.width, t.height) && (
                    <span className="rounded bg-surface-2 px-1.5 py-0 text-[10px] font-medium text-ink-2">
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

            <div className="mt-2 flex flex-wrap items-center gap-1.5">
              {missingCount > 0 && (
                <Button size="xs" variant="primary" onClick={() => onFillOne(t.id)}>
                  <Download className="h-3 w-3" />
                  Fill {missingCount} missing
                </Button>
              )}
              <Button
                size="xs"
                variant="secondary"
                onClick={() => {
                  setShowRescrape((v) => !v);
                  setSearchOpen(false);
                }}
              >
                <Sparkles className="h-3 w-3 text-accent" />
                Re-scrape
              </Button>
              <Button
                size="xs"
                variant="secondary"
                onClick={() => {
                  setSearchOpen((v) => !v);
                  setShowRescrape(false);
                }}
              >
                <Search className="h-3 w-3" />
                Identify
              </Button>
              <Button size="xs" variant="ghost" onClick={() => onSendToRenamer([t.id])}>
                Rename
              </Button>
              {tmdbLink && (
                <a
                  href={tmdbLink}
                  target="_blank"
                  rel="noreferrer"
                  className="ml-auto inline-flex items-center gap-1 text-[10px] text-ink-3 hover:text-ink"
                >
                  TMDb <ExternalLink className="h-2.5 w-2.5" />
                </a>
              )}
              {imdbLink && (
                <a
                  href={imdbLink}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1 text-[10px] text-ink-3 hover:text-ink"
                >
                  IMDb <ExternalLink className="h-2.5 w-2.5" />
                </a>
              )}
            </div>
          </div>
        </div>

        {/* Inline selective re-scrape drawer */}
        {showRescrape && (
          <div className="border-t border-line bg-surface px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-3 text-xs">
              <span className="font-medium text-ink-2">Refresh from TMDb:</span>
              {(["metadata", "cast", "ratings", "ids"] as const).map((sec) => (
                <label key={sec} className="inline-flex items-center gap-1.5 cursor-pointer text-ink">
                  <input
                    type="checkbox"
                    checked={Boolean(sections[sec])}
                    onChange={(e) => setSections((p) => ({ ...p, [sec]: e.target.checked }))}
                    className="accent-accent rounded"
                  />
                  <span className="capitalize">{sec}</span>
                </label>
              ))}
            </div>
            <div className="flex items-center gap-1.5">
              <Button size="xs" variant="primary" loading={rescraping} onClick={() => runRescrape()}>
                Apply
              </Button>
              <Button size="xs" variant="ghost" onClick={() => setShowRescrape(false)}>
                Cancel
              </Button>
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
                    onClick={() => runRescrape(c.id)}
                    className="flex w-full items-center gap-2.5 px-2.5 py-2 text-left hover:bg-surface-2 transition-colors cursor-pointer"
                  >
                    <div className="h-10 w-7 shrink-0 overflow-hidden rounded bg-surface">
                      {c.poster && <img src={tmdbPosterUrl(c.poster, "w92")} alt="" className="h-full w-full object-cover" />}
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-xs font-medium text-ink">
                        {c.title} {c.year ? <span className="text-ink-3">({c.year})</span> : null}
                      </div>
                      <div className="truncate text-[11px] text-ink-3">{c.overview || `TMDb #${c.id}`}</div>
                    </div>
                    <span className="text-[10px] font-mono text-ink-3 shrink-0">#{c.id}</span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}

        {/* Inspector tabs */}
        <div className="flex items-center gap-1 border-t border-line px-3 pt-1">
          {(
            [
              ["overview", "Overview"],
              ["nfo", dirty ? "Edit NFO •" : "Edit NFO"],
              ["artwork", "Artwork Picker"],
              ["files", t.kind === "tv" ? `Episodes (${t.episodeCount || 0})` : `Files (${detail.files.length})`],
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
      <div className="flex-1 overflow-y-auto p-3.5">
        {tab === "overview" && (
          <div className="flex flex-col gap-4">
            {/* Missing notice */}
            {missingCount > 0 && (
              <div className="flex items-center justify-between gap-2 rounded-lg border border-warn/30 bg-warn/10 px-3 py-2 text-xs">
                <span className="text-warn">Missing: {formatMissingSummary(detail.missing)}</span>
                <Button size="xs" variant="primary" onClick={() => onFillOne(t.id)}>
                  Fill missing
                </Button>
              </div>
            )}

            {/* Visual Local Assets Showcase */}
            <div>
              <div className="mb-2 flex items-center justify-between">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-ink-3">
                  Artwork & Files
                </span>
                <span className="font-mono text-[10px] text-ink-3 truncate max-w-[260px]" title={t.dir}>
                  {t.relDir}
                </span>
              </div>

              {/* 3 Visual Artwork Previews: Poster, Backdrop, Clearlogo */}
              <div className="grid grid-cols-3 gap-2 mb-2.5">
                <button
                  type="button"
                  onClick={() => openArt("poster")}
                  className="group flex flex-col overflow-hidden rounded-lg border border-line bg-surface text-left hover:border-accent/60 transition-colors cursor-pointer"
                >
                  <div className="relative h-24 w-full bg-panel flex items-center justify-center overflow-hidden">
                    {posterSrc ? (
                      <img src={posterSrc} alt="" className="h-full w-full object-contain bg-panel" />
                    ) : (
                      <ImageIcon className="h-5 w-5 text-ink-3/40" />
                    )}
                    <span className="absolute top-1.5 right-1.5 h-2 w-2 rounded-full ring-2 ring-panel bg-ok data-[miss=true]:bg-warn" data-miss={!detail.assets.poster?.present} />
                  </div>
                  <div className="px-2 py-1.5">
                    <div className="text-[11px] font-semibold text-ink">Poster</div>
                    <div className="truncate text-[10px] text-ink-3">
                      {detail.assets.poster?.present
                        ? `${detail.assets.poster.file} · ${formatBytes(detail.assets.poster.size)}`
                        : detail.unavailable.poster ? "Unavailable" : "Missing"}
                    </div>
                  </div>
                </button>

                <button
                  type="button"
                  onClick={() => openArt("fanart")}
                  className="group flex flex-col overflow-hidden rounded-lg border border-line bg-surface text-left hover:border-accent/60 transition-colors cursor-pointer"
                >
                  <div className="relative h-24 w-full bg-panel flex items-center justify-center overflow-hidden">
                    {backdropSrc ? (
                      <img src={backdropSrc} alt="" className="h-full w-full object-cover" />
                    ) : (
                      <ImageIcon className="h-5 w-5 text-ink-3/40" />
                    )}
                    <span className="absolute top-1.5 right-1.5 h-2 w-2 rounded-full ring-2 ring-panel bg-ok data-[miss=true]:bg-warn" data-miss={!detail.assets.fanart?.present} />
                  </div>
                  <div className="px-2 py-1.5">
                    <div className="text-[11px] font-semibold text-ink">Backdrop</div>
                    <div className="truncate text-[10px] text-ink-3">
                      {detail.assets.fanart?.present
                        ? `${detail.assets.fanart.file} · ${formatBytes(detail.assets.fanart.size)}`
                        : detail.unavailable.fanart ? "Unavailable" : "Missing"}
                    </div>
                  </div>
                </button>

                <button
                  type="button"
                  disabled={t.flat}
                  onClick={() => openArt("logo")}
                  className="group flex flex-col overflow-hidden rounded-lg border border-line bg-surface text-left hover:border-accent/60 transition-colors cursor-pointer disabled:opacity-50"
                >
                  <div className="relative h-24 w-full checkerboard p-2.5 flex items-center justify-center overflow-hidden">
                    {logoSrc ? (
                      <img src={logoSrc} alt="" className="max-h-full max-w-full object-contain" />
                    ) : (
                      <ImageIcon className="h-5 w-5 text-ink-3/40" />
                    )}
                    {!t.flat && (
                      <span className="absolute top-1.5 right-1.5 h-2 w-2 rounded-full ring-2 ring-panel bg-ok data-[miss=true]:bg-warn" data-miss={!detail.assets.logo?.present} />
                    )}
                  </div>
                  <div className="px-2 py-1.5">
                    <div className="text-[11px] font-semibold text-ink">Clearlogo</div>
                    <div className="truncate text-[10px] text-ink-3">
                      {t.flat
                        ? "N/A (flat folder)"
                        : detail.assets.logo?.present
                          ? `${detail.assets.logo.file} · ${formatBytes(detail.assets.logo.size)}`
                          : detail.unavailable.logo ? "Unavailable" : "Missing"}
                    </div>
                  </div>
                </button>
              </div>

              {/* Compact non-image asset status strip: NFO, Actors, Theme, Seasons/Episodes */}
              <div className="grid grid-cols-2 gap-2">
                <button
                  type="button"
                  onClick={() => setTab("nfo")}
                  className="flex items-center justify-between rounded-lg border border-line bg-surface px-2.5 py-2 text-left hover:border-line-strong cursor-pointer"
                >
                  <div className="min-w-0">
                    <div className="text-[11px] font-semibold text-ink">NFO Metadata</div>
                    <div className="truncate text-[10px] text-ink-3">
                      {detail.hasNfo ? "Present · click to edit" : "Missing NFO"}
                    </div>
                  </div>
                  <span className={cx("h-2 w-2 shrink-0 rounded-full", detail.hasNfo ? "bg-ok" : "bg-warn")} />
                </button>

                <div className="flex items-center justify-between rounded-lg border border-line bg-surface px-2.5 py-2">
                  <div className="min-w-0">
                    <div className="text-[11px] font-semibold text-ink">Actor Portraits</div>
                    <div className="truncate text-[10px] text-ink-3 tabular-nums">
                      {(() => {
                        const list = detail.nfo.actors || [];
                        const local = list.filter((a) => a.hasLocal).length;
                        return list.length > 0 ? `${local}/${list.length} in .actors/` : "No cast in NFO";
                      })()}
                    </div>
                  </div>
                  <span className={cx("h-2 w-2 shrink-0 rounded-full", (detail.missing.actors || 0) === 0 ? "bg-ok" : "bg-warn")} />
                </div>

                {t.kind === "movie" && !t.flat && (
                  <div className="col-span-2 flex items-center justify-between rounded-lg border border-line bg-surface px-2.5 py-2">
                    <div className="min-w-0">
                      <div className="text-[11px] font-semibold text-ink flex items-center gap-1">
                        <Film className="h-3 w-3 text-ink-3" /> Trailer
                      </div>
                      <div className="truncate text-[10px] text-ink-3">
                        {detail.assets.trailer?.present
                          ? `${detail.assets.trailer.file} · ${formatBytes(detail.assets.trailer.size)}`
                          : detail.unavailable.trailer
                            ? "Unavailable online"
                            : "Missing local trailer"}
                      </div>
                    </div>
                    {detail.assets.trailer?.present ? (
                      <a
                        href={`/watch/${encodeURIComponent(t.itemId)}/trailer`}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 rounded-md border border-line-strong bg-panel px-2 py-1 text-[10px] font-medium text-ink hover:border-accent"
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
                  </div>
                )}

                {t.kind === "tv" && (
                  <div className="flex items-center justify-between rounded-lg border border-line bg-surface px-2.5 py-2">
                    <div className="min-w-0">
                      <div className="text-[11px] font-semibold text-ink flex items-center gap-1">
                        <Music className="h-3 w-3 text-ink-3" /> Theme Music
                      </div>
                      <div className="truncate text-[10px] text-ink-3">
                        {detail.assets.theme?.present
                          ? `theme.mp3 · ${formatBytes(detail.assets.theme.size)}`
                          : detail.unavailable.theme
                            ? "Unavailable online"
                            : "Missing theme.mp3"}
                      </div>
                    </div>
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
                  </div>
                )}

                {t.kind === "tv" && (
                  <button
                    type="button"
                    onClick={() => setTab("files")}
                    className="flex items-center justify-between rounded-lg border border-line bg-surface px-2.5 py-2 text-left hover:border-line-strong cursor-pointer"
                  >
                    <div className="min-w-0">
                      <div className="text-[11px] font-semibold text-ink">Seasons & Episodes</div>
                      <div className="truncate text-[10px] text-ink-3 tabular-nums">
                        {(() => {
                          const ss = detail.seasons || [];
                          const sp = ss.filter((s) => s.hasPoster).length;
                          const eps = ss.flatMap((s) => s.episodes);
                          const st = eps.filter((e) => e.hasThumb).length;
                          return `${sp}/${ss.length} season art · ${st}/${eps.length} stills`;
                        })()}
                      </div>
                    </div>
                    <span
                      className={cx(
                        "h-2 w-2 shrink-0 rounded-full",
                        (detail.missing.seasons || 0) === 0 && (detail.missing.stills || 0) === 0 ? "bg-ok" : "bg-warn",
                      )}
                    />
                  </button>
                )}
              </div>
            </div>

            {/* Ratings */}
            {(detail.nfo.ratings?.length || 0) > 0 && (
              <div>
                <div className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-ink-3">
                  Ratings
                </div>
                <div className="flex flex-wrap gap-2">
                  {detail.nfo.ratings!.map((r, i) => (
                    <div
                      key={`${r.name}-${i}`}
                      className="flex items-baseline gap-1.5 rounded-md border border-line bg-surface px-2.5 py-1.5 tabular-nums"
                    >
                      <span className="text-[10px] uppercase text-ink-3">{r.name}</span>
                      <span className="text-xs font-semibold text-ink">
                        {r.max === 100 ? `${Math.round(r.value)}%` : r.value.toFixed(1)}
                      </span>
                      {r.votes > 0 && (
                        <span className="text-[10px] text-ink-3">({r.votes.toLocaleString()})</span>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Story */}
            {(detail.nfo.tagline || detail.nfo.plot) && (
              <div className="rounded-lg border border-line bg-surface p-3">
                {detail.nfo.tagline && (
                  <p className="mb-1 text-xs italic text-ink-2">“{detail.nfo.tagline}”</p>
                )}
                <p className="text-xs leading-relaxed text-ink-2">
                  {detail.nfo.plot || "No plot in NFO."}
                </p>
                {(detail.nfo.genres?.length || 0) > 0 && (
                  <div className="mt-2.5 flex flex-wrap gap-1">
                    {detail.nfo.genres.map((g) => (
                      <span
                        key={g}
                        className="rounded-full border border-line bg-panel px-2 py-0.5 text-[10px] text-ink-2"
                      >
                        {g}
                      </span>
                    ))}
                  </div>
                )}
              </div>
            )}

            {/* Cast & .actors status */}
            {(detail.nfo.actors?.length || 0) > 0 && (
              <div>
                <div className="mb-2 flex items-center justify-between">
                  <span className="text-[11px] font-semibold uppercase tracking-wider text-ink-3 flex items-center gap-1.5">
                    <Users className="h-3 w-3" />
                    Cast ({detail.nfo.actors!.length})
                  </span>
                  {detail.missing.actors ? (
                    <Button size="xs" variant="ghost" onClick={() => onFillOne(t.id, ["actors"])}>
                      Download {detail.missing.actors} missing portraits
                    </Button>
                  ) : null}
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5 max-h-64 overflow-y-auto pr-1">
                  {detail.nfo.actors!.slice(0, 40).map((a, i) => (
                    <div
                      key={`${a.name}-${i}`}
                      className="flex items-center gap-2 rounded-md border border-line bg-surface px-2 py-1.5"
                    >
                      <span
                        title={a.hasLocal ? "Portrait saved in .actors/" : a.thumb ? "URL in NFO (not downloaded yet)" : "No portrait URL"}
                        className={cx(
                          "h-2 w-2 shrink-0 rounded-full",
                          a.hasLocal ? "bg-ok" : a.thumb ? "bg-warn" : "bg-ink-3/35",
                        )}
                      />
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-xs text-ink">{a.name}</div>
                        {a.role && <div className="truncate text-[10px] text-ink-3">{a.role}</div>}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}

        {tab === "nfo" && (
          <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between gap-2 rounded-lg border border-line bg-surface px-3 py-2">
              <div className="min-w-0">
                <div className="text-xs font-medium text-ink flex items-center gap-1.5">
                  <FileCode2 className="h-3.5 w-3.5 text-accent" />
                  {detail.hasNfo ? "Surgical NFO Editor" : "Create New NFO"}
                </div>
                <div className="truncate font-mono text-[10px] text-ink-3" title={detail.nfoPath}>
                  {detail.nfoPath}
                </div>
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                {dirty && (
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
                <Button size="sm" variant="primary" loading={saving} disabled={!dirty && detail.hasNfo} onClick={saveNFO}>
                  <Save className="h-3.5 w-3.5" />
                  Save NFO
                </Button>
              </div>
            </div>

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
                rows={4}
                value={form.plot}
                onChange={(e) => updateField("plot", e.target.value)}
                className={cx(inputCls, "h-auto py-2 resize-y leading-relaxed")}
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

            <div className="grid grid-cols-3 gap-2.5 pt-1 border-t border-line">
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
            {t.kind === "tv" && (detail.seasons?.length || 0) > 0 && (
              <div className="flex flex-col gap-2">
                <div className="text-[11px] font-semibold uppercase tracking-wider text-ink-3">
                  Seasons & Episodes
                </div>
                {detail.seasons!.map((sec) => {
                  const open = Boolean(openSeasons[sec.number]);
                  return (
                    <div key={sec.number} className="overflow-hidden rounded-lg border border-line bg-surface">
                      <div className="flex items-center gap-2 px-2.5 py-2 hover:bg-surface-2">
                        <button
                          type="button"
                          onClick={() => setOpenSeasons((p) => ({ ...p, [sec.number]: !p[sec.number] }))}
                          className="flex flex-1 items-center gap-2 text-left cursor-pointer"
                        >
                          {open ? (
                            <ChevronDown className="h-3.5 w-3.5 text-ink-3" />
                          ) : (
                            <ChevronRight className="h-3.5 w-3.5 text-ink-3" />
                          )}
                          <span className="text-xs font-semibold text-ink">
                            {sec.number === 0 ? "Specials" : `Season ${sec.number}`}
                          </span>
                          <span className="text-[11px] text-ink-3 tabular-nums">
                            {sec.episodes.length} ep · {sec.folder || "root"}
                          </span>
                        </button>
                        <button
                          type="button"
                          onClick={() => openArt("season", sec.number)}
                          className="inline-flex items-center gap-1 rounded border border-line-strong bg-panel px-2 py-0.5 text-[10px] text-ink-2 hover:text-ink cursor-pointer"
                        >
                          <ImageIcon className="h-2.5 w-2.5" />
                          {sec.hasPoster ? "Change poster" : "Pick poster"}
                        </button>
                      </div>
                      {open && (
                        <div className="divide-y divide-line border-t border-line bg-panel">
                          {sec.episodes.map((ep) => (
                            <div key={ep.id} className="flex items-center gap-2 px-3 py-1.5 text-xs">
                              <span className="w-14 shrink-0 font-mono text-[11px] text-ink-3">
                                S{String(ep.season).padStart(2, "0")}E{String(ep.episode).padStart(2, "0")}
                              </span>
                              <div className="min-w-0 flex-1">
                                <div className="truncate text-ink">{ep.title || ep.file}</div>
                                <div className="truncate font-mono text-[10px] text-ink-3">{ep.file}</div>
                              </div>
                              <div className="flex items-center gap-1 shrink-0">
                                <AssetChip label="NFO" present={ep.hasNfo} title="Episode NFO" />
                                <AssetChip label="IMG" present={ep.hasThumb} title="Episode still" />
                                <span className="ml-1 w-14 text-right text-[10px] text-ink-3 tabular-nums">
                                  {formatBytes(ep.sizeBytes)}
                                </span>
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
                <span className="text-[11px] font-semibold uppercase tracking-wider text-ink-3 flex items-center gap-1.5">
                  <FolderOpen className="h-3 w-3" />
                  Folder Files ({detail.files.length})
                </span>
                <span className="font-mono text-[10px] text-ink-3 truncate max-w-[260px]" title={t.dir}>
                  {t.dir}
                </span>
              </div>
              <div className="divide-y divide-line rounded-lg border border-line bg-surface">
                {detail.files.map((f) => (
                  <div key={f.relPath} className="flex items-center gap-2 px-3 py-1.5 text-xs">
                    <span className="w-12 shrink-0 rounded bg-panel px-1.5 py-0.5 text-center font-mono text-[9px] uppercase text-ink-3">
                      {f.kind}
                    </span>
                    <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-ink-2">
                      {f.name}
                    </span>
                    <span className="shrink-0 text-[11px] text-ink-3 tabular-nums">
                      {formatBytes(f.size)}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

const inputCls =
  "h-7 w-full rounded-md border border-line-strong bg-surface px-2.5 text-xs text-ink outline-none focus:border-accent transition-colors";

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="flex flex-col gap-1">
      <span className="text-[10px] font-semibold uppercase tracking-wider text-ink-3">{label}</span>
      {children}
    </label>
  );
}
