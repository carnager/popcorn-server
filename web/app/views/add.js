// Manage: unified admin workspace for importing downloads (Inbox),
// maintaining library metadata/artwork/NFOs (Upkeep), and tracking jobs (Activity).
import { html, useState, useEffect, useRef, useCallback, cx } from "../lib/html.js";
import { api, q } from "../lib/api.js";
import { replaceQuery, Link } from "../lib/router.js";
import { paths, formatBytes } from "../lib/paths.js";
import { toast } from "../lib/toast.js";
import { Icon } from "../ui/icons.js";
import { Empty, ErrorState, Modal } from "../ui/controls.js";

const KIND_LABEL = { movie: "Movie", episode: "Episode", season: "Season", series: "Seasons", unknown: "Unclear", ignored: "Not a video" };
const STATUS_TONE = { new: "good", partial: "good", review: "warn", in_library: "muted", skipped: "muted", busy: "muted", ignored: "muted" };
const INBOX_SCOPES = [
  { id: "todo", label: "To do", statuses: ["new", "partial", "review"], always: true },
  { id: "busy", label: "Downloading", statuses: ["busy"] },
  { id: "skipped", label: "Skipped", statuses: ["skipped"] },
  { id: "library", label: "In library", statuses: ["in_library"] },
  { id: "ignored", label: "Ignored", statuses: ["ignored"] },
];
const EXTRA_LABELS = [
  ["nfo", "NFO files", "NFO file"],
  ["theme", "theme songs", "theme song"],
  ["poster", "posters", "poster"],
  ["fanart", "backgrounds", "background"],
  ["logo", "logos", "logo"],
  ["seasons", "season posters", "season poster"],
  ["stills", "episode previews", "episode preview"],
  ["actors", "actor images", "actor image"],
];
const BATCH_DONE = { import: "queued", confirm: "confirmed", skip: "skipped", unskip: "brought back" };
const DISMISSED_KEY = "popcorn.manage.dismissedActivity";
const PAGE = 100;

const posterUrl = (path, size = "w154") => (path ? `https://image.tmdb.org/t/p/${size}${path}` : "");
const jobActive = (j) => j.status === "queued" || j.status === "running";
const shortTarget = (target) => target.split("/").pop().replace(/^.*? - (S\d+E\d+)/, "$1");

function loadDismissed() {
  try {
    const raw = JSON.parse(localStorage.getItem(DISMISSED_KEY) || "[]");
    return new Set(Array.isArray(raw) ? raw : []);
  } catch {
    return new Set();
  }
}

function saveDismissed(set) {
  try {
    localStorage.setItem(DISMISSED_KEY, JSON.stringify([...set].slice(-120)));
  } catch { /* ignore */ }
}

function kindLabel(r) {
  if (r.kind === "season" && r.seasons?.length === 1) return `Season ${r.seasons[0]}`;
  if (r.kind === "series" && r.seasons?.length) return `Seasons ${r.seasons[0]}–${r.seasons[r.seasons.length - 1]}`;
  return KIND_LABEL[r.kind] || r.kind;
}

function extraCountLabel(key, count) {
  const row = EXTRA_LABELS.find(([k]) => k === key);
  if (!row) return `${count.toLocaleString()} ${key}`;
  return `${count.toLocaleString()} ${count === 1 ? row[2] : row[1]}`;
}

function missingText(m, onlyKind = "") {
  if (!m) return "";
  if (onlyKind) return m[onlyKind] > 0 ? extraCountLabel(onlyKind, m[onlyKind]) : "";
  return EXTRA_LABELS.filter(([k]) => m[k] > 0).map(([k]) => extraCountLabel(k, m[k])).join(" · ");
}

function countTotal(m) {
  if (!m) return 0;
  return EXTRA_LABELS.reduce((sum, [k]) => sum + (m[k] || 0), 0);
}

function taskResult(t) {
  if (!t) return "";
  if (t.error) return `Failed: ${t.error}`;
  const stop = t.cancelled ? "Stopped. " : "";
  if (t.kind === "extras") {
    const added = `${(t.added || 0).toLocaleString()} ${t.added === 1 ? "file" : "files"} added`;
    const unavail = t.unavailable ? `, ${t.unavailable.toLocaleString()} unavailable online` : "";
    const failed = t.failed ? `, ${t.failed.toLocaleString()} failed` : "";
    return `${stop}${added}${unavail}${failed}.`;
  }
  const n = (t.changed || 0).toLocaleString();
  return `${stop}${t.dry ? `${n} NFO files would get new ratings` : `${n} NFO files updated`}${t.failed ? `, ${t.failed.toLocaleString()} failed` : ""}.`;
}

const languageNames = (() => {
  try { return new Intl.DisplayNames(["en"], { type: "language" }); } catch { return null; }
})();
const languageName = (code) => {
  if (!code) return "Unknown";
  try { return languageNames?.of(code) || code; } catch { return code; }
};
const formatRuntime = (s) => {
  const m = Math.round(s / 60);
  return m >= 60 ? `${Math.floor(m / 60)}h ${m % 60}m` : `${m} min`;
};
const formatBitrate = (b) => `${(b / 1e6).toFixed(b >= 1e7 ? 0 : 1)} Mbit/s`;

function Poster({ path, title }) {
  return html`<span class="inbox-poster">${path ? html`<img src=${posterUrl(path, "w92")} alt="" loading="lazy" decoding="async" />` : html`<span>${(title || "?").slice(0, 1)}</span>`}</span>`;
}

function ProgressBar({ label, done, total, indeterminate = false }) {
  const pct = !indeterminate && total ? Math.min(100, Math.floor((done / total) * 100)) : null;
  return html`<div class="job-progress" role="status">
    <span>${label}${pct != null ? ` · ${pct}%` : ""}${total ? ` (${done}/${total})` : ""}</span>
    <div class=${cx(pct == null && "is-indeterminate")}><span style=${pct != null ? `width:${pct}%` : ""}></span></div>
  </div>`;
}

function Candidates({ list, current, onPick }) {
  if (!list?.length) return null;
  return html`<ul class="cand-list">
    ${list.map((c) => {
      const on = current && current.id === c.id && current.kind === c.kind;
      return html`<li key=${`${c.kind}:${c.id}`}><button type="button" class=${cx("cand", on && "is-on")} aria-pressed=${on} onClick=${() => onPick(c)}>
        <${Poster} path=${c.poster} title=${c.title} />
        <span class="cand-copy">
          <strong>${c.title}${c.year ? html` <small>(${c.year})</small>` : ""}</strong>
          ${c.originalTitle && c.originalTitle !== c.title && html`<em>${c.originalTitle}</em>`}
          <span>${c.kind === "tv" ? "Show" : "Movie"}${c.overview ? ` · ${c.overview}` : ""}</span>
        </span>
        ${on && html`<${Icon} name="check" size=${18} />`}
      </button></li>`;
    })}
  </ul>`;
}

function ReleaseInfo({ id, version }) {
  const [info, setInfo] = useState(null);
  useEffect(() => {
    let live = true;
    setInfo(null);
    api(`/api/inbox/releases/${id}/info`).then((i) => live && setInfo(i)).catch(() => live && setInfo({ failed: true }));
    return () => { live = false; };
  }, [id, version]);
  if (!info) return html`<section class="release-info is-loading" aria-busy="true"><h3>This download</h3><div class="release-skeleton"></div></section>`;
  if (info.failed) return null;
  const d = info.details;
  const facts = [formatBytes(info.size), `${info.files} file${info.files === 1 ? "" : "s"}`, info.archived && "Archive"].filter(Boolean);
  const video = d ? [d.resolution, d.codec, d.hdr, d.seconds > 0 && formatRuntime(d.seconds), d.bitrate > 0 && formatBitrate(d.bitrate)].filter(Boolean) : [];
  return html`<section class="release-info">
    <h3>This download</h3>
    <p class="release-facts">${facts.join(" · ")}</p>
    ${video.length > 0 && html`<p class="release-tags">${video.map((v) => html`<span key=${v}>${v}</span>`)}</p>`}
    ${d && html`<dl>
      <dt>Audio</dt>
      <dd>${d.audio?.length ? d.audio.map((a, i) => html`<span key=${i}>${languageName(a.language)} <small>${a.codec}${a.channels ? ` ${a.channels}` : ""}</small></span>`) : "None"}</dd>
      <dt>Subtitles</dt>
      <dd>${d.subtitles?.length ? d.subtitles.map((t, i) => html`<span key=${i}>${languageName(t.language)}${t.forced ? html` <small>forced</small>` : ""}</span>`) : "None"}</dd>
    </dl>`}
    ${info.files > 1 && info.sample && d && html`<p class="release-note" title=${info.sample}>Tracks from the largest file</p>`}
    ${info.note && html`<p class="release-note">${info.note}</p>`}
  </section>`;
}

