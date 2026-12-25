// List pages: search, watchlist, watch history, and a person's filmography.
import { html, useState, cx } from "../lib/html.js";
import { useResource, seed, setData, invalidate } from "../lib/cache.js";
import { Link, replaceQuery } from "../lib/router.js";
import { paths } from "../lib/paths.js";
import { Artwork } from "../ui/artwork.js";
import { ActorPhoto } from "../ui/cast.js";
import { R } from "../lib/resources.js";
import { api, q } from "../lib/api.js";
import { useUserState } from "../lib/userstate.js";
import { toast } from "../lib/toast.js";
import { CatalogueCard, ItemCard, ShowCard, SkeletonCard } from "../ui/cards.js";
import { Icon } from "../ui/icons.js";
import { RequestModal } from "./discover.js";
import { Empty, ErrorState, SelectField } from "../ui/controls.js";

function Grid({ title, shows = [], items = [] }) {
  if (!shows.length && !items.length) return null;
  return html`<section class="section">
    <h2>${title} <span class="count">${shows.length + items.length}</span></h2>
    <div class="grid">
      ${shows.map((s) => html`<${ShowCard} key=${`${s.libraryId}:${s.title}`} show=${s} />`)}
      ${items.map((i) => html`<${ItemCard} key=${i.id} item=${i} />`)}
    </div>
  </section>`;
}

const SCOPES = [["", "Movies & TV"], ["movies", "Movies"], ["tv", "TV shows"]];
const FIELDS = [["title", "Title"], ["original", "Original title"], ["people", "People"], ["description", "Description"]];

function Chips({ label, options, isOn, onPick }) {
  return html`<div class="chips" role="group" aria-label=${label}>
    <span class="chips-label">${label}</span>
    ${options.map(([value, text]) => html`<button type="button" key=${value} class=${cx("chip-btn", isOn(value) && "is-on")} aria-pressed=${isOn(value)} onClick=${() => onPick(value)}>${text}</button>`)}
  </div>`;
}

