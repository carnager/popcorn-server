// Discover & Requests: upcoming episodes, personalized Trakt upcoming
// recommendations, TMDb search-to-request, and live request status tracking.
import { html, useState, useEffect, useCallback, cx } from "../lib/html.js";
import { api, q } from "../lib/api.js";
import { Link, replaceQuery } from "../lib/router.js";
import { paths } from "../lib/paths.js";
import { toast } from "../lib/toast.js";
import { Icon } from "../ui/icons.js";
import { Empty } from "../ui/controls.js";

const ACTIVE_STATUSES = new Set(["pending", "upcoming", "approved", "searching", "downloading", "copying", "importing"]);

function statusLabel(status, releaseDate) {
  switch (status) {
    case "pending": return "Pending approval";
    case "upcoming": return releaseDate ? `Upcoming · ${formatDateShort(releaseDate)}` : "Upcoming";
    case "approved": return "Approved";
    case "searching": return "Searching";
    case "downloading": return "Downloading";
    case "copying": return "Copying";
    case "importing": return "Importing";
    case "available": return "Available";
    case "declined": return "Declined";
    case "failed": return "Failed";
    default: return status || "";
  }
}

function statusClass(status) {
  if (status === "available") return "is-ok";
  if (status === "pending" || status === "upcoming") return "is-warn";
  if (ACTIVE_STATUSES.has(status)) return "is-active";
  if (status === "failed") return "is-danger";
  return "is-muted";
}

function releaseTypeLabel(rt) {
  switch (rt) {
    case "digital": return "Digital drop";
    case "new_series": return "New series";
    case "premiere": return "Premiere";
    case "watchlist": return "Watchlist";
    case "anticipated": return "Anticipated";
    default: return "Upcoming";
  }
}

function formatDateShort(raw) {
  if (!raw) return "";
  const s = String(raw).slice(0, 10);
  const d = new Date(`${s}T12:00:00Z`);
  if (Number.isNaN(d.getTime())) return s;
  return d.toLocaleDateString([], { month: "short", day: "numeric", year: d.getUTCFullYear() !== new Date().getUTCFullYear() ? "numeric" : undefined });
}

