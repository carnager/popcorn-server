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
  ArrowDown,
  ArrowUp,
  Download,
  Film,
  FolderEdit,
  RefreshCw,
  Search,
  Sparkles,
  Tv,
  X,
} from "lucide-react";
import { api, itemImageUrl } from "../lib/api";
import { cx, formatBytes, resolutionTag } from "../lib/format";
import type { StudioCatalog, StudioTitle } from "../lib/types";
import { AssetChip, Button, EmptyBox, Pill } from "../components/ui";
import { useToast } from "../components/Toast";
import { TitleInspector } from "./TitleInspector";

type Facet =
  | "all"
  | "missing_nfo"
  | "missing_art"
  | "missing_theme"
  | "missing_actors"
  | "unmatched"
  | "4k";

export function LibraryView({
  catalog,
  loading,
  externalSelectedId,
  onReload,
  onFillTitles,
  onSendToRenamer,
}: {
  catalog: StudioCatalog | null;
  loading: boolean;
  externalSelectedId?: string;
  onReload: () => void;
  onFillTitles: (ids: string[], kinds?: string[]) => void;
  onSendToRenamer: (ids: string[]) => void;
}) {
  const { toast } = useToast();
  const [kindFilter, setKindFilter] = useState<"all" | "movie" | "tv">("all");
  const [facet, setFacet] = useState<Facet>("all");
  const [search, setSearch] = useState("");
  const [sorting, setSorting] = useState<SortingState>([{ id: "title", desc: false }]);
  const [selectedId, setSelectedId] = useState<string>("");
  const [checked, setChecked] = useState<Set<string>>(() => new Set());
  const [batchBusy, setBatchBusy] = useState(false);

  const searchRef = useRef<HTMLInputElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);

  const allTitles = catalog?.titles || [];

  const counts = useMemo(() => {
    let movies = 0;
    let tv = 0;
    let missingNfo = 0;
    let missingArt = 0;
    let missingTheme = 0;
    let missingActors = 0;
    let unmatched = 0;
    let uhd = 0;
    for (const t of allTitles) {
      if (t.kind === "movie") movies++;
      else tv++;
      if (!t.hasNfo) missingNfo++;
      if (!t.hasPoster || !t.hasFanart || (!t.flat && !t.hasLogo)) missingArt++;
      if (t.kind === "tv" && !t.hasTheme) missingTheme++;
      if ((t.missingActors || 0) > 0) missingActors++;
      if (t.unmatched) unmatched++;
      if ((t.height || 0) >= 2000 || (t.width || 0) >= 3200) uhd++;
    }
    return { movies, tv, missingNfo, missingArt, missingTheme, missingActors, unmatched, uhd };
  }, [allTitles]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return allTitles.filter((t) => {
      if (kindFilter !== "all" && t.kind !== kindFilter) return false;
      if (facet === "missing_nfo" && t.hasNfo) return false;
      if (facet === "missing_art" && t.hasPoster && t.hasFanart && (t.flat || t.hasLogo)) return false;
      if (facet === "missing_theme" && (t.kind !== "tv" || t.hasTheme)) return false;
      if (facet === "missing_actors" && !(t.missingActors || 0)) return false;
      if (facet === "unmatched" && !t.unmatched) return false;
      if (facet === "4k" && !((t.height || 0) >= 2000 || (t.width || 0) >= 3200)) return false;
      if (q) {
        const hay = `${t.title} ${t.originalTitle || ""} ${t.year || ""} ${t.relDir} ${(t.genres || []).join(" ")} ${t.imdbId || ""} ${t.tmdbId || ""}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [allTitles, kindFilter, facet, search]);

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
            <div className="flex items-center gap-2.5 min-w-0">
              <div className="h-9 w-6 shrink-0 overflow-hidden rounded-[3px] border border-line bg-surface flex items-center justify-center">
                {t.hasPoster ? (
                  <img
                    src={itemImageUrl(t.itemId, "poster", t.posterV)}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    className="h-full w-full object-cover"
                  />
                ) : t.kind === "tv" ? (
                  <Tv className="h-3 w-3 text-ink-3" />
                ) : (
                  <Film className="h-3 w-3 text-ink-3" />
                )}
              </div>
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium text-ink leading-tight">{t.title}</div>
                <div className="truncate text-[10px] text-ink-3 leading-tight mt-0.5 font-mono">
                  {t.relDir}
                </div>
              </div>
            </div>
          );
        },
      },
      {
        accessorKey: "kind",
        header: "Type",
        size: 56,
        cell: ({ row }) => (
          <span
            className={cx(
              "inline-flex rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase",
              row.original.kind === "tv"
                ? "bg-sky-500/12 text-sky-300"
                : "bg-surface-2 text-ink-2",
            )}
          >
            {row.original.kind === "tv" ? "TV" : "MOV"}
          </span>
        ),
      },
      {
        accessorKey: "year",
        header: "Year",
        size: 58,
        cell: ({ row }) => (
          <span className="tabular-nums text-ink-2">{row.original.year || "—"}</span>
        ),
      },
      {
        accessorKey: "rating",
        header: "Rate",
        size: 58,
        cell: ({ row }) =>
          row.original.rating ? (
            <span className="tabular-nums text-ink-2">★ {row.original.rating.toFixed(1)}</span>
          ) : (
            <span className="text-ink-3">—</span>
          ),
      },
      {
        id: "quality",
        accessorFn: (row) => row.height || 0,
        header: "Video",
        size: 92,
        cell: ({ row }) => {
          const res = resolutionTag(row.original.width, row.original.height);
          const codec = row.original.videoCodec?.toUpperCase();
          return res ? (
            <span className="tabular-nums text-[11px] text-ink-2">
              <strong className={cx(res === "4K" ? "text-accent" : "text-ink-2")}>{res}</strong>
              {codec ? <span className="text-ink-3 ml-1">{codec}</span> : null}
            </span>
          ) : (
            <span className="text-ink-3">—</span>
          );
        },
      },
      {
        accessorKey: "sizeBytes",
        header: "Size",
        size: 82,
        cell: ({ row }) => (
          <div className="text-right tabular-nums text-[11px] text-ink-2">
            <div>{formatBytes(row.original.sizeBytes)}</div>
            {row.original.kind === "tv" && (
              <div className="text-[10px] text-ink-3">
                {row.original.seasonCount}S · {row.original.episodeCount}E
              </div>
            )}
          </div>
        ),
      },
      {
        id: "assets",
        accessorFn: (t) =>
          (t.hasNfo ? 1 : 0) +
          (t.hasPoster ? 1 : 0) +
          (t.hasFanart ? 1 : 0) +
          (t.hasLogo ? 1 : 0) +
          (t.kind === "tv" ? (t.hasTheme ? 1 : 0) : 1),
        header: "Assets",
        size: 162,
        cell: ({ row }) => {
          const t = row.original;
          return (
            <div className="flex items-center gap-1">
              <AssetChip label="NFO" present={t.hasNfo} title={t.hasNfo ? "NFO present" : "Missing NFO"} />
              <AssetChip label="P" present={t.hasPoster} title={t.hasPoster ? "Poster present" : "Missing poster"} />
              <AssetChip label="B" present={t.hasFanart} title={t.hasFanart ? "Backdrop present" : "Missing backdrop"} />
              {!t.flat && (
                <AssetChip label="L" present={t.hasLogo} title={t.hasLogo ? "Logo present" : "Missing clearlogo"} />
              )}
              {t.kind === "tv" && (
                <AssetChip label="T" present={t.hasTheme} title={t.hasTheme ? "Theme music present" : "Missing theme.mp3"} />
              )}
              {(t.missingActors || 0) > 0 && (
                <AssetChip
                  label={`A${t.missingActors}`}
                  present={false}
                  warn
                  title={`${t.missingActors} missing actor portraits`}
                />
              )}
            </div>
          );
        },
      },
    ],
    [checked, filtered],
  );

  const table = useReactTable({
    data: filtered,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  });

  const rows = table.getRowModel().rows;

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 48,
    overscan: 14,
  });

  // Sync external selection when jumping from Health -> Library
  useEffect(() => {
    if (externalSelectedId) {
      setSelectedId(externalSelectedId);
      setKindFilter("all");
      setFacet("all");
      setSearch("");
    }
  }, [externalSelectedId]);

  // Select first item automatically once catalog loads
  useEffect(() => {
    if (!selectedId && rows.length > 0) {
      setSelectedId(rows[0].original.id);
    }
  }, [rows.length, selectedId]);

  // Keyboard navigation: / search, j/k or Down/Up move selection, Space check, Esc clear
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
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
          setSelectedId(rows[next].original.id);
          virtualizer.scrollToIndex(next, { align: "auto" });
        }
      } else if (e.key === "k" || e.key === "ArrowUp") {
        e.preventDefault();
        const idx = rows.findIndex((r) => r.original.id === selectedId);
        const prev = Math.max(0, idx <= 0 ? 0 : idx - 1);
        if (rows[prev]) {
          setSelectedId(rows[prev].original.id);
          virtualizer.scrollToIndex(prev, { align: "auto" });
        }
      } else if (e.key === " " && selectedId) {
        e.preventDefault();
        toggleCheck(selectedId);
      } else if (e.key === "Escape") {
        if (checked.size > 0) setChecked(new Set());
        else if (search) setSearch("");
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [rows, selectedId, checked, search, virtualizer]);

  const batchRescrape = async (sections: string[]) => {
    const ids = Array.from(checked);
    if (!ids.length) return;
    setBatchBusy(true);
    try {
      const res = await api<{ updated: number; errors?: string[] }>("/api/studio/title/rescrape", {
        method: "POST",
        body: { ids, sections },
      });
      toast(
        `Re-scraped ${res.updated} title${res.updated === 1 ? "" : "s"}${res.errors?.length ? ` · ${res.errors.length} failed` : ""}`,
        res.errors?.length ? "error" : "ok",
      );
      onReload();
    } catch (e) {
      toast(`Batch re-scrape failed: ${(e as Error).message}`, "error");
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
                  "h-6 rounded px-2.5 text-[11px] font-medium transition-colors cursor-pointer tabular-nums",
                  kindFilter === k ? "bg-surface-2 text-ink shadow-sm" : "text-ink-3 hover:text-ink-2",
                )}
              >
                {label}
              </button>
            ))}
          </div>

          <label className="relative flex items-center flex-1 min-w-[200px] max-w-md">
            <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
            <input
              ref={searchRef}
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={`Search ${filtered.length.toLocaleString()} titles, genres, IDs, folders…`}
              className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-7 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
            />
            {search ? (
              <button
                type="button"
                onClick={() => setSearch("")}
                className="absolute right-2 text-ink-3 hover:text-ink cursor-pointer"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            ) : (
              <kbd className="pointer-events-none absolute right-2 rounded border border-line-strong px-1 text-[10px] text-ink-3">
                /
              </kbd>
            )}
          </label>

          <div className="ml-auto flex items-center gap-1.5">
            <span className="hidden lg:inline text-[11px] text-ink-3 mr-1">
              <kbd className="rounded border border-line px-1 text-[10px]">j</kbd>/
              <kbd className="rounded border border-line px-1 text-[10px]">k</kbd> navigate ·{" "}
              <kbd className="rounded border border-line px-1 text-[10px]">Space</kbd> select
            </span>
            <Button size="sm" variant="secondary" onClick={onReload} loading={loading}>
              <RefreshCw className="h-3.5 w-3.5" />
              Refresh
            </Button>
          </div>
        </div>

        {/* Facet filter pills */}
        <div className="flex flex-wrap items-center gap-1.5">
          <Pill active={facet === "all"} count={allTitles.length} onClick={() => setFacet("all")}>
            All
          </Pill>
          {counts.missingNfo > 0 && (
            <Pill active={facet === "missing_nfo"} count={counts.missingNfo} tone="warn" onClick={() => setFacet(facet === "missing_nfo" ? "all" : "missing_nfo")}>
              Missing NFO
            </Pill>
          )}
          {counts.missingArt > 0 && (
            <Pill active={facet === "missing_art"} count={counts.missingArt} tone="warn" onClick={() => setFacet(facet === "missing_art" ? "all" : "missing_art")}>
              Missing Art
            </Pill>
          )}
          {counts.missingTheme > 0 && (
            <Pill active={facet === "missing_theme"} count={counts.missingTheme} onClick={() => setFacet(facet === "missing_theme" ? "all" : "missing_theme")}>
              Missing Theme
            </Pill>
          )}
          {counts.missingActors > 0 && (
            <Pill active={facet === "missing_actors"} count={counts.missingActors} onClick={() => setFacet(facet === "missing_actors" ? "all" : "missing_actors")}>
              Missing Actors
            </Pill>
          )}
          {counts.unmatched > 0 && (
            <Pill active={facet === "unmatched"} count={counts.unmatched} tone="warn" onClick={() => setFacet(facet === "unmatched" ? "all" : "unmatched")}>
              Unmatched
            </Pill>
          )}
          {counts.uhd > 0 && (
            <Pill active={facet === "4k"} count={counts.uhd} onClick={() => setFacet(facet === "4k" ? "all" : "4k")}>
              4K UHD
            </Pill>
          )}
        </div>

        {/* Multi-select batch bar */}
        {checked.size > 0 && (
          <div className="flex flex-wrap items-center gap-2 rounded-md border border-accent/35 bg-accent-soft px-3 py-1.5 text-xs">
            <strong className="text-accent tabular-nums">{checked.size} selected</strong>
            <div className="h-3.5 w-px bg-accent/30" />
            <Button
              size="xs"
              variant="primary"
              onClick={() => onFillTitles(Array.from(checked))}
            >
              <Download className="h-3 w-3" />
              Fill missing
            </Button>
            <Button
              size="xs"
              variant="secondary"
              loading={batchBusy}
              onClick={() => batchRescrape(["cast"])}
            >
              <Sparkles className="h-3 w-3" />
              Refresh cast
            </Button>
            <Button
              size="xs"
              variant="secondary"
              loading={batchBusy}
              onClick={() => batchRescrape(["metadata", "cast", "ratings", "ids"])}
            >
              Full re-scrape
            </Button>
            <Button
              size="xs"
              variant="secondary"
              onClick={() => onSendToRenamer(Array.from(checked))}
            >
              <FolderEdit className="h-3 w-3" />
              Rename selected
            </Button>
            <Button size="xs" variant="ghost" className="ml-auto" onClick={() => setChecked(new Set())}>
              Clear
            </Button>
          </div>
        )}
      </div>

      {/* Main master-detail split */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Left: Virtualized Table */}
        <div className="flex min-w-0 flex-1 flex-col overflow-hidden border-r border-line">
          {/* Table header */}
          <div className="shrink-0 border-b border-line bg-rail px-3">
            {table.getHeaderGroups().map((hg) => (
              <div
                key={hg.id}
                className="grid items-center gap-2 py-2 text-[10px] font-semibold uppercase tracking-wider text-ink-3 select-none"
                style={{
                  gridTemplateColumns: "28px minmax(200px,1fr) 48px 50px 54px 86px 76px 158px",
                }}
              >
                {hg.headers.map((h) => {
                  const canSort = h.column.getCanSort();
                  const dir = h.column.getIsSorted();
                  return (
                    <div
                      key={h.id}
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
                subtitle={search ? "Try a shorter query or clear filters." : undefined}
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
                      onClick={() => setSelectedId(t.id)}
                      style={{
                        position: "absolute",
                        top: 0,
                        left: 0,
                        width: "100%",
                        height: `${vRow.size}px`,
                        transform: `translateY(${vRow.start}px)`,
                        gridTemplateColumns: "28px minmax(200px,1fr) 48px 50px 54px 86px 76px 158px",
                      }}
                      className={cx(
                        "grid items-center gap-2 border-b border-line/60 px-3 cursor-pointer transition-colors",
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
        <div className="w-[460px] xl:w-[540px] shrink-0 overflow-hidden">
          {selectedId ? (
            <TitleInspector
              titleId={selectedId}
              onMutated={onReload}
              onFillOne={(id, kinds) => onFillTitles([id], kinds)}
              onSendToRenamer={onSendToRenamer}
            />
          ) : (
            <EmptyBox title="Select a title" subtitle="Inspect metadata, edit its NFO, or swap artwork." />
          )}
        </div>
      </div>
    </div>
  );
}
