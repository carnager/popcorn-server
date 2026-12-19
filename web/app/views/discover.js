import { Trailer } from "../ui/trailer.js";
// Discover & Requests: upcoming episodes, personalized Trakt upcoming
// recommendations, TMDb search-to-request, and live request status tracking.
import { html, useState, useEffect, useCallback, cx } from "../lib/html.js";
import { api, q } from "../lib/api.js";
import { peek, fetchNow, seed, setData } from "../lib/cache.js";
import { R } from "../lib/resources.js";
import { Link, replaceQuery } from "../lib/router.js";
import { paths } from "../lib/paths.js";
import { toast } from "../lib/toast.js";
import { Icon } from "../ui/icons.js";
import { Empty } from "../ui/controls.js";

const ACTIVE_STATUSES = new Set(["pending", "upcoming", "approved", "searching", "downloading", "copying", "importing"]);

function statusLabel(status, releaseDate, statusMessage) {
  switch (status) {
    case "pending": return "Pending approval";
    case "upcoming": return releaseDate ? `Upcoming · ${formatDateShort(releaseDate)}` : "Upcoming";
    case "approved": return "Approved";
    case "searching": return "Searching";
    case "downloading": return "Downloading";
    case "copying": {
      const m = String(statusMessage || "").toLowerCase();
      if (m.includes("ocr") || m.includes("subtitle")) return "OCR subtitles";
      if (m.includes("transcod") || m.includes("analyz")) return "Transcoding";
      return "Copying";
    }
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

function formatDateFull(raw) {
  if (!raw) return "";
  const s = String(raw).slice(0, 10);
  const d = new Date(`${s}T12:00:00Z`);
  if (Number.isNaN(d.getTime())) return s;
  return d.toLocaleDateString([], { month: "long", day: "numeric", year: "numeric" });
}

function dateIncludesYear(raw, year) {
  if (!raw || !year) return false;
  return formatDateShort(raw).includes(String(year));
}

function cleanReason(reason) {
  if (!reason) return "";
  // Trim legacy cached "On your Watchlist · drops YYYY-MM-DD" suffix since date is shown in the header.
  return String(reason).replace(/\s*·\s*drops\s+\d{4}-\d{2}-\d{2}\s*$/i, "");
}

function normalizeModalItem(item, kindOverride) {
  const rk = kindOverride || (item.kind === "movie" ? "movie" : "tv");
  return {
    kind: rk,
    tmdbId: item.tmdbId || 0,
    imdbId: item.imdbId || "",
    tvdbId: item.tvdbId || 0,
    title: item.title || "",
    year: item.year || 0,
    releaseDate: item.releaseDate || "",
    releaseType: item.releaseType || "",
    posterUrl: item.posterUrl || "",
    overview: item.overview || "",
    rating: item.rating || 0,
    imdbRating: item.imdbRating || 0,
    rottenTomatoes: item.rottenTomatoes || 0,
    runtime: item.runtime || 0,
    genres: item.genres || "",
    reason: cleanReason(item.reason || ""),
    inLibrary: Boolean(item.inLibrary),
    librarySeasons: item.librarySeasons || [],
    requestStatus: item.requestStatus || "",
    requestId: item.requestId || 0,
  };
}

function DiscoverRatings({ item }) {
  const [scores, setScores] = useState({});
  useEffect(() => {
    if (!item.tmdbId) return;
    const controller = new AbortController();
    api(q("/api/requests/ratings", { kind: item.kind, tmdbId: item.tmdbId }), { signal: controller.signal })
      .then(data => { if (!controller.signal.aborted && data) setScores(data); })
      .catch(() => {});
    return () => controller.abort();
  }, [item.kind, item.tmdbId]);
  const ratings = [
    ["TMDb", scores.tmdbRating || item.rating, "/10"],
    ["IMDb", scores.imdbRating || item.imdbRating, "/10"],
    ["Rotten Tomatoes", scores.rottenTomatoesRating || item.rottenTomatoes, "%"],
    ["Metacritic", scores.metacriticRating, "/100"],
  ].filter(([, value]) => value > 0);
  return ratings.length > 0 && html`<div class="req-tags" aria-label="Ratings">
    ${ratings.map(([name, value, scale]) => html`<span key=${name} class="chip">${name} ${scale === "/10" ? value.toFixed(1) : value}${scale}</span>`)}
  </div>`;
}

function tvLabel({ season, episode }) {
  return episode ? `S${String(season).padStart(2, "0")}E${String(episode).padStart(2, "0")}` : `Season ${season} pack`;
}

function MonitorShow({ item }) {
  const [enabled, setEnabled] = useState(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    api("/api/requests/monitored", { signal: controller.signal })
      .then(rows => setEnabled(rows.some(row => row.tmdbId === item.tmdbId && row.enabled)))
      .catch(() => {});
    return () => controller.abort();
  }, [item.tmdbId]);
  if (enabled === null) return null;
  const toggle = async () => {
    if (!window.confirm(enabled ? "Stop automatically downloading new episodes for everyone?"
      : "Automatically download new episodes for everyone? If the library has no episodes, this includes uploads from the last 14 days.")) return;
    setBusy(true);
    try {
      const row = await api("/api/requests/monitored", {
        method: "POST", body: { tmdbId: item.tmdbId, title: item.title, enabled: !enabled },
      });
      setEnabled(row.enabled);
    } catch (error) {
      toast(error.message || "Could not update monitoring");
    } finally {
      setBusy(false);
    }
  };
  return html`<button class="btn" type="button" disabled=${busy} onClick=${toggle}>
    ${enabled ? "Monitoring · Stop" : "Monitor new episodes"}
  </button>`;
}

function AvailabilityCheck({ item, onResult }) {
  const tv = item.kind === "tv";
  const part = tv && !item.manual ? item.part : null;
  const [attempt, retry] = useState(tv || item.checkRequested ? 1 : 0);
  const [result, setResult] = useState(null);
  const [guide, setGuide] = useState(null);
  useEffect(() => {
    if (!attempt) {
      onResult(null);
      return;
    }
    if (tv && !part && guide?.state === "guide") {
      setResult(guide);
      onResult(guide);
      return;
    }
    const controller = new AbortController();
    setResult(null);
    onResult(part ? guide : null);
    const body = { kind: item.kind, tmdbId: item.tmdbId };
    if (part) Object.assign(body, { season: part.season, episode: part.episode || 0 });
    api("/api/requests/availability", { method: "POST", body, signal: controller.signal })
      .catch(() => ({ state: "unreachable", message: "Couldn’t load availability. You can still send a request." }))
      .then(value => {
        if (controller.signal.aborted) return;
        if (tv && !part) setGuide(value);
        setResult(value);
        onResult(part ? { ...value, tvOptions: guide?.tvOptions, checked: part } : value);
      });
    return () => controller.abort();
  }, [item.kind, item.tmdbId, attempt, part]);
  if (!attempt) return html`<button type="button" class="btn" onClick=${() => retry(1)}>
    <${Icon} name="search" size=${15} /> ${item.kind === "tv" ? "See seasons & episodes" : "Check availability"}
  </button>`;
  return html`<div class="availability-check" role="status" aria-live="polite">
    <div>
      <strong class=${result?.state === "available" ? "availability-found" : ""}>${result?.message || (tv && !part ? "Loading seasons…" : "Checking availability…")}</strong>
      <div>${!result ? "Nothing has been requested."
        : result.autoApprove === false ? "Your request will go to an admin for approval."
        : result.autoApprove ? "Your request will be approved automatically." : ""}</div>
    </div>
    ${["unreachable", "busy", "guide_error"].includes(result?.state) && html`<button type="button" class="btn" onClick=${() => retry(n => n + 1)}>Retry</button>`}
  </div>`;
}

export function DiscoverView({ query, user }) {
  const initialTab = ["upcoming", "request", "requests"].includes(query.get("tab")) ? query.get("tab") : "upcoming";
  const [tab, setTab] = useState(initialTab);
  const [kind, setKind] = useState("all");

  const [recent, setRecent] = useState([]);
  useEffect(() => {
    if (tab !== "upcoming" && tab !== "request") return;
    let active = true;
    api("/api/requests/recent").then(items => {
      if (active && Array.isArray(items)) setRecent(items);
    }).catch(() => {});
    return () => { active = false; };
  }, [tab]);

  // Upcoming state (hydrated from client cache for instant navigation)
  const [calendar, setCalendar] = useState(() => peek(R.calendar(21).key) || null);
  const [recs, setRecs] = useState(() => peek(R.upcomingRecs("all", 45).key) || null);
  const [recsError, setRecsError] = useState("");
  const [loadingUpcoming, setLoadingUpcoming] = useState(false);

  // Request search state
  const [searchQ, setSearchQ] = useState(query.get("q") || "");
  const [searchKind, setSearchKind] = useState("all");
  const [hits, setHits] = useState([]);
  const [searching, setSearching] = useState(false);
  const [searchedOnce, setSearchedOnce] = useState(false);


  // Requests queue state (hydrated from client cache for instant navigation)
  const initialCachedReqs = peek(R.requests(false).key);
  const [requests, setRequests] = useState(() => (Array.isArray(initialCachedReqs) ? initialCachedReqs : []));
  const [loadingReqs, setLoadingReqs] = useState(() => !Array.isArray(initialCachedReqs));
  const [loadedReqsOnce, setLoadedReqsOnce] = useState(() => Array.isArray(initialCachedReqs));
  const [reqFilter, setReqFilter] = useState("active");
  const [mineOnly, setMineOnly] = useState(false);
  const [cancellingId, setCancellingId] = useState(0);

  const cachePut = (key, value) => {
    seed(key, value);
    setData(key, value);
  };

  // Detail preview modal
  const [selected, setSelected] = useState(null);

  const switchTab = (next) => {
    setTab(next);
    replaceQuery({ tab: next === "upcoming" ? "" : next });
  };

  const loadCalendar = useCallback(async (refresh = false) => {
    try {
      const res = R.calendar(21);
      const calRes = refresh
        ? await api(q("/api/calendar", { days: 21, refresh: 1 }))
        : await fetchNow(res);
      if (calRes) {
        cachePut(res.key, calRes);
        setCalendar(calRes);
      }
    } catch {
      /* ignore transient calendar errors */
    }
  }, []);

  const loadRecs = useCallback(async (refresh = false) => {
    const res = R.upcomingRecs(kind, 45);
    const cached = !refresh ? peek(res.key) : null;
    if (cached) {
      setRecs(cached);
    }
    setLoadingUpcoming(true);
    setRecsError("");
    try {
      const recRes = refresh
        ? await api(q("/api/trakt/live/upcoming-recommendations", { kind, days: 45, refresh: 1 }))
        : await fetchNow(res);
      if (recRes) {
        cachePut(res.key, recRes);
        setRecs(recRes);
      }
    } catch (e) {
      if (e.status === 409) {
        setRecsError("Link your Trakt account in Settings to unlock personalized upcoming recommendations.");
      } else {
        setRecsError(e.message || "Could not load upcoming recommendations.");
      }
    } finally {
      setLoadingUpcoming(false);
    }
  }, [kind]);

  const loadUpcoming = useCallback(async (refresh = false) => {
    await Promise.all([loadCalendar(refresh), loadRecs(refresh)]);
  }, [loadCalendar, loadRecs]);

  const loadRequests = useCallback(async (silent = false) => {
    const res = R.requests(mineOnly);
    const cached = peek(res.key);
    if (!silent && !Array.isArray(cached)) setLoadingReqs(true);
    try {
      const list = await api(q("/api/requests", { mine: mineOnly ? 1 : undefined }));
      const next = Array.isArray(list) ? list : [];
      cachePut(res.key, next);
      setRequests(next);
      setLoadedReqsOnce(true);
    } catch (e) {
      if (!silent) toast(e.message || "Could not load requests");
    } finally {
      if (!silent) setLoadingReqs(false);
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
    void loadRequests(false);
  }, [loadRequests]);

  // Live auto-refresh on Requests tab (every 4s while visible, non-overlapping)
  useEffect(() => {
    if (tab !== "requests") return undefined;
    let alive = true;
    let timer = 0;
    let inflight = false;
    const tick = async () => {
      timer = 0;
      if (!alive || document.hidden || inflight) return;
      inflight = true;
      try {
        await loadRequests(true);
      } finally {
        inflight = false;
        if (alive && !document.hidden) {
          timer = window.setTimeout(tick, 4000);
        }
      }
    };
    const onVis = () => {
      if (document.hidden) {
        if (timer) {
          window.clearTimeout(timer);
          timer = 0;
        }
      } else if (!timer && !inflight) {
        void tick();
      }
    };
    document.addEventListener("visibilitychange", onVis);
    timer = window.setTimeout(tick, 4000);
    return () => {
      alive = false;
      document.removeEventListener("visibilitychange", onVis);
      if (timer) window.clearTimeout(timer);
    };
  }, [tab, loadRequests]);

  useEffect(() => {
    if (tab === "upcoming") void loadCalendar(false);
  }, [tab, loadCalendar]);

  useEffect(() => {
    if (tab === "upcoming") void loadRecs(false);
  }, [tab, loadRecs]);

  useEffect(() => {
    if (tab === "request" && query.get("q")) {
      void runSearch(query.get("q"), searchKind);
    }
  }, []);

  const onRequested = (payload, created) => {
    setRecent(prev => prev.map(item => item.kind === payload.kind && item.tmdbId === payload.tmdbId
      ? { ...item, requestStatus: created.status, requestId: created.id } : item));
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
            entries: (prev.entries || []).map((en) => {
              const ek = en.kind === "movie" ? "movie" : "tv";
              return ek === payload.kind && en.tmdbId === payload.tmdbId
                ? { ...en, requestStatus: created.status, requestId: created.id }
                : en;
            }),
          }
        : prev,
    );
    void loadRequests();
  };

  const cancelRequest = async (id) => {
    setCancellingId(id);
    try {
      await api(`/api/requests/${id}`, { method: "DELETE" });
      setRequests((prev) => {
        const next = prev.filter((r) => r.id !== id);
        cachePut(R.requests(mineOnly).key, next);
        return next;
      });
      toast("Request cancelled");
    } catch (e) {
      toast(e.message || "Could not cancel request");
    } finally {
      setCancellingId(0);
    }
  };

  const episodes = (calendar?.episodes || []).filter((ep) => (ep.season || 0) > 0);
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

    ${recent.length > 0 && (tab === "upcoming" || (tab === "request" && !searchQ.trim())) && html`
      <section class="section recent-section" aria-label="Recently available">
        <h2>Recently available · Last 7 days <span class="count">${recent.length}</span></h2>
        <div class="recent-strip">
          ${recent.map(item => html`<button type="button" key=${item.kind + ":" + item.tmdbId} class="recent-title"
            onClick=${() => setSelected(normalizeModalItem(item))}>
            <span class="recent-cover">${item.posterUrl ? html`<img src=${item.posterUrl} loading="lazy" alt="" />` : html`<${Icon} name="film" size=${22} />`}</span>
            <strong>${item.title}</strong>
            <span>${item.kind === "tv" ? "TV" : "Movie"}${item.year ? " · " + item.year : ""}</span>
            ${item.requestStatus && html`<span class=${cx("req-pill",statusClass(item.requestStatus))}>${statusLabel(item.requestStatus)}</span>`}
          </button>`)}
        </div>
      </section>
    `}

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
                      const showYear = Boolean(entry.year) && !dateIncludesYear(entry.releaseDate, entry.year);
                      const reason = cleanReason(entry.reason);
                      const openPreview = (checkRequested = false) => setSelected({ ...normalizeModalItem(entry, rk), checkRequested });
                      return html`<article
                        key=${key}
                        class="req-card is-clickable"
                        role="button"
                        tabindex="0"
                        onClick=${() => openPreview()}
                        onKeyDown=${(e) => {
                          if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) {
                            e.preventDefault();
                            openPreview();
                          }
                        }}
                      >
                        <div class="req-poster">
                          ${entry.posterUrl ? html`<img src=${entry.posterUrl} alt="" loading="lazy" />` : html`<${Icon} name="film" size=${24} />`}
                        </div>
                        <div class="req-info">
                          <div class="req-title-row">
                            <strong class="req-title" title=${entry.title}>${entry.title}</strong>
                            ${showYear ? html`<span class="req-year">${entry.year}</span>` : ""}
                          </div>
                          <div class="req-tags">
                            <span class="req-kind-chip">${rk === "tv" ? "TV" : "Movie"}</span>
                            ${entry.releaseType && entry.releaseType !== "upcoming" && html`<span class="chip">${releaseTypeLabel(entry.releaseType)}</span>`}
                            ${entry.releaseDate && html`<span class="req-date">${formatDateShort(entry.releaseDate)}</span>`}
                            ${rating && html`<span class="req-rating">${rating}</span>`}
                          </div>
                          ${reason && html`<div class="req-reason">${reason}</div>`}
                          ${entry.overview && html`<p class="req-overview">${entry.overview}</p>`}
                          <div class="req-actions">
                            <span class="req-more-hint">Details</span>
                            ${entry.requestStatus
                              ? html`<span class=${cx("req-pill", statusClass(entry.requestStatus))}>${statusLabel(entry.requestStatus)}</span>`
                              : entry.tmdbId > 0 && html`<button type="button" class="btn req-btn" onClick=${(e) => { e.stopPropagation(); openPreview(true); }}>
                                  <${Icon} name="search" size=${15} /> Check availability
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
                    const openPreview = (checkRequested = false) => setSelected({ ...normalizeModalItem(hit, hit.kind), checkRequested });
                    return html`<article
                      key=${key}
                      class="req-card is-clickable"
                      role="button"
                      tabindex="0"
                      onClick=${() => openPreview()}
                      onKeyDown=${(e) => {
                        if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) {
                          e.preventDefault();
                          openPreview();
                        }
                      }}
                    >
                      <div class="req-poster">
                        ${hit.posterUrl ? html`<img src=${hit.posterUrl} alt="" loading="lazy" />` : html`<${Icon} name="film" size=${24} />`}
                      </div>
                      <div class="req-info">
                        <div class="req-title-row">
                          <strong class="req-title" title=${hit.title}>${hit.title}</strong>
                          ${hit.year ? html`<span class="req-year">${hit.year}</span>` : ""}
                        </div>
                        <div class="req-tags">
                          <span class="req-kind-chip">${hit.kind === "tv" ? "TV" : "Movie"}</span>
                          ${hit.rating > 0 && html`<span class="req-rating">★ ${hit.rating.toFixed(1)}</span>`}
                        </div>
                        ${hit.overview && html`<p class="req-overview">${hit.overview}</p>`}
                        <div class="req-actions">
                          <span class="req-more-hint">Details</span>
                          ${hit.inLibrary
                            ? html`<span class="req-pill is-ok"><${Icon} name="check" size=${14} /> ${hit.kind === "tv" && hit.librarySeasons?.length ? `In library (${hit.librarySeasons.length}S)` : "In library"}</span>`
                            : hit.requestStatus
                              ? html`<span class=${cx("req-pill", statusClass(hit.requestStatus))}>${statusLabel(hit.requestStatus)}</span>`
                              : html`<button type="button" class="btn req-btn" onClick=${(e) => { e.stopPropagation(); openPreview(true); }}>
                                  <${Icon} name="search" size=${15} /> Check availability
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

        ${!loadedReqsOnce && loadingReqs
          ? html`<div class="req-list">${Array.from({ length: 3 }, (_, i) => html`<div key=${i} class="req-row is-skeleton"></div>`)}</div>`
          : visibleRequests.length === 0
            ? html`<${Empty} title=${reqFilter === "active" ? "No active requests" : "No requests yet"}>Use <button type="button" class="btn btn-text" onClick=${() => switchTab("request")}>Request a title</button> or pick something from Upcoming.<//>`
            : html`<ul class="req-list">
                ${visibleRequests.map((req) => {
                  const pct = Math.min(100, Math.round(req.progress || 0));
                  const isWorking = req.status === "downloading" || req.status === "copying" || req.status === "importing";
                  const showBar = isWorking && (pct > 0 || req.status === "copying");
                  const canCancel = user?.isAdmin || (req.status === "pending" && req.userId === user?.id);
                  return html`<li key=${req.id} class="req-row">
                    <div class="req-row-art">
                      ${req.posterUrl ? html`<img src=${req.posterUrl} alt="" loading="lazy" />` : html`<${Icon} name="film" size=${20} />`}
                    </div>
                    <div class="req-row-copy">
                      <div class="req-row-head">
                        <strong>${req.title}</strong>
                        ${req.year ? html`<span class="req-year">${req.year}</span>` : ""}
                        <span class="req-kind-chip">${req.kind === "tv" ? "TV" : "Movie"}</span>
                        ${req.seasons?.length > 0 && html`<span>${req.seasons.map(season => tvLabel({ season, episode: req.episode })).join(", ")}</span>` }
                      </div>
                      <div class="req-row-meta">
                        ${req.username ? html`<span>Requested by ${req.username}</span>` : ""}
                        ${req.statusMessage ? html`<span>· ${req.statusMessage}</span>` : ""}
                      </div>
                      ${showBar && html`<div class=${cx("req-progress", pct <= 0 && "is-indeterminate")}><span style=${pct > 0 ? `width:${pct}%` : undefined}></span></div>`}
                    </div>
                    <div class="req-row-end">
                      <span class=${cx("req-pill", statusClass(req.status))}>${statusLabel(req.status, req.releaseDate, req.statusMessage)}</span>
                      ${canCancel && html`<button type="button" class="btn req-cancel" disabled=${cancellingId === req.id} onClick=${() => void cancelRequest(req.id)}>${req.status === "available" || req.status === "declined" || req.status === "failed" ? "Remove" : "Cancel"}</button>`}
                    </div>
                  </li>`;
                })}
              </ul>`}
      </div>
    `}

    ${selected && html`<${RequestModal} user=${user} selected=${selected} setSelected=${setSelected} onRequested=${onRequested} />`}
  </main>`;
}