export function DiscoverView({ query, user }) {
  const initialTab = ["upcoming", "request", "requests"].includes(query.get("tab")) ? query.get("tab") : "upcoming";
  const [tab, setTab] = useState(initialTab);
  const [kind, setKind] = useState("all");

  // Upcoming state
  const [calendar, setCalendar] = useState(null);
  const [recs, setRecs] = useState(null);
  const [recsError, setRecsError] = useState("");
  const [loadingUpcoming, setLoadingUpcoming] = useState(false);

  // Request search state
  const [searchQ, setSearchQ] = useState(query.get("q") || "");
  const [searchKind, setSearchKind] = useState("all");
  const [hits, setHits] = useState([]);
  const [searching, setSearching] = useState(false);
  const [searchedOnce, setSearchedOnce] = useState(false);
  const [busyKey, setBusyKey] = useState("");

  // Requests queue state
  const [requests, setRequests] = useState([]);
  const [loadingReqs, setLoadingReqs] = useState(false);
  const [reqFilter, setReqFilter] = useState("active");
  const [mineOnly, setMineOnly] = useState(false);
  const [cancellingId, setCancellingId] = useState(0);

  const switchTab = (next) => {
    setTab(next);
    replaceQuery({ tab: next === "upcoming" ? "" : next });
  };

  const loadUpcoming = useCallback(async (refresh = false) => {
    setLoadingUpcoming(true);
    setRecsError("");
    try {
      const [calRes, recRes] = await Promise.all([
        api(q("/api/calendar", { days: 21, refresh: refresh ? 1 : undefined })).catch(() => null),
        api(q("/api/trakt/live/upcoming-recommendations", { kind, days: 45, refresh: refresh ? 1 : undefined })).catch((e) => {
          if (e.status === 409) {
            setRecsError("Link your Trakt account in Settings to unlock personalized upcoming recommendations.");
            return null;
          }
          throw e;
        }),
      ]);
      if (calRes) setCalendar(calRes);
      if (recRes) setRecs(recRes);
    } catch (e) {
      setRecsError(e.message || "Could not load upcoming recommendations.");
    } finally {
      setLoadingUpcoming(false);
    }
  }, [kind]);

  const loadRequests = useCallback(async () => {
    setLoadingReqs(true);
    try {
      const list = await api(q("/api/requests", { mine: mineOnly ? 1 : undefined }));
      setRequests(Array.isArray(list) ? list : []);
    } catch (e) {
      toast(e.message || "Could not load requests");
    } finally {
      setLoadingReqs(false);
    }
  }, [mineOnly]);

  const runSearch = useCallback(async (term, k) => {
    const cleaned = String(term || "").trim();
    if (!cleaned) {
      setHits([]);
      setSearchedOnce(false);
      return;
    }
    setSearching(true);
    setSearchedOnce(true);
    try {
      const list = await api(q("/api/requests/search", { q: cleaned, kind: k }));
      setHits(Array.isArray(list) ? list : []);
    } catch (e) {
      toast(e.message || "Search failed");
    } finally {
      setSearching(false);
    }
  }, []);

  useEffect(() => {
    void loadRequests();
  }, [loadRequests]);

  useEffect(() => {
    if (tab === "upcoming") void loadUpcoming(false);
  }, [tab, loadUpcoming]);

  useEffect(() => {
    if (tab === "request" && query.get("q")) {
      void runSearch(query.get("q"), searchKind);
    }
  }, []);

  const submitRequest = async (payload) => {
    const key = `${payload.kind}:${payload.tmdbId}`;
    setBusyKey(key);
    try {
      const created = await api("/api/requests", { method: "POST", body: payload });
      toast(
        created.status === "upcoming"
          ? `Added to upcoming queue: ${created.title} (${formatDateShort(created.releaseDate)})`
          : created.status === "approved"
            ? `Requested & approved: ${created.title}`
            : `Requested: ${created.title} (pending approval)`,
      );
      setHits((prev) =>
        prev.map((h) =>
          h.kind === payload.kind && h.tmdbId === payload.tmdbId
            ? { ...h, requestStatus: created.status, requestId: created.id }
            : h,
        ),
      );
      setRecs((prev) =>
        prev
          ? {
              ...prev,
              entries: (prev.entries || []).map((e) => {
                const ek = e.kind === "movie" ? "movie" : "tv";
                return ek === payload.kind && e.tmdbId === payload.tmdbId
                  ? { ...e, requestStatus: created.status, requestId: created.id }
                  : e;
              }),
            }
          : prev,
      );
      void loadRequests();
    } catch (e) {
      toast(e.message || "Could not submit request");
    } finally {
      setBusyKey("");
    }
  };

  const cancelRequest = async (id) => {
    setCancellingId(id);
    try {
      await api(`/api/requests/${id}`, { method: "DELETE" });
      setRequests((prev) => prev.filter((r) => r.id !== id));
      toast("Request cancelled");
    } catch (e) {
      toast(e.message || "Could not cancel request");
    } finally {
      setCancellingId(0);
    }
  };

  const episodes = calendar?.episodes || [];
  const entries = recs?.entries || [];
  const activeCount = requests.filter((r) => ACTIVE_STATUSES.has(r.status)).length;
  const visibleRequests = reqFilter === "active" ? requests.filter((r) => ACTIVE_STATUSES.has(r.status)) : requests;

  return html`<main class="page list-page discover-page">
    <header class="page-head discover-head">
      <div>
        <h1 class="display">Discover</h1>
        <p class="discover-sub">Upcoming episodes, personalized recommendations, and title requests.</p>
      </div>
      <div class="discover-tabs" role="tablist" aria-label="Discover sections">
        <button type="button" role="tab" aria-selected=${tab === "upcoming"} class=${cx("chip-btn", tab === "upcoming" && "is-on")} onClick=${() => switchTab("upcoming")}>
          <${Icon} name="calendar" size=${16} /> Upcoming
        </button>
        <button type="button" role="tab" aria-selected=${tab === "request"} class=${cx("chip-btn", tab === "request" && "is-on")} onClick=${() => switchTab("request")}>
          <${Icon} name="plus" size=${16} /> Request a title
        </button>
        <button type="button" role="tab" aria-selected=${tab === "requests"} class=${cx("chip-btn", tab === "requests" && "is-on")} onClick=${() => switchTab("requests")}>
          <${Icon} name="download" size=${16} /> Requests ${activeCount > 0 ? html`<span class="discover-badge">${activeCount}</span>` : ""}
        </button>
      </div>
    </header>

    ${tab === "upcoming" && html`
      <div class="discover-body">
        ${episodes.length > 0 && html`
          <section class="section">
            <h2>Airing soon in your library <span class="count">${episodes.length}</span></h2>
            <div class="cal-strip">
              ${episodes.slice(0, 18).map((ep, i) => html`
                <div key=${`${ep.showTmdbId || ep.showTitle}-${ep.season}-${ep.episode}-${i}`} class="cal-card">
                  <div class="cal-art">
                    ${ep.posterUrl ? html`<img src=${ep.posterUrl} alt="" loading="lazy" />` : html`<${Icon} name="film" size=${22} />`}
                  </div>
                  <div class="cal-copy">
                    <div class="cal-show">${ep.showTitle}</div>
                    <div class="cal-ep">
                      <span class="cal-code">S${String(ep.season || 0).padStart(2, "0")}E${String(ep.episode || 0).padStart(2, "0")}</span>
                      <span>${ep.title}</span>
                    </div>
                    <div class="cal-meta">
                      <span>${formatDateShort(ep.airedAt)}</span>
                      ${ep.inLibrary && html`<span class="req-pill is-ok">In library</span>`}
                    </div>
                  </div>
                </div>
              `)}
            </div>
          </section>
        `}

        <section class="section">
          <div class="discover-sec-head">
            <h2>Upcoming recommendations ${entries.length > 0 && html`<span class="count">${entries.length}</span>`}</h2>
            <div class="discover-controls">
              <div class="chips" role="group" aria-label="Media type">
                ${[["all", "All"], ["movies", "Movies"], ["shows", "TV shows"]].map(([v, label]) => html`
                  <button type="button" key=${v} class=${cx("chip-btn", kind === v && "is-on")} onClick=${() => setKind(v)}>${label}</button>
                `)}
              </div>
              <button type="button" class="btn discover-refresh" disabled=${loadingUpcoming} onClick=${() => void loadUpcoming(true)}>
                <${Icon} name="restart" size=${16} /> ${loadingUpcoming ? "Refreshing…" : "Refresh"}
              </button>
            </div>
          </div>

          ${loadingUpcoming && entries.length === 0
            ? html`<div class="req-grid">${Array.from({ length: 6 }, (_, i) => html`<div key=${i} class="req-card is-skeleton"></div>`)}</div>`
            : recsError
              ? html`<${Empty} title="Connect Trakt for upcoming recommendations">${recsError} <${Link} href=${paths.settings("trakt")}>Open Trakt settings<//> or <button type="button" class="btn btn-text" onClick=${() => switchTab("request")}>search to request a title</button>.<//>`
              : entries.length === 0
                ? html`<${Empty} title="No upcoming recommendations yet">Click Refresh to fetch upcoming digital releases and series premieres from Trakt.<//>`
                : html`<div class="req-grid">
                    ${entries.map((entry) => {
                      const rk = entry.kind === "movie" ? "movie" : "tv";
                      const key = `${rk}:${entry.tmdbId || 0}`;
                      const rating = entry.imdbRating ? `IMDb ${entry.imdbRating.toFixed(1)}` : entry.rating ? `★ ${entry.rating.toFixed(1)}` : "";
                      return html`<article key=${key} class="req-card">
                        <div class="req-poster">
                          ${entry.posterUrl ? html`<img src=${entry.posterUrl} alt="" loading="lazy" />` : html`<${Icon} name="film" size=${24} />`}
                        </div>
                        <div class="req-info">
                          <div class="req-title-row">
                            <strong class="req-title">${entry.title}</strong>
                            ${entry.year ? html`<span class="req-year">${entry.year}</span>` : ""}
                          </div>
                          <div class="req-tags">
                            <span class="chip">${releaseTypeLabel(entry.releaseType)}</span>
                            ${entry.releaseDate && html`<span class="req-date">${formatDateShort(entry.releaseDate)}</span>`}
                            ${rating && html`<span class="req-rating">${rating}</span>`}
                          </div>
                          ${entry.reason && html`<div class="req-reason">${entry.reason}</div>`}
                          ${entry.overview && html`<p class="req-overview">${entry.overview}</p>`}
                          <div class="req-actions">
                            ${entry.requestStatus
                              ? html`<span class=${cx("req-pill", statusClass(entry.requestStatus))}>${statusLabel(entry.requestStatus)}</span>`
                              : entry.tmdbId > 0 && html`<button type="button" class="btn btn-primary req-btn" disabled=${busyKey === key} onClick=${() => void submitRequest({
                                  kind: rk,
                                  tmdbId: entry.tmdbId,
                                  imdbId: entry.imdbId,
                                  tvdbId: entry.tvdbId,
                                  title: entry.title,
                                  year: entry.year,
                                  releaseDate: entry.releaseDate,
                                  posterUrl: entry.posterUrl,
                                  overview: entry.overview,
                                })}>
                                  <${Icon} name="plus" size=${15} /> ${busyKey === key ? "Requesting…" : "Request"}
                                </button>`}
                          </div>
                        </div>
                      </article>`;
                    })}
                  </div>`}
        </section>
      </div>
    `}

    ${tab === "request" && html`
      <div class="discover-body">
        <form class="req-search-bar" onSubmit=${(e) => { e.preventDefault(); void runSearch(searchQ, searchKind); }}>
          <div class="chips" role="group" aria-label="Search type">
            ${[["all", "All"], ["movie", "Movies"], ["tv", "TV shows"]].map(([v, label]) => html`
              <button type="button" key=${v} class=${cx("chip-btn", searchKind === v && "is-on")} onClick=${() => {
                setSearchKind(v);
                if (searchQ.trim()) void runSearch(searchQ, v);
              }}>${label}</button>
            `)}
          </div>
          <div class="req-search-input">
            <${Icon} name="search" size=${18} />
            <input type="search" value=${searchQ} placeholder="Search any movie or TV show on TMDb…" autofocus
              onInput=${(e) => setSearchQ(e.currentTarget.value)} />
          </div>
          <button type="submit" class="btn btn-primary" disabled=${searching || !searchQ.trim()}>
            ${searching ? "Searching…" : "Search"}
          </button>
        </form>

        ${searching
          ? html`<div class="req-grid">${Array.from({ length: 6 }, (_, i) => html`<div key=${i} class="req-card is-skeleton"></div>`)}</div>`
          : !searchedOnce
            ? html`<${Empty} title="Request a movie or TV show">Search TMDb above to find titles that aren't in the library yet.<//>`
            : hits.length === 0
              ? html`<${Empty} title=${`No TMDb matches for “${searchQ.trim()}”`}>Try a different spelling or the original title.<//>`
              : html`<div class="req-grid">
                  ${hits.map((hit) => {
                    const key = `${hit.kind}:${hit.tmdbId}`;
                    return html`<article key=${key} class="req-card">
                      <div class="req-poster">
                        ${hit.posterUrl ? html`<img src=${hit.posterUrl} alt="" loading="lazy" />` : html`<${Icon} name="film" size=${24} />`}
                      </div>
                      <div class="req-info">
                        <div class="req-title-row">
                          <strong class="req-title">${hit.title}</strong>
                          ${hit.year ? html`<span class="req-year">${hit.year}</span>` : ""}
                        </div>
                        <div class="req-tags">
                          <span class="chip">${hit.kind === "tv" ? "TV show" : "Movie"}</span>
                          ${hit.rating > 0 && html`<span class="req-rating">★ ${hit.rating.toFixed(1)}</span>`}
                        </div>
                        ${hit.overview && html`<p class="req-overview">${hit.overview}</p>`}
                        <div class="req-actions">
                          ${hit.inLibrary
                            ? html`<span class="req-pill is-ok"><${Icon} name="check" size=${14} /> ${hit.kind === "tv" && hit.librarySeasons?.length ? `In library (${hit.librarySeasons.length}S)` : "In library"}</span>`
                            : hit.requestStatus
                              ? html`<span class=${cx("req-pill", statusClass(hit.requestStatus))}>${statusLabel(hit.requestStatus)}</span>`
                              : html`<button type="button" class="btn btn-primary req-btn" disabled=${busyKey === key} onClick=${() => void submitRequest({
                                  kind: hit.kind,
                                  tmdbId: hit.tmdbId,
                                  title: hit.title,
                                  year: hit.year,
                                  releaseDate: hit.releaseDate,
                                  posterUrl: hit.posterUrl,
                                  overview: hit.overview,
                                })}>
                                  <${Icon} name="plus" size=${15} /> ${busyKey === key ? "Requesting…" : "Request"}
                                </button>`}
                        </div>
                      </div>
                    </article>`;
                  })}
                </div>`}
      </div>
    `}

    ${tab === "requests" && html`
      <div class="discover-body">
        <div class="discover-sec-head">
          <div class="chips" role="group" aria-label="Filter requests">
            <button type="button" class=${cx("chip-btn", reqFilter === "active" && "is-on")} onClick=${() => setReqFilter("active")}>Active${activeCount > 0 ? ` (${activeCount})` : ""}</button>
            <button type="button" class=${cx("chip-btn", reqFilter === "all" && "is-on")} onClick=${() => setReqFilter("all")}>All (${requests.length})</button>
            <button type="button" class=${cx("chip-btn", mineOnly && "is-on")} onClick=${() => setMineOnly((v) => !v)}>My requests</button>
          </div>
          <button type="button" class="btn discover-refresh" disabled=${loadingReqs} onClick=${() => void loadRequests()}>
            <${Icon} name="restart" size=${16} /> Refresh
          </button>
        </div>

        ${visibleRequests.length === 0
          ? html`<${Empty} title=${reqFilter === "active" ? "No active requests" : "No requests yet"}>Use <button type="button" class="btn btn-text" onClick=${() => switchTab("request")}>Request a title</button> or pick something from Upcoming.<//>`
          : html`<ul class="req-list">
              ${visibleRequests.map((req) => {
                const showBar = (req.status === "downloading" || req.status === "copying") && (req.progress || 0) > 0;
                const canCancel = user?.isAdmin || (req.status === "pending" && req.userId === user?.id);
                return html`<li key=${req.id} class="req-row">
                  <div class="req-row-art">
                    ${req.posterUrl ? html`<img src=${req.posterUrl} alt="" loading="lazy" />` : html`<${Icon} name="film" size=${20} />`}
                  </div>
                  <div class="req-row-copy">
                    <div class="req-row-head">
                      <strong>${req.title}</strong>
                      ${req.year ? html`<span class="req-year">${req.year}</span>` : ""}
                      <span class="chip">${req.kind === "tv" ? "TV" : "Movie"}</span>
                    </div>
                    <div class="req-row-meta">
                      ${req.username ? html`<span>Requested by ${req.username}</span>` : ""}
                      ${req.statusMessage ? html`<span>· ${req.statusMessage}</span>` : ""}
                    </div>
                    ${showBar && html`<div class="req-progress"><span style=${`width:${Math.min(100, Math.round(req.progress || 0))}%`}></span></div>`}
                  </div>
                  <div class="req-row-end">
                    <span class=${cx("req-pill", statusClass(req.status))}>${statusLabel(req.status, req.releaseDate)}</span>
                    ${canCancel && html`<button type="button" class="btn req-cancel" disabled=${cancellingId === req.id} onClick=${() => void cancelRequest(req.id)}>${req.status === "available" || req.status === "declined" || req.status === "failed" ? "Remove" : "Cancel"}</button>`}
                  </div>
                </li>`;
              })}
            </ul>`}
      </div>
    `}
  </main>`;
}