export function SearchView({ query, caramel }) {
  const term = (query.get("q") || "").trim();
  const RequestLink = caramel ? "a" : Link;
  const requestURL = caramel ? "/caramel" + paths.search(term) : paths.discover("request", term);
  const scope = query.get("scope") || "";
  const fields = (query.get("in") || "title").split(",").filter(Boolean);
  const { data, error } = useResource(term.length >= 2 ? R.search(term, scope, fields.join(",")) : null);
  const toggleField = (value) => {
    const on = fields.includes(value);
    // At least one field stays selected.
    if (on && fields.length === 1) return;
    const next = on ? fields.filter((f) => f !== value) : [...fields, value];
    replaceQuery({ in: next.join(",") === "title" ? "" : next.join(",") });
  };
  const count = data ? data.shows.length + data.movies.length : 0;
  return html`<main class="page list-page">
    <header class="page-head"><h1 class="display">${term ? html`“${term}”` : "Search"}</h1>${data && term.length >= 2 && html`<span class="count">${count} result${count === 1 ? "" : "s"}</span>`}</header>
    ${caramel && html`<div class="search-scopes" role="navigation" aria-label="Search in">
      <span aria-current="page">Library</span><a href=${requestURL}>Caramel</a>
    </div>`}
    <div class="search-options">
      <${Chips} label="Scope" options=${SCOPES} isOn=${(v) => v === scope} onPick=${(v) => replaceQuery({ scope: v })} />
      <${Chips} label="Search in" options=${FIELDS} isOn=${(v) => fields.includes(v)} onPick=${toggleField} />
    </div>
    ${term.length < 2 ? html`<${Empty} title="Type at least two letters">Press <kbd>/</kbd> anywhere to jump to search.<//>`
      : error ? html`<${ErrorState} error=${error} />`
      : !data ? html`<div class="grid">${Array.from({ length: 12 }, (_, i) => html`<${SkeletonCard} key=${i} />`)}</div>`
      : !count ? html`<${Empty} title=${`Nothing found for “${term}”`}>Try another phrase, or <${RequestLink} href=${requestURL}>request “${term}” in ${caramel ? "Caramel" : "Discover"}<//>.<//>`
      : html`<${Grid} title="Shows" shows=${data.shows} /><${Grid} title="Movies" items=${data.movies} />
          <div class="search-request-cta">
            <span>Looking for something not in the library yet?</span>
            <${RequestLink} href=${requestURL} class="btn">Request “${term}”<//>
          </div>`}
  </main>`;
}

function historyTime(value) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return String(value || "").replace("T", " ").slice(0, 16);
  return date.toLocaleString([], { dateStyle: "medium", timeStyle: "short" });
}

function cataloguePath(target) {
  const match = /^(movie|tv)\/([1-9]\d*)(?:\/(\d+)\/(\d+))?$/.exec(target || "");
  if (!match) return null;
  const [, kind, id, season, episode] = match;
  return q(`/caramel/${kind}/${id}`, { season, episode });
}

function HistoryRow({ entry, caramel }) {
  const href = caramel && !entry.item && (cataloguePath(entry.target) ||
    "/caramel" + paths.search(entry.showTitle || entry.subtitle?.split(" · S")[0] || entry.title));
  const body = html`
    <div class="history-art">${entry.item ? html`<${Artwork} item=${entry.item} kind="poster" width=${160} />` : html`<span>${entry.kind === "episode" ? "TV" : "FILM"}</span>`}</div>
    <div class="history-copy"><strong>${entry.title}</strong><span>${[entry.subtitle, entry.year].filter(Boolean).join(" · ")}</span></div>
    ${!entry.item && html`<span class="chip">${href ? (entry.target ? "Missing" : "Find title") : "Trakt"}</span>`}
    <time datetime=${entry.watchedAt}>${historyTime(entry.watchedAt)}</time>`;
  return html`<li>${entry.item
    ? html`<${Link} href=${paths.item(entry.item)} class="history-row" onPointerEnter=${() => seed(`item:${entry.item.id}`, entry.item)}>${body}<//>`
    : href ? html`<a class="history-row" href=${href}>${body}</a>`
    : html`<div class="history-row">${body}</div>`}</li>`;
}

export function HistoryView({ caramel }) {
  const { data, error } = useResource(R.history());
  return html`<main class="page list-page history">
    <header class="page-head"><h1 class="display">Watch history</h1>${data && html`<span class="count">${data.source === "trakt" ? "Trakt" : "This server"}</span>`}
      ${caramel && html`<a class="btn btn-ghost" href="/caramel/journal">Viewing calendar</a>`}
    </header>
    ${error ? html`<${ErrorState} error=${error} />`
      : !data ? html`<ul class="history-list is-loading">${Array.from({ length: 8 }, (_, i) => html`<li key=${i}><div class="history-row is-skeleton"><div class="history-art"><div class="art"></div></div></div></li>`)}</ul>`
      : !data.items?.length ? html`<${Empty} title="Nothing watched yet" />`
      : html`<ul class="history-list">${data.items.map((entry, i) => html`<${HistoryRow} key=${entry.id || i} entry=${entry} caramel=${caramel} />`)}</ul>`}
  </main>`;
}

const CREDIT_SCOPES = [["", "All"], ["library", "In library"], ["missing", "Missing"], ["upcoming", "Upcoming"]];
const CREDIT_KINDS = [["", "Movies & TV"], ["movie", "Movies"], ["tv", "TV shows"]];
const CREDIT_JOBS = [["", "All roles"], ...["Acting", "Directing", "Writing"].map(job => [job, job])];

function CreditCard({ credit, job, onOpen }) {
  const tv = credit.kind === "tv";
  const role = (job ? credit.roles[job] : Object.values(credit.roles).flat()).join(" · ");
  const badge = credit.inLibrary ? "In library" : credit.requestStatus ? "Requested" : "";
  const content = html`
    <div class="card-art">
      <div class="art art-poster is-loaded">
        <${Icon} name="film" size=${32} />
        ${credit.posterUrl && html`<img loading="lazy" decoding="async" src=${credit.posterUrl} alt="" onError=${e => { e.currentTarget.style.display = "none"; }} />`}
      </div>
      ${badge && html`<span class="credit-badge">${badge}</span>`}
    </div>
    <div class="card-text">
      <strong title=${credit.title}>${credit.title}</strong>
      <span>${[tv ? "TV show" : "Movie", credit.year].filter(Boolean).join(" · ")}</span>
      <span title=${role}>${role}</span>
    </div>`;
  if (credit.inLibrary) {
    const href = tv ? paths.show(credit.libraryId, credit.libraryTitle) : paths.item({ libraryId: credit.libraryId, id: credit.libraryItemId });
    return html`<${Link} class="card credit" href=${href}>${content}<//>`;
  }
  return html`<button type="button" class="card credit" aria-haspopup="dialog"
    onClick=${() => onOpen({ ...credit, reason: role })}>${content}</button>`;
}

