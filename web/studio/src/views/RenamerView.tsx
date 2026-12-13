import { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Check,
  Eye,
  FileVideo,
  Film,
  Folder,
  FolderEdit,
  Play,
  RotateCcw,
  Save,
  Search,
  Tv,
  X,
} from "lucide-react";
import { api } from "../lib/api";
import { cx } from "../lib/format";
import type {
  StudioRenameApplyResult,
  StudioRenamePreviewResult,
  StudioRenameTemplates,
} from "../lib/types";
import { Button, EmptyBox, Pill } from "../components/ui";
import { useToast } from "../components/Toast";

type TemplateFieldKey = "movieFolder" | "movieFile" | "showFolder" | "seasonFolder" | "episodeFile";

const DEFAULT_TEMPLATES: StudioRenameTemplates = {
  movieFolder: "{title} ({year})",
  movieFile: "{title} ({year})",
  showFolder: "{title} ({year})",
  seasonFolder: "Season {season}",
  episodeFile: "{title} - S{season:02d}E{episode:02d} - {epTitle}",
  ascii: true,
};

const QUALITY_TEMPLATES: StudioRenameTemplates = {
  movieFolder: "{title} ({year})",
  movieFile: "{title} ({year}) [{resolution} {codec}]",
  showFolder: "{title} ({year})",
  seasonFolder: "Season {season:02d}",
  episodeFile: "{title} - S{season:02d}E{episode:02d} - {epTitle} [{resolution}]",
  ascii: true,
};

const MOVIE_FIELDS: Array<{ key: TemplateFieldKey; label: string; hint: string }> = [
  { key: "movieFolder", label: "Movie folder", hint: "Subfolder inside the movie library" },
  { key: "movieFile", label: "Movie file stem", hint: "Extension (.mkv, .mp4) preserved automatically" },
];

const TV_FIELDS: Array<{ key: TemplateFieldKey; label: string; hint: string }> = [
  { key: "showFolder", label: "Show folder", hint: "Top-level series folder" },
  { key: "seasonFolder", label: "Season folder", hint: "Season 0 always maps to Specials" },
  { key: "episodeFile", label: "Episode file stem", hint: "Extension preserved automatically" },
];

const FIELD_TOKENS: Record<TemplateFieldKey, string[]> = {
  movieFolder: ["{title}", "{originalTitle}", "{year}", "{resolution}", "{codec}", "{tmdbId}", "{imdbId}"],
  movieFile: ["{title}", "{originalTitle}", "{year}", "{resolution}", "{codec}", "{tmdbId}", "{imdbId}"],
  showFolder: ["{title}", "{year}", "{tmdbId}", "{imdbId}"],
  seasonFolder: ["{season}", "{season:02d}"],
  episodeFile: [
    "{title}",
    "{year}",
    "{season}",
    "{season:02d}",
    "{episode}",
    "{episode:02d}",
    "{epTitle}",
    "{resolution}",
    "{codec}",
    "{tmdbId}",
    "{imdbId}",
  ],
};

function transliterateAscii(s: string): string {
  return s
    .replace(/Ä/g, "Ae")
    .replace(/Ö/g, "Oe")
    .replace(/Ü/g, "Ue")
    .replace(/ä/g, "ae")
    .replace(/ö/g, "oe")
    .replace(/ü/g, "ue")
    .replace(/ß/g, "ss")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "");
}