function TitlePreview({ match }) {
  const [state, setState] = useState(null);
  useEffect(() => {
    let live = true;
    api(q("/api/inbox/preview", { kind: match.kind, id: match.id }))
      .then((p) => live && setState({ p, poster: match.poster }))
      .catch(() => live && setState({ failed: true }));
    return () => { live = false; };
  }, [match.kind, match.id]);
  if (!state) return html`<section class="preview is-loading" aria-busy="true"><div class="preview-skeleton"></div></section>`;
  if (state.failed) return html`<p class="review-none">Story and cast could not be loaded.</p>`;
  const p = state.p;
  const stale = p.id !== match.id || p.kind !== match.kind;
  const facts = [p.year, p.runtime ? `${p.runtime} min` : "", p.rating ? `★ ${p.rating.toFixed(1)}` : "", (p.genres || []).join(", ")].filter(Boolean);
  return html`<section class=${cx("preview", stale && "is-stale")}>
    <div class="preview-top">
      ${state.poster ? html`<img class="preview-poster" src=${posterUrl(state.poster, "w342")} alt="" decoding="async" />` : html`<${Poster} path="" title=${p.title} />`}
      <div class="preview-copy">
        <strong>${p.title}</strong>
        ${p.originalTitle && p.originalTitle !== p.title && html`<em>${p.originalTitle}</em>`}
        <p class="preview-facts">${facts.join(" · ")}</p>
        ${p.tagline && html`<p class="preview-tagline">${p.tagline}</p>`}
        <p class="preview-story">${p.overview || "No description on TMDb."}</p>
        ${p.directors?.length > 0 && html`<p class="preview-facts">Directed by ${p.directors.join(", ")}</p>`}
      </div>
    </div>
    ${p.cast?.length > 0 && html`<ul class="preview-cast" aria-label="Cast">
      ${p.cast.map((c) => html`<li key=${`${c.name}:${c.role}`}>
        ${c.image ? html`<img src=${`https://image.tmdb.org/t/p/w185${c.image}`} alt="" loading="lazy" />` : html`<span class="preview-noface">${c.name.slice(0, 1)}</span>`}
        <strong>${c.name}</strong>
        ${c.role && html`<span>${c.role}</span>`}
      </li>`)}
    </ul>`}
  </section>`;
}

function FileRow({ file: f, isShow, onChange, onToggle }) {
  const [season, setSeason] = useState(f.numbered ? String(f.season) : "");
  const [episode, setEpisode] = useState(f.numbered ? String(f.episode) : "");
  useEffect(() => { setSeason(f.numbered ? String(f.season) : ""); setEpisode(f.numbered ? String(f.episode) : ""); }, [f.season, f.episode, f.numbered]);
  const commit = () => {
    if (season === "" || episode === "") return;
    const s = Number(season), e = Number(episode);
    if (f.numbered && s === f.season && e === f.episode) return;
    onChange(f.source, { season: s, episode: e });
  };
  const name = f.source.split("/").pop();
  return html`<li class=${cx("plan-file", `is-${f.state}`)}>
    <label class="plan-use" title="Shift-click for a range">
      <input type="checkbox" checked=${!f.excluded} aria-label=${`Include ${name}`} onClick=${(e) => onToggle(f.source, e.currentTarget.checked, e.shiftKey)} />
    </label>
    ${isShow && html`<span class="plan-num">
      <label>S<input inputmode="numeric" aria-label="Season" value=${season} disabled=${f.excluded} onInput=${(e) => setSeason(e.currentTarget.value.replace(/\D/g, ""))} onBlur=${commit} onKeyDown=${(e) => e.key === "Enter" && commit()} /></label>
      <label>E<input inputmode="numeric" aria-label="Episode" value=${episode} disabled=${f.excluded} onInput=${(e) => setEpisode(e.currentTarget.value.replace(/\D/g, ""))} onBlur=${commit} onKeyDown=${(e) => e.key === "Enter" && commit()} /></label>
    </span>`}
    <span class="plan-names">
      <span class="plan-from" title=${f.source}>${f.archive ? "📦 " : ""}${name}</span>
      ${f.target ? html`<strong class="plan-to" title=${f.target}>${shortTarget(f.target)}</strong>` : ""}
      ${f.note && html`<small>${f.note}</small>`}
    </span>
    <span class=${cx("plan-state", `state-${f.state}`)}>${{ new: "New", exists: "Already there", excluded: "Left out", unresolved: "Needs input" }[f.state]}</span>
  </li>`;
}

function PlanTools({ isShow, canFill, busy, onFill, onNumber, onInclude, onInvert }) {
  const [season, setSeason] = useState("1");
  const [first, setFirst] = useState("1");
  const digits = (set) => (e) => set(e.currentTarget.value.replace(/\D/g, ""));
  return html`<div class="plan-tools">
    ${canFill && html`<button type="button" class="tool tool-primary" disabled=${busy} onClick=${onFill}>Fill in episodes</button>`}
    ${isShow && html`<form class="plan-order" title="Numbers the included files in name order" onSubmit=${(e) => { e.preventDefault(); if (season !== "" && first !== "") onNumber(Number(season), Number(first)); }}>
      <label>S<input inputmode="numeric" aria-label="Season" value=${season} onInput=${digits(setSeason)} /></label>
      <label>E<input inputmode="numeric" aria-label="First episode" value=${first} onInput=${digits(setFirst)} /></label>
      <button type="submit" class="tool" disabled=${busy || season === "" || first === ""}>Number in order</button>
    </form>`}
    <span class="set-spacer"></span>
    <span class="tool-group">
      <button type="button" class="tool" disabled=${busy} onClick=${() => onInclude(true)}>All</button>
      <button type="button" class="tool" disabled=${busy} onClick=${() => onInclude(false)}>None</button>
      <button type="button" class="tool" disabled=${busy} onClick=${onInvert}>Invert</button>
    </span>
  </div>`;
}

// ---- Slim live status banner across all Manage tabs -------------------------

function LiveBanner({ inbox, upkeep, onCancelJob, onCancelUpkeep }) {
  const activeJobs = (inbox?.jobs || []).filter(jobActive);
  const upkeepRunning = Boolean(upkeep?.task?.running);
  const auditing = Boolean(upkeep?.audit?.auditing);
  const matching = Boolean(inbox?.matching);
  if (!activeJobs.length && !upkeepRunning && !auditing && !matching) return null;
  return html`<section class="live-banner" aria-label="Active operations">
    ${matching && html`<div class="live-row">
      <${ProgressBar} label="Matching inbox releases" done=${inbox.matchDone} total=${inbox.matchTotal} />
    </div>`}
    ${auditing && html`<div class="live-row">
      <${ProgressBar} label="Auditing library for missing files" indeterminate=${true} />
    </div>`}
    ${upkeepRunning && html`<div class="live-row">
      <${ProgressBar} label=${`${upkeep.task.stage || "Working"}${upkeep.task.current ? ` · ${upkeep.task.current}` : ""}`} done=${upkeep.task.done} total=${upkeep.task.total} indeterminate=${!upkeep.task.total} />
      <button type="button" class="tool" onClick=${onCancelUpkeep}>Stop</button>
    </div>`}
    ${activeJobs.map((j) => html`<div class="live-row" key=${j.id}>
      <${ProgressBar} label=${`${j.title} · ${j.status === "queued" ? "Waiting in line" : j.stage || "Starting"}`} done=${j.done} total=${j.total} indeterminate=${!j.total} />
      ${j.stage !== "Publishing" && j.stage !== "Updating library" && html`<button type="button" class="tool" onClick=${() => onCancelJob(j.id)}>Cancel</button>`}
    </div>`)}
  </section>`;
}

// ---- Inbox: Release inspector (right pane of master-detail) -----------------

