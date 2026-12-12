// Add: downloads waiting to become library titles. Nothing is imported on its
// own. Every release is reviewed here, can be skipped, and files from anywhere
// on the server (a transcode, say) can be added by hand.
import { html, useState, useEffect, useRef, useCallback, cx } from "../lib/html.js";
import { api, q } from "../lib/api.js";
import { replaceQuery, Link } from "../lib/router.js";
import { paths, formatBytes } from "../lib/paths.js";
import { toast } from "../lib/toast.js";
import { Icon } from "../ui/icons.js";
import { Empty, ErrorState, Modal } from "../ui/controls.js";

const TABS = [
  { id: "new", label: "New", statuses: ["new", "partial"], always: true },
  { id: "review", label: "Needs review", statuses: ["review"], always: true },
  { id: "skipped", label: "Skipped", statuses: ["skipped"] },
  { id: "library", label: "In library", statuses: ["in_library"] },
  { id: "busy", label: "Downloading", statuses: ["busy"] },
  { id: "ignored", label: "Ignored", statuses: ["ignored"] },
];
const KIND_LABEL = { movie: "Movie", episode: "Episode", season: "Season", series: "Seasons", unknown: "Unclear", ignored: "Not a video" };
const STATUS_TONE = { new: "good", partial: "good", review: "warn", in_library: "muted", skipped: "muted", busy: "muted", ignored: "muted" };
const PAGE = 80;
const DISMISSED_JOBS_KEY = "popcorn.add.dismissedJobs";

const posterUrl = (path, size = "w154") => (path ? `https://image.tmdb.org/t/p/${size}${path}` : "");

function loadDismissedJobs() {
  try {
    const raw = JSON.parse(localStorage.getItem(DISMISSED_JOBS_KEY) || "[]");
    return new Set(Array.isArray(raw) ? raw : []);
  } catch {
    return new Set();
  }
}

function saveDismissedJobs(set) {
  try {
    localStorage.setItem(DISMISSED_JOBS_KEY, JSON.stringify([...set].slice(-100)));
  } catch { /* ignore storage errors */ }
}

function kindLabel(r) {
  if (r.kind === "season" && r.seasons?.length === 1) return `Season ${r.seasons[0]}`;
  if (r.kind === "series" && r.seasons?.length) return `Seasons ${r.seasons[0]}–${r.seasons[r.seasons.length - 1]}`;
  return KIND_LABEL[r.kind] || r.kind;
}

function Poster({ path, title }) {
  return html`<span class="inbox-poster">${path ? html`<img src=${posterUrl(path, "w92")} alt="" loading="lazy" decoding="async" />` : html`<span>${(title || "?").slice(0, 1)}</span>`}</span>`;
}

function rowQuickActions(r) {
  if (r.status === "new" || r.status === "partial") {
    return [["import", "Add", true], ["skip", "Skip", false]];
  }
  if (r.status === "review") {
    return r.match ? [["confirm", "Confirm", true], ["skip", "Skip", false]] : [["skip", "Skip", false]];
  }
  if (r.status === "skipped") return [["unskip", "Bring back", false]];
  if (r.status === "in_library") return [["skip", "Hide", false]];
  return [];
}

function ReleaseRow({ release: r, onOpen, selected, cursor, onSelect, onQuick, busy }) {
  const title = r.match?.title || r.title || r.entry;
  const year = r.match?.year || r.year;
  const actions = rowQuickActions(r);
  return html`<li class=${cx("inbox-item", selected && "is-selected", cursor && "is-cursor")}>
    <label class="inbox-check"><input type="checkbox" checked=${selected} aria-label=${`Select ${title}`} onClick=${(e) => onSelect(r.id, e.currentTarget.checked, e.shiftKey)} /></label>
    <button type="button" class="inbox-row" onClick=${() => onOpen(r.id)}>
      <${Poster} path=${r.match?.poster} title=${title} />
      <span class="inbox-copy">
        <strong>${title}${year ? html` <small>(${year})</small>` : ""}</strong>
        <span title=${r.entry}>${r.entry}</span>
      </span>
      <span class="inbox-tags">
        ${r.incoming && html`<span class="chip" title="Moves into the library when added">Incoming</span>`}
        ${r.manual && html`<span class="chip">Added by hand</span>`}
        ${r.archived && html`<span class="chip">Archive</span>`}
        <span class="chip">${kindLabel(r)}${r.fileCount > 1 ? ` · ${r.fileCount}` : ""}</span>
      </span>
      <span class=${cx("inbox-status", `tone-${STATUS_TONE[r.status]}`)}>${r.statusText}</span>
      <span class="inbox-size">${formatBytes(r.size)}</span>
    </button>
    ${actions.length > 0 && html`<span class="inbox-quick">
      ${actions.map(([action, label, primary]) => html`<button type="button" key=${action} class=${cx("tool", primary && "tool-primary")} disabled=${busy} onClick=${() => onQuick(action, r.id)}>${label}</button>`)}
    </span>`}
  </li>`;
}