function Filmography({ personId, movies, shows, user, query }) {
  const key = `filmography:${personId}:${user.metadataLanguage || ""}`;
  const { data: credits, error, loading } = useResource(personId ? {
    key, fetch: () => api(q("/api/actors/filmography", { id: personId })),
  } : null);
  const [selected, setSelected] = useState(null);
  const local = html`<${Grid} title="Movies" items=${movies} /><${Grid} title="TV shows" shows=${shows} />`;
  if (!credits?.length) return html`
    ${loading && html`<p role="status">Loading filmography…</p>`}
    ${error && html`<p role="status">TMDb credits are unavailable. <button class="btn btn-text" onClick=${() => invalidate(key)}>Retry</button></p>`}
    ${movies.length || shows.length ? local : !loading && html`<${Empty} title="Nothing in your library" />`}`;

  const pick = (param, options) => options.find(([value]) => value === query.get(param))?.[0] || "";
  const scope = pick("scope", CREDIT_SCOPES);
  const kind = pick("kind", CREDIT_KINDS);
  const job = pick("job", CREDIT_JOBS);
  const today = new Date().toISOString().slice(0, 10);
  const visible = credits.filter(c => (!kind || c.kind === kind) && (!job || c.roles[job]) &&
    (!scope || (scope === "library" && c.inLibrary) || (scope === "missing" && !c.inLibrary) ||
      (scope === "upcoming" && c.releaseDate > today)));
  // Local NFO credits can be absent from TMDb, or lack a TMDb ID.
  const matched = new Set(credits.filter(c => c.inLibrary).map(c => c.kind === "movie"
    ? "movie:" + c.libraryItemId : JSON.stringify([c.libraryId, c.libraryTitle])));
  const extras = (!scope || scope === "library") && !job;
  const moreMovies = extras && kind !== "tv" ? movies.filter(m => !matched.has("movie:" + m.id)) : [];
  const moreShows = extras && kind !== "movie" ? shows.filter(s => !matched.has(JSON.stringify([s.libraryId, s.title]))) : [];
  const count = visible.length + moreMovies.length + moreShows.length;
  const requested = (payload, created) => {
    invalidate("requests:");
    if (payload.seasons?.length) return;
    setData(key, rows => rows.map(c => c.kind === payload.kind && c.tmdbId === payload.tmdbId
      ? { ...c, requestStatus: created.status } : c));
  };
  return html`<section class="section">
    <h2>Filmography <span class="count">${count}</span></h2>
    <div class="credit-filters">
      <${Chips} label="Show" options=${CREDIT_SCOPES} isOn=${v => v === scope} onPick=${scope => replaceQuery({ scope })} />
      <${SelectField} class="is-bare" label="Format" options=${CREDIT_KINDS} value=${kind} onChange=${kind => replaceQuery({ kind })} />
      <${SelectField} class="is-bare" label="Role" options=${CREDIT_JOBS} value=${job} onChange=${job => replaceQuery({ job })} />
    </div>
    ${count ? html`<div class="grid">
      ${visible.map(c => html`<${CreditCard} key=${c.kind + c.tmdbId} credit=${c} job=${job} onOpen=${setSelected} />`)}
      ${moreMovies.map(m => html`<${ItemCard} key=${m.id} item=${m} />`)}
      ${moreShows.map(s => html`<${ShowCard} key=${JSON.stringify([s.libraryId, s.title])} show=${s} />`)}
    </div>` : html`<${Empty} title="No credits match these filters" />`}
    ${selected && html`<${RequestModal} user=${user} selected=${selected} setSelected=${setSelected} onRequested=${requested} />`}
  </section>`;
}

export function ActorView({ name, user, query }) {
  const { data, error } = useResource(R.actor(name));
  const [open, setOpen] = useState(false);
  if (error) return html`<main class="page"><${ErrorState} error=${error} /></main>`;
  const info = data?.info || {};
  const photo = data?.profileUrl || data?.actor?.thumb;
  const meta = [info.knownForDepartment, info.birthday, info.placeOfBirth].filter(Boolean);
  const movies = data?.movies || [];
  const shows = data?.shows || [];
  return html`<main class="page actor">
    <header class="actor-head">
      <${ActorPhoto} class="actor-photo" name=${name} src=${photo} />
      <div class="actor-copy">
        <h1 class="display">${data?.actor?.name || name}</h1>
        ${meta.length > 0 && html`<p class="meta">${meta.map((m, i) => html`${i ? html`<i>·</i>` : ""}<span>${m}</span>`)}</p>`}
        ${info.biography && html`<div class=${cx("overview", open && "is-open")}><p class="overview-text">${info.biography}</p>
          ${info.biography.length > 280 && html`<button type="button" class="btn btn-text" onClick=${() => setOpen(!open)}>${open ? "Less" : "More"}</button>`}</div>`}
      </div>
    </header>
    ${!data ? html`<div class="grid">${Array.from({ length: 12 }, (_, i) => html`<${SkeletonCard} key=${i} />`)}</div>`
      : html`<${Filmography} personId=${info.tmdbId} movies=${movies} shows=${shows} user=${user} query=${query} />`}
  </main>`;
}