function ReleaseInspector({ id, jobs, onChanged, onAdvance, onBack }) {
  const [detail, setDetail] = useState(null);
  const [error, setError] = useState(null);
  const [busy, setBusy] = useState(false);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState(null);
  const [editingMatch, setEditingMatch] = useState(false);

  useEffect(() => {
    let live = true;
    setDetail(null);
    setError(null);
    setEditingMatch(false);
    setResults(null);
    api(`/api/inbox/releases/${id}`).then((d) => { if (live) { setDetail(d); setQuery(d.title || ""); } }).catch((e) => live && setError(e));
    return () => { live = false; };
  }, [id]);

  const save = async (next) => {
    setBusy(true);
    try {
      const d = next === null
        ? await api(`/api/inbox/releases/${id}/choice`, { method: "DELETE" })
        : await api(`/api/inbox/releases/${id}/choice`, { method: "PUT", body: next });
      setDetail(d);
      setResults(null);
      if (d?.match?.confident) setEditingMatch(false);
      onChanged();
      return d;
    } catch (e) {
      toast(`Not saved: ${e.message}`, { tone: "error" });
      return null;
    } finally {
      setBusy(false);
    }
  };
  const choice = detail?.choice || {};
  const pick = (c) => save({ ...choice, kind: c.kind, tmdbId: c.id });
  const setKind = (kind) => save({ ...choice, kind, tmdbId: 0 });
  const setFile = (path, patch) => {
    const files = { ...(choice.files || {}) };
    files[path] = { ...(files[path] || {}), ...patch };
    if ("season" in patch || "episode" in patch) delete files[path].auto;
    save({ ...choice, files });
  };
  const fillEpisodes = async () => {
    const d = await save({ ...choice, kind: detail.match.kind, tmdbId: detail.match.id });
    if (d?.plan.unresolved) toast(`${d.plan.unresolved} file${d.plan.unresolved === 1 ? "" : "s"} could not be matched to an episode`);
  };
  const numberInOrder = (season, first) => {
    const files = { ...(choice.files || {}) };
    const included = detail.plan.files.filter((f) => !f.excluded)
      .sort((a, b) => a.source.localeCompare(b.source, undefined, { numeric: true }));
    included.forEach((f, i) => {
      const { auto, ...kept } = files[f.source] || {};
      files[f.source] = { ...kept, season, episode: first + i };
    });
    save({ ...choice, files });
  };
  const includeAll = (on) => {
    const files = { ...(choice.files || {}) };
    for (const f of detail.plan.files) files[f.source] = { ...(files[f.source] || {}), excluded: !on };
    save({ ...choice, files });
  };
  const invertFiles = () => {
    const files = { ...(choice.files || {}) };
    for (const f of detail.plan.files) files[f.source] = { ...(files[f.source] || {}), excluded: !f.excluded };
    save({ ...choice, files });
  };
  const lastFile = useRef(null);
  const toggleFile = (path, on, range) => {
    const list = detail.plan.files.map((f) => f.source);
    const from = range && lastFile.current ? list.indexOf(lastFile.current) : -1;
    const to = list.indexOf(path);
    const targets = from < 0 ? [path] : list.slice(Math.min(from, to), Math.max(from, to) + 1);
    lastFile.current = path;
    const files = { ...(choice.files || {}) };
    for (const p of targets) files[p] = { ...(files[p] || {}), excluded: !on };
    save({ ...choice, files });
  };
  const search = async (e) => {
    e.preventDefault();
    const term = query.trim();
    if (!term) return;
    const kinds = detail.plan.kind ? [detail.plan.kind] : ["movie", "tv"];
    setBusy(true);
    try {
      const lists = await Promise.all(kinds.map((k) => api(q("/api/inbox/search", { kind: k, q: term }))));
      setResults(lists.flat());
    } catch (err) {
      toast(`Search failed: ${err.message}`, { tone: "error" });
    } finally {
      setBusy(false);
    }
  };
  const job = jobs.find((j) => j.releaseId === id && jobActive(j));
  const lastJob = jobs.find((j) => j.releaseId === id);

  const startImport = async () => {
    setBusy(true);
    try {
      await api(`/api/inbox/releases/${id}/import`, { method: "POST" });
      toast(`Queued ${detail?.match?.title || detail?.title || "release"}`);
      onChanged();
      onAdvance(id);
    } catch (e) {
      toast(`Not started: ${e.message}`, { tone: "error" });
    } finally {
      setBusy(false);
    }
  };
  const confirmAndAdd = async () => {
    const d = await pick(detail.match);
    if (!d) return;
    if (!d.plan.ready) {
      if (d.plan.blockers?.[0]) toast(d.plan.blockers[0]);
      return;
    }
    setBusy(true);
    try {
      await api(`/api/inbox/releases/${id}/import`, { method: "POST" });
      toast(`Queued ${d.match?.title || d.title || "release"}`);
      onChanged();
      onAdvance(id);
    } catch (e) {
      toast(`Not started: ${e.message}`, { tone: "error" });
    } finally {
      setBusy(false);
    }
  };
  const toggleSkip = async () => {
    const nextSkip = !choice.skip;
    const d = await save({ ...choice, skip: nextSkip });
    if (d && nextSkip) onAdvance(id);
  };
  const removeManual = async () => {
    await api(`/api/inbox/releases/${id}/manual`, { method: "DELETE" });
    onChanged();
    onAdvance(id);
  };

  if (error) return html`<div class="pane-card"><${ErrorState} error=${error} /></div>`;
  if (!detail) return html`<div class="pane-card"><div class="set-loading"></div></div>`;
  const plan = detail.plan;
  const isShow = plan.kind === "tv";
  const skipped = Boolean(choice.skip);
  const list = results ?? detail.candidates;
  const showPicker = !detail.match?.confident || editingMatch;

  return html`<div class=${cx("pane-card inspector", busy && "is-busy")}>
    <header class="inspector-head">
      <div class="inspector-title">
        <button type="button" class="tool mobile-back" onClick=${onBack}><${Icon} name="chevronLeft" size=${15} /> List</button>
        <h2>${detail.match?.title || detail.title || detail.entry}</h2>
        <p class="review-entry" title=${`${detail.folder}/${detail.entry}`}>${detail.entry}</p>
        <p class=${cx("inbox-status", `tone-${STATUS_TONE[detail.status]}`)}>${detail.statusText}</p>
      </div>
      <div class="inspector-cta">
        ${job ? html`<${ProgressBar} label=${job.stage || "Importing"} done=${job.done} total=${job.total} indeterminate=${!job.total} />`
          : detail.status === "in_library"
            ? html`<span class=${cx("inbox-status", `tone-${STATUS_TONE.in_library}`)}>In library</span>
              <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${toggleSkip}>Hide</button>`
            : detail.match && !detail.match.confident && !skipped
              ? html`<button type="button" class="btn btn-primary" disabled=${busy} onClick=${confirmAndAdd}>Confirm & Add</button>
                <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${() => pick(detail.match)}>Confirm</button>
                <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${toggleSkip}>Skip</button>`
              : html`<button type="button" class="btn btn-primary" disabled=${!plan.ready || busy || skipped} onClick=${startImport}>
                  ${isShow && plan.new > 0 ? `Add ${plan.new} ep${plan.new === 1 ? "" : "s"}` : "Add to library"}
                </button>
                <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${toggleSkip}>${skipped ? "Bring back" : "Skip"}</button>`}
      </div>
    </header>

    ${lastJob?.status === "failed" && html`<p class="set-result is-error">Last attempt failed: ${lastJob.error}</p>`}
    ${plan.blockers?.[0] && !skipped && detail.status !== "in_library" && !(detail.match && !detail.match.confident) && html`<p class="set-result">${plan.blockers[0]}</p>`}
    ${detail.problems?.length > 0 && html`<ul class="review-problems">${detail.problems.map((p) => html`<li key=${p}>${p}</li>`)}</ul>`}
    ${detail.matchError && html`<p class="set-result is-error">TMDb: ${detail.matchError}</p>`}

    ${detail.kind !== "ignored" && (showPicker ? html`
      <div class="inspector-match-edit">
        <header class="review-head">
          <h3>Identify on TMDb</h3>
          <span class="review-head-actions">
            <span class="segmented" role="group" aria-label="Type">
              <button type="button" class=${cx(plan.kind === "movie" && "is-on")} aria-pressed=${plan.kind === "movie"} onClick=${() => setKind("movie")}>Movie</button>
              <button type="button" class=${cx(isShow && "is-on")} aria-pressed=${isShow} onClick=${() => setKind("tv")}>Show</button>
            </span>
            ${detail.match?.confident && html`<button type="button" class="tool" onClick=${() => setEditingMatch(false)}>Done</button>`}
          </span>
        </header>
        <form class="review-search" onSubmit=${search}>
          <input type="search" aria-label="Search TMDb" placeholder="Search TMDb" value=${query} onInput=${(e) => setQuery(e.currentTarget.value)} />
          <button type="submit" class="btn btn-ghost" disabled=${busy}><${Icon} name="search" size=${16} /> Search</button>
        </form>
        <${Candidates} list=${list} current=${detail.match} onPick=${pick} />
        ${list && !list.length && html`<p class="review-none">No matches. Try another spelling.</p>`}
        ${detail.match && html`<${TitlePreview} match=${detail.match} />`}
        <${ReleaseInfo} id=${id} version=${JSON.stringify(choice.files || {})} />
      </div>` : html`
      <div class="inspector-matched">
        <div class="inspector-matched-main">
          <header class="review-head">
            <h3>Matched ${isShow ? "show" : "movie"}</h3>
            <button type="button" class="tool" onClick=${() => setEditingMatch(true)}>Change match</button>
          </header>
          <${TitlePreview} match=${detail.match} />
        </div>
        <${ReleaseInfo} id=${id} version=${JSON.stringify(choice.files || {})} />
      </div>`)}

    ${detail.kind !== "ignored" && html`<section class="inspector-section">
      <header class="review-head">
        <h3>Destination & files</h3>
        <span class="plan-count">${plan.new} new${plan.existing ? ` · ${plan.existing} already there` : ""}${plan.unresolved ? ` · ${plan.unresolved} need input` : ""}</span>
      </header>
      ${plan.root && plan.folder && html`<p class="plan-root" title=${plan.root}>${plan.existsAs ? "Into existing: " : plan.maybeAs ? "Probably already in your library: " : "New folder: "}<code>${plan.maybeAs ? plan.maybeAs.split("/").pop() : plan.folder}</code></p>`}
      ${plan.files.length > 1 && html`<${PlanTools} isShow=${isShow} canFill=${isShow && Boolean(detail.match) && plan.unresolved > 0} busy=${busy} onFill=${fillEpisodes} onNumber=${numberInOrder} onInclude=${includeAll} onInvert=${invertFiles} />`}
      <ul class="plan-files">${plan.files.map((f) => html`<${FileRow} key=${f.source} file=${f} isShow=${isShow} onChange=${setFile} onToggle=${toggleFile} />`)}</ul>
    </section>`}

    ${detail.kind === "ignored" && html`<p class="review-none">${detail.reason}</p>`}

    ${(detail.choice || detail.manual) && html`<div class="inspector-foot">
      ${detail.choice && html`<button type="button" class="btn btn-text" disabled=${busy} onClick=${() => save(null)}>Reset changes</button>`}
      ${detail.manual && html`<button type="button" class="btn btn-text" onClick=${removeManual}>Remove from inbox</button>`}
    </div>`}
  </div>`;
}