export function RequestModal({ user, selected, setSelected, onRequested }) {
  const [availability, setAvailability] = useState(null);
  const [busyKey, setBusyKey] = useState("");
  useEffect(() => {
    if (!selected) return undefined;
    const onKey = (e) => {
      if (e.key === "Escape") setSelected(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [selected]);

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
      onRequested(payload, created);
      setSelected((prev) =>
        prev && prev.kind === payload.kind && prev.tmdbId === payload.tmdbId
          ? { ...prev, requestStatus: created.status, requestId: created.id }
          : prev,
      );
    } catch (err) {
      toast(err.message || "Could not submit request");
    } finally {
      setBusyKey("");
    }
  };

  const canChooseTV = selected?.kind === "tv" && !ACTIVE_STATUSES.has(selected.requestStatus);
  const selectedKey = selected ? `${selected.kind}:${selected.tmdbId}` : "";
  return html`
      <div class="modal-backdrop" onClick=${() => setSelected(null)}>
        <div class="modal discover-modal" role="dialog" aria-modal="true" aria-label=${selected.title} onClick=${(e) => e.stopPropagation()}>
          <div class="modal-head">
            <h2>${selected.kind === "tv" ? "TV show" : "Movie"} details</h2>
            <button type="button" class="icon-btn" aria-label="Close" onClick=${() => setSelected(null)}>
              <${Icon} name="x" size=${18} />
            </button>
          </div>
          <div class="modal-body discover-modal-body">
            <div class="discover-modal-hero">
              <div class="discover-modal-poster">
                ${selected.posterUrl ? html`<img src=${selected.posterUrl} alt="" />` : html`<${Icon} name="film" size=${32} />`}
              </div>
              <div class="discover-modal-meta">
                <h3 class="discover-modal-title">
                  ${selected.title} ${selected.year ? html`<span class="req-year">(${selected.year})</span>` : ""}
                </h3>
                <div class="discover-modal-facts">
                  <span class="req-kind-chip">${selected.kind === "tv" ? "TV Show" : "Movie"}</span>
                  ${selected.releaseType && selected.releaseType !== "upcoming" && html`<span class="chip">${releaseTypeLabel(selected.releaseType)}</span>`}
                  ${selected.releaseDate && html`<span class="req-date">${formatDateFull(selected.releaseDate)}</span>`}
                  ${selected.runtime > 0 && html`<span>${selected.runtime} min</span>`}
                </div>
                <${Trailer} item=${selected} />
                <${DiscoverRatings} key=${selectedKey} item=${selected} />
                ${selected.genres && html`<div class="discover-modal-genres">${selected.genres}</div>`}
                ${selected.reason && html`<div class="req-reason">${selected.reason}</div>`}
              </div>
            </div>

            <p class="discover-modal-overview">
              ${selected.overview || "No synopsis available yet."}
            </p>

            ${(canChooseTV || (!selected.inLibrary && !selected.requestStatus)) && selected.tmdbId > 0 && html`
              <${AvailabilityCheck} key=${selectedKey} item=${selected} onResult=${setAvailability} />
              ${selected.kind === "tv" && availability?.tvOptions?.length > 0 && html`
                <select class="btn" aria-label="Season pack or episode" value=${selected.part ? tvLabel(selected.part) : ""}
                  onChange=${e => {
                    const part = availability.tvOptions.find(option => tvLabel(option) === e.target.value);
                    setSelected(prev => ({ ...prev, part, manual: "" }));
                  }}>
                  <option value="">Choose one season pack or episode</option>
                  ${availability.tvOptions.map(option => html`<option key=${tvLabel(option)} value=${tvLabel(option)} disabled=${option.inLibrary}>
                    ${[tvLabel(option), option.resolution, option.inLibrary && "In library"].filter(Boolean).join(" · ")}
                  </option>`)}
                </select>
              `}
              ${canChooseTV && html`<label class="req-tags">Request for later
                <input class="input" placeholder="2 or S02E03" maxLength="7" value=${selected.manual || ""}
                  onInput=${e => {
                    const manual = e.target.value;
                    const match = /^s?([0-9]{1,2})(?:e([0-9]{1,3}))?$/i.exec(manual.trim());
                    const part = match && +match[1] > 0 && (!match[2] || +match[2] > 0)
                      ? { season: +match[1], episode: Number(match[2] || 0) } : null;
                    setSelected(prev => ({ ...prev, manual, part }));
                  }} />
              </label>`}
            `}
            ${user?.isAdmin && selected.kind === "tv" && selected.tmdbId > 0 && html`<${MonitorShow} key=${selectedKey} item=${selected} />`}
            <div class="discover-modal-foot">
              <div class="discover-modal-links">
                ${selected.tmdbId > 0 && html`<a
                  class="discover-ext-link"
                  href=${`https://www.themoviedb.org/${selected.kind === "tv" ? "tv" : "movie"}/${selected.tmdbId}`}
                  target="_blank"
                  rel="noopener noreferrer"
                >TMDb ↗</a>`}
                ${selected.imdbId && html`<a
                  class="discover-ext-link"
                  href=${`https://www.imdb.com/title/${selected.imdbId}/`}
                  target="_blank"
                  rel="noopener noreferrer"
                >IMDb ↗</a>`}
              </div>
              <div>
                ${selected.inLibrary && !canChooseTV
                  ? html`<span class="req-pill is-ok"><${Icon} name="check" size=${14} /> ${selected.kind === "tv" && selected.librarySeasons?.length ? `In library (${selected.librarySeasons.length}S)` : "In library"}</span>`
                  : selected.requestStatus && !canChooseTV
                    ? html`<span class=${cx("req-pill", statusClass(selected.requestStatus))}>${statusLabel(selected.requestStatus, selected.releaseDate)}</span>`
                    : selected.tmdbId > 0 && html`<button type="button" class="btn btn-primary req-btn-primary" disabled=${busyKey === selectedKey || (selected.kind === "tv" && (!selected.part || (!selected.manual && availability?.checked !== selected.part)))} onClick=${() => void submitRequest({
                        ...(selected.part ? { seasons: [selected.part.season], episode: selected.part.episode || 0 } : {}),
                        kind: selected.kind,
                        tmdbId: selected.tmdbId,
                        imdbId: selected.imdbId,
                        tvdbId: selected.tvdbId,
                        title: selected.title,
                        year: selected.year,
                        releaseDate: selected.releaseDate,
                        posterUrl: selected.posterUrl,
                        overview: selected.overview,
                      })}>
                        <${Icon} name="plus" size=${16} /> ${busyKey === selectedKey ? "Requesting…" : selected.kind === "tv" ? (selected.part ? `Request ${tvLabel(selected.part)}` : "Choose a release") : !availability ? "Send request" :
                          ["filtered", "missing"].includes(availability.state) ? "Request for later" :
                          availability.state === "available" ? "Request title" : "Request anyway"}
                      </button>`}
              </div>
            </div>
          </div>
        </div>
      </div>
  `;
}
