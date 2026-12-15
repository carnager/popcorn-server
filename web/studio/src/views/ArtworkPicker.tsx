import { useEffect, useMemo, useRef, useState } from "react";
import { Check, Image as ImageIcon, Loader2, RefreshCw, Sparkles, Upload } from "lucide-react";
import { api, studioArtworkUrl, q } from "../lib/api";
import { cx, formatBytes } from "../lib/format";
import type { StudioAssetStatus, StudioArtworkCandidate, StudioArtworkResponse, StudioTitleDetail } from "../lib/types";
import { Button, Pill } from "../components/ui";
import { useToast } from "../components/Toast";

type ArtKind = "poster" | "fanart" | "logo" | "season";
const EMPTY_SEASONS: NonNullable<StudioTitleDetail["seasons"]> = [];

export function ArtworkPicker({
  detail,
  initialKind = "poster",
  initialSeason = 1,
  onApplied,
}: {
  detail: StudioTitleDetail;
  initialKind?: ArtKind;
  initialSeason?: number;
  onApplied: () => void;
}) {
  const { toast } = useToast();
  const [kind, setKind] = useState<ArtKind>(initialKind);
  const [season, setSeason] = useState<number>(initialSeason);
  const [data, setData] = useState<StudioArtworkResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [applying, setApplying] = useState<string>("");
  const [lang, setLang] = useState<string>("all");
  const [source, setSource] = useState<"all" | "tmdb" | "fanart">("all");
  const [cacheV, setCacheV] = useState<number>(0);

  const seasons = detail.seasons || EMPTY_SEASONS;
  const isShow = detail.title.kind === "tv";

  useEffect(() => {
    setKind(initialKind);
  }, [initialKind, detail.title.id]);

  useEffect(() => {
    if (initialSeason !== undefined) setSeason(initialSeason);
  }, [initialSeason, detail.title.id]);

  useEffect(() => {
    if (kind === "season" && seasons.length > 0 && !seasons.some((s) => s.number === season)) {
      setSeason(seasons[0].number);
    }
  }, [kind, seasons, season]);

  const input = useRef<HTMLInputElement>(null);
  const request = useRef(0);
  const savedSlot = useRef<StudioAssetStatus | null>(null);
  const [upload, setUpload] = useState<File>();
  const [preview, setPreview] = useState("");
  const slot = kind === "season" ? (season ? `season ${season} poster` : "specials poster") :
    kind === "fanart" ? "backdrop" : kind === "logo" ? "clearlogo" : "poster";

  useEffect(() => {
    if (!upload) { setPreview(""); return; }
    const url = URL.createObjectURL(upload);
    setPreview(url);
    return () => URL.revokeObjectURL(url);
  }, [upload]);

  const choose = (file?: File) => {
    if (!file || applying) return;
    if (file.size > 16 * 1024 * 1024 || !/^(image\/(jpeg|png|webp))$/.test(file.type)) {
      toast("Choose a JPEG, PNG or WebP image up to 16 MiB.", "error");
      return;
    }
    setUpload(file);
  };

  const load = async () => {
    const current = ++request.current;
    savedSlot.current = null;
    setLoading(true);
    try {
      const res = await api<StudioArtworkResponse>(
        q("/api/studio/title/artwork", {
          id: detail.title.id,
          kind,
          season: kind === "season" ? season : undefined,
        }),
      );
      if (request.current === current) setData(savedSlot.current ? { ...res, current: savedSlot.current } : res);
    } catch (e) {
      if (request.current !== current) return;
      toast(`Could not load artwork: ${(e as Error).message}`, "error");
      if (!savedSlot.current) setData(null);
    } finally {
      if (request.current === current) setLoading(false);
    }
  };

  useEffect(() => {
    setUpload(undefined);
    setData(null);
    setSource("all");
    setLang("all");
    void load();
    return () => { request.current++; };
  }, [detail.title.id, kind, kind === "season" ? season : 0]);

  const apply = async (cand?: StudioArtworkCandidate) => {
    if (!cand && !upload) return;
    const target = { id: detail.title.id, kind, season: kind === "season" ? season : 0 };
    const current = request.current;
    setApplying(cand?.id ?? "upload");
    try {
      const path = "/api/studio/title/artwork";
      const saved = cand
        ? await api<StudioAssetStatus>(path, { method: "POST", body: { ...target, url: cand.fullUrl } })
        : await api<StudioAssetStatus>(q(path, target), { method: "PUT", body: upload });
      if (current !== request.current) return;
      // Preserve the gallery and filters. A save already returns the new slot.
      savedSlot.current = saved;
      setData(previous => ({ kind, candidates: [], ...previous, current: saved }));
      setUpload(undefined);
      setCacheV(Date.now());
      toast(`Saved new ${slot}`, "ok");
      onApplied();
    } catch (e) {
      toast(`Failed to save artwork: ${(e as Error).message}`, "error");
    } finally {
      setApplying("");
    }
  };

  const candidates = useMemo(() => {
    const list = data?.candidates || [];
    return list.filter((c) => {
      if (source !== "all" && c.source !== source) return false;
      if (lang === "none") return !c.language;
      if (lang !== "all") return c.language === lang;
      return true;
    });
  }, [data, lang, source]);

  const langs = useMemo(() => {
    const counts = new Map<string, number>();
    for (const c of data?.candidates || []) {
      const k = c.language || "none";
      counts.set(k, (counts.get(k) || 0) + 1);
    }
    return counts;
  }, [data]);

  const currentImgUrl = useMemo(() => {
    if (!data?.current.present) return "";
    const v = Math.max((data.current.mtime || 0) * 1000, cacheV);
    if (kind !== "season") return studioArtworkUrl(detail.title.id, kind, v);
    return q("/api/studio/title/season-poster", { id: detail.title.id, season, v });
  }, [data, kind, season, detail.title.id, cacheV]);

  const aspectClass =
    kind === "poster" || kind === "season"
      ? "aspect-[2/3]"
      : kind === "fanart"
        ? "aspect-video"
        : "aspect-[16/7]";

  const gridCols =
    kind === "poster" || kind === "season"
      ? "grid-cols-2 sm:grid-cols-3"
      : "grid-cols-1 sm:grid-cols-2";

  return (
    <div className="flex flex-col gap-3">
      <fieldset disabled={Boolean(applying)} className="min-w-0 flex flex-col gap-3">
        {/* Slot switcher */}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1">
            <Pill active={kind === "poster"} onClick={() => setKind("poster")}>
              Poster
            </Pill>
            <Pill active={kind === "fanart"} onClick={() => setKind("fanart")}>
              Backdrop
            </Pill>
            {!detail.title.flat && (
              <Pill active={kind === "logo"} onClick={() => setKind("logo")}>
                Clearlogo
              </Pill>
            )}
            {isShow && seasons.length > 0 && (
              <Pill active={kind === "season"} onClick={() => setKind("season")}>
                Season poster
              </Pill>
            )}
          </div>
          <Button size="xs" variant="ghost" onClick={load} loading={loading}>
            <RefreshCw className="h-3 w-3" />
            Reload
          </Button>
        </div>

        {kind === "season" && seasons.length > 0 && (
          <div className="flex flex-wrap items-center gap-1">
            {seasons.map((s) => (
              <Pill key={s.number} active={season === s.number} onClick={() => setSeason(s.number)}>
                {s.number === 0 ? "Specials" : `Season ${s.number}`}
              </Pill>
            ))}
          </div>
        )}

      </fieldset>
      <input hidden ref={input} type="file" accept="image/jpeg,image/png,image/webp"
        aria-label={`Choose ${slot} image`}
        onChange={e => { choose(e.target.files?.[0]); e.target.value = ""; }} />
      <div className="flex flex-wrap items-center gap-3 rounded-lg border border-line bg-surface p-2.5"
        onDragOver={e => e.preventDefault()}
        onDrop={e => { e.preventDefault(); choose(e.dataTransfer.files[0]); }}>
        <div
          className={cx(
            "shrink-0 overflow-hidden rounded border border-line bg-panel flex items-center justify-center",
            kind === "poster" || kind === "season" ? "w-12 h-[72px]" : "w-28 h-14",
            kind === "logo" && "checkerboard p-2",
          )}
        >
          {preview || currentImgUrl ? (
            <img
              src={preview || currentImgUrl}
              alt={preview ? `Preview of ${slot}` : ""}
              onError={() => {
                if (preview) { setUpload(undefined); toast("Could not read this image.", "error"); }
              }}
              className={cx("w-full h-full", preview || kind === "logo" ? "object-contain" : "object-cover")}
            />
          ) : (
            <ImageIcon className="h-4 w-4 text-ink-3" />
          )}
        </div>
        <div className="min-w-0 flex-1 basis-36">
          <div className="truncate text-[12.5px] font-semibold text-ink">
            {upload ? upload.name : data?.current.present ? data.current.file : loading ? `Checking ${slot}…` : `No local ${slot} yet`}
          </div>
          <div className="text-[12.5px] text-ink-3">
            {upload ? `${formatBytes(upload.size)} · Save to the title folder` : "Drop an image here or upload a JPEG, PNG or WebP up to 16 MiB."}
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          {upload ? <>
            <Button size="xs" disabled={Boolean(applying)} onClick={() => setUpload(undefined)}>Cancel</Button>
            <Button size="xs" variant="primary" loading={applying === "upload"} onClick={() => void apply()}>
              {data?.current.present ? "Replace" : "Save"} {slot}
            </Button>
          </> : <Button size="xs" variant="primary" disabled={Boolean(applying)} onClick={() => input.current?.click()}>
            <Upload className="h-3.5 w-3.5" /> Upload image
          </Button>}
        </div>
      </div>

      {!!data?.candidates?.length && (
        <div className="flex flex-wrap items-center gap-1.5">
          <Pill active={lang === "all"} count={data?.candidates?.length || 0} onClick={() => setLang("all")}>
            All languages
          </Pill>
          {(langs.get("en") || 0) > 0 && (
            <Pill active={lang === "en"} count={langs.get("en")} onClick={() => setLang("en")}>
              EN
            </Pill>
          )}
          {(langs.get("de") || 0) > 0 && (
            <Pill active={lang === "de"} count={langs.get("de")} onClick={() => setLang("de")}>
              DE
            </Pill>
          )}
          {(langs.get("none") || 0) > 0 && (
            <Pill active={lang === "none"} count={langs.get("none")} onClick={() => setLang("none")}>
              Textless
            </Pill>
          )}
          <div className="ml-auto flex items-center gap-1">
            <Pill active={source === "all"} onClick={() => setSource("all")}>
              All
            </Pill>
            <Pill active={source === "tmdb"} onClick={() => setSource("tmdb")}>
              TMDb
            </Pill>
            <Pill active={source === "fanart"} onClick={() => setSource("fanart")}>
              Fanart.tv
            </Pill>
          </div>
        </div>

      )}
      {data?.warning && (
        <div className="rounded-md border border-warn/30 bg-warn/10 px-3 py-2 text-xs text-warn">
          {data.warning}
        </div>
      )}

      {loading && !data ? (
        <div className="flex items-center justify-center py-12 text-ink-3 gap-2 text-xs">
          <Loader2 className="h-4 w-4 animate-spin text-accent" />
          Loading artwork gallery…
        </div>
      ) : !data?.candidates?.length ? null : candidates.length === 0 ? (
        <div className="rounded-lg border border-dashed border-line py-10 text-center text-xs text-ink-3">
          No artwork candidates match this filter.
        </div>
      ) : (
        <div className={cx("grid gap-2.5", gridCols)}>
          {candidates.map((c) => {
            const busy = applying === c.id;
            return (
              <button
                key={c.id}
                type="button"
                disabled={Boolean(applying || upload)}
                onClick={() => apply(c)}
                className="group relative flex flex-col overflow-hidden rounded-lg border border-line bg-surface text-left transition-all hover:border-accent/60 hover:bg-surface-2 cursor-pointer disabled:opacity-60"
              >
                <div
                  className={cx(
                    "relative w-full overflow-hidden bg-panel",
                    aspectClass,
                    kind === "logo" && "checkerboard p-3",
                  )}
                >
                  <img
                    src={c.previewUrl}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    className={cx(
                      "w-full h-full transition-transform duration-200 group-hover:scale-[1.03]",
                      preview || kind === "logo" ? "object-contain" : "object-cover",
                    )}
                  />
                  <div className="absolute inset-0 flex items-center justify-center bg-black/55 opacity-0 transition-opacity group-hover:opacity-100">
                    <span className="inline-flex items-center gap-1.5 rounded-full bg-accent px-3 py-1 text-[12.5px] font-semibold text-accent-ink shadow-lg">
                      {busy ? <Loader2 className="h-3 w-3 animate-spin" /> : <Check className="h-3 w-3" />}
                      {busy ? "Saving…" : "Use this"}
                    </span>
                  </div>
                  {busy && (
                    <div className="absolute inset-0 flex items-center justify-center bg-black/65">
                      <Loader2 className="h-5 w-5 animate-spin text-accent" />
                    </div>
                  )}
                </div>
                <div className="flex items-center justify-between gap-1 px-2 py-1.5 text-[11.5px] text-ink-3 tabular-nums">
                  <span className="flex items-center gap-1">
                    <span className="uppercase font-semibold text-ink-2">
                      {c.language ? c.language : "∅"}
                    </span>
                    {c.width && c.height ? (
                      <span>
                        {c.width}×{c.height}
                      </span>
                    ) : null}
                  </span>
                  <span className="flex items-center gap-1">
                    {c.source === "fanart" ? (
                      <Sparkles className="h-2.5 w-2.5 text-accent" />
                    ) : null}
                    <span className="uppercase">{c.source}</span>
                  </span>
                </div>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