function renderSample(tmpl: string, vars: Record<string, string>, ascii: boolean, colon: string): string {
  let out = tmpl;
  for (const [k, v] of Object.entries(vars)) {
    out = out.split(`{${k}}`).join(v);
  }
  if (ascii) out = transliterateAscii(out);
  if (colon === "-") out = out.replaceAll(": ", " - ");
  out = out.replaceAll(":", colon);
  out = out.replace(/[/\\?*"<>|]/g, " ");
  out = out.replace(/\(\)/g, "").replace(/\[\]/g, "");
  out = out.replace(/\s+/g, " ").trim().replace(/^[ .-]+|[ .-]+$/g, "");
  return out || "(empty)";
}

export function RenamerView({
  scopedIds,
  modal = false,
  onClearScope,
  onRenamed,
}: {
  scopedIds: string[];
  modal?: boolean;
  onClearScope: () => void;
  onRenamed: (res: StudioRenameApplyResult) => void;
}) {
  const { toast } = useToast();
  const [templates, setTemplates] = useState<StudioRenameTemplates>(DEFAULT_TEMPLATES);
  const [kind, setKind] = useState<"" | "movie" | "tv">("");
  const [preview, setPreview] = useState<StudioRenamePreviewResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [applying, setApplying] = useState(false);
  const [savingTpl, setSavingTpl] = useState(false);

  // Diff filter & search
  const [statusFilter, setStatusFilter] = useState<"all" | "ready" | "conflicts">("all");
  const [search, setSearch] = useState("");

  // Active input tracking for clickable token chips
  const [activeField, setActiveField] = useState<TemplateFieldKey>("movieFolder");
  const inputRefs = useRef<Partial<Record<TemplateFieldKey, HTMLInputElement | null>>>({});

  // Infer effective scope when items come from Library selection
  const scopedKind = useMemo<"" | "movie" | "tv">(() => {
    if (scopedIds.length === 0) return "";
    const hasMovies = scopedIds.some((id) => id.startsWith("m:"));
    const hasTV = scopedIds.some((id) => id.startsWith("s:"));
    if (hasMovies && !hasTV) return "movie";
    if (hasTV && !hasMovies) return "tv";
    return "";
  }, [scopedIds]);

  const effectiveKind: "" | "movie" | "tv" = scopedIds.length > 0 ? scopedKind : kind;
  const showMovieFields = effectiveKind === "" || effectiveKind === "movie";
  const showTvFields = effectiveKind === "" || effectiveKind === "tv";

  // Keep activeField aligned with visible fields
  useEffect(() => {
    if (effectiveKind === "movie" && !activeField.startsWith("movie")) {
      setActiveField("movieFolder");
    } else if (effectiveKind === "tv" && activeField.startsWith("movie")) {
      setActiveField("episodeFile");
    }
  }, [effectiveKind, activeField]);

  // Load saved renamer templates on mount
  useEffect(() => {
    api<{ templates?: StudioRenameTemplates | null }>("/api/studio/rename/templates")
      .then((res) => {
        if (res.templates && res.templates.movieFolder) {
          setTemplates({ ...DEFAULT_TEMPLATES, ...res.templates });
        }
      })
      .catch(() => {});
  }, []);

  const saveTemplates = async () => {
    setSavingTpl(true);
    try {
      await api("/api/studio/rename/templates", { method: "PUT", body: templates });
      toast("Renamer templates saved as default", "ok");
    } catch (e) {
      toast(`Could not save templates: ${(e as Error).message}`, "error");
    } finally {
      setSavingTpl(false);
    }
  };

  const applyPreset = (preset: StudioRenameTemplates) => {
    setTemplates((prev) => {
      if (effectiveKind === "movie") {
        return { ...prev, movieFolder: preset.movieFolder, movieFile: preset.movieFile };
      }
      if (effectiveKind === "tv") {
        return {
          ...prev,
          showFolder: preset.showFolder,
          seasonFolder: preset.seasonFolder,
          episodeFile: preset.episodeFile,
        };
      }
      return { ...preset, ascii: prev.ascii };
    });
  };

  // Invalidate any stale preview whenever templates, scope, or kind change
  useEffect(() => {
    setPreview(null);
    setStatusFilter("all");
  }, [templates, kind, scopedIds]);

  const runPreview = async () => {
    setLoading(true);
    try {
      const res = await api<StudioRenamePreviewResult>("/api/studio/rename/preview", {
        method: "POST",
        body: {
          ids: scopedIds.length ? scopedIds : undefined,
          kind: scopedIds.length ? "" : kind,
          templates,
        },
      });
      setPreview(res);
    } catch (e) {
      toast(`Preview failed: ${(e as Error).message}`, "error");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (scopedIds.length > 0) {
      void runPreview();
    }
  }, [scopedIds]);

  const applyRenames = async () => {
    if (!preview || preview.total === 0) return;
    const runnable = preview.total - preview.conflicts;
    if (runnable <= 0) {
      toast("No conflict-free renames to apply", "error");
      return;
    }
    if (!window.confirm(`Rename ${runnable.toLocaleString()} item${runnable === 1 ? "" : "s"} on disk?`)) {
      return;
    }
    setApplying(true);
    try {
      const res = await api<StudioRenameApplyResult>("/api/studio/rename/apply", {
        method: "POST",
        body: {
          ids: scopedIds.length ? scopedIds : undefined,
          kind: scopedIds.length ? "" : kind,
          templates,
        },
      });
      toast(
        `Renamed ${res.renamed} item${res.renamed === 1 ? "" : "s"}${res.skipped ? ` · ${res.skipped} skipped` : ""}${res.errors?.length ? ` · ${res.errors.length} errors` : ""}`,
        res.errors?.length ? "error" : "ok",
      );
      onRenamed(res);
      const cleanSuccess = res.renamed > 0 && res.skipped === 0 && !(res.errors?.length);
      if (modal && cleanSuccess) {
        onClearScope();
        return;
      }
      if (!res.idMap || Object.keys(res.idMap).length === 0) {
        await runPreview();
      } else {
        setPreview(null);
      }
    } catch (e) {
      toast(`Rename failed: ${(e as Error).message}`, "error");
    } finally {
      setApplying(false);
    }
  };

  const insertToken = (token: string) => {
    const key = activeField;
    const el = inputRefs.current[key];
    setTemplates((prev) => {
      const cur = prev[key];
      if (el && typeof el.selectionStart === "number" && typeof el.selectionEnd === "number") {
        const start = el.selectionStart;
        const end = el.selectionEnd;
        const next = cur.slice(0, start) + token + cur.slice(end);
        requestAnimationFrame(() => {
          el.focus();
          const pos = start + token.length;
          el.setSelectionRange(pos, pos);
        });
        return { ...prev, [key]: next };
      }
      return { ...prev, [key]: cur ? `${cur} ${token}` : token };
    });
  };

  const moviePreviewPath = useMemo(() => {
    const vars = {
      title: "Amélie",
      originalTitle: "Le Fabuleux Destin d'Amélie Poulain",
      year: "2001",
      resolution: "1080p",
      codec: "HEVC",
      tmdbId: "194",
      imdbId: "tt0211915",
    };
    const folder = renderSample(templates.movieFolder, vars, templates.ascii, "-");
    const stem = renderSample(templates.movieFile, vars, templates.ascii, "-");
    return `${folder}/${stem}.mkv`;
  }, [templates.movieFolder, templates.movieFile, templates.ascii]);

  const tvPreviewPath = useMemo(() => {
    const show = renderSample(
      templates.showFolder,
      { title: "Breaking Bad", year: "2008", tmdbId: "1396", imdbId: "tt0903747" },
      templates.ascii,
      " ",
    );
    const season = renderSample(
      templates.seasonFolder,
      { season: "1", "season:02d": "01" },
      templates.ascii,
      " ",
    );
    const ep = renderSample(
      templates.episodeFile,
      {
        title: "Breaking Bad",
        year: "2008",
        season: "1",
        "season:02d": "01",
        episode: "1",
        "episode:02d": "01",
        epTitle: "Pilot",
        resolution: "1080p",
        codec: "H264",
        tmdbId: "1396",
        imdbId: "tt0903747",
      },
      templates.ascii,
      "-",
    );
    return `${show}/${season}/${ep}.mkv`;
  }, [templates.showFolder, templates.seasonFolder, templates.episodeFile, templates.ascii]);

  const runnableCount = preview ? preview.total - preview.conflicts : 0;
  const previewOps = preview?.ops || [];

  const visibleOps = useMemo(() => {
    if (!preview) return [];
    const q = search.trim().toLowerCase();
    return (preview.ops || []).filter((op) => {
      if (statusFilter === "ready" && op.conflict) return false;
      if (statusFilter === "conflicts" && !op.conflict) return false;
      if (q) {
        const hay = `${op.title} ${op.oldRel} ${op.newRel} ${op.conflict || ""}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [preview, statusFilter, search]);

  const groupedOps = useMemo(() => {
    const groups: Array<{
      key: string;
      title: string;
      kind: string;
      conflicts: number;
      ops: typeof visibleOps;
    }> = [];
    const byKey = new Map<string, (typeof groups)[number]>();
    for (const op of visibleOps) {
      const k = op.titleId || op.title;
      let g = byKey.get(k);
      if (!g) {
        g = { key: k, title: op.title, kind: op.kind, conflicts: 0, ops: [] };
        byKey.set(k, g);
        groups.push(g);
      }
      if (op.conflict) g.conflicts++;
      g.ops.push(op);
    }
    return groups;
  }, [visibleOps]);

  const activeFieldLabel =
    [...MOVIE_FIELDS, ...TV_FIELDS].find((f) => f.key === activeField)?.label || "Template";
  const tokensForActive = FIELD_TOKENS[activeField] || [];

  const scopeLabel = useMemo(() => {
    if (scopedIds.length === 0) return "";
    if (scopedKind === "movie") {
      return `${scopedIds.length} selected movie${scopedIds.length === 1 ? "" : "s"}`;
    }
    if (scopedKind === "tv") {
      return `${scopedIds.length} selected TV show${scopedIds.length === 1 ? "" : "s"}`;
    }
    return `${scopedIds.length} selected titles`;
  }, [scopedIds, scopedKind]);

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Top workstation toolbar */}
      <div className="shrink-0 border-b border-line bg-panel px-4 py-2.5 flex flex-wrap items-center gap-2">
        {scopedIds.length > 0 ? (
          <div className="inline-flex items-center gap-2 rounded-md border border-accent/35 bg-accent-soft px-2.5 h-7 text-[12.5px] text-accent">
            <span className="font-medium">Scope: {scopeLabel}</span>
            {!modal && (
              <button
                type="button"
                onClick={onClearScope}
                className="rounded px-1 text-accent/80 hover:text-ink hover:bg-surface/60 cursor-pointer"
                title="Clear selection scope and rename across libraries"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            )}
          </div>
        ) : (
          <div className="inline-flex rounded-md border border-line bg-surface p-0.5">
            {(
              [
                ["", "All"],
                ["movie", "Movies"],
                ["tv", "TV Shows"],
              ] as const
            ).map(([k, label]) => (
              <button
                key={k || "all"}
                type="button"
                onClick={() => setKind(k)}
                className={cx(
                  "h-6 rounded px-2.5 text-[12.5px] font-medium transition-colors cursor-pointer",
                  kind === k ? "bg-surface-2 text-ink shadow-sm" : "text-ink-3 hover:text-ink-2",
                )}
              >
                {label}
              </button>
            ))}
          </div>
        )}

        <div className="h-4 w-px bg-line hidden sm:block" />

        <div className="flex items-center gap-1">
          <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3 mr-1">Preset</span>
          <Button size="xs" variant="ghost" onClick={() => applyPreset(DEFAULT_TEMPLATES)}>
            <RotateCcw className="h-3 w-3" />
            Standard
          </Button>
          <Button size="xs" variant="ghost" onClick={() => applyPreset(QUALITY_TEMPLATES)}>
            With quality
          </Button>
        </div>

        <label className="inline-flex items-center gap-1.5 text-[12.5px] text-ink-2 cursor-pointer ml-1">
          <input
            type="checkbox"
            checked={templates.ascii}
            onChange={(e) => setTemplates((p) => ({ ...p, ascii: e.target.checked }))}
            className="accent-accent"
          />
          ASCII (ä → ae)
        </label>

        <div className="ml-auto flex flex-wrap items-center gap-1.5">
          <Button size="sm" variant="ghost" loading={savingTpl} onClick={() => void saveTemplates()}>
            <Save className="h-3.5 w-3.5" />
            Save default
          </Button>
          <Button
            size="sm"
            variant={preview ? "secondary" : "primary"}
            loading={loading}
            onClick={() => void runPreview()}
          >
            <Eye className="h-3.5 w-3.5" />
            Dry-run preview
          </Button>
          {preview && runnableCount > 0 && (
            <Button size="sm" variant="primary" loading={applying} onClick={() => void applyRenames()}>
              <Play className="h-3.5 w-3.5" />
              Apply {runnableCount.toLocaleString()}
            </Button>
          )}
        </div>
      </div>

      {/* Context-aware naming templates strip */}
      <div className="shrink-0 border-b border-line bg-rail px-4 py-3 flex flex-col gap-3">
        {showMovieFields && (
          <div className="flex flex-col gap-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                <Film className="h-3 w-3 text-ink-3" />
                Movies
              </span>
              <span className="truncate font-mono text-[12px] text-ink-3" title={moviePreviewPath}>
                Example: <span className="text-ink-2">{moviePreviewPath}</span>
              </span>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
              {MOVIE_FIELDS.map(({ key, label, hint }) => (
                <label key={key} className="flex flex-col gap-1">
                  <div className="flex items-baseline justify-between gap-2">
                    <span
                      className={cx(
                        "text-[11.5px] font-semibold uppercase tracking-wider",
                        activeField === key ? "text-accent" : "text-ink-3",
                      )}
                    >
                      {label}
                    </span>
                    <span className="text-[11.5px] text-ink-3 truncate">{hint}</span>
                  </div>
                  <input
                    ref={(el) => {
                      inputRefs.current[key] = el;
                    }}
                    value={templates[key]}
                    onFocus={() => setActiveField(key)}
                    onChange={(e) => setTemplates((p) => ({ ...p, [key]: e.target.value }))}
                    spellCheck={false}
                    className={cx(
                      "h-8 rounded-md border bg-surface px-2.5 font-mono text-[12.5px] text-ink outline-none transition-colors",
                      activeField === key ? "border-accent" : "border-line-strong focus:border-accent",
                    )}
                  />
                </label>
              ))}
            </div>
          </div>
        )}

        {showMovieFields && showTvFields && <div className="h-px bg-line" />}

        {showTvFields && (
          <div className="flex flex-col gap-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                <Tv className="h-3 w-3 text-ink-3" />
                TV Shows
              </span>
              <span className="truncate font-mono text-[12px] text-ink-3" title={tvPreviewPath}>
                Example: <span className="text-ink-2">{tvPreviewPath}</span>
              </span>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-3 gap-2.5">
              {TV_FIELDS.map(({ key, label, hint }) => (
                <label key={key} className="flex flex-col gap-1">
                  <div className="flex items-baseline justify-between gap-2">
                    <span
                      className={cx(
                        "text-[11.5px] font-semibold uppercase tracking-wider",
                        activeField === key ? "text-accent" : "text-ink-3",
                      )}
                    >
                      {label}
                    </span>
                    <span className="text-[11.5px] text-ink-3 truncate">{hint}</span>
                  </div>
                  <input
                    ref={(el) => {
                      inputRefs.current[key] = el;
                    }}
                    value={templates[key]}
                    onFocus={() => setActiveField(key)}
                    onChange={(e) => setTemplates((p) => ({ ...p, [key]: e.target.value }))}
                    spellCheck={false}
                    className={cx(
                      "h-8 rounded-md border bg-surface px-2.5 font-mono text-[12.5px] text-ink outline-none transition-colors",
                      activeField === key ? "border-accent" : "border-line-strong focus:border-accent",
                    )}
                  />
                </label>
              ))}
            </div>
          </div>
        )}

        {/* Clickable tokens for the currently focused field */}
        <div className="flex flex-wrap items-center gap-1.5 pt-2 border-t border-line">
          <span className="text-[11.5px] font-medium text-ink-3 mr-1">
            Insert into <span className="text-ink-2">{activeFieldLabel}</span>:
          </span>
          {tokensForActive.map((tok) => (
            <button
              key={tok}
              type="button"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => insertToken(tok)}
              className="rounded border border-line-strong bg-surface px-1.5 py-0.5 font-mono text-[11.5px] text-ink-2 hover:border-accent hover:text-accent transition-colors cursor-pointer"
            >
              {tok}
            </button>
          ))}
          <span className="ml-auto text-[11.5px] text-ink-3 hidden xl:inline">
            Companion files (.nfo, subtitles, stills) move automatically with each video.
          </span>
        </div>
      </div>

      {/* Preview filter & summary bar */}
      <div className="shrink-0 flex flex-wrap items-center gap-2 border-b border-line bg-panel px-4 py-2">
        {preview ? (
          <>
            <Pill active={statusFilter === "all"} count={preview.total} onClick={() => setStatusFilter("all")}>
              Planned
            </Pill>
            <Pill
              active={statusFilter === "ready"}
              count={runnableCount}
              tone="ok"
              onClick={() => setStatusFilter("ready")}
            >
              Ready
            </Pill>
            {preview.conflicts > 0 && (
              <Pill
                active={statusFilter === "conflicts"}
                count={preview.conflicts}
                tone="warn"
                onClick={() => setStatusFilter("conflicts")}
              >
                Conflicts
              </Pill>
            )}
            <span className="text-[12.5px] text-ink-3 tabular-nums ml-1">
              {(preview.unchanged || 0).toLocaleString()} already matching
            </span>
          </>
        ) : (
          <span className="text-[12.5px] text-ink-3">
            No preview loaded — click <strong className="font-medium text-ink-2">Dry-run preview</strong> to inspect exact file changes before renaming.
          </span>
        )}

        {preview && previewOps.length > 0 && (
          <label className="relative ml-auto flex items-center w-60">
            <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={`Filter ${visibleOps.length.toLocaleString()} paths…`}
              className="h-7 w-full rounded-md border border-line-strong bg-surface pl-8 pr-2.5 text-xs text-ink placeholder:text-ink-3 outline-none focus:border-accent"
            />
          </label>
        )}
      </div>

      {/* Full-bleed grouped stacked diff list */}
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
        <div className="flex-1 overflow-y-auto">
          {!preview ? (
            <EmptyBox
              icon={<FolderEdit className="h-7 w-7" />}
              title="Ready to preview"
              subtitle="Adjust your naming rules above and run a dry-run preview. Nothing on disk is modified until you click Apply."
              action={
                <Button size="sm" variant="primary" loading={loading} onClick={() => void runPreview()}>
                  <Eye className="h-3.5 w-3.5" />
                  Run preview
                </Button>
              }
            />
          ) : previewOps.length === 0 ? (
            <EmptyBox
              icon={<Check className="h-7 w-7 text-ok" />}
              title="Everything already matches"
              subtitle={`${(preview.unchanged || 0).toLocaleString()} item${preview.unchanged === 1 ? "" : "s"} already match the active naming template.`}
            />
          ) : visibleOps.length === 0 ? (
            <EmptyBox
              title="No matching operations"
              subtitle="Try clearing the search or status filter."
              action={
                <Button
                  size="xs"
                  variant="secondary"
                  onClick={() => {
                    setStatusFilter("all");
                    setSearch("");
                  }}
                >
                  Reset filter
                </Button>
              }
            />
          ) : (
            <div className="divide-y divide-line">
              {groupedOps.map((group) => (
                <div key={group.key}>
                  {/* Title group header */}
                  <div className="sticky top-0 z-10 flex items-center justify-between gap-2 border-b border-line bg-rail px-4 py-1.5 text-xs">
                    <div className="flex items-center gap-2 min-w-0">
                      {group.kind === "tv" ? (
                        <Tv className="h-3.5 w-3.5 shrink-0 text-ink-3" />
                      ) : (
                        <Film className="h-3.5 w-3.5 shrink-0 text-ink-3" />
                      )}
                      <span className="truncate font-semibold text-ink">{group.title}</span>
                      <span className="text-[11.5px] text-ink-3 tabular-nums shrink-0">
                        {group.ops.length} rename{group.ops.length === 1 ? "" : "s"}
                      </span>
                    </div>
                    {group.conflicts > 0 && (
                      <span className="inline-flex items-center gap-1 rounded border border-warn/35 bg-warn/12 px-1.5 py-0 text-[11px] font-medium text-warn tabular-nums shrink-0">
                        <AlertTriangle className="h-3 w-3" />
                        {group.conflicts} conflict{group.conflicts === 1 ? "" : "s"}
                      </span>
                    )}
                  </div>

                  {/* Vertically aligned old/new diff rows */}
                  <div className="divide-y divide-line/60">
                    {group.ops.map((op, i) => (
                      <div
                        key={`${op.oldPath}-${i}`}
                        className={cx(
                          "flex items-start justify-between gap-4 px-4 py-2 transition-colors",
                          op.conflict ? "bg-warn/6" : "hover:bg-surface/60",
                        )}
                      >
                        <div className="flex items-start gap-3 min-w-0 flex-1">
                          <div className="mt-0.5 inline-flex items-center gap-1 rounded border border-line bg-panel px-1.5 py-0.5 font-mono text-[10.5px] uppercase text-ink-3 shrink-0 w-[56px] justify-center">
                            {op.opType === "dir" ? (
                              <Folder className="h-3 w-3 text-accent shrink-0" />
                            ) : (
                              <FileVideo className="h-3 w-3 text-ink-3 shrink-0" />
                            )}
                            <span>{op.opType}</span>
                          </div>

                          <div className="min-w-0 flex-1 flex flex-col gap-0.5 font-mono text-[12.5px] leading-snug">
                            <div className="flex items-baseline gap-1.5 min-w-0 text-ink-3" title={op.oldRel}>
                              <span className="select-none shrink-0 font-semibold text-ink-3/70">−</span>
                              <span className="break-all">{op.oldRel}</span>
                            </div>
                            <div
                              className={cx(
                                "flex items-baseline gap-1.5 min-w-0",
                                op.conflict ? "text-warn" : "text-ok",
                              )}
                              title={op.newRel}
                            >
                              <span className="select-none shrink-0 font-semibold">+</span>
                              <span className="break-all">{op.newRel}</span>
                            </div>
                          </div>
                        </div>

                        <div className="flex items-center gap-1.5 shrink-0 pt-0.5">
                          {op.companions ? (
                            <span className="rounded border border-line bg-surface px-1.5 py-0.5 text-[11.5px] text-ink-2 tabular-nums">
                              +{op.companions} companion{op.companions === 1 ? "" : "s"}
                            </span>
                          ) : null}
                          {op.conflict ? (
                            <span className="inline-flex items-center gap-1 rounded border border-warn/35 bg-warn/12 px-2 py-0.5 text-[11.5px] font-medium text-warn">
                              <AlertTriangle className="h-3 w-3 shrink-0" />
                              <span>{op.conflict}</span>
                            </span>
                          ) : (
                            <span className="text-[11.5px] text-ok font-medium">Ready</span>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
