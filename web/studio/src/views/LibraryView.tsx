import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  useReactTable,
  getCoreRowModel,
  getSortedRowModel,
  type ColumnDef,
  type SortingState,
  flexRender,
} from "@tanstack/react-table";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Check,
  ChevronDown,
  Download,
  Film,
  FolderEdit,
  Minus,
  RefreshCw,
  Search,
  Sparkles,
  Trash2,
  Tv,
  X,
} from "lucide-react";
import { api } from "../lib/api";
import { countMissing, cx, formatBytes, resolutionTag } from "../lib/format";
import type { StudioCatalog, StudioLib, StudioTitle } from "../lib/types";
import { Button, EmptyBox, Pill } from "../components/ui";
import { useToast } from "../components/Toast";
import { TitleInspector } from "./TitleInspector";

type Facet =
  | "all"
  | "incomplete"
  | "complete"
  | "missing_nfo"
  | "missing_poster"
  | "missing_fanart"
  | "missing_logo"
  | "missing_theme"
  | "missing_trailer"
  | "missing_actors"
  | "missing_seasons"
  | "missing_stills"
  | "unmatched"
  | "4k";

type SlotState = "ok" | "missing" | "unavail" | "na";

function MatrixDot({
  state,
  count,
  title,
}: {
  state: SlotState;
  count?: number;
  title: string;
}) {
  if (state === "na") {
    return (
      <span title={title} className="inline-flex h-5 w-6 items-center justify-center text-ink-3/25 text-[11.5px]">
        ·
      </span>
    );
  }
  if (state === "ok") {
    return (
      <span
        title={title}
        className="inline-flex h-5 w-6 items-center justify-center rounded bg-ok/12 text-ok"
      >
        <Check className="h-3 w-3 stroke-[2.5]" />
      </span>
    );
  }
  if (state === "unavail") {
    return (
      <span
        title={title}
        className="inline-flex h-5 w-6 items-center justify-center rounded bg-surface-2/70 text-ink-3/70"
      >
        <Minus className="h-3 w-3" />
      </span>
    );
  }
  return (
    <span
      title={title}
      className="inline-flex h-5 w-6 items-center justify-center rounded bg-warn/18 text-warn font-semibold text-[11.5px] tabular-nums"
    >
      {count && count > 1 ? (count > 99 ? "99+" : count) : <X className="h-3 w-3 stroke-[2.5]" />}
    </span>
  );
}

function slotStateOf(
  applicable: boolean,
  present: boolean,
  missingCount: number,
  unavailCount: number,
): SlotState {
  if (!applicable) return "na";
  if (missingCount > 0) return "missing";
  if (unavailCount > 0) return "unavail";
  return present ? "ok" : "missing";
}

const EMPTY_TITLES: StudioTitle[] = [];
const EMPTY_LIBRARIES: StudioLib[] = [];
const CORE_ROW_MODEL = getCoreRowModel<StudioTitle>();
const SORTED_ROW_MODEL = getSortedRowModel<StudioTitle>();
const ESTIMATE_ROW_SIZE = () => 36;