// ---- Inbox Tab --------------------------------------------------------------

function InboxQueueRow({ r, active, selected, onOpen, onSelect }) {
  const title = r.match?.title || r.title || r.entry;
  const year = r.match?.year || r.year;
  return html`<li class=${cx("queue-item", active && "is-active", selected && "is-selected")}>
    <label class="queue-check"><input type="checkbox" checked=${selected} aria-label=${`Select ${title}`} onClick=${(e) => onSelect(r.id, e.currentTarget.checked, e.shiftKey)} /></label>
    <button type="button" class="queue-row" onClick=${() => onOpen(r.id)}>
      <${Poster} path=${r.match?.poster} title=${title} />
      <span class="queue-copy">
        <strong>${title}${year ? html` <small>(${year})</small>` : ""}</strong>
        <span class="queue-sub">${kindLabel(r)}${r.fileCount > 1 ? ` · ${r.fileCount} files` : ""}${r.size ? ` · ${formatBytes(r.size)}` : ""}</span>
        <span class=${cx("queue-status", `tone-${STATUS_TONE[r.status]}`)}>${r.statusText}</span>
      </span>
    </button>
  </li>`;
}

function InboxTab({ state, scope, filter, selectedId, onSelectId, onChanged, onBrowse }) {
  const [selected, setSelected] = useState(() => new Set());
  const [batching, setBatching] = useState(false);
  const [shown, setShown] = useState(PAGE);
  const lastPicked = useRef(null);

  useEffect(() => { setSelected(new Set()); setShown(PAGE); }, [scope]);

  const releases = state?.releases || [];
  const countScope = (s) => s.statuses.reduce((n, k) => n + (state?.counts?.[k] || 0), 0);
  const activeScope = INBOX_SCOPES.find((s) => s.id === scope) || INBOX_SCOPES[0];
  const visibleScopes = INBOX_SCOPES.filter((s) => s.always || s.id === activeScope.id || countScope(s) > 0);

  const needle = filter.trim().toLowerCase();
  const matchFilter = (r) => !needle || r.entry.toLowerCase().includes(needle) || (r.match?.title || "").toLowerCase().includes(needle) || (r.title || "").toLowerCase().includes(needle);

  const scopedRows = releases.filter((r) => activeScope.statuses.includes(r.status) && matchFilter(r));
  const readyRows = activeScope.id === "todo" ? scopedRows.filter((r) => r.status === "new" || r.status === "partial") : [];
  const reviewRows = activeScope.id === "todo" ? scopedRows.filter((r) => r.status === "review") : [];
  const orderedRows = activeScope.id === "todo" ? [...readyRows, ...reviewRows] : scopedRows;
  const rowIds = orderedRows.map((r) => r.id);

  // Keep a valid selection on desktop when rows change.
  const currentId = selectedId && rowIds.includes(selectedId) ? selectedId : (orderedRows[0]?.id || null);

  const advanceAfter = (doneId) => {
    const i = rowIds.indexOf(doneId);
    const next = rowIds[i + 1] || rowIds[i - 1] || null;
    onSelectId(next);
  };

  const selectOne = (id, on, range) => {
    const from = range && lastPicked.current ? rowIds.indexOf(lastPicked.current) : -1;
    const to = rowIds.indexOf(id);
    const targets = from < 0 ? [id] : rowIds.slice(Math.min(from, to), Math.max(from, to) + 1);
    lastPicked.current = id;
    setSelected((old) => {
      const next = new Set(old);
      for (const t of targets) { if (on) next.add(t); else next.delete(t); }
      return next;
    });
  };

  const runBatch = async (action, ids) => {
    if (!ids.length || batching) return;
    setBatching(true);
    try {
      const res = await api("/api/inbox/batch", { method: "POST", body: { action, ids } });
      const failed = res.failed || [];
      toast(`${res.done} ${BATCH_DONE[action]}${failed.length ? `, ${failed.length} not: ${failed[0].error}` : ""}`, failed.length ? { tone: "error" } : undefined);
      setSelected(new Set(failed.map((f) => f.id)));
      await onChanged();
    } catch (e) {
      toast(`Failed: ${e.message}`, { tone: "error" });
    } finally {
      setBatching(false);
    }
  };

  useEffect(() => {
    const onKey = (e) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const el = e.target;
      if (el instanceof HTMLElement && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName))) {
        if (e.key === "Escape") el.blur();
        return;
      }
      if (!rowIds.length) return;
      const at = rowIds.indexOf(currentId);
      if (e.key === "j" || e.key === "ArrowDown") {
        e.preventDefault();
        onSelectId(rowIds[Math.min(rowIds.length - 1, at + 1)]);
      } else if (e.key === "k" || e.key === "ArrowUp") {
        e.preventDefault();
        onSelectId(rowIds[Math.max(0, at - 1)]);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [rowIds.join(","), currentId]);

  const pickedIds = orderedRows.filter((r) => selected.has(r.id)).map((r) => r.id);
  const settling = state?.counts?.busy || 0;

  return html`<div class=${cx("split-workspace", selectedId && "has-mobile-detail")}>
    ${state && !state.folders.length && !state.incoming && html`<div class="set-result split-notice">No download folder set yet. <${Link} href=${paths.settings("library")}>Choose one in Settings → Library<//>.</div>`}
    ${state && !state.tmdb && html`<div class="set-result is-error split-notice">TMDb isn't configured, so releases can't be matched.</div>`}
    ${state?.error && html`<div class="set-result is-error split-notice">${state.error}</div>`}
    ${settling > 0 && activeScope.id !== "busy" && html`<button type="button" class="add-settling split-notice" onClick=${() => replaceQuery({ scope: "busy" })}>
      <span class="dot-spinner"></span> ${settling === 1 ? "1 download is" : `${settling} downloads are`} still being written and will appear when finished
    </button>`}

    <div class="split-grid">
      <aside class="split-list">
        <div class="pane-controls">
          <div class="scope-pills" role="tablist" aria-label="Inbox filter">
            ${visibleScopes.map((s) => html`<button type="button" key=${s.id} class=${cx("chip-btn", s.id === activeScope.id && "is-on")} onClick=${() => replaceQuery({ scope: s.id === "todo" ? "" : s.id })}>
              ${s.label} <span class="pill-count">${countScope(s)}</span>
            </button>`)}
          </div>
          <input class="pane-search" type="search" placeholder="Filter releases…" aria-label="Filter releases" value=${filter} onInput=${(e) => replaceQuery({ q: e.currentTarget.value })} />
        </div>

        ${pickedIds.length > 0 && html`<div class="pane-batch">
          <span>${pickedIds.length} selected</span>
          <span class="set-spacer"></span>
          ${activeScope.id === "todo" && html`
            <button type="button" class="tool tool-primary" disabled=${batching} onClick=${() => runBatch("import", pickedIds)}>Add</button>
            <button type="button" class="tool" disabled=${batching} onClick=${() => runBatch("skip", pickedIds)}>Skip</button>
          `}
          ${activeScope.id === "skipped" && html`<button type="button" class="tool tool-primary" disabled=${batching} onClick=${() => runBatch("unskip", pickedIds)}>Bring back</button>`}
          ${activeScope.id === "library" && html`<button type="button" class="tool" disabled=${batching} onClick=${() => runBatch("skip", pickedIds)}>Hide</button>`}
          <button type="button" class="tool" onClick=${() => setSelected(new Set())}>Clear</button>
        </div>`}

        ${!orderedRows.length ? html`<div class="pane-empty">
          <strong>${state?.scanning ? "Scanning folders…" : activeScope.id === "todo" ? "Inbox is clear" : "Nothing here"}</strong>
          ${state?.incoming && activeScope.id === "todo" && html`<p>Drop files into <code>${state.incoming}</code> or browse a server folder.</p>`}
          ${activeScope.id === "todo" && html`<button type="button" class="btn btn-ghost" onClick=${onBrowse}>Browse server…</button>`}
        </div>` : activeScope.id === "todo" ? html`<div class="queue-scroll">
          ${readyRows.length > 0 && html`<section class="queue-group">
            <header class="queue-group-head">
              <h3>Ready to add <span>${readyRows.length}</span></h3>
              <button type="button" class="tool tool-primary" disabled=${batching} onClick=${() => runBatch("import", readyRows.map((r) => r.id))}>Add all ready</button>
            </header>
            <ul class="queue-list">${readyRows.slice(0, shown).map((r) => html`<${InboxQueueRow} key=${r.id} r=${r} active=${r.id === currentId} selected=${selected.has(r.id)} onOpen=${onSelectId} onSelect=${selectOne} />`)}</ul>
          </section>`}
          ${reviewRows.length > 0 && html`<section class="queue-group">
            <header class="queue-group-head"><h3>Needs review <span>${reviewRows.length}</span></h3></header>
            <ul class="queue-list">${reviewRows.slice(0, shown).map((r) => html`<${InboxQueueRow} key=${r.id} r=${r} active=${r.id === currentId} selected=${selected.has(r.id)} onOpen=${onSelectId} onSelect=${selectOne} />`)}</ul>
          </section>`}
        </div>` : html`<div class="queue-scroll">
          <ul class="queue-list">${orderedRows.slice(0, shown).map((r) => html`<${InboxQueueRow} key=${r.id} r=${r} active=${r.id === currentId} selected=${selected.has(r.id)} onOpen=${onSelectId} onSelect=${selectOne} />`)}</ul>
          ${orderedRows.length > shown && html`<button type="button" class="btn btn-text queue-more" onClick=${() => setShown((n) => n + PAGE)}>Show more (${orderedRows.length - shown} remaining)</button>`}
        </div>`}
      </aside>

      <section class="split-detail" aria-label="Release details">
        ${currentId
          ? html`<${ReleaseInspector} key=${currentId} id=${currentId} jobs=${state?.jobs || []} onChanged=${onChanged} onAdvance=${advanceAfter} onBack=${() => onSelectId(null)} />`
          : html`<div class="pane-card pane-empty"><strong>Nothing selected</strong><p>Pick a release from the queue on the left to inspect its match, audio/subtitle tracks, and destination files.</p></div>`}
      </section>
    </div>
  </div>`;
}

// ---- Upkeep Tab (Full-page Master-Detail Workspace) -------------------------

function UpkeepInspector({ title: t, busy, onFill, onIdentify, onRecheck, onBack }) {
  const [editingId, setEditingId] = useState(false);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState(null);
  const [searching, setSearching] = useState(false);

  const needsId = Boolean(t.unmatched || t.missing.nfo > 0);
  const showIdentify = needsId || editingId;

  useEffect(() => {
    setEditingId(false);
    setQuery(t.title || "");
    setResults(null);
    if (t.unmatched || t.missing.nfo > 0) {
      let live = true;
      setSearching(true);
      api(q("/api/inbox/search", { kind: t.kind, q: t.title || "", year: t.year || "" }))
        .then((list) => live && setResults(list))
        .catch(() => live && setResults([]))
        .finally(() => live && setSearching(false));
      return () => { live = false; };
    }
    return undefined;
  }, [t.id]);

  const runSearch = async (e) => {
    e.preventDefault();
    if (!query.trim()) return;
    setSearching(true);
    try {
      setResults(await api(q("/api/inbox/search", { kind: t.kind, q: query.trim() })));
    } catch (err) {
      toast(`Search failed: ${err.message}`, { tone: "error" });
    } finally {
      setSearching(false);
    }
  };

  const missingEntries = EXTRA_LABELS.filter(([k]) => (t.missing?.[k] || 0) > 0);
  const unavailEntries = EXTRA_LABELS.filter(([k]) => (t.unavailable?.[k] || 0) > 0);

  return html`<div class="pane-card inspector">
    <header class="inspector-head">
      <div class="inspector-title">
        <button type="button" class="tool mobile-back" onClick=${onBack}><${Icon} name="chevronLeft" size=${15} /> List</button>
        <h2>${t.title}${t.year ? html` <small>(${t.year})</small>` : ""}</h2>
        <p class="review-entry">${t.kind === "tv" ? "TV Show" : "Movie"}${t.unmatched ? " · Not linked to TMDb yet" : ""}</p>
      </div>
      <div class="inspector-cta">
        ${missingEntries.length > 0 && html`<button type="button" class="btn btn-primary" disabled=${busy} onClick=${() => onFill([t.id])}>Fill in missing</button>`}
        ${!needsId && html`<button type="button" class="btn btn-ghost" disabled=${busy} onClick=${() => setEditingId((v) => !v)}>${editingId ? "Done" : "Re-identify"}</button>`}
      </div>
    </header>

    ${missingEntries.length > 0 && html`<section class="inspector-section">
      <header class="review-head"><h3>Actionable missing files</h3></header>
      <ul class="asset-list">
        ${missingEntries.map(([k]) => html`<li key=${k}>
          <span>${extraCountLabel(k, t.missing[k])}</span>
          <button type="button" class="tool" disabled=${busy} onClick=${() => onFill([t.id], [k])}>Fill</button>
        </li>`)}
      </ul>
    </section>`}

    ${unavailEntries.length > 0 && html`<section class="inspector-section">
      <header class="review-head">
        <h3>Checked · not available online</h3>
        <button type="button" class="tool" disabled=${busy} onClick=${() => onRecheck(t.id, "")}>Recheck</button>
      </header>
      <ul class="asset-list is-muted">
        ${unavailEntries.map(([k]) => html`<li key=${k}>
          <span>${extraCountLabel(k, t.unavailable[k])}</span>
          <button type="button" class="tool" disabled=${busy} onClick=${() => onRecheck(t.id, k)}>Retry</button>
        </li>`)}
      </ul>
    </section>`}

    ${showIdentify && html`<section class="inspector-section">
      <header class="review-head">
        <h3>${needsId ? "Identify on TMDb" : "Pick a different TMDb match"}</h3>
      </header>
      <p class="review-none">Picking a match writes its NFO file and fills missing artwork and themes in place without moving video files.</p>
      <form class="review-search" onSubmit=${runSearch}>
        <input type="search" aria-label="Search TMDb" placeholder="Search TMDb" value=${query} onInput=${(e) => setQuery(e.currentTarget.value)} />
        <button type="submit" class="btn btn-ghost" disabled=${searching || busy}><${Icon} name="search" size=${16} /> Search</button>
      </form>
      ${searching && !results ? html`<div class="set-loading"></div>` : html`<${Candidates} list=${results} current=${null} onPick=${(c) => onIdentify(t.id, c.id)} />`}
      ${results && !results.length && html`<p class="review-none">No matches. Try another spelling.</p>`}
    </section>`}
  </div>`;
}

function UpkeepTab({ st, onPost }) {
  const [filter, setFilter] = useState("");
  const [kind, setKind] = useState("");
  const [showUnavail, setShowUnavail] = useState(false);
  const [selectedId, setSelectedId] = useState(null);
  const [shown, setShown] = useState(PAGE);

  if (!st) return html`<div class="set-loading"></div>`;
  const { audit, task } = st;
  const running = Boolean(task?.running);
  const busy = running || Boolean(audit?.auditing);

  const list = audit.list || [];
  const actionableTitles = list.filter((t) => countTotal(t.missing) > 0);
  const unavailTitles = list.filter((t) => countTotal(t.unavailable) > 0);
  const actionableTotal = countTotal(audit.totals);
  const unavailTotal = countTotal(audit.unavailable);
  const unmatchedCount = list.filter((t) => t.unmatched || t.missing.nfo > 0).length;

  const titleCountFor = (k) => list.filter((t) => (t.missing?.[k] || 0) > 0).length;
  const activeKinds = EXTRA_LABELS.filter(([k]) => titleCountFor(k) > 0);
  const selectedKind = !showUnavail && kind && ((kind === "_identify" && unmatchedCount > 0) || titleCountFor(kind) > 0) ? kind : "";

  const needle = filter.trim().toLowerCase();
  const rows = list.filter((t) => {
    if (needle && !t.title.toLowerCase().includes(needle)) return false;
    if (showUnavail) return countTotal(t.unavailable) > 0;
    if (selectedKind === "_identify") return t.unmatched || t.missing.nfo > 0;
    if (selectedKind) return (t.missing?.[selectedKind] || 0) > 0;
    return countTotal(t.missing) > 0;
  });

  const currentTitle = rows.find((t) => t.id === selectedId) || rows[0] || null;
  const dryDone = task && !task.running && task.kind === "ratings" && task.dry && !task.error && !task.cancelled;

  const fillTitles = (ids, kinds) => {
    const body = ids ? { ids } : { all: true };
    if (kinds?.length) body.kinds = kinds;
    onPost("extras", body);
  };
  const identifyTitle = (id, tmdbId) => onPost("identify", { id, tmdbId });
  const recheckUnavail = (id, k) => onPost("recheck", { id: id || "", kind: k || "" });

  const fillAllLabel = selectedKind && selectedKind !== "_identify"
    ? `Fill in ${extraCountLabel(selectedKind, audit.totals[selectedKind])}`
    : "Fill in all missing";

  return html`<div class=${cx("upkeep-page", selectedId && "has-mobile-detail")}>
    <div class="upkeep-cards">
      <div class="stat-card">
        <div class="stat-copy">
          <span class="stat-label">Missing extras</span>
          <strong class="stat-value">${audit.auditing && !audit.at ? "Checking…" : actionableTitles.length > 0 ? `${actionableTitles.length.toLocaleString()} ${actionableTitles.length === 1 ? "title" : "titles"}` : "All caught up"}</strong>
          <small>${actionableTotal > 0 ? missingText(audit.totals) : unavailTitles.length > 0 ? `${unavailTitles.length.toLocaleString()} ${unavailTitles.length === 1 ? "title" : "titles"} checked & unavailable online` : "Every title has its NFO and artwork."}</small>
        </div>
        <div class="stat-actions">
          ${actionableTotal > 0 && html`<button type="button" class="btn btn-primary" disabled=${busy} onClick=${() => fillTitles(null, selectedKind && selectedKind !== "_identify" ? [selectedKind] : null)}>${fillAllLabel}</button>`}
          <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${() => onPost("audit", {})}>${audit.auditing ? "Checking…" : "Check again"}</button>
        </div>
      </div>

      <div class="stat-card">
        <div class="stat-copy">
          <span class="stat-label">Needs identification</span>
          <strong class="stat-value">${unmatchedCount.toLocaleString()}</strong>
          <small>${unmatchedCount > 0 ? "Titles without NFO / TMDb ID — identify or auto-match." : "All library titles are identified."}</small>
        </div>
        <div class="stat-actions">
          ${unmatchedCount > 0 && html`<button type="button" class="btn btn-ghost" onClick=${() => { setShowUnavail(false); setKind("_identify"); }}>Show unmatched</button>`}
        </div>
      </div>

      <div class="stat-card">
        <div class="stat-copy">
          <span class="stat-label">IMDb & TMDb ratings</span>
          <strong class="stat-value">${dryDone ? `${(task.changed || 0).toLocaleString()} ready` : "NFO ratings"}</strong>
          <small>${dryDone ? "Check finished — ready to update NFO ratings." : "Refresh ratings inside existing NFO files without touching anything else."}</small>
        </div>
        <div class="stat-actions">
          <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${() => onPost("ratings", { dry: true })}>Check ratings</button>
          ${dryDone && task.changed > 0 && html`<button type="button" class="btn btn-primary" disabled=${busy} onClick=${() => onPost("ratings", { dry: false })}>Update ${task.changed.toLocaleString()}</button>`}
        </div>
      </div>
    </div>

    ${audit.error && html`<p class="set-result is-error">${audit.error}</p>`}

    ${task && !task.running && html`<div class=${cx("upkeep-result", (task.error || task.failed) && "is-error")}>
      <p>${taskResult(task)}</p>
      ${task.issues?.length > 0 && html`<details class="upkeep-issues">
        <summary>Show ${task.issues.length} ${task.issues.length === 1 ? "issue" : "issues"}</summary>
        <ul>${task.issues.map((it, i) => html`<li key=${i}><strong>${it.title}</strong><span>${it.message}</span></li>`)}</ul>
      </details>`}
    </div>`}

    <div class="upkeep-toolbar">
      <div class="scope-pills" role="group" aria-label="Filter missing extras">
        <button type="button" class=${cx("chip-btn", !showUnavail && !selectedKind && "is-on")} onClick=${() => { setShowUnavail(false); setKind(""); }}>
          Actionable <span class="pill-count">${actionableTitles.length.toLocaleString()}</span>
        </button>
        ${activeKinds.map(([k, plural]) => html`<button type="button" key=${k} class=${cx("chip-btn", !showUnavail && selectedKind === k && "is-on")} onClick=${() => { setShowUnavail(false); setKind(selectedKind === k ? "" : k); }}>
          ${plural.charAt(0).toUpperCase() + plural.slice(1)} <span class="pill-count">${titleCountFor(k).toLocaleString()}</span>
        </button>`)}
        ${unavailTitles.length > 0 && html`<button type="button" class=${cx("chip-btn is-muted-pill", showUnavail && "is-on")} onClick=${() => { setShowUnavail((v) => !v); setKind(""); }}>
          Unavailable online <span class="pill-count">${unavailTitles.length.toLocaleString()}</span>
        </button>`}
      </div>
      ${showUnavail && unavailTitles.length > 0 && html`<button type="button" class="tool" disabled=${busy} onClick=${() => recheckUnavail("", "")}>Recheck all unavailable</button>`}
    </div>

    <div class="split-grid">
      <aside class="split-list">
        <div class="pane-controls">
          <input class="pane-search" type="search" placeholder=${`Filter ${rows.length.toLocaleString()} titles…`} aria-label="Filter titles" value=${filter} onInput=${(e) => setFilter(e.currentTarget.value)} />
        </div>
        ${!rows.length ? html`<div class="pane-empty">
          <strong>${audit.auditing ? "Checking library…" : showUnavail ? "No unavailable items" : "Nothing needs attention"}</strong>
          <p>${showUnavail ? "Everything checked online was found." : unavailTotal > 0 ? `${unavailTotal.toLocaleString()} missing files were already checked and aren't available online.` : "Your library has all its NFOs, artwork, and themes."}</p>
        </div>` : html`<div class="queue-scroll">
          <ul class="queue-list">
            ${rows.slice(0, shown).map((t) => html`<li key=${t.id} class=${cx("queue-item", currentTitle?.id === t.id && "is-active")}>
              <button type="button" class="queue-row upkeep-row" onClick=${() => setSelectedId(t.id)}>
                <span class="queue-copy">
                  <strong>${t.title}${t.year ? html` <small>(${t.year})</small>` : ""}</strong>
                  <span class="queue-sub">${showUnavail ? missingText(t.unavailable) : missingText(t.missing, selectedKind === "_identify" ? "" : selectedKind)}</span>
                </span>
                ${t.unmatched && html`<span class="chip tone-warn-chip">Identify</span>`}
              </button>
            </li>`)}
          </ul>
          ${rows.length > shown && html`<button type="button" class="btn btn-text queue-more" onClick=${() => setShown((n) => n + PAGE)}>Show more (${rows.length - shown} remaining)</button>`}
        </div>`}
      </aside>

      <section class="split-detail" aria-label="Title upkeep details">
        ${currentTitle
          ? html`<${UpkeepInspector} key=${currentTitle.id} title=${currentTitle} busy=${busy} onFill=${fillTitles} onIdentify=${identifyTitle} onRecheck=${recheckUnavail} onBack=${() => setSelectedId(null)} />`
          : html`<div class="pane-card pane-empty"><strong>All set</strong><p>Select a title on the left to fill missing extras, recheck unavailable items, or identify it on TMDb.</p></div>`}
      </section>
    </div>
  </div>`;
}

// ---- Activity Tab -----------------------------------------------------------

function ActivityTab({ inbox, upkeep, dismissed, onDismiss, onClear, onRetry, onOpenRelease }) {
  const releaseIds = new Set((inbox?.releases || []).map((r) => r.id));
  const imports = (inbox?.jobs || [])
    .filter((j) => !jobActive(j) && j.status !== "cancelled" && !dismissed.has(`job:${j.id}`))
    .map((j) => ({ key: `job:${j.id}`, kind: "import", job: j }));
  const upkeeps = (upkeep?.history || [])
    .filter((t) => !dismissed.has(`upkeep:${t.id}`))
    .map((t) => ({ key: `upkeep:${t.id}`, kind: "upkeep", task: t }));
  const items = [...imports, ...upkeeps];

  if (!items.length) {
    return html`<div class="pane-card pane-empty">
      <strong>No recent activity</strong>
      <p>Completed imports and library upkeep runs appear here.</p>
    </div>`;
  }

  return html`<div class="activity-page">
    <div class="activity-head">
      <span>${items.length} recent ${items.length === 1 ? "entry" : "entries"}</span>
      <button type="button" class="tool" onClick=${() => onClear(items.map((x) => x.key))}>Clear all</button>
    </div>
    <ul class="activity-list">
      ${items.map((entry) => {
        if (entry.kind === "import") {
          const j = entry.job;
          const hasRelease = releaseIds.has(j.releaseId);
          const warned = j.status === "done" && j.warnings?.length > 0;
          const failed = j.status === "failed";
          return html`<li key=${entry.key} class=${cx("activity-card", failed && "is-failed", warned && "is-warn")}>
            <div class="activity-main">
              <div class="activity-top">
                <span class="chip">Import</span>
                ${hasRelease
                  ? html`<button type="button" class="activity-title" onClick=${() => onOpenRelease(j.releaseId)}>${j.title}</button>`
                  : j.status === "done"
                    ? html`<${Link} class="activity-title" href=${paths.search(j.title)}>${j.title}<//>`
                    : html`<span class="activity-title is-static">${j.title}</span>`}
              </div>
              <p class="activity-msg">${j.status === "done" ? "Added to library" : j.error}</p>
              ${warned && html`<ul class="activity-warnings">${j.warnings.map((w, i) => html`<li key=${i}>${w}</li>`)}</ul>`}
            </div>
            <div class="activity-actions">
              ${failed && hasRelease && html`<button type="button" class="tool" onClick=${() => onRetry(j.releaseId)}>Retry</button>`}
              <button type="button" class="job-dismiss" aria-label="Dismiss" title="Dismiss" onClick=${() => onDismiss(entry.key)}><${Icon} name="x" size=${15} /></button>
            </div>
          </li>`;
        }
        const t = entry.task;
        const failed = Boolean(t.error || t.failed);
        return html`<li key=${entry.key} class=${cx("activity-card", failed && "is-warn")}>
          <div class="activity-main">
            <div class="activity-top">
              <span class="chip">Upkeep</span>
              <span class="activity-title is-static">${t.kind === "ratings" ? "Ratings refresh" : "Library extras"}</span>
            </div>
            <p class="activity-msg">${taskResult(t)}</p>
            ${t.issues?.length > 0 && html`<details class="upkeep-issues">
              <summary>${t.issues.length} ${t.issues.length === 1 ? "issue" : "issues"}</summary>
              <ul>${t.issues.map((it, i) => html`<li key=${i}><strong>${it.title}</strong><span>${it.message}</span></li>`)}</ul>
            </details>`}
          </div>
          <div class="activity-actions">
            <button type="button" class="job-dismiss" aria-label="Dismiss" title="Dismiss" onClick=${() => onDismiss(entry.key)}><${Icon} name="x" size=${15} /></button>
          </div>
        </li>`;
      })}
    </ul>
  </div>`;
}

// ---- Browse server modal (secondary tool from Inbox toolbar) ----------------

function BrowseDialog({ onClose, onAdded }) {
  const [state, setState] = useState(null);
  const [error, setError] = useState("");
  const [adding, setAdding] = useState(false);
  const open = useCallback(async (path) => {
    setError("");
    try {
      setState(await api(q("/api/inbox/browse", { path })));
    } catch (e) {
      setError(e.message);
    }
  }, []);
  useEffect(() => { open(""); }, []);
  const add = async (path) => {
    setAdding(true);
    setError("");
    try {
      const { id } = await api("/api/inbox/manual", { method: "POST", body: { path } });
      onAdded(id);
    } catch (e) {
      setError(e.message);
    } finally {
      setAdding(false);
    }
  };
  return html`<${Modal} title="Browse server" onClose=${onClose} class="modal-wide">
    <p class="browse-help">Pick a file or folder on the server to bring into your Inbox. Originals are only read.</p>
    ${state && html`<div class="browse-roots">${state.roots.map((r) => html`<button type="button" key=${r} class=${cx("chip-btn", state.path.startsWith(r) && "is-on")} onClick=${() => open(r)}>${r}</button>`)}</div>
    <div class="browse-path">
      <button type="button" class="btn btn-icon" aria-label="Up one folder" disabled=${!state.parent} onClick=${() => open(state.parent)}><${Icon} name="chevronLeft" size=${18} /></button>
      <code title=${state.path}>${state.path}</code>
      <button type="button" class="btn btn-ghost" disabled=${adding} onClick=${() => add(state.path)}>Add this folder</button>
    </div>`}
    ${error && html`<p class="set-result is-error" role="alert">${error}</p>`}
    ${state && html`<ul class="browse-list">
      ${state.entries.length === 0 && html`<li class="review-none">No folders, videos or archives here.</li>`}
      ${state.entries.map((e) => html`<li key=${e.path}>
        ${e.dir
          ? html`<button type="button" class="browse-name" onClick=${() => open(e.path)}><${Icon} name="layers" size=${16} /> <span>${e.name}</span></button>`
          : html`<span class="browse-name is-file"><${Icon} name="film" size=${16} /> <span>${e.name}</span><small>${formatBytes(e.size)}</small></span>`}
        <button type="button" class="btn btn-text" disabled=${adding} onClick=${() => add(e.path)}>Add</button>
      </li>`)}
    </ul>`}
  <//>`;
}

// ---- Main Manage Workspace --------------------------------------------------

export function AddView({ query, user }) {
  const [inbox, setInbox] = useState(null);
  const [upkeep, setUpkeep] = useState(null);
  const [error, setError] = useState(null);
  const [selectedReleaseId, setSelectedReleaseId] = useState(null);
  const [browsing, setBrowsing] = useState(false);
  const [dismissed, setDismissed] = useState(loadDismissed);

  const view = query.get("view") || "inbox";
  const scope = query.get("scope") || "todo";
  const filter = query.get("q") || "";

  const loadInbox = useCallback(async () => {
    try {
      setInbox(await api("/api/inbox"));
      setError(null);
    } catch (e) {
      setError(e);
    }
  }, []);

  const loadUpkeep = useCallback(async () => {
    try {
      const s = await api("/api/inbox/upkeep");
      setUpkeep(s);
      return s;
    } catch {
      return null;
    }
  }, []);

  const postUpkeep = useCallback(async (path, body) => {
    try {
      const s = await api(`/api/inbox/upkeep/${path}`, { method: "POST", body });
      setUpkeep(s);
      // Fast follow-up poll so very quick runs never sit at 0%.
      if (s?.task?.running) setTimeout(() => loadUpkeep(), 250);
    } catch (e) {
      toast(e.message, { tone: "error" });
    }
  }, [loadUpkeep]);

  useEffect(() => {
    loadInbox();
    loadUpkeep();
  }, []);

  // Auto-start audit the first time the user opens the Upkeep tab.
  useEffect(() => {
    if (view !== "upkeep" || !upkeep) return;
    if (!upkeep.audit?.at && !upkeep.audit?.auditing && !upkeep.task?.running) {
      postUpkeep("audit", {});
    }
  }, [view, Boolean(upkeep)]);

  // Poll inbox while scanning/matching/importing.
  const importing = (inbox?.jobs || []).some(jobActive);
  const inboxWorking = Boolean(inbox?.scanning || inbox?.matching);
  useEffect(() => {
    if (!inboxWorking && !importing) return undefined;
    const t = setInterval(loadInbox, importing ? 800 : 1500);
    return () => clearInterval(t);
  }, [inboxWorking, importing]);

  // Poll upkeep quickly while auditing or filling.
  const upkeepBusy = Boolean(upkeep?.task?.running || upkeep?.audit?.auditing);
  const prevUpkeepRunning = useRef(false);
  useEffect(() => {
    const nowRunning = Boolean(upkeep?.task?.running);
    if (prevUpkeepRunning.current && !nowRunning && upkeep?.task && !upkeep.task.cancelled) {
      toast(taskResult(upkeep.task), upkeep.task.error ? { tone: "error" } : undefined);
      loadInbox();
    }
    prevUpkeepRunning.current = nowRunning;
  }, [upkeep?.task?.running, upkeep?.task?.id]);

  useEffect(() => {
    if (!upkeepBusy) return undefined;
    const t = setInterval(loadUpkeep, 500);
    return () => clearInterval(t);
  }, [upkeepBusy]);

  // Poll settling downloads and _incoming revision pulse.
  const settling = inbox?.counts?.busy || 0;
  useEffect(() => {
    if (!settling || inboxWorking) return undefined;
    const t = setInterval(loadInbox, 5000);
    return () => clearInterval(t);
  }, [settling, inboxWorking]);

  const revision = useRef(null);
  useEffect(() => {
    const t = setInterval(async () => {
      if (document.hidden) return;
      try {
        const { revision: now } = await api("/api/inbox/pulse");
        if (revision.current !== null && now !== revision.current) {
          loadInbox();
          loadUpkeep();
        }
        revision.current = now;
      } catch { /* retry next tick */ }
    }, 4000);
    return () => clearInterval(t);
  }, []);

  if (!user?.isAdmin) return html`<main class="page"><${Empty} title="Admins only" /></main>`;

  const rescan = async () => {
    await api("/api/inbox/scan", { method: "POST" }).catch(() => {});
    setTimeout(loadInbox, 200);
  };
  const cancelJob = async (id) => {
    await api(`/api/inbox/jobs/${id}/cancel`, { method: "POST" }).catch((e) => toast(`Not cancelled: ${e.message}`, { tone: "error" }));
    loadInbox();
  };
  const retryJob = async (releaseId) => {
    try {
      await api(`/api/inbox/releases/${releaseId}/import`, { method: "POST" });
      toast("Import queued");
      await loadInbox();
    } catch (e) {
      toast(`Not started: ${e.message}`, { tone: "error" });
    }
  };
  const dismissOne = (key) => {
    setDismissed((old) => { const next = new Set(old); next.add(key); saveDismissed(next); return next; });
  };
  const clearMany = (keys) => {
    setDismissed((old) => { const next = new Set(old); for (const k of keys) next.add(k); saveDismissed(next); return next; });
  };

  const inboxCount = (inbox?.counts?.new || 0) + (inbox?.counts?.partial || 0) + (inbox?.counts?.review || 0);
  const upkeepActionable = upkeep?.audit?.list
    ? upkeep.audit.list.filter((t) => countTotal(t.missing) > 0).length
    : (inbox?.upkeepCount || 0);
  const activityCount = (inbox?.jobs || []).filter((j) => !jobActive(j) && j.status !== "cancelled" && !dismissed.has(`job:${j.id}`)).length
    + (upkeep?.history || []).filter((t) => !dismissed.has(`upkeep:${t.id}`)).length;
  const anyBusy = importing || upkeepBusy || inboxWorking;

  const setView = (next) => replaceQuery({ view: next === "inbox" ? "" : next, scope: "", q: "" });

  return html`<main class="page manage">
    <header class="manage-head">
      <div class="manage-head-left">
        <h1 class="display">Manage</h1>
        <nav class="manage-tabs" aria-label="Manage sections">
          <button type="button" class=${cx("manage-tab", view === "inbox" && "is-active")} aria-current=${view === "inbox" ? "page" : undefined} onClick=${() => setView("inbox")}>
            Inbox ${inboxCount > 0 && html`<span class="manage-badge">${inboxCount}</span>`}
          </button>
          <button type="button" class=${cx("manage-tab", view === "upkeep" && "is-active")} aria-current=${view === "upkeep" ? "page" : undefined} onClick=${() => setView("upkeep")}>
            Library upkeep ${upkeepActionable > 0 && html`<span class="manage-badge">${upkeepActionable}</span>`}
          </button>
          <button type="button" class=${cx("manage-tab", view === "activity" && "is-active")} aria-current=${view === "activity" ? "page" : undefined} onClick=${() => setView("activity")}>
            Activity ${anyBusy ? html`<span class="dot-spinner"></span>` : activityCount > 0 && html`<span class="manage-badge is-muted">${activityCount}</span>`}
          </button>
        </nav>
      </div>
      <div class="manage-actions">
        ${view === "inbox" && html`
          <button type="button" class="tool" disabled=${inboxWorking} onClick=${rescan}>${inbox?.scanning ? "Scanning…" : "Rescan"}</button>
          <button type="button" class="tool" onClick=${() => setBrowsing(true)}>Browse server…</button>
        `}
        ${view === "upkeep" && html`
          <button type="button" class="tool" disabled=${upkeepBusy} onClick=${() => postUpkeep("audit", {})}>${upkeep?.audit?.auditing ? "Checking…" : "Audit library"}</button>
        `}
      </div>
    </header>

    ${error && html`<${ErrorState} error=${error} retry=${loadInbox} />`}
    <${LiveBanner} inbox=${inbox} upkeep=${upkeep} onCancelJob=${cancelJob} onCancelUpkeep=${() => postUpkeep("cancel", {})} />

    ${view === "inbox" && (!inbox && !error
      ? html`<div class="set-loading"></div>`
      : html`<${InboxTab} state=${inbox} scope=${scope} filter=${filter} selectedId=${selectedReleaseId} onSelectId=${setSelectedReleaseId} onChanged=${loadInbox} onBrowse=${() => setBrowsing(true)} />`)}

    ${view === "upkeep" && html`<${UpkeepTab} st=${upkeep} onPost=${postUpkeep} />`}

    ${view === "activity" && html`<${ActivityTab}
      inbox=${inbox}
      upkeep=${upkeep}
      dismissed=${dismissed}
      onDismiss=${dismissOne}
      onClear=${clearMany}
      onRetry=${retryJob}
      onOpenRelease=${(rid) => { setSelectedReleaseId(rid); setView("inbox"); }}
    />`}

    ${browsing && html`<${BrowseDialog} onClose=${() => setBrowsing(false)} onAdded=${(id) => { setBrowsing(false); loadInbox(); setSelectedReleaseId(id); setView("inbox"); }} />`}
  </main>`;
}