// The folder is shown once above the list; each row only needs what differs.
const shortTarget = (target) => target.split("/").pop().replace(/^.*? - (S\d+E\d+)/, "$1");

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

// Changes for every file in a release at once.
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

// What is in the download, as opposed to what the title is about.
function ReleaseInfo({ id, version }) {
  const [info, setInfo] = useState(null);
  useEffect(() => {
    let live = true;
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
    // The previous title stays, dimmed, until the next one is here: no jump.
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

const jobActive = (j) => j.status === "queued" || j.status === "running";

function JobProgress({ job }) {
  const pct = job.total ? Math.min(100, (job.done / job.total) * 100) : null;
  return html`<div class="job-progress" role="status">
    <span>${job.status === "queued" ? "Waiting in line" : job.stage || "Starting"}${pct != null ? ` · ${Math.floor(pct)}%` : ""}</span>
    <div class=${cx(pct == null && "is-indeterminate")}><span style=${pct != null ? `width:${pct}%` : ""}></span></div>
  </div>`;
}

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

function extraCountLabel(key, count) {
  const row = EXTRA_LABELS.find(([k]) => k === key);
  if (!row) return `${count.toLocaleString()} ${key}`;
  return `${count.toLocaleString()} ${count === 1 ? row[2] : row[1]}`;
}

function missingText(m, onlyKind = "") {
  if (onlyKind) {
    return m[onlyKind] > 0 ? extraCountLabel(onlyKind, m[onlyKind]) : "";
  }
  return EXTRA_LABELS.filter(([k]) => m[k] > 0).map(([k]) => extraCountLabel(k, m[k])).join(" · ");
}

function taskResult(t) {
  if (t.error) return `Failed: ${t.error}`;
  const stop = t.cancelled ? "Stopped. " : "";
  if (t.kind === "extras") {
    const added = `${t.added.toLocaleString()} ${t.added === 1 ? "file" : "files"} added`;
    const unavail = t.unavailable ? `, ${t.unavailable.toLocaleString()} not available online` : "";
    const failed = t.failed ? `, ${t.failed.toLocaleString()} failed` : "";
    return `${stop}${added}${unavail}${failed}.`;
  }
  const n = (t.changed || 0).toLocaleString();
  return `${stop}${t.dry ? `${n} NFO files would get new ratings` : `${n} NFO files updated`}${t.failed ? `, ${t.failed.toLocaleString()} failed` : ""}.`;
}

function UpkeepDialog({ onClose }) {
  const [st, setSt] = useState(null);
  const [filter, setFilter] = useState("");
  const [kind, setKind] = useState("");
  const [identifying, setIdentifying] = useState(null);
  const [idQuery, setIdQuery] = useState("");
  const [idResults, setIdResults] = useState(null);
  const [idBusy, setIdBusy] = useState(false);
  const load = useCallback(() => api("/api/inbox/upkeep").then((s) => { setSt(s); return s; }), []);
  const post = async (path, body) => {
    try {
      setSt(await api(`/api/inbox/upkeep/${path}`, { method: "POST", body }));
    } catch (e) {
      toast(e.message, { tone: "error" });
    }
  };
  const openIdentify = async (t) => {
    setIdentifying(t);
    setIdQuery(t.title || "");
    setIdResults(null);
    setIdBusy(true);
    try {
      setIdResults(await api(q("/api/inbox/search", { kind: t.kind, q: t.title || "", year: t.year || "" })));
    } catch (e) {
      toast(`Search failed: ${e.message}`, { tone: "error" });
      setIdResults([]);
    } finally {
      setIdBusy(false);
    }
  };
  const searchIdentify = async (e) => {
    e.preventDefault();
    if (!identifying || !idQuery.trim()) return;
    setIdBusy(true);
    try {
      setIdResults(await api(q("/api/inbox/search", { kind: identifying.kind, q: idQuery.trim() })));
    } catch (err) {
      toast(`Search failed: ${err.message}`, { tone: "error" });
    } finally {
      setIdBusy(false);
    }
  };
  const pickIdentify = async (c) => {
    if (!identifying) return;
    const target = identifying;
    setIdentifying(null);
    setIdResults(null);
    await post("identify", { id: target.id, tmdbId: c.id });
  };
  useEffect(() => {
    load().then((s) => { if (!s.audit.at && !s.audit.auditing && !s.task?.running) post("audit", {}); }).catch(() => {});
  }, []);
  const running = Boolean(st?.task?.running);
  const busy = running || Boolean(st?.audit.auditing);
  useEffect(() => {
    if (!busy) return undefined;
    const t = setInterval(() => load().catch(() => {}), 1000);
    return () => clearInterval(t);
  }, [busy]);
  if (!st) return html`<${Modal} title="Library upkeep" onClose=${onClose}><div class="set-loading"></div><//>`;
  const { audit, task } = st;
  const total = EXTRA_LABELS.reduce((sum, [k]) => sum + audit.totals[k], 0);
  const activeKinds = EXTRA_LABELS.filter(([k]) => audit.totals[k] > 0);
  const selectedKind = kind && audit.totals[kind] > 0 ? kind : "";
  const needle = filter.trim().toLowerCase();
  const rows = audit.list.filter((t) => (!selectedKind || t.missing[selectedKind] > 0) && (!needle || t.title.toLowerCase().includes(needle)));
  const dryDone = task && !task.running && task.kind === "ratings" && task.dry && !task.error && !task.cancelled;
  const fillAllBody = selectedKind ? { all: true, kinds: [selectedKind] } : { all: true };
  const fillAllLabel = selectedKind ? `Fill in ${extraCountLabel(selectedKind, audit.totals[selectedKind])}` : "Fill in all";
  const hasIssues = Boolean(task && !task.running && task.issues?.length);
  return html`<${Modal} title="Library upkeep" onClose=${onClose} class="modal-wide">
    <div class="upkeep">
      ${running && html`<div class="upkeep-progress">
        <${JobProgress} job=${{ status: "running", stage: task.stage, done: task.done, total: task.total }} />
        <button type="button" class="btn btn-text" onClick=${() => post("cancel", {}).then(load)}>Stop</button>
        ${task.current && html`<small>${task.current}</small>`}
      </div>`}
      ${task && !task.running && html`<div class=${cx("upkeep-result", (task.error || task.failed) && "is-error")}>
        <p>${taskResult(task)}</p>
        ${hasIssues && html`<details class="upkeep-issues">
          <summary>Show ${task.issues.length} ${task.issues.length === 1 ? "issue" : "issues"}</summary>
          <ul>${task.issues.map((it, i) => html`<li key=${i}><strong>${it.title}</strong><span>${it.message}</span></li>`)}</ul>
        </details>`}
      </div>`}
      ${identifying && html`<section class="upkeep-identify">
        <header class="review-head">
          <h3>Identify: ${identifying.title}${identifying.year ? ` (${identifying.year})` : ""}</h3>
          <button type="button" class="tool" onClick=${() => setIdentifying(null)}>Cancel</button>
        </header>
        <form class="review-search" onSubmit=${searchIdentify}>
          <input type="search" aria-label="Search TMDb" placeholder="Search TMDb" value=${idQuery} onInput=${(e) => setIdQuery(e.currentTarget.value)} />
          <button type="submit" class="btn btn-ghost" disabled=${idBusy}><${Icon} name="search" size=${16} /> Search</button>
        </form>
        ${idBusy && !idResults ? html`<div class="set-loading"></div>` : html`<${Candidates} list=${idResults} current=${null} onPick=${pickIdentify} />`}
        ${idResults && !idResults.length && html`<p class="review-none">No matches. Try another spelling.</p>`}
      </section>`}
      <section>
        <header class="review-head"><h3>Missing extras</h3>
          <button type="button" class="btn btn-text" disabled=${busy} onClick=${() => post("audit", {})}>${audit.auditing ? "Checking…" : "Check again"}</button>
        </header>
        ${audit.error && html`<p class="set-result is-error">${audit.error}</p>`}
        ${audit.auditing && !audit.at && html`<p class="review-none">Checking your library…</p>`}
        ${audit.at && html`<p class="upkeep-sum">${total ? missingText(audit.totals) : "Nothing is missing."}</p>
          <p class="review-none">Creates missing NFOs and artwork in each title's folder without touching existing files.</p>`}
        ${total > 0 && html`
          ${activeKinds.length > 1 && html`<div class="upkeep-pills" role="group" aria-label="Filter by asset type">
            <button type="button" class=${cx("chip-btn", !selectedKind && "is-on")} onClick=${() => setKind("")}>All (${total.toLocaleString()})</button>
            ${activeKinds.map(([k, plural]) => html`<button type="button" key=${k} class=${cx("chip-btn", selectedKind === k && "is-on")} onClick=${() => setKind(selectedKind === k ? "" : k)}>
              ${plural.charAt(0).toUpperCase() + plural.slice(1)} (${audit.totals[k].toLocaleString()})
            </button>`)}
          </div>`}
          <div class="upkeep-bar">
            <input type="search" aria-label="Filter titles" placeholder=${`Filter ${rows.length.toLocaleString()} titles`} value=${filter} onInput=${(e) => setFilter(e.currentTarget.value)} />
            <button type="button" class="btn btn-primary" disabled=${busy} onClick=${() => post("extras", fillAllBody)}>${fillAllLabel}</button>
          </div>
          <ul class="upkeep-list">
            ${rows.slice(0, 150).map((t) => html`<li key=${t.id}>
              <span><strong>${t.title}${t.year ? html` <small>(${t.year})</small>` : ""}</strong><small>${missingText(t.missing, selectedKind)}</small></span>
              <span class="upkeep-row-actions">
                ${(t.unmatched || t.missing.nfo > 0) && html`<button type="button" class="btn btn-text" disabled=${busy} onClick=${() => openIdentify(t)}>Identify</button>`}
                <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${() => post("extras", selectedKind ? { ids: [t.id], kinds: [selectedKind] } : { ids: [t.id] })}>Fill in</button>
              </span>
            </li>`)}
            ${rows.length > 150 && html`<li class="review-none">${(rows.length - 150).toLocaleString()} more. Filter to find one.</li>`}
          </ul>`}
      </section>
      <section>
        <header class="review-head"><h3>IMDb and TMDb ratings</h3></header>
        <p class="review-none">Updates the ratings inside your NFO files and changes nothing else in them. Check first to see how many would change.</p>
        <div class="upkeep-actions">
          <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${() => post("ratings", { dry: true })}>Check ratings</button>
          <button type="button" class="btn btn-primary" disabled=${busy || !dryDone || !task.changed} onClick=${() => post("ratings", { dry: false })}>${dryDone && task.changed ? `Update ${task.changed.toLocaleString()} files` : "Update ratings"}</button>
        </div>
      </section>
    </div>
  <//>`;
}

const BATCH_ACTIONS = {
  new: [["import", "Add", "a"], ["skip", "Skip", "s"]],
  review: [["confirm", "Confirm", "c"], ["import", "Add", "a"], ["skip", "Skip", "s"]],
  skipped: [["unskip", "Bring back", "u"]],
  library: [["skip", "Hide", "s"]],
  busy: [],
  ignored: [],
};
const BATCH_DONE = { import: "queued", confirm: "confirmed", skip: "skipped", unskip: "brought back" };

function BatchBar({ tab, rows, selected, setSelected, busy, onRun }) {
  const [showKeys, setShowKeys] = useState(false);
  const count = rows.filter((r) => selected.has(r.id)).length;
  const all = rows.length > 0 && count === rows.length;
  if (!rows.length) return null;
  return html`<div class=${cx("batch-bar", count > 0 && "is-active")}>
    <label><input type="checkbox" checked=${all} onChange=${(e) => setSelected(new Set(e.currentTarget.checked ? rows.map((r) => r.id) : []))} /> ${count ? `${count} selected` : `${rows.length} ${rows.length === 1 ? "item" : "items"}`}</label>
    ${count > 0 && (BATCH_ACTIONS[tab] || []).map(([action, label, key]) => html`<button type="button" key=${action} class=${cx("tool", action === "import" && "tool-primary")} disabled=${busy} onClick=${() => onRun(action)}>${label} <kbd>${key}</kbd></button>`)}
    <span class="set-spacer"></span>
    ${showKeys && html`<span class="batch-keys"><kbd>j</kbd><kbd>k</kbd> move <kbd>x</kbd> select <kbd>⇧</kbd> range <kbd>↵</kbd> open <kbd>f</kbd> filter</span>`}
    <button type="button" class=${cx("tool batch-help", showKeys && "is-on")} aria-pressed=${showKeys} title="Keyboard shortcuts" onClick=${() => setShowKeys((v) => !v)}>?</button>
  </div>`;
}

function JobsPanel({ jobs, releaseIds, dismissed, onDismiss, onClear, onCancel, onRetry, onOpen }) {
  const active = jobs.filter(jobActive);
  const recent = jobs.filter((j) => !jobActive(j) && j.status !== "cancelled" && !dismissed.has(j.id)).slice(0, 5);
  if (!active.length && !recent.length) return null;
  return html`<section class="jobs" aria-label="Imports">
    ${active.map((j) => html`<div class="job" key=${j.id}>
      <button type="button" class="job-title" onClick=${() => onOpen(j.releaseId)}>${j.title}</button>
      <${JobProgress} job=${j} />
      ${j.stage !== "Publishing" && j.stage !== "Updating library" && html`<button type="button" class="btn btn-text" onClick=${() => onCancel(j.id)}>Cancel</button>`}
    </div>`)}
    ${recent.length > 0 && html`<div class="jobs-finished">
      ${recent.map((j) => {
        const hasRelease = releaseIds.has(j.releaseId);
        const warned = j.status === "done" && j.warnings?.length > 0;
        const failed = j.status === "failed";
        return html`<div class=${cx("job", failed && "is-failed", warned && "is-warn")} key=${j.id}>
          ${hasRelease
            ? html`<button type="button" class="job-title" onClick=${() => onOpen(j.releaseId)}>${j.title}</button>`
            : j.status === "done"
              ? html`<${Link} class="job-title" href=${paths.search(j.title)}>${j.title}<//>`
              : html`<span class="job-title is-static">${j.title}</span>`}
          <span class="job-result" title=${j.warnings?.join("\n") || j.error || ""}>
            ${j.status === "done" ? "Added to library" : j.error}
            ${warned && html` · ${j.warnings.join(" · ")}`}
          </span>
          <span class="job-actions">
            ${failed && hasRelease && html`<button type="button" class="tool" onClick=${() => onRetry(j.releaseId)}>Retry</button>`}
            <button type="button" class="job-dismiss" aria-label=${`Dismiss ${j.title}`} title="Dismiss" onClick=${() => onDismiss(j.id)}><${Icon} name="x" size=${14} /></button>
          </span>
        </div>`;
      })}
      ${recent.length > 1 && html`<div class="jobs-foot"><button type="button" class="btn btn-text" onClick=${() => onClear(recent.map((j) => j.id))}>Clear finished</button></div>`}
    </div>`}
  </section>`;
}

function ReleaseDialog({ id, ids, jobs, onOpen, onClose, onChanged }) {
  const [detail, setDetail] = useState(null);
  const [error, setError] = useState(null);
  const [busy, setBusy] = useState(false);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState(null);
  const [editingMatch, setEditingMatch] = useState(false);

  useEffect(() => {
    let live = true;
    setEditingMatch(false);
    setResults(null);
    api(`/api/inbox/releases/${id}`).then((d) => { if (live) { setDetail(d); setQuery(d.title || ""); } }).catch((e) => live && setError(e));
    return () => { live = false; };
  }, [id]);

  const idx = ids.indexOf(id);
  const prevId = idx > 0 ? ids[idx - 1] : null;
  const nextId = idx >= 0 && idx < ids.length - 1 ? ids[idx + 1] : null;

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
  const wasActive = useRef(false);
  useEffect(() => {
    if (job) wasActive.current = true;
    else if (wasActive.current) {
      wasActive.current = false;
      api(`/api/inbox/releases/${id}`).then(setDetail).catch(() => {});
    }
  }, [Boolean(job)]);
  const startImport = async () => {
    setBusy(true);
    try {
      await api(`/api/inbox/releases/${id}/import`, { method: "POST" });
      toast(`Queued ${detail?.match?.title || detail?.title || "release"}`);
      onChanged();
      onClose();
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
      onClose();
    } catch (e) {
      toast(`Not started: ${e.message}`, { tone: "error" });
    } finally {
      setBusy(false);
    }
  };
  const removeManual = async () => {
    await api(`/api/inbox/releases/${id}/manual`, { method: "DELETE" });
    onChanged();
    onClose();
  };

  const primary = useRef(null);
  useEffect(() => {
    const onKey = (e) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && primary.current) { e.preventDefault(); primary.current(); }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  primary.current = null;
  if (detail && !busy && !job && detail.status !== "in_library" && !detail.choice?.skip) {
    if (detail.match && !detail.match.confident) primary.current = confirmAndAdd;
    else if (detail.plan.ready) primary.current = startImport;
  }
  if (error) return html`<${Modal} title="Release" onClose=${onClose}><${ErrorState} error=${error} /><//>`;
  if (!detail) return html`<${Modal} title="Loading…" onClose=${onClose}><div class="set-loading"></div><//>`;
  const plan = detail.plan;
  const isShow = plan.kind === "tv";
  const skipped = Boolean(choice.skip);
  const list = results ?? detail.candidates;
  const showPicker = !detail.match?.confident || editingMatch;
  return html`<${Modal} title=${detail.match?.title || detail.title || detail.entry} onClose=${onClose} class="modal-wide modal-review">
    <div class=${cx("review", busy && "is-busy")}>
      <div class="review-meta">
        <div>
          <p class="review-entry" title=${`${detail.folder}/${detail.entry}`}>${detail.entry}</p>
          <p class=${cx("inbox-status", `tone-${STATUS_TONE[detail.status]}`)}>${detail.statusText}</p>
        </div>
        ${ids.length > 1 && idx >= 0 && html`<span class="review-nav">
          <small>${idx + 1} / ${ids.length}</small>
          <span class="tool-group">
            <button type="button" class="tool" disabled=${!prevId} aria-label="Previous release" onClick=${() => prevId && onOpen(prevId)}><${Icon} name="chevronLeft" size=${14} /></button>
            <button type="button" class="tool" disabled=${!nextId} aria-label="Next release" onClick=${() => nextId && onOpen(nextId)}><${Icon} name="chevronRight" size=${14} /></button>
          </span>
        </span>`}
      </div>
      ${detail.problems?.length > 0 && html`<ul class="review-problems">${detail.problems.map((p) => html`<li key=${p}>${p}</li>`)}</ul>`}
      ${detail.matchError && html`<p class="set-result is-error">TMDb: ${detail.matchError}</p>`}

      ${detail.kind !== "ignored" && (showPicker ? html`
        <div class="review-pick">
          <section class="review-matches">
            <${ReleaseInfo} id=${id} version=${JSON.stringify(choice.files || {})} />
            <header class="review-head"><h3>What is it?</h3>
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
          </section>
          ${detail.match ? html`<${TitlePreview} match=${detail.match} />` : html`<p class="review-none review-nopick">Pick a match to see its story and cast.</p>`}
        </div>` : html`
        <div class="review-matched">
          <div class="review-matched-main">
            <header class="review-head">
              <h3>Matched ${isShow ? "show" : "movie"}</h3>
              <button type="button" class="tool" onClick=${() => setEditingMatch(true)}>Change match</button>
            </header>
            <${TitlePreview} match=${detail.match} />
          </div>
          <${ReleaseInfo} id=${id} version=${JSON.stringify(choice.files || {})} />
        </div>`)}

      ${detail.kind !== "ignored" && html`<section>
        <header class="review-head"><h3>Files and final names</h3>
          <span class="plan-count">${plan.new} new${plan.existing ? ` · ${plan.existing} already there` : ""}${plan.unresolved ? ` · ${plan.unresolved} need input` : ""}</span>
        </header>
        ${plan.root && plan.folder && html`<p class="plan-root" title=${plan.root}>${plan.existsAs ? "Into existing: " : plan.maybeAs ? "Probably already in your library: " : "New folder: "}<code>${plan.maybeAs ? plan.maybeAs.split("/").pop() : plan.folder}</code></p>`}
        ${plan.files.length > 1 && html`<${PlanTools} isShow=${isShow} canFill=${isShow && Boolean(detail.match) && plan.unresolved > 0} busy=${busy} onFill=${fillEpisodes} onNumber=${numberInOrder} onInclude=${includeAll} onInvert=${invertFiles} />`}
        <ul class="plan-files">${plan.files.map((f) => html`<${FileRow} key=${f.source} file=${f} isShow=${isShow} onChange=${setFile} onToggle=${toggleFile} />`)}</ul>
      </section>`}
      ${detail.kind === "ignored" && html`<p class="review-none">${detail.reason}</p>`}
    </div>
    <footer class="review-foot">
      <button type="button" class="btn btn-ghost" disabled=${busy} onClick=${() => save({ ...choice, skip: !skipped })}>${skipped ? "Bring back" : "Skip"}</button>
      ${detail.choice && html`<button type="button" class="btn btn-text" disabled=${busy} onClick=${() => save(null)}>Reset my changes</button>`}
      ${detail.manual && html`<button type="button" class="btn btn-text" onClick=${removeManual}>Remove from inbox</button>`}
      <span class="set-spacer"></span>
      ${job ? html`<${JobProgress} job=${job} />`
        : html`${lastJob?.status === "failed" && html`<span class="review-block is-error" title=${lastJob.error}>Failed: ${lastJob.error}</span>`}
          ${detail.status === "in_library"
            ? html`<span class=${cx("inbox-status", `tone-${STATUS_TONE.in_library}`)}>In your library</span>`
            : detail.match && !detail.match.confident && !skipped
              ? html`<button type="button" class="btn btn-ghost" disabled=${busy} onClick=${() => pick(detail.match)}>Confirm only</button>
                <button type="button" class="btn btn-primary btn-confirm" disabled=${busy} onClick=${confirmAndAdd} title="Ctrl+Enter">Confirm & Add</button>`
              : html`${plan.blockers?.[0] && !(lastJob?.status === "failed") && html`<span class="review-block">${plan.blockers[0]}</span>`}
                <button type="button" class="btn btn-primary" title="Ctrl+Enter" disabled=${!plan.ready || busy || skipped} onClick=${startImport}>
                  ${isShow && plan.new > 0 ? `Add ${plan.new} episode${plan.new === 1 ? "" : "s"}` : "Add to library"}
                </button>`}`}
    </footer>
  <//>`;
}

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
  return html`<${Modal} title="Add from elsewhere" onClose=${onClose} class="modal-wide">
    <p class="browse-help">Pick a file or folder on the server, like a finished transcode. It's only read and stays where it is.</p>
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

export function AddView({ query, user }) {
  const [state, setState] = useState(null);
  const [error, setError] = useState(null);
  const [openId, setOpenId] = useState(null);
  const [browsing, setBrowsing] = useState(false);
  const [upkeep, setUpkeep] = useState(false);
  const [shown, setShown] = useState(PAGE);
  const [selected, setSelected] = useState(() => new Set());
  const [cursor, setCursor] = useState(-1);
  const [batching, setBatching] = useState(false);
  const [dismissedJobs, setDismissedJobs] = useState(loadDismissedJobs);
  const sentinel = useRef(null);
  const tab = query.get("tab") || "new";
  const filter = query.get("q") || "";

  const load = useCallback(async () => {
    try {
      setState(await api("/api/inbox"));
      setError(null);
    } catch (e) {
      setError(e);
    }
  }, []);
  useEffect(() => { load(); }, []);
  const importing = (state?.jobs || []).some(jobActive);
  const working = state?.scanning || state?.matching;
  useEffect(() => {
    if (!working && !importing) return undefined;
    const t = setInterval(load, importing ? 1000 : 1500);
    return () => clearInterval(t);
  }, [working, importing]);
  // A download that is still settling moves on by itself; keep the list current.
  const settling = state?.counts?.busy || 0;
  useEffect(() => {
    if (!settling || working) return undefined;
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  }, [settling, working]);
  // New files in _incoming show up by themselves while the page is open.
  const revision = useRef(null);
  useEffect(() => {
    const t = setInterval(async () => {
      if (document.hidden) return;
      try {
        const { revision: now } = await api("/api/inbox/pulse");
        if (revision.current !== null && now !== revision.current) load();
        revision.current = now;
      } catch { /* the next tick tries again */ }
    }, 4000);
    return () => clearInterval(t);
  }, []);
  useEffect(() => { setShown(PAGE); setSelected(new Set()); setCursor(-1); window.scrollTo(0, 0); }, [tab]);

  const active = TABS.find((t) => t.id === tab) || TABS[0];
  const needle = filter.trim().toLowerCase();
  const rows = (state?.releases || []).filter((r) => active.statuses.includes(r.status)
    && (!needle || r.entry.toLowerCase().includes(needle) || (r.match?.title || "").toLowerCase().includes(needle) || (r.title || "").toLowerCase().includes(needle)));
  const rowIds = rows.map((r) => r.id);
  const releaseIds = new Set((state?.releases || []).map((r) => r.id));

  useEffect(() => {
    const el = sentinel.current;
    if (!el || shown >= rows.length) return undefined;
    const io = new IntersectionObserver((e) => { if (e.some((x) => x.isIntersecting)) setShown((n) => n + PAGE); }, { rootMargin: "800px 0px" });
    io.observe(el);
    return () => io.disconnect();
  }, [shown, rows.length]);

  const lastPicked = useRef(null);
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
  const runBatch = async (action, list) => {
    if (!list.length || batching) return;
    setBatching(true);
    try {
      const res = await api("/api/inbox/batch", { method: "POST", body: { action, ids: list } });
      const failed = res.failed || [];
      toast(`${res.done} ${BATCH_DONE[action]}${failed.length ? `, ${failed.length} not: ${failed[0].error}` : ""}`, failed.length ? { tone: "error" } : undefined);
      setSelected(new Set(failed.map((f) => f.id)));
      await load();
    } catch (e) {
      toast(`Failed: ${e.message}`, { tone: "error" });
    } finally {
      setBatching(false);
    }
  };
  const dismissJob = (jobId) => {
    setDismissedJobs((old) => {
      const next = new Set(old);
      next.add(jobId);
      saveDismissedJobs(next);
      return next;
    });
  };
  const clearJobs = (jobIds) => {
    setDismissedJobs((old) => {
      const next = new Set(old);
      for (const jid of jobIds) next.add(jid);
      saveDismissedJobs(next);
      return next;
    });
  };
  const retryJob = async (releaseId) => {
    try {
      await api(`/api/inbox/releases/${releaseId}/import`, { method: "POST" });
      await load();
    } catch (e) {
      toast(`Not started: ${e.message}`, { tone: "error" });
    }
  };

  useEffect(() => {
    const onKey = (e) => {
      if (openId || browsing || upkeep || e.ctrlKey || e.metaKey || e.altKey) return;
      const el = e.target;
      if (el instanceof HTMLElement && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName))) {
        if (e.key === "Escape") el.blur();
        return;
      }
      if (!rows.length) return;
      const at = Math.min(cursor, rows.length - 1);
      const move = (n) => {
        e.preventDefault();
        const next = Math.max(0, Math.min(rows.length - 1, at + n));
        setCursor(next);
        if (next >= shown) setShown(next + PAGE);
        requestAnimationFrame(() => document.querySelector(".inbox-item.is-cursor")?.scrollIntoView({ block: "nearest" }));
      };
      const bound = (BATCH_ACTIONS[active.id] || []).find(([, , key]) => key === e.key);
      if (e.key === "j" || e.key === "ArrowDown") move(1);
      else if (e.key === "k" || e.key === "ArrowUp") move(-1);
      else if (e.key === "x" && at >= 0) { e.preventDefault(); selectOne(rows[at].id, !selected.has(rows[at].id), false); }
      else if (e.key === "Enter" && at >= 0 && el === document.body) { e.preventDefault(); setOpenId(rows[at].id); }
      else if (e.key === "f") { e.preventDefault(); document.querySelector(".add-filter")?.focus(); }
      else if (bound) {
        const picked = rows.filter((r) => selected.has(r.id)).map((r) => r.id);
        const list = picked.length ? picked : at >= 0 ? [rows[at].id] : [];
        e.preventDefault();
        runBatch(bound[0], list);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  if (!user?.isAdmin) return html`<main class="page"><${Empty} title="Admins only" /></main>`;
  const rescan = async () => {
    await api("/api/inbox/scan", { method: "POST" }).catch(() => {});
    setTimeout(load, 200);
  };
  const count = (t) => t.statuses.reduce((n, s) => n + (state?.counts?.[s] || 0), 0);
  const visibleTabs = TABS.filter((t) => t.always || t.id === active.id || count(t) > 0);
  return html`<main class="page add">
    <header class="page-head add-head">
      <h1 class="display">Add</h1>
      <span class="add-actions">
        <button type="button" class="tool" disabled=${working} onClick=${rescan}>${state?.scanning ? "Scanning…" : "Rescan"}</button>
        <button type="button" class="tool" onClick=${() => setUpkeep(true)}>Library upkeep${state?.upkeepCount > 0 ? html` <span class="tool-badge">${state.upkeepCount}</span>` : ""}</button>
        <button type="button" class="tool" onClick=${() => setBrowsing(true)}>Add from elsewhere</button>
      </span>
    </header>
    ${error && html`<${ErrorState} error=${error} retry=${load} />`}
    ${state?.incoming && html`<p class="add-incoming">Drop files into <code>${state.incoming}</code></p>`}
    ${state && !state.folders.length && !state.incoming && html`<div class="set-result">No download folder set yet. <${Link} href=${paths.settings("library")}>Choose one in Settings → Library<//>.</div>`}
    ${state && !state.tmdb && html`<div class="set-result is-error">TMDb isn't configured, so releases can't be matched.</div>`}
    ${state?.error && html`<div class="set-result is-error">${state.error}</div>`}
    ${state?.matching && html`<div class="add-progress" role="status"><span>Matching ${state.matchDone} of ${state.matchTotal}</span>
      <div><span style=${`width:${state.matchTotal ? (state.matchDone / state.matchTotal) * 100 : 0}%`}></span></div></div>`}
    ${settling > 0 && active.id !== "busy" && html`<button type="button" class="add-settling" onClick=${() => replaceQuery({ tab: "busy" })}>
      <span class="dot-spinner"></span> ${settling === 1 ? "1 download is" : `${settling} downloads are`} still being written and will appear here when finished
    </button>`}
    ${state && html`<${JobsPanel}
      jobs=${state.jobs || []}
      releaseIds=${releaseIds}
      dismissed=${dismissedJobs}
      onDismiss=${dismissJob}
      onClear=${clearJobs}
      onRetry=${retryJob}
      onOpen=${setOpenId}
      onCancel=${async (id) => {
        await api(`/api/inbox/jobs/${id}/cancel`, { method: "POST" }).catch((e) => toast(`Not cancelled: ${e.message}`, { tone: "error" }));
        load();
      }}
    />`}
    <div class="add-bar">
      <nav class="tabs" aria-label="Inbox">
        ${visibleTabs.map((t) => html`<button type="button" key=${t.id} class=${cx("tab", t.id === active.id && "is-active")} aria-current=${t.id === active.id ? "true" : undefined}
          onClick=${() => replaceQuery({ tab: t.id === "new" ? "" : t.id })}>${t.label} <span class="count">${count(t)}</span></button>`)}
      </nav>
      <input class="add-filter" type="search" placeholder="Filter" aria-label="Filter this list" value=${filter} onInput=${(e) => replaceQuery({ q: e.currentTarget.value })} />
    </div>
    ${!state && !error ? html`<div class="set-loading"></div>`
      : state && !rows.length ? html`<${Empty} title=${state.scanning ? "Scanning…" : "Nothing here"} />`
      : html`<${BatchBar} tab=${active.id} rows=${rows} selected=${selected} setSelected=${setSelected} busy=${batching} onRun=${(action) => runBatch(action, rows.filter((r) => selected.has(r.id)).map((r) => r.id))} />
        <ul class="inbox-list">${rows.slice(0, shown).map((r, i) => html`<${ReleaseRow} key=${r.id} release=${r} onOpen=${setOpenId} cursor=${i === cursor} selected=${selected.has(r.id)} onSelect=${selectOne} onQuick=${(action, id) => runBatch(action, [id])} busy=${batching} />`)}</ul>`}
    <div ref=${sentinel} class="sentinel" aria-hidden="true"></div>
    ${openId && html`<${ReleaseDialog} key=${openId} id=${openId} ids=${rowIds} jobs=${state?.jobs || []} onOpen=${setOpenId} onClose=${() => setOpenId(null)} onChanged=${load} />`}
    ${upkeep && html`<${UpkeepDialog} onClose=${() => { setUpkeep(false); load(); }} />`}
    ${browsing && html`<${BrowseDialog} onClose=${() => setBrowsing(false)} onAdded=${(id) => { setBrowsing(false); load(); setOpenId(id); }} />`}
  </main>`;
}
