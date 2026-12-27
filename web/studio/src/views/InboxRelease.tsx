import React, { useEffect, useState } from "react";
import { AlertTriangle, Check, Download, Film, Folder, RotateCcw, Star, Tv } from "lucide-react";
import { api, q, tmdbPosterUrl } from "../lib/api";
import { cx, formatBytes } from "../lib/format";
import { formatRuntime, importProgress, isShow, trackLanguages } from "../lib/inbox";
import type {
  Candidate,
  InboxSummary,
  JobView,
  PlannedFile,
  ReleaseDetail,
  ReleaseInfo,
  StudioLib,
  TitlePreviewData,
} from "../lib/types";
import { Button } from "../components/ui";
import { useToast } from "../components/Toast";

// The page already says these through its state or the match picker.
const OBVIOUS_BLOCKERS = ["Choose what this is", "Confirm the match first", "Still downloading", "Nothing new to add"];

const FILE_STATE: Record<string, string> = { exists: "In library", excluded: "Left out", unresolved: "Needs a number" };

// A quiet button lines its text up with the page when it comes first.
const QUIET = "px-3! first:-ml-3";

function ImportStatus({ job, disconnected, onCancel }: { job: JobView; disconnected: boolean; onCancel?: () => void }) {
  const { label, pct, final } = importProgress(job);
  const text = disconnected ? "Connection lost, reconnecting…" : label;
  return (
    <div className="flex h-9 max-w-md items-center gap-4">
      <div className="min-w-0 flex-1">
        <div className="mb-1.5 truncate text-xs text-ink-2 tabular-nums">{text}</div>
        <div role="progressbar" aria-label="Import progress" aria-valuenow={pct} aria-valuetext={text} className="h-1 overflow-hidden rounded-full bg-surface-2">
          <div className="h-full rounded-full bg-accent transition-[width] duration-700 ease-out" style={{ width: `${pct}%` }} />
        </div>
      </div>
      {/* Keeps its space once the import can no longer be cancelled. */}
      <Button variant="ghost" className={cx((final || !onCancel) && "invisible")} onClick={onCancel}>Cancel</Button>
    </div>
  );
}

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-7 items-center gap-3 text-xs">
      <dt className="w-20 shrink-0 text-ink-3">{label}</dt>
      <dd className="min-w-0 wrap-anywhere text-ink">{children}</dd>
    </div>
  );
}