export function LibraryView({
  active, onDraftChange, onFocusConsumed,
  catalog,
  loading,
  externalSelectedId,
  idRemap,
  onConsumeIdRemap,
  refreshKey = 0,
  onReload,
  onRescanSeason,
  scanDisabled,
  onFillTitles,
  onBatchRescrape,
  onSendToRenamer,
}: {
  active: boolean;
  onDraftChange: (dirty: boolean) => void;
  onFocusConsumed: () => void;
  catalog: StudioCatalog | null;
  loading: boolean;
  externalSelectedId?: string;
  idRemap?: Record<string, string>;
  onConsumeIdRemap?: (oldId: string) => void;
  refreshKey?: number;
  onReload: (fresh?: boolean) => void;
  onRescanSeason: (id: string, season: number) => void;
  scanDisabled: boolean;
  onFillTitles: (ids: string[], kinds?: string[]) => void;
  onBatchRescrape: (ids: string[], sections: string[]) => Promise<void>;
  onSendToRenamer: (ids: string[]) => void;
}) {
  const { toast } = useToast();
  const [kindFilter, setKindFilter] = useState<"all" | "movie" | "tv">("all");
  const [libFilter, setLibFilter] = useState<string>("all");
  const [metadataOpen, setMetadataOpen] = useState(false);
  const [facet, setFacet] = useState<Facet>("all");
  const [search, setSearch] = useState("");
  const [sorting, setSorting] = useState<SortingState>([{ id: "title", desc: false }]);
  const [selectedId, setSelectedId] = useState<string>("");
  const [inspectorDirty, setInspectorDirty] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [wideList, setWideList] = useState(false);
  const [toolsOpen, setToolsOpen] = useState(false);
  useEffect(() => onDraftChange(inspectorDirty), [inspectorDirty, onDraftChange]);
  const [checked, setChecked] = useState<Set<string>>(() => new Set());
  const [batchBusy, setBatchBusy] = useState(false);
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false);
  const [batchDeletePermanent, setBatchDeletePermanent] = useState(false);
  const [batchDeleting, setBatchDeleting] = useState(false);

  const selectTitle = (nextId: string) => {
    setWideList(false);
    setInspecting(true);
    if (nextId === selectedId) return;
    if (inspectorDirty && !window.confirm("You have unsaved NFO edits. Discard changes and switch title?")) {
      return;
    }
    setInspectorDirty(false);
    setSelectedId(nextId);
  };

  const searchRef = useRef<HTMLInputElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);

  const allTitles = catalog?.titles || EMPTY_TITLES;
  const libraries = catalog?.libraries || EMPTY_LIBRARIES;

  const libraryMap = useMemo(() => {
    const map = new Map<string, string>();
    for (const l of libraries) {
      map.set(l.id, l.name || l.id);
    }
    return map;
  }, [libraries]);

  const libCounts = useMemo(() => {
    const map = new Map<string, number>();
    for (const t of allTitles) {
      map.set(t.libraryId, (map.get(t.libraryId) || 0) + 1);
    }
    return map;
  }, [allTitles]);

  const kindCounts = useMemo(() => {
    let movies = 0;
    let tv = 0;
    for (const t of allTitles) {
      if (t.kind === "movie") movies++;
      else tv++;
    }
    return { movies, tv };
  }, [allTitles]);

  const kindScoped = useMemo(
    () =>
      allTitles.filter((t) => {
        if (kindFilter !== "all" && t.kind !== kindFilter) return false;
        if (libFilter !== "all" && t.libraryId !== libFilter) return false;
        return true;
      }),
    [allTitles, kindFilter, libFilter],
  );

  const counts = useMemo(() => {
    let incomplete = 0;
    let complete = 0;
    let missingNfo = 0;
    let missingPoster = 0;
    let missingFanart = 0;
    let missingLogo = 0;
    let missingTheme = 0;
    let missingTrailer = 0;
    let missingActors = 0;
    let missingSeasons = 0;
    let missingStills = 0;
    let unmatched = 0;
    let uhd = 0;
    for (const t of kindScoped) {
      const missTotal = countMissing(t.missing);
      if (missTotal > 0) incomplete++;
      else complete++;
      if ((t.missing?.nfo || 0) > 0 || !t.hasNfo) missingNfo++;
      if ((t.missing?.poster || 0) > 0) missingPoster++;
      if ((t.missing?.fanart || 0) > 0) missingFanart++;
      if (!t.flat && (t.missing?.logo || 0) > 0) missingLogo++;
      if (t.kind === "tv" && (t.missing?.theme || 0) > 0) missingTheme++;
      if (t.kind === "movie" && !t.flat && (t.missing?.trailer || 0) > 0) missingTrailer++;
      if ((t.missing?.actors || t.missingActors || 0) > 0) missingActors++;
      if ((t.missing?.seasons || t.missingSeasons || 0) > 0) missingSeasons++;
      if ((t.missing?.stills || t.missingStills || 0) > 0) missingStills++;
      if (t.unmatched) unmatched++;
      if ((t.height || 0) >= 2000 || (t.width || 0) >= 3200) uhd++;
    }
    return {
      movies: kindCounts.movies,
      tv: kindCounts.tv,
      total: kindScoped.length,
      incomplete,
      complete,
      missingNfo,
      missingPoster,
      missingFanart,
      missingLogo,
      missingTheme,
      missingTrailer,
      missingActors,
      missingSeasons,
      missingStills,
      unmatched,
      uhd,
    };
  }, [kindScoped, kindCounts]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return kindScoped.filter((t) => {
      if (facet === "incomplete" && countMissing(t.missing) === 0) return false;
      if (facet === "complete" && countMissing(t.missing) > 0) return false;
      if (facet === "missing_nfo" && t.hasNfo && !(t.missing?.nfo || 0)) return false;
      if (facet === "missing_poster" && !(t.missing?.poster || 0)) return false;
      if (facet === "missing_fanart" && !(t.missing?.fanart || 0)) return false;
      if (facet === "missing_logo" && (t.flat || !(t.missing?.logo || 0))) return false;
      if (facet === "missing_theme" && (t.kind !== "tv" || !(t.missing?.theme || 0))) return false;
      if (facet === "missing_trailer" && (t.kind !== "movie" || t.flat || !(t.missing?.trailer || 0))) return false;
      if (facet === "missing_actors" && !(t.missing?.actors || t.missingActors || 0)) return false;
      if (facet === "missing_seasons" && !(t.missing?.seasons || t.missingSeasons || 0)) return false;
      if (facet === "missing_stills" && !(t.missing?.stills || t.missingStills || 0)) return false;
      if (facet === "unmatched" && !t.unmatched) return false;
      if (facet === "4k" && !((t.height || 0) >= 2000 || (t.width || 0) >= 3200)) return false;
      if (q) {
        const libLabel = libraryMap.get(t.libraryId) || t.libraryId;
        const hay = `${t.title} ${t.originalTitle || ""} ${t.year || ""} ${libLabel} ${t.relDir} ${(t.genres || []).join(" ")} ${t.imdbId || ""} ${t.tmdbId || ""}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [kindScoped, facet, search, libraryMap]);

  const toggleCheck = (id: string, e?: React.MouseEvent) => {
    e?.stopPropagation();
    setChecked((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const columns = useMemo<ColumnDef<StudioTitle>[]>(
    () => [
      {
        id: "select",
        size: 34,
        enableSorting: false,
        header: () => {
          const allChecked = filtered.length > 0 && filtered.every((t) => checked.has(t.id));
          return (
            <input
              type="checkbox"
              checked={allChecked}
              onChange={() => {
                if (allChecked) setChecked(new Set());
                else setChecked(new Set(filtered.map((t) => t.id)));
              }}
              aria-label="Select all visible"
              className="accent-accent cursor-pointer"
            />
          );
        },
        cell: ({ row }) => (
          <input
            type="checkbox"
            checked={checked.has(row.original.id)}
            onClick={(e) => toggleCheck(row.original.id, e)}
            onChange={() => {}}
            aria-label={`Select ${row.original.title}`}
            className="accent-accent cursor-pointer"
          />
        ),
      },
      {
        accessorKey: "title",
        header: "Title",
        size: 320,
        cell: ({ row }) => {
          const t = row.original;
          return (
            <div className="flex items-center gap-2 min-w-0" title={`${t.title} — ${t.relDir}`}>
              {t.kind === "tv" ? (
                <Tv className="h-3.5 w-3.5 shrink-0 text-sky-400/80" />
              ) : (
                <Film className="h-3.5 w-3.5 shrink-0 text-ink-3" />
              )}
              <span className="truncate font-medium text-ink text-[13.5px]">{t.title}</span>
              {t.kind === "tv" && t.episodeCount ? (
                <span className="shrink-0 text-[11.5px] text-ink-3 tabular-nums">
                  {t.seasonCount}S·{t.episodeCount}E
                </span>
              ) : null}
            </div>
          );
        },
      },
      {
        id: "library",
        accessorFn: (row) => libraryMap.get(row.libraryId) || row.libraryId,
        header: "Library",
        size: 108,
        cell: ({ row }) => {
          const name = libraryMap.get(row.original.libraryId) || row.original.libraryId;
          return (
            <span
              title={name}
              className="inline-block max-w-full truncate rounded border border-line bg-surface px-1.5 py-0.5 text-[11.5px] font-medium text-ink-2 leading-none"
            >
              {name}
            </span>
          );
        },
      },
      {
        accessorKey: "year",
        header: "Year",
        size: 50,
        cell: ({ row }) => (
          <span className="tabular-nums text-[12.5px] text-ink-2">{row.original.year || "—"}</span>
        ),
      },
      {
        accessorKey: "rating",
        header: "Rate",
        size: 50,
        cell: ({ row }) =>
          row.original.rating ? (
            <span className="tabular-nums text-[12.5px] text-ink-2">★{row.original.rating.toFixed(1)}</span>
          ) : (
            <span className="text-ink-3 text-[12.5px]">—</span>
          ),
      },
      {
        id: "quality",
        accessorFn: (row) => row.height || 0,
        header: "Video",
        size: 84,
        cell: ({ row }) => {
          const res = resolutionTag(row.original.width, row.original.height);
          const codec = row.original.videoCodec?.toUpperCase();
          return res ? (
            <span className="tabular-nums text-[12.5px] text-ink-2 truncate">
              <strong className={cx(res === "4K" ? "text-accent" : "text-ink-2")}>{res}</strong>
              {codec ? <span className="text-ink-3 ml-1">{codec}</span> : null}
            </span>
          ) : (
            <span className="text-ink-3 text-[12.5px]">—</span>
          );
        },
      },
      {
        accessorKey: "sizeBytes",
        header: "Size",
        size: 68,
        cell: ({ row }) => (
          <span className="block text-right tabular-nums text-[12.5px] text-ink-3">
            {formatBytes(row.original.sizeBytes)}
          </span>
        ),
      },
      {
        id: "assets",
        accessorFn: (t) => countMissing(t.missing),
        header: () => (
          <div className="grid grid-cols-9 gap-1 text-center text-[11px] tracking-normal font-semibold text-ink-3" title="NFO · Poster · Backdrop · Logo · Actors · Trailer · Theme · Seasons · Stills">
            <span title="NFO file(s)">NFO</span>
            <span title="Poster">P</span>
            <span title="Backdrop / Fanart">B</span>
            <span title="Clearlogo">L</span>
            <span title="Actor portraits">A</span>
            <span title="Trailer (Movie)">▶</span>
            <span title="Theme music (TV)">♪</span>
            <span title="Season posters (TV)">S</span>
            <span title="Episode stills (TV)">E</span>
          </div>
        ),
        size: 248,
        cell: ({ row }) => {
          const t = row.original;
          const isTV = t.kind === "tv";
          const m = t.missing || {};
          const u = t.unavailable || {};
          const nfoState = slotStateOf(true, t.hasNfo, m.nfo || 0, 0);
          const posterState = slotStateOf(true, t.hasPoster, m.poster || 0, u.poster || 0);
          const fanartState = slotStateOf(true, t.hasFanart, m.fanart || 0, u.fanart || 0);
          const logoState = slotStateOf(!t.flat, t.hasLogo, m.logo || 0, u.logo || 0);
          const actorMiss = m.actors || t.missingActors || 0;
          const actorsState = slotStateOf(!t.flat, actorMiss === 0, actorMiss, u.actors || 0);
          const trailerState = slotStateOf(!isTV && !t.flat, Boolean(t.hasTrailer), m.trailer || 0, u.trailer || 0);
          const themeState = slotStateOf(isTV, t.hasTheme, m.theme || 0, u.theme || 0);
          const seasonMiss = m.seasons || t.missingSeasons || 0;
          const seasonsState = slotStateOf(isTV, seasonMiss === 0, seasonMiss, u.seasons || 0);
          const stillMiss = m.stills || t.missingStills || 0;
          const stillsState = slotStateOf(isTV, stillMiss === 0, stillMiss, u.stills || 0);

          const labelFor = (name: string, st: SlotState, cnt?: number) =>
            st === "ok"
              ? `${name}: present`
              : st === "unavail"
                ? `${name}: unavailable online`
                : st === "na"
                  ? `${name}: N/A`
                  : `${name}: ${cnt && cnt > 1 ? `${cnt} missing` : "missing"}`;

          return (
            <div className="grid grid-cols-9 gap-1">
              <MatrixDot state={nfoState} count={m.nfo} title={labelFor("NFO", nfoState, m.nfo)} />
              <MatrixDot state={posterState} title={labelFor("Poster", posterState)} />
              <MatrixDot state={fanartState} title={labelFor("Backdrop", fanartState)} />
              <MatrixDot state={logoState} title={labelFor("Clearlogo", logoState)} />
              <MatrixDot state={actorsState} count={actorMiss} title={labelFor("Actors", actorsState, actorMiss)} />
              <MatrixDot state={trailerState} title={labelFor("Trailer", trailerState)} />
              <MatrixDot state={themeState} title={labelFor("Theme", themeState)} />
              <MatrixDot state={seasonsState} count={seasonMiss} title={labelFor("Season posters", seasonsState, seasonMiss)} />
              <MatrixDot state={stillsState} count={stillMiss} title={labelFor("Episode stills", stillsState, stillMiss)} />
            </div>
          );
        },
      },
    ],
    [checked, filtered, libraryMap],
  );

  const table = useReactTable({
    data: filtered,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: CORE_ROW_MODEL,
    getSortedRowModel: SORTED_ROW_MODEL,
  });

  const rows = table.getRowModel().rows;

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: ESTIMATE_ROW_SIZE,
    overscan: 20,
  });

  // Always jump back to top when changing filters/search so narrow result sets are immediately visible
  useEffect(() => {
    scrollRef.current?.scrollTo({ top: 0 });
  }, [kindFilter, libFilter, facet, search]);

  // Sync external selection when jumping from Health -> Library
  useEffect(() => {
    if (externalSelectedId) {
      onFocusConsumed();
      if (inspectorDirty && selectedId !== externalSelectedId && !window.confirm("Discard your draft and inspect another title?")) return;
      setInspecting(true);
      setWideList(false);
      setSelectedId(externalSelectedId);
      setKindFilter("all");
      setLibFilter("all");
      setFacet("all");
      setSearch("");
    }
  }, [externalSelectedId]);

  // Follow renamed TV show folder IDs once the rescan adds the new path to the catalog
  useEffect(() => {
    if (inspectorDirty || !idRemap || !selectedId) return;
    const nextId = idRemap[selectedId];
    if (!nextId) return;
    if (allTitles.some((t) => t.id === nextId)) {
      setSelectedId(nextId);
      setChecked((prev) => {
        if (!prev.has(selectedId)) return prev;
        const next = new Set(prev);
        next.delete(selectedId);
        next.add(nextId);
        return next;
      });
      onConsumeIdRemap?.(selectedId);
    }
  }, [idRemap, selectedId, allTitles, onConsumeIdRemap, inspectorDirty]);

  const visibleIds = useMemo(() => new Set(filtered.map(t => t.id)), [filtered]);
  useEffect(() => {
    if (externalSelectedId || !active || idRemap?.[selectedId]) return;
    if (!inspectorDirty && !visibleIds.has(selectedId)) setSelectedId(rows[0]?.original.id || "");
    setChecked(prev => {
      const next = new Set([...prev].filter(id => visibleIds.has(id)));
      return next.size === prev.size ? prev : next;
    });
  }, [visibleIds, rows, selectedId, inspectorDirty, externalSelectedId, active, idRemap]);

  // Keyboard navigation: / search, j/k or Down/Up move selection, Space check, Esc clear
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!active || e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey ||
          document.querySelector('[role="dialog"]') ||
          document.activeElement?.closest('button,a,summary,[contenteditable=true]')) return;
      const tag = (document.activeElement?.tagName || "").toUpperCase();
      const typing = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
      if (e.key === "/" && !typing) {
        e.preventDefault();
        searchRef.current?.focus();
        return;
      }
      if (typing) return;
      if (e.key === "j" || e.key === "ArrowDown") {
        e.preventDefault();
        const idx = rows.findIndex((r) => r.original.id === selectedId);
        const next = Math.min(rows.length - 1, idx + 1);
        if (next >= 0 && rows[next]) {
          selectTitle(rows[next].original.id);
          virtualizer.scrollToIndex(next, { align: "auto" });
        }
      } else if (e.key === "k" || e.key === "ArrowUp") {
        e.preventDefault();
        const idx = rows.findIndex((r) => r.original.id === selectedId);
        const prev = Math.max(0, idx <= 0 ? 0 : idx - 1);
        if (rows[prev]) {
          selectTitle(rows[prev].original.id);
          virtualizer.scrollToIndex(prev, { align: "auto" });
        }
      } else if (e.key === " " && visibleIds.has(selectedId)) {
        e.preventDefault();
        toggleCheck(selectedId);
      } else if (e.key === "Escape") {
        if (batchDeleteOpen) {
          if (!batchDeleting) setBatchDeleteOpen(false);
        } else if (checked.size > 0) setChecked(new Set());
        else if (search) setSearch("");
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [rows, selectedId, checked, search, virtualizer, batchDeleteOpen, batchDeleting, active, inspectorDirty, visibleIds]);

  const checkedTitles = useMemo(
    () => filtered.filter((t) => checked.has(t.id)),
    [filtered, checked],
  );
  const draftSelected = inspectorDirty && checked.has(selectedId);
  const checkedTotalBytes = useMemo(
    () => checkedTitles.reduce((acc, t) => acc + (t.sizeBytes || 0), 0),
    [checkedTitles],
  );

  const runBatchDelete = async () => {
    const ids = checkedTitles.map((t) => t.id);
    if (!ids.length) return;
    setBatchDeleting(true);
    try {
      const res = await api<{
        deleted: string[];
        deletedCount: number;
        failed: Array<{ id: string; error: string }>;
        removedFiles: number;
        reclaimedBytes: number;
        permanent: boolean;
        trashMode: string;
      }>("/api/studio/title/delete", {
        method: "POST",
        body: { ids, permanent: batchDeletePermanent },
      });
      const deletedSet = new Set(res.deleted || []);
      const failedCount = res.failed?.length || 0;
      const sizeStr = res.reclaimedBytes > 0 ? ` (${formatBytes(res.reclaimedBytes)})` : "";
      const verb = res.permanent
        ? "Deleted permanently"
        : res.trashMode === "system"
          ? "Moved to Trash"
          : res.trashMode === "local"
            ? "Moved to .popcorn-trash"
            : "Moved to Trash";
      if (res.deletedCount > 0) {
        toast(
          `${verb}: ${res.deletedCount} title${res.deletedCount === 1 ? "" : "s"}${sizeStr}${failedCount ? ` · ${failedCount} failed` : ""}`,
          failedCount ? "error" : "ok",
        );
      } else if (failedCount > 0) {
        toast(`Could not delete ${failedCount} title${failedCount === 1 ? "" : "s"}: ${res.failed[0].error}`, "error");
      }
      setBatchDeleteOpen(false);
      setBatchDeletePermanent(false);
      setChecked((prev) => {
        const next = new Set(prev);
        for (const id of deletedSet) next.delete(id);
        return next;
      });
      if (selectedId && deletedSet.has(selectedId)) {
        const nextRow = rows.find((r) => !deletedSet.has(r.original.id));
        setInspectorDirty(false);
        setSelectedId(nextRow ? nextRow.original.id : "");
      }
      onReload(true);
    } catch (e) {
      toast(`Delete failed: ${(e as Error).message}`, "error");
    } finally {
      setBatchDeleting(false);
    }
  };

  const batchRescrape = async (sections: string[]) => {
    const ids = checkedTitles.map(t => t.id);
    if (!ids.length) return;
    if (!window.confirm(`Refresh ${sections.join(", ")} for ${ids.length} selected titles? Existing values may be replaced.`)) return;
    setBatchBusy(true);
    try {
      await onBatchRescrape(ids, sections);
    } finally {
      setBatchBusy(false);
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Top toolbar */}
      <div className="shrink-0 border-b border-line bg-panel px-4 py-2.5 flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex rounded-md border border-line bg-surface p-0.5">
            {(
              [
                ["all", `All (${allTitles.length.toLocaleString()})`],
                ["movie", `Movies (${counts.movies.toLocaleString()})`],
                ["tv", `TV Shows (${counts.tv.toLocaleString()})`],
              ] as const
            ).map(([k, label]) => (
              <button
                key={k}
                type="button"
                onClick={() => setKindFilter(k)}
                className={cx(
                  "h-6 rounded px-2.5 text-[12.5px] font-medium transition-colors cursor-pointer tabular-nums",
                  kindFilter === k ? "bg-surface-2 text-ink shadow-sm" : "text-ink-3 hover:text-ink-2",
                )}
              >
                {label}
              </button>
            ))}
          </div>

          {libraries.length > 1 && (
            <select
              value={libFilter}
              onChange={(e) => setLibFilter(e.target.value)}
              aria-label="Filter by library"
              className="h-7 rounded-md border border-line-strong bg-surface px-2 text-[12.5px] text-ink outline-none focus:border-accent cursor-pointer"
            >
              <option value="all">All libraries</option>
              {libraries.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.name || l.id} ({(libCounts.get(l.id) || 0).toLocaleString()})
                </option>
              ))}
            </select>
          )}

          <label className="relative flex items-center flex-1 min-w-[200px] max-w-md">
            <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
            <input
              ref={searchRef}
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              aria-label="Search library"
              placeholder={`Search ${filtered.length.toLocaleString()} titles, genres, IDs, folders…`}
              className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-7 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
            />
            {search ? (
              <button
                type="button"
                onClick={() => setSearch("")}
                aria-label="Clear search"
                className="absolute right-2 text-ink-3 hover:text-ink cursor-pointer"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            ) : (
              <kbd className="pointer-events-none absolute right-2 rounded border border-line-strong px-1 text-[11.5px] text-ink-3">
                /
              </kbd>
            )}
          </label>

          <div className="ml-auto flex items-center gap-1.5">
            {wideList && <Button size="sm" onClick={() => setWideList(false)}>Show inspector</Button>}
            <Button size="sm" variant="ghost" onClick={() => setToolsOpen(!toolsOpen)} aria-expanded={toolsOpen}>More options</Button>
            <Button size="sm" variant="secondary" onClick={() => onReload()} loading={loading}>
              <RefreshCw className="h-3.5 w-3.5" />
              Refresh
            </Button>
          </div>
        </div>

        {toolsOpen && <div className="flex flex-wrap items-center gap-3 text-xs text-ink-2">
          <Button size="xs" className="hidden min-[860px]:inline-flex" onClick={() => setWideList(!wideList)}>
            {wideList ? "Show inspector" : "Expand table"}
          </Button>
          <Button size="xs" onClick={() => onReload(true)} loading={loading}>Check files on storage</Button>
          <span>Reads media folders and may take longer on a NAS.</span>
          <span>Shortcuts · / Search · ↑ ↓ Browse · Space Select · Esc Clear</span>
        </div>}
        {inspectorDirty && !visibleIds.has(selectedId) && <div role="status" className="text-xs text-warn">Your draft is outside the results. Save or revert it before switching titles.</div>}
        {/* Facet filter pills */}
        <div className="flex shrink-0 items-center gap-1.5 overflow-x-auto [&>*]:shrink-0">
          <Pill active={facet === "all"} count={counts.total} onClick={() => setFacet("all")}>
            All
          </Pill>
          {counts.uhd > 0 && (
            <Pill active={facet === "4k"} count={counts.uhd} onClick={() => setFacet(facet === "4k" ? "all" : "4k")}>
              4K UHD
            </Pill>
          )}
          <Button
            size="xs"
            variant="ghost"
            aria-expanded={metadataOpen}
            onClick={() => {
              if (metadataOpen && facet !== "4k") setFacet("all");
              setMetadataOpen(!metadataOpen);
            }}
          >
            Metadata filters
            <ChevronDown className={cx("h-3.5 w-3.5", metadataOpen && "rotate-180")} />
          </Button>
          {metadataOpen && (
            <>
              <Pill active={facet === "complete"} count={counts.complete} tone="ok" onClick={() => setFacet(facet === "complete" ? "all" : "complete")}>
                Complete
              </Pill>
              {counts.incomplete > 0 && (
                <Pill active={facet === "incomplete"} count={counts.incomplete} tone="warn" onClick={() => setFacet(facet === "incomplete" ? "all" : "incomplete")}>
                  Incomplete
                </Pill>
              )}
              {counts.missingNfo > 0 && (
                <Pill active={facet === "missing_nfo"} count={counts.missingNfo} tone="warn" onClick={() => setFacet(facet === "missing_nfo" ? "all" : "missing_nfo")}>
                  No NFO
                </Pill>
              )}
              {counts.missingPoster > 0 && (
                <Pill active={facet === "missing_poster"} count={counts.missingPoster} tone="warn" onClick={() => setFacet(facet === "missing_poster" ? "all" : "missing_poster")}>
                  No Poster
                </Pill>
              )}
              {counts.missingFanart > 0 && (
                <Pill active={facet === "missing_fanart"} count={counts.missingFanart} tone="warn" onClick={() => setFacet(facet === "missing_fanart" ? "all" : "missing_fanart")}>
                  No Backdrop
                </Pill>
              )}
              {counts.missingLogo > 0 && (
                <Pill active={facet === "missing_logo"} count={counts.missingLogo} tone="warn" onClick={() => setFacet(facet === "missing_logo" ? "all" : "missing_logo")}>
                  No Logo
                </Pill>
              )}
              {counts.missingTheme > 0 && (
                <Pill active={facet === "missing_theme"} count={counts.missingTheme} onClick={() => setFacet(facet === "missing_theme" ? "all" : "missing_theme")}>
                  No Theme
                </Pill>
              )}
              {counts.missingTrailer > 0 && (
                <Pill active={facet === "missing_trailer"} count={counts.missingTrailer} onClick={() => setFacet(facet === "missing_trailer" ? "all" : "missing_trailer")}>
                  No Trailer
                </Pill>
              )}
              {counts.missingActors > 0 && (
                <Pill active={facet === "missing_actors"} count={counts.missingActors} onClick={() => setFacet(facet === "missing_actors" ? "all" : "missing_actors")}>
                  Missing Actors
                </Pill>
              )}
              {counts.missingSeasons > 0 && (
                <Pill active={facet === "missing_seasons"} count={counts.missingSeasons} onClick={() => setFacet(facet === "missing_seasons" ? "all" : "missing_seasons")}>
                  Missing Seasons
                </Pill>
              )}
              {counts.missingStills > 0 && (
                <Pill active={facet === "missing_stills"} count={counts.missingStills} onClick={() => setFacet(facet === "missing_stills" ? "all" : "missing_stills")}>
                  Missing Stills
                </Pill>
              )}
              {counts.unmatched > 0 && (
                <Pill active={facet === "unmatched"} count={counts.unmatched} tone="warn" onClick={() => setFacet(facet === "unmatched" ? "all" : "unmatched")}>
                  Unmatched
                </Pill>
              )}
            </>
          )}
        </div>

        {/* Multi-select batch bar */}
        {checkedTitles.length > 0 && (
          <div className="flex flex-wrap items-center gap-2 rounded-md border border-accent/35 bg-accent-soft px-3 py-1.5 text-xs">
            <strong className="text-accent tabular-nums">{checkedTitles.length} selected</strong>
            {draftSelected && <span className="text-warn">Save or revert the selected draft to continue.</span>}
            <div className="h-3.5 w-px bg-accent/30" />
            <Button disabled={draftSelected}
              size="xs"
              variant="primary"
              onClick={() => onFillTitles(checkedTitles.map(t => t.id))}
            >
              <Download className="h-3 w-3" />
              Fill missing
            </Button>
            <Button disabled={draftSelected}
              size="xs"
              variant="secondary"
              loading={batchBusy}
              onClick={() => batchRescrape(["cast"])}
            >
              <Sparkles className="h-3 w-3" />
              Refresh cast
            </Button>
            <Button disabled={draftSelected}
              size="xs"
              variant="secondary"
              loading={batchBusy}
              onClick={() => batchRescrape(["metadata", "episodes", "cast", "ratings", "ids"])}
            >
              Full re-scrape
            </Button>
            <Button disabled={draftSelected}
              size="xs"
              variant="secondary"
              onClick={() => onSendToRenamer(checkedTitles.map(t => t.id))}
            >
              <FolderEdit className="h-3 w-3" />
              Rename selected
            </Button>
            <div className="ml-auto flex items-center gap-1.5">
              <button disabled={draftSelected}
                type="button"
                onClick={() => {
                  setBatchDeletePermanent(false);
                  setBatchDeleteOpen(true);
                }}
                title={`Delete ${checked.size} selected title${checked.size === 1 ? "" : "s"}`}
                className="inline-flex h-6 items-center gap-1 rounded px-2 text-[12px] font-medium text-ink-3 hover:bg-danger/12 hover:text-danger transition-colors cursor-pointer"
              >
                <Trash2 className="h-3 w-3" />
                Delete ({checked.size})
              </button>
              <Button size="xs" variant="ghost" onClick={() => setChecked(new Set())}>
                Clear
              </Button>
            </div>
          </div>
        )}
      </div>

      {/* Main master-detail split */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Left: Virtualized Table */}
        <div className="studio-table flex min-w-0 flex-1 flex-col overflow-hidden border-r border-line">
          {/* Table header */}
          <div className="shrink-0 border-b border-line bg-rail px-3">
            {table.getHeaderGroups().map((hg) => (
              <div
                key={hg.id}
                className="studio-row grid items-center gap-2 py-2 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3 select-none"
                style={{
                  gridTemplateColumns: "var(--studio-columns)",
                }}
              >
                {hg.headers.map((h) => {
                  const canSort = h.column.getCanSort();
                  const dir = h.column.getIsSorted();
                  return (
                    <div
                      key={h.id}
                      role={canSort ? "button" : undefined}
                      tabIndex={canSort ? 0 : undefined}
                      onKeyDown={e => {
                        if (canSort && (e.key === "Enter" || e.key === " ")) {
                          e.preventDefault();
                          h.column.getToggleSortingHandler()?.(e);
                        }
                      }}
                      onClick={canSort ? h.column.getToggleSortingHandler() : undefined}
                      className={cx(
                        "flex items-center gap-1",
                        canSort && "cursor-pointer hover:text-ink",
                        h.id === "sizeBytes" && "justify-end",
                      )}
                    >
                      {flexRender(h.column.columnDef.header, h.getContext())}
                      {dir === "asc" && <ArrowUp className="h-2.5 w-2.5 text-accent" />}
                      {dir === "desc" && <ArrowDown className="h-2.5 w-2.5 text-accent" />}
                    </div>
                  );
                })}
              </div>
            ))}
          </div>

          {/* Virtualized rows */}
          <div ref={scrollRef} className="flex-1 overflow-y-auto">
            {rows.length === 0 ? (
              <EmptyBox
                title={loading ? "Loading library…" : "No matching titles"}
                subtitle={search || facet !== "all" || kindFilter !== "all" || libFilter !== "all" ? "Active filters or search hid all titles." : undefined}
                action={
                  (search || facet !== "all" || kindFilter !== "all" || libFilter !== "all") ? (
                    <Button
                      size="xs"
                      variant="secondary"
                      onClick={() => {
                        setKindFilter("all");
                        setLibFilter("all");
                        setFacet("all");
                        setSearch("");
                      }}
                    >
                      Clear filters
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <div
                style={{
                  height: `${virtualizer.getTotalSize()}px`,
                  width: "100%",
                  position: "relative",
                }}
              >
                {virtualizer.getVirtualItems().map((vRow) => {
                  const row = rows[vRow.index];
                  const t = row.original;
                  const active = t.id === selectedId;
                  const isChecked = checked.has(t.id);
                  return (
                    <div
                      key={row.id}
                      tabIndex={0}
                      onKeyDown={(e) => {
                        if (e.target === e.currentTarget && e.key === "Enter") selectTitle(t.id);
                      }}
                      onClick={() => selectTitle(t.id)}
                      style={{
                        position: "absolute",
                        top: 0,
                        left: 0,
                        width: "100%",
                        height: `${vRow.size}px`,
                        transform: `translateY(${vRow.start}px)`,
                        gridTemplateColumns: "var(--studio-columns)",
                      }}
                      className={cx(
                        "studio-row grid items-center gap-2 border-b border-line/60 px-3 cursor-pointer transition-colors",
                        active
                          ? "bg-accent-soft/80 shadow-[inset_2px_0_0_0_var(--color-accent)]"
                          : isChecked
                            ? "bg-surface-2/60"
                            : "hover:bg-surface/80",
                      )}
                    >
                      {row.getVisibleCells().map((cell) => (
                        <div key={cell.id} className="min-w-0">
                          {flexRender(cell.column.columnDef.cell, cell.getContext())}
                        </div>
                      ))}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>

        {/* Right: Title Inspector */}
        <div data-wide={wideList} className="studio-inspector flex w-[46%] max-w-[600px] min-w-[440px] shrink-0 flex-col overflow-hidden" data-open={inspecting && !!selectedId}>
          <button type="button" className="studio-back" onClick={() => setInspecting(false)}>← Back to results</button>
          {selectedId ? (
            <TitleInspector
              key={selectedId}
              active={active}
              titleId={selectedId}
              refreshKey={refreshKey}
              libraryName={(() => {
                const cur = allTitles.find((x) => x.id === selectedId);
                return cur ? libraryMap.get(cur.libraryId) || cur.libraryId : undefined;
              })()}
              onMutated={onReload}
              onDeleted={(deletedId) => {
                setChecked((prev) => {
                  if (!prev.has(deletedId)) return prev;
                  const next = new Set(prev);
                  next.delete(deletedId);
                  return next;
                });
                const idx = rows.findIndex((r) => r.original.id === deletedId);
                const fallback =
                  (idx >= 0 && rows[idx + 1]?.original.id) ||
                  (idx > 0 && rows[idx - 1]?.original.id) ||
                  "";
                setInspectorDirty(false);
                setSelectedId(fallback);
                onReload(true);
              }}
              onRescanSeason={onRescanSeason}
              scanDisabled={scanDisabled}
              onFillOne={(id, kinds) => onFillTitles([id], kinds)}
              onSendToRenamer={onSendToRenamer}
              onDirtyChange={setInspectorDirty}
            />
          ) : (
            <EmptyBox title="Select a title" subtitle="View details, edit metadata or change artwork." />
          )}
        </div>
      </div>

      {/* Batch delete confirmation modal */}
      {batchDeleteOpen && checkedTitles.length > 0 && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-4"
          onClick={() => !batchDeleting && setBatchDeleteOpen(false)}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="studio-batch-delete-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-lg rounded-lg border border-line-strong bg-surface shadow-2xl overflow-hidden"
          >
            <div className="flex items-center justify-between border-b border-line bg-rail px-4 py-3">
              <div className="flex items-center gap-2">
                <AlertTriangle
                  className={cx("h-4 w-4 shrink-0", batchDeletePermanent ? "text-danger" : "text-warn")}
                />
                <h3 id="studio-batch-delete-title" className="text-sm font-semibold text-ink">
                  {batchDeletePermanent
                    ? `Delete ${checkedTitles.length.toLocaleString()} title${checkedTitles.length === 1 ? "" : "s"} permanently?`
                    : `Move ${checkedTitles.length.toLocaleString()} title${checkedTitles.length === 1 ? "" : "s"} to Trash?`}
                </h3>
              </div>
              <button
                type="button"
                disabled={batchDeleting}
                onClick={() => setBatchDeleteOpen(false)}
                className="rounded p-1 text-ink-3 hover:bg-surface-2 hover:text-ink cursor-pointer disabled:opacity-40"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="p-4 flex flex-col gap-3 text-xs">
              <div className="flex items-center justify-between text-[12px] text-ink-3 tabular-nums">
                <span>
                  {checkedTitles.length.toLocaleString()} selected title{checkedTitles.length === 1 ? "" : "s"}
                </span>
                {checkedTotalBytes > 0 && <span>Total size: {formatBytes(checkedTotalBytes)}</span>}
              </div>

              <div className="max-h-56 overflow-y-auto rounded-md border border-line bg-panel divide-y divide-line/60">
                {checkedTitles.map((item) => (
                  <div key={item.id} className="flex items-center justify-between gap-2 px-3 py-1.5">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5 min-w-0">
                        {item.kind === "tv" ? (
                          <Tv className="h-3 w-3 shrink-0 text-ink-3" />
                        ) : (
                          <Film className="h-3 w-3 shrink-0 text-ink-3" />
                        )}
                        <span className="truncate font-medium text-ink">
                          {item.title}
                          {item.year ? (
                            <span className="ml-1 font-normal text-ink-3 tabular-nums">({item.year})</span>
                          ) : null}
                        </span>
                      </div>
                      <div className="truncate font-mono text-[11px] text-ink-3">
                        {libraryMap.get(item.libraryId) || item.libraryId} · {item.relDir}
                      </div>
                    </div>
                    {item.sizeBytes > 0 && (
                      <span className="shrink-0 text-[11.5px] text-ink-3 tabular-nums">
                        {formatBytes(item.sizeBytes)}
                      </span>
                    )}
                  </div>
                ))}
              </div>

              <label className="flex items-start gap-2 rounded-md border border-line bg-panel/60 px-3 py-2.5 cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={batchDeletePermanent}
                  disabled={batchDeleting}
                  onChange={(e) => setBatchDeletePermanent(e.target.checked)}
                  className="mt-0.5 accent-danger"
                />
                <span className="flex flex-col gap-0.5">
                  <span className="font-medium text-ink">Delete permanently (skip trash)</span>
                  <span className="text-[12px] text-ink-3">
                    {batchDeletePermanent
                      ? "Files will be erased from disk immediately and cannot be recovered."
                      : "Unchecked: moves to system Trash when on the same disk, or .popcorn-trash/ on the same mount for NAS/external drives."}
                  </span>
                </span>
              </label>
            </div>

            <div className="flex items-center justify-end gap-2 border-t border-line bg-panel px-4 py-3">
              <Button size="sm" variant="ghost" disabled={batchDeleting} onClick={() => setBatchDeleteOpen(false)}>
                Cancel
              </Button>
              <Button
                size="sm"
                variant="danger"
                loading={batchDeleting}
                onClick={() => void runBatchDelete()}
              >
                <Trash2 className="h-3.5 w-3.5" />
                {batchDeletePermanent
                  ? `Delete ${checkedTitles.length} permanently`
                  : `Move ${checkedTitles.length} to Trash`}
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