const watchlistResource = (caramel) => ({
  key: "watchlist",
  fetch: () => api(q("/api/watchlist", { limit: 1000, catalogue: caramel ? 1 : undefined })),
  maxAge: 15_000,
});

async function removeSaved(entry, episode) {
  try {
    if (episode) {
      await api("/caramel/api/v1/episode-saves", { method: "PUT", body: { target: entry.target, name: entry.title, saved: false } });
    } else {
      await api("/caramel/api/v1/wishlist/" + entry.target, { method: "DELETE" });
    }
    const group = episode ? "episodes" : "missing";
    setData("watchlist", (list) => ({ ...list, [group]: list[group].filter((e) => e.target !== entry.target) }));
  } catch {
    toast("Watchlist not updated", { tone: "error" });
  }
}

function SavedGrid({ title, entries, episodes = false }) {
  if (!entries.length) return null;
  return html`<section class="section">
    <h2>${title} <span class="count">${entries.length}</span></h2>
    <div class="grid">${entries.map((entry) => {
      const [kind, id, season, episode] = entry.target.split("/");
      const name = entry.name || entry.title || `${kind === "tv" ? "Show" : "Movie"} #${id}`;
      const poster = /^\/[a-zA-Z0-9_-]+\.(jpg|webp|png)$/.test(entry.poster || "")
        ? "/caramel/api/v1/tmdb/image/w500" + entry.poster
        : `/caramel/api/v1/tmdb/poster/${kind}/${id}`;
      const subtitle = episodes ? `S${season} E${episode} · ${entry.item ? "In library" : "Missing"}`
        : [kind === "tv" ? "TV show" : "Movie", entry.year].filter(Boolean).join(" · ");
      return html`<${CatalogueCard} key=${entry.target} href=${entry.item ? paths.item(entry.item) : cataloguePath(entry.target)}
        name=${name} poster=${poster} subtitle=${subtitle} onRemove=${() => removeSaved(entry, episodes)} />`;
    })}</div>
  </section>`;
}

export function WatchlistView({ query, caramel }) {
  const state = useUserState();
  const { data, error } = useResource(watchlistResource(caramel));
  const mode = caramel && ["library", "missing"].includes(query.get("filter")) ? query.get("filter") : "";
  const items = mode === "missing" ? [] : (data?.items || []).filter((i) => !state.ready || state.watchlistItems.has(Number(i.id)));
  const shows = mode === "missing" ? [] : (data?.shows || []).filter((s) => !state.ready || state.watchlistShows.has(`${s.libraryId}\u0000${s.title}`));
  const missing = mode === "library" ? [] : (data?.missing || []);
  const episodes = (data?.episodes || []).filter((e) => !mode || Boolean(e.item) === (mode === "library"));
  return html`<main class="page list-page">
    <header class="page-head"><h1 class="display">Watchlist</h1></header>
    ${caramel && html`<${Chips} label="Availability" options=${[["", "All"], ["library", "In library"], ["missing", "Missing"]]}
      isOn=${(v) => mode === v} onPick=${(filter) => replaceQuery({ filter })} />`}
    ${error ? html`<${ErrorState} error=${error} />`
      : !data ? html`<div class="grid">${Array.from({ length: 12 }, (_, i) => html`<${SkeletonCard} key=${i} />`)}</div>`
      : !items.length && !shows.length && !missing.length && !episodes.length
        ? html`<${Empty} title=${mode === "missing" ? "No missing titles" : mode ? "No saved titles in your library" : "Your watchlist is empty"} />`
      : html`<${Grid} title="Shows" shows=${shows} /><${Grid} title="Movies" items=${items} />
        <${SavedGrid} title="Episodes" entries=${episodes} episodes />
        <${SavedGrid} title="Missing" entries=${missing} />`}
  </main>`;
}
