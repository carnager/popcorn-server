import { useEffect, useState } from "react";
import { AlertTriangle, Check, Eye, FolderEdit, Play, RotateCcw, Save } from "lucide-react";
import { api } from "../lib/api";
import { cx } from "../lib/format";
import type {
  StudioRenameApplyResult,
  StudioRenamePreviewResult,
  StudioRenameTemplates,
} from "../lib/types";
import { Button, EmptyBox, Pill } from "../components/ui";
import { useToast } from "../components/Toast";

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

export function RenamerView({
  scopedIds,
  onClearScope,
  onRenamed,
}: {
  scopedIds: string[];
  onClearScope: () => void;
  onRenamed: () => void;
}) {
  const { toast } = useToast();
  const [templates, setTemplates] = useState<StudioRenameTemplates>(DEFAULT_TEMPLATES);
  const [kind, setKind] = useState<"" | "movie" | "tv">("");
  const [preview, setPreview] = useState<StudioRenamePreviewResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [applying, setApplying] = useState(false);
  const [savingTpl, setSavingTpl] = useState(false);

  // Load saved renamer templates on mount.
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

  // Invalidate any stale preview whenever templates, scope, or kind change.
  useEffect(() => {
    setPreview(null);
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
      onRenamed();
      await runPreview();
    } catch (e) {
      toast(`Rename failed: ${(e as Error).message}`, "error");
    } finally {
      setApplying(false);
    }
  };

  const runnableCount = preview ? preview.total - preview.conflicts : 0;

  return (
    <div className="flex h-full flex-col overflow-hidden p-4 gap-4">
      {/* Template config card */}
      <div className="shrink-0 rounded-xl border border-line bg-surface p-4 flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="font-display text-base font-bold text-ink flex items-center gap-2">
              <FolderEdit className="h-4 w-4 text-accent" />
              File & Folder Renamer
            </h2>
            <p className="text-xs text-ink-3">
              Companion files (.nfo, subtitles, episode stills) move automatically with each video. Always preview first.
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            <Button size="xs" variant="ghost" onClick={() => setTemplates(DEFAULT_TEMPLATES)}>
              <RotateCcw className="h-3 w-3" />
              Popcorn Default
            </Button>
            <Button size="xs" variant="ghost" onClick={() => setTemplates(QUALITY_TEMPLATES)}>
              With Quality Tags
            </Button>
            <Button size="xs" variant="secondary" loading={savingTpl} onClick={() => void saveTemplates()}>
              <Save className="h-3 w-3" />
              Save default
            </Button>
          </div>
        </div>

        {/* Scope selector */}
        <div className="flex flex-wrap items-center gap-2">
          {scopedIds.length > 0 ? (
            <div className="inline-flex items-center gap-2 rounded-md border border-accent/35 bg-accent-soft px-2.5 py-1 text-xs text-accent">
              <span>Scoped to {scopedIds.length} selected title{scopedIds.length === 1 ? "" : "s"} from Library</span>
              <button type="button" onClick={onClearScope} className="underline hover:text-ink cursor-pointer">
                Switch to full library
              </button>
            </div>
          ) : (
            <div className="flex items-center gap-1.5">
              <Pill active={kind === ""} onClick={() => setKind("")}>All libraries</Pill>
              <Pill active={kind === "movie"} onClick={() => setKind("movie")}>Movies only</Pill>
              <Pill active={kind === "tv"} onClick={() => setKind("tv")}>TV Shows only</Pill>
            </div>
          )}

          <label className="ml-auto inline-flex items-center gap-1.5 text-xs text-ink-2 cursor-pointer">
            <input
              type="checkbox"
              checked={templates.ascii}
              onChange={(e) => setTemplates((p) => ({ ...p, ascii: e.target.checked }))}
              className="accent-accent"
            />
            Transliterate umlauts/accents (ä → ae)
          </label>
        </div>

        {/* Template inputs */}
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-5 gap-2.5">
          {(
            [
              ["movieFolder", "Movie Folder"],
              ["movieFile", "Movie File Stem"],
              ["showFolder", "Show Folder"],
              ["seasonFolder", "Season Folder"],
              ["episodeFile", "Episode File Stem"],
            ] as const
          ).map(([key, label]) => (
            <label key={key} className="flex flex-col gap-1">
              <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">{label}</span>
              <input
                value={templates[key]}
                onChange={(e) => setTemplates((p) => ({ ...p, [key]: e.target.value }))}
                className="h-7 rounded-md border border-line-strong bg-panel px-2.5 font-mono text-[12.5px] text-ink outline-none focus:border-accent"
              />
            </label>
          ))}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 pt-1 border-t border-line">
          <div className="text-[12.5px] text-ink-3 font-mono">
            Tokens: {"{title}"} {"{originalTitle}"} {"{year}"} {"{season}"} {"{season:02d}"} {"{episode:02d}"} {"{epTitle}"} {"{resolution}"} {"{codec}"} {"{tmdbId}"}
          </div>
          <div className="flex items-center gap-2">
            <Button size="sm" variant="secondary" loading={loading} onClick={runPreview}>
              <Eye className="h-3.5 w-3.5" />
              Dry-run preview
            </Button>
            {preview && runnableCount > 0 && (
              <Button size="sm" variant="primary" loading={applying} onClick={applyRenames}>
                <Play className="h-3.5 w-3.5" />
                Apply {runnableCount.toLocaleString()} rename{runnableCount === 1 ? "" : "s"}
              </Button>
            )}
          </div>
        </div>
      </div>

      {/* Preview diff table */}
      <div className="flex min-h-0 flex-1 flex-col rounded-xl border border-line bg-surface overflow-hidden">
        <div className="flex items-center justify-between border-b border-line bg-panel px-3.5 py-2 text-xs">
          {preview ? (
            <div className="flex items-center gap-3 tabular-nums">
              <span className="font-semibold text-ink">{preview.total.toLocaleString()} planned changes</span>
              <span className="text-ink-3">{preview.unchanged.toLocaleString()} already matching</span>
              {preview.conflicts > 0 && (
                <span className="inline-flex items-center gap-1 text-warn">
                  <AlertTriangle className="h-3.5 w-3.5" />
                  {preview.conflicts} conflict{preview.conflicts === 1 ? "" : "s"} (will be skipped)
                </span>
              )}
            </div>
          ) : (
            <span className="text-ink-3">Click Dry-run preview to see exact before/after paths.</span>
          )}
        </div>

        <div className="flex-1 overflow-y-auto divide-y divide-line/60 font-mono text-[12.5px]">
          {!preview ? (
            <EmptyBox
              icon={<FolderEdit className="h-7 w-7" />}
              title="Ready to preview"
              subtitle="Adjust your templates above and click Dry-run preview. Nothing is touched until you click Apply."
            />
          ) : preview.ops.length === 0 ? (
            <EmptyBox
              icon={<Check className="h-7 w-7 text-ok" />}
              title="Everything already matches"
              subtitle={`${preview.unchanged.toLocaleString()} titles already match the active naming template.`}
            />
          ) : (
            preview.ops.map((op, i) => (
              <div
                key={`${op.oldPath}-${i}`}
                className={cx(
                  "flex flex-col gap-0.5 px-3.5 py-2",
                  op.conflict ? "bg-warn/5" : "hover:bg-surface-2/40",
                )}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <span className="rounded bg-panel border border-line px-1.5 py-0 text-[11px] uppercase text-ink-3 shrink-0">
                      {op.opType}
                    </span>
                    <span className="truncate text-ink-3">{op.oldRel}</span>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    {op.companions ? (
                      <span className="text-[11.5px] text-ink-3">+{op.companions} companion{op.companions === 1 ? "" : "s"}</span>
                    ) : null}
                    {op.conflict && (
                      <span className="rounded bg-warn/15 px-1.5 py-0.5 text-[11.5px] text-warn font-sans">
                        {op.conflict}
                      </span>
                    )}
                  </div>
                </div>
                <div className={cx("truncate pl-11", op.conflict ? "text-warn" : "text-ok")}>
                  → {op.newRel}
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