export function InboxRelease({
  release,
  job,
  importError,
  libraries,
  disconnected,
  confirmingDelete,
  deleting,
  onImport,
  onCancelJob,
  onToggleSkip,
  onDelete,
  onRemoveManual,
  onRescan,
  onReload,
}: {
  release: InboxSummary;
  job?: JobView;
  importError?: string;
  libraries: StudioLib[];
  disconnected: boolean;
  confirmingDelete: boolean;
  deleting: boolean;
  onImport: () => void;
  onCancelJob: (id: number) => void;
  onToggleSkip: () => void;
  onDelete: () => void;
  onRemoveManual: () => void;
  onRescan: () => void;
  onReload: () => void;
}) {
  const { toast } = useToast();
  const [detail, setDetail] = useState<ReleaseDetail | null>(null);
  const [info, setInfo] = useState<ReleaseInfo | null>(null);
  const [infoLoading, setInfoLoading] = useState(true);
  const [previewData, setPreview] = useState<TitlePreviewData | null>(null);
  const [filesToggled, setFilesToggled] = useState<boolean | null>(null);

  const [editMatch, setEditMatch] = useState(false);
  const [matchQ, setMatchQ] = useState(release.match?.title || release.title || "");
  const [matchKind, setMatchKind] = useState<"movie" | "tv">(isShow(release) ? "tv" : "movie");
  const [matchHits, setMatchHits] = useState<Candidate[] | null>(null);
  const [searching, setSearching] = useState(false);

  const base = `/api/inbox/releases/${encodeURIComponent(release.id)}`;
  const match = release.match;
  const ignored = release.status === "ignored";
  const skipped = release.status === "skipped";
  const settling = release.status === "busy";

  // A refresh keeps what is on screen until the new answer arrives.
  useEffect(() => {
    let live = true;
    api<ReleaseDetail>(base).then((d) => live && setDetail(d)).catch(() => {});
    return () => { live = false; };
  }, [base, release.status, match?.id, match?.kind]);

  useEffect(() => {
    if (!match) return;
    let live = true;
    api<TitlePreviewData>(q("/api/inbox/preview", { kind: match.kind, id: match.id }))
      .then((p) => live && setPreview(p))
      .catch(() => {});
    return () => { live = false; };
  }, [match?.id, match?.kind]);

  useEffect(() => {
    if (ignored || !release.fileCount) {
      setInfoLoading(false);
      return;
    }
    let live = true;
    setInfoLoading(true);
    api<ReleaseInfo>(`${base}/info`)
      .then((i) => live && setInfo(i))
      .catch(() => {})
      .finally(() => live && setInfoLoading(false));
    return () => { live = false; };
  }, [base, ignored, settling, release.fileCount]);

  const saveChoice = async (body: unknown) => {
    await api(`${base}/choice`, { method: "PUT", body });
    setDetail(await api<ReleaseDetail>(base));
    onReload();
  };

  const pickCandidate = async (c: Candidate) => {
    try {
      const prevKind = detail?.choice?.kind || match?.kind;
      const keepLib = prevKind === c.kind ? detail?.choice?.libraryId : undefined;
      await saveChoice({ ...(detail?.choice || {}), kind: c.kind, tmdbId: c.id, libraryId: keepLib, skip: false });
      setEditMatch(false);
      toast(`Matched to ${c.title}`, "ok");
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const updateTargetLibrary = async (libraryId: string) => {
    try {
      await saveChoice({ ...(detail?.choice || {}), libraryId, skip: false });
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const updateFileChoice = async (f: PlannedFile, patch: { season?: number; episode?: number; excluded?: boolean }) => {
    if (!detail) return;
    const files = { ...(detail.choice?.files || {}) };
    const prev = files[f.source] || {
      season: f.numbered ? f.season : undefined,
      episode: f.numbered ? f.episode : undefined,
      excluded: f.excluded,
    };
    files[f.source] = { ...prev, ...patch };
    try {
      await saveChoice({
        kind: detail.choice?.kind || detail.match?.kind,
        tmdbId: detail.choice?.tmdbId || detail.match?.id,
        libraryId: detail.choice?.libraryId,
        files,
      });
    } catch (e) {
      toast((e as Error).message, "error");
    }
  };

  const searchTMDb = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!matchQ.trim()) return;
    setSearching(true);
    try {
      setMatchHits((await api<Candidate[]>(q("/api/inbox/search", { q: matchQ.trim(), kind: matchKind }))) || []);
    } catch (err) {
      toast((err as Error).message, "error");
    } finally {
      setSearching(false);
    }
  };

  const preview = match && previewData?.id === match.id ? previewData : null;
  const plan = detail?.plan;
  const files = plan?.files || [];
  const show = (plan?.kind || (isShow(release) ? "tv" : "movie")) === "tv";
  const targetLibs = libraries.filter((l) => l.type === (show ? "tv" : "movies"));
  const libraryId = plan?.libraryId || detail?.choice?.libraryId || targetLibs[0]?.id || "";
  const libraryName = libraries.find((l) => l.id === libraryId)?.name || libraryId;

  const unconfirmed = Boolean(match && release.status === "review" && plan?.blockers?.includes("Confirm the match first"));
  const canImport = Boolean(
    match && !ignored && !settling && release.status !== "in_library" &&
      (plan ? plan.ready : release.status === "new" || release.status === "partial"),
  );
  const picking = !ignored && !job && (editMatch || !match || unconfirmed);

  const blockers = (plan?.blockers || []).map((b) =>
    b === "Some files have no target yet" && show ? "Give each file a season and episode number, or leave it out" : b,
  );
  const problems = [importError && `The last import failed: ${importError}`, detail?.matchError, ...blockers].filter(
    (b): b is string => Boolean(b) && !OBVIOUS_BLOCKERS.includes(b!),
  );
  const notice = release.status === "review" ? (problems.length ? "" : release.statusText)
    : release.status === "in_library" ? "Already in your library"
    : skipped ? "Skipped"
    : settling ? "Still downloading. You can import it once the file is complete."
    : "";

  // Files open by themselves only when one of them needs a decision.
  const needsFiles = !unconfirmed && !job && files.some((f) => f.state === "unresolved" || (f.state === "new" && f.note));
  const filesOpen = filesToggled ?? (needsFiles || (files.length > 1 && problems.length > 0));

  const title = preview?.title || match?.title || release.title;
  const year = preview?.year || match?.year || release.year;
  const overview = preview?.overview || match?.overview;
  const facts = [
    release.episodeLabel,
    formatRuntime(preview?.runtime),
    preview?.genres?.slice(0, 3).join(", "),
  ].filter(Boolean);
  const media = info?.details;
  const quality = [media?.resolution || release.quality, media?.hdr, formatBytes(release.size)].filter(Boolean).join(" · ");
  const waiting = infoLoading ? <span className="text-ink-3">…</span> : null;
  const audio = trackLanguages(media?.audio) || waiting;
  const subtitles = trackLanguages(media?.subtitles) || waiting;
  const candidates = matchHits ?? detail?.candidates ?? [];

  const deleteButton = release.incoming && (
    <Button variant={confirmingDelete ? "danger" : "ghost"} size="md" className={confirmingDelete ? undefined : QUIET} loading={deleting} onClick={onDelete}>
      {confirmingDelete ? "Delete files for good?" : ignored ? "Delete folder" : "Delete"}
    </Button>
  );
  const removeButton = release.manual && (
    <Button variant="ghost" size="md" className={QUIET} onClick={onRemoveManual} title="Keeps the files on disk">Remove from inbox</Button>
  );

  return (
    <div className="flex max-w-3xl flex-col gap-6 px-5 py-6 sm:px-8">
      <div className="flex items-start gap-5 sm:gap-6">
        <div className="flex aspect-[2/3] w-20 shrink-0 items-center justify-center overflow-hidden rounded-md bg-surface text-ink-3 sm:w-32">
          {match?.poster ? <img src={tmdbPosterUrl(match.poster, "w342")} alt="" className="h-full w-full object-cover" />
            : ignored ? <Folder size={24} /> : show ? <Tv size={24} /> : <Film size={24} />}
        </div>
        <div className="min-w-0 flex-1">
          <h2 className="font-display text-xl font-bold leading-snug text-ink wrap-anywhere">
            {title}{year ? <span className="ml-2 font-sans text-base font-normal text-ink-3 tabular-nums">{year}</span> : null}
          </h2>
          {!ignored && match && (
            <div className="mt-1 flex min-h-5 flex-wrap items-center gap-x-2 text-xs text-ink-2">
              <span>{facts.join(" · ")}</span>
              {preview?.rating ? (
                <span className="inline-flex items-center gap-1 tabular-nums"><Star className="h-3 w-3 fill-warn text-warn" />{preview.rating.toFixed(1)}</span>
              ) : null}
            </div>
          )}
          {ignored ? (
            <p className="mt-2 text-xs leading-relaxed text-ink-2">
              {release.reason || "No playable video here"}.{" "}
              {release.incoming ? "Probably leftovers from an earlier import, so it is safe to delete." : "There is nothing to import."}
            </p>
          ) : match ? (
            <p className="mt-3 line-clamp-3 min-h-[3.75rem] text-xs leading-5 text-ink-2" title={overview}>{overview}</p>
          ) : (
            <p className="mt-2 text-xs text-ink-3 wrap-anywhere">{release.entry}</p>
          )}
          {notice && !job && (
            <p className={cx("mt-3 text-xs", release.status === "review" ? "text-warn" : "text-ink-2")}>{notice}</p>
          )}
        </div>
      </div>

      {job ? (
        <ImportStatus job={job} disconnected={disconnected} onCancel={job.id ? () => onCancelJob(job.id) : undefined} />
      ) : (
        <div className="flex min-h-9 flex-wrap items-center gap-1">
          {ignored ? null : skipped ? (
            <>
              <Button variant="primary" size="md" onClick={onToggleSkip}><RotateCcw className="h-4 w-4" />Restore</Button>
              {canImport && <Button size="md" onClick={onImport}>Import anyway</Button>}
            </>
          ) : settling ? (
            <Button size="md" onClick={onRescan}>Check now</Button>
          ) : unconfirmed && match ? (
            <Button variant="primary" size="md" onClick={() => void pickCandidate(match)}><Check className="h-4 w-4" />Yes, this is it</Button>
          ) : canImport ? (
            <Button variant="primary" size="md" onClick={onImport}><Download className="h-4 w-4" />Import</Button>
          ) : null}
          {!ignored && match && !unconfirmed && (
            <Button variant="ghost" size="md" className={QUIET} aria-expanded={editMatch} onClick={() => setEditMatch((v) => !v)}>Wrong title?</Button>
          )}
          {!ignored && !skipped && release.status !== "in_library" && (
            <Button variant="ghost" size="md" className={QUIET} onClick={onToggleSkip}>Skip</Button>
          )}
          {deleteButton}
          {removeButton}
        </div>
      )}

      {problems.length > 0 && !ignored && !job && (
        <div className="flex flex-col gap-1.5 text-xs text-warn">
          {problems.map((p) => <div key={p} className="flex items-start gap-2"><AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />{p}</div>)}
        </div>
      )}

      {picking && (
        <section aria-label="Choose the title" className="flex flex-col gap-3">
          <h3 className="text-sm font-semibold text-ink">{unconfirmed ? "Not it? Pick another title" : "Which title is this?"}</h3>
          <form onSubmit={searchTMDb} className="flex flex-wrap items-center gap-2">
            <select
              aria-label="Type"
              value={matchKind}
              onChange={(e) => setMatchKind(e.target.value as "movie" | "tv")}
              className="h-9 rounded-md border border-line-strong bg-surface px-2 text-xs text-ink"
            >
              <option value="movie">Movie</option>
              <option value="tv">TV show</option>
            </select>
            <input
              aria-label="Title or TMDb ID"
              value={matchQ}
              onChange={(e) => setMatchQ(e.target.value)}
              placeholder="Title or TMDb ID"
              className="h-9 min-w-44 flex-1 rounded-md border border-line-strong bg-surface px-3 text-xs text-ink"
            />
            <Button type="submit" size="md" disabled={searching}>Search</Button>
          </form>
          {matchHits?.length === 0 && <p className="text-xs text-ink-3">Nothing found.</p>}
          {candidates.length > 0 && (
            <div className="-mx-2 flex max-h-72 flex-col overflow-y-auto">
              {candidates.map((c) => {
                const on = match?.id === c.id && match?.kind === c.kind;
                return (
                  <button
                    key={`${c.kind}:${c.id}`}
                    type="button"
                    onClick={() => void pickCandidate(c)}
                    className="flex w-full cursor-pointer items-center gap-3 rounded-md px-2 py-2 text-left hover:bg-surface-2"
                  >
                    <div className="h-12 w-8 shrink-0 overflow-hidden rounded bg-surface">
                      {c.poster && <img src={tmdbPosterUrl(c.poster, "w92")} alt="" className="h-full w-full object-cover" />}
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="text-xs font-medium text-ink">{c.title} {c.year ? <span className="font-normal text-ink-3">{c.year}</span> : null}</div>
                      <div className="truncate text-xs text-ink-3">{c.overview || (c.kind === "tv" ? "TV show" : "Movie")}</div>
                    </div>
                    {on && <Check className="h-4 w-4 shrink-0 text-accent" />}
                  </button>
                );
              })}
            </div>
          )}
        </section>
      )}

      {!ignored && (
        <dl className="border-t border-line pt-4">
          {match && !unconfirmed && libraryId && (
            <Fact label="Saves to">
              {targetLibs.length > 1 && detail && !plan?.existsAs && !job && release.status !== "in_library" ? (
                <select
                  aria-label="Destination library"
                  value={libraryId}
                  onChange={(e) => void updateTargetLibrary(e.target.value)}
                  className="h-7 cursor-pointer rounded-md border border-line-strong bg-surface px-1.5 text-xs text-ink"
                >
                  {targetLibs.map((l) => <option key={l.id} value={l.id}>{l.name || l.id}</option>)}
                </select>
              ) : libraryName}
            </Fact>
          )}
          {show && plan && plan.new + plan.existing > 0 && (
            <Fact label="Episodes">{[plan.new && `${plan.new} new`, plan.existing && `${plan.existing} already in your library`].filter(Boolean).join(" · ")}</Fact>
          )}
          <Fact label="Quality">{quality}</Fact>
          {audio && <Fact label="Audio">{audio}</Fact>}
          {subtitles && <Fact label="Subtitles">{subtitles}</Fact>}
        </dl>
      )}

      {!ignored && detail && (
        <details open={filesOpen} className="text-xs">
          <summary className="w-fit text-ink-3 hover:text-ink" onClick={(e) => { e.preventDefault(); setFilesToggled(!filesOpen); }}>
            {files.length > 1 ? `Files (${files.length})` : "File details"}
          </summary>
          <div className="flex flex-col gap-3">
            <div className="text-ink-3 wrap-anywhere">
              {release.entry}
              {media && (
                <div className="mt-1">
                  {[
                    media.codec,
                    media.bitrate ? `${(media.bitrate / 1e6).toFixed(1)} Mbit/s` : "",
                    ...(media.audio || []).map((a) => `${trackLanguages([a])} ${a.codec || ""} ${a.channels || ""}`.trim()),
                  ].filter(Boolean).join(" · ")}
                </div>
              )}
              {info?.note && <div className="mt-1">{info.note}</div>}
            </div>
            <div className="divide-y divide-line border-y border-line empty:hidden">
              {files.map((f) => (
                <div key={f.source} className={cx("flex flex-wrap items-center gap-x-4 gap-y-2 py-2.5", f.excluded && "opacity-60")}>
                  <div className="min-w-48 flex-1">
                    <div className="text-ink-2 wrap-anywhere" title={f.source}>{f.source.split("/").pop()}</div>
                    {f.target && f.state === "new" && <div className="mt-0.5 text-ink-3 wrap-anywhere">Saved as {f.target}</div>}
                    {f.state === "new" && f.note && <div className="mt-0.5 text-warn">{f.note}</div>}
                  </div>
                  {FILE_STATE[f.state] && (
                    <span className={f.state === "unresolved" ? "text-warn" : "text-ink-3"} title={f.note}>
                      {f.state === "unresolved" && f.numbered ? f.note : FILE_STATE[f.state]}
                    </span>
                  )}
                  {!job && show && (
                    <div className="flex items-center gap-2 text-ink-3">
                      {(["season", "episode"] as const).map((part) => (
                        <label key={part} className="inline-flex items-center gap-1.5">
                          {part === "season" ? "Season" : "Episode"}
                          <input
                            key={`${f.source}:${f.numbered ? f[part] : ""}`}
                            type="number"
                            min={0}
                            defaultValue={f.numbered ? f[part] : ""}
                            onBlur={(e) => {
                              const v = parseInt(e.target.value, 10);
                              if (Number.isNaN(v) || (f.numbered && v === f[part])) return;
                              void updateFileChoice(f, part === "season"
                                ? { season: v, episode: f.episode || 1 }
                                : { season: f.season || 1, episode: v });
                            }}
                            className="h-7 w-12 rounded border border-line-strong bg-surface px-1.5 text-center text-xs text-ink"
                          />
                        </label>
                      ))}
                    </div>
                  )}
                  {!job && (files.length > 1 || f.excluded) && (
                    <Button variant="ghost" size="xs" onClick={() => void updateFileChoice(f, { excluded: !f.excluded })}>
                      {f.excluded ? "Include" : "Leave out"}
                    </Button>
                  )}
                </div>
              ))}
            </div>
          </div>
        </details>
      )}
    </div>
  );
}
