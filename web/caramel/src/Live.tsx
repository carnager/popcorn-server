import { libraryPath, LibraryLabel, useLibraryMatch } from "./LibraryMatch";
import { paths } from "../../app/lib/paths.js";
import { appPath, routePath } from "./paths";
import { RequestButton, RequestLink, Requests } from "./Requests";
import { GlobalSearch, nowPlaying } from "./Popcorn";
import { ForYou, editTaste } from "./ForYou";
import { Trakt } from "./Trakt";
import { LanguageField, storeLanguage } from "./LanguageField";
import { tr, german, locale, progress } from "./language";
import { Cast, TitleView, Still } from "./TitleView";
import {
  Account,
  Watch,
  Journal,
  Recent,
  useActivity,
  EpisodeSave,
  playPath,
} from "./Personal";
import { actionId, catalog, personalFetch, posterUrl } from "./catalog";
import {
  useContext,
  useRef,
  useCallback,
  useEffect,
  useLayoutEffect,
  useState,
  type ReactNode,
} from "react";
import {
  Play,
  Library,
  Search,
  Shuffle,
  Plus,
  X,
  Eye,
  Languages,
  SlidersHorizontal,
  AudioLines,
  Popcorn,
  History,
  ArrowRight,
  ChevronLeft,
  ChevronRight,
} from "lucide-react";
import {
  type Snapshot,
  Link,
  Back,
  CoverMarks,
  Save,
  Filters,
  Pager,
  wishlist,
  query,
  updateParam,
} from "./shared";

type Kind = "movie" | "tv" | "person";
export type Item = {
  genre_ids?: number[];
  alternate_title?: string;
  id: number;
  media_type?: Kind;
  title?: string;
  name?: string;
  release_date?: string;
  first_air_date?: string;
  poster_path?: string;
  profile_path?: string;
  backdrop_path?: string;
  overview?: string;
  vote_average?: number;
  vote_count?: number;
  known_for_department?: string;
  character?: string;
  job?: string;
  adult?: boolean;
};
type Results = { results: Item[]; total_pages?: number };
type Credits = { cast: Item[]; crew: Item[] };
type Season = {
  episode_count?: number;
  season_number: number;
  name: string;
  air_date?: string;
};
type Episode = {
  episode_number: number;
  still_path?: string;
  runtime?: number;
  name: string;
  overview: string;
  air_date?: string;
};
type Details = Item & {
  imdb_id?: string;
  external_ids?: { imdb_id?: string };
  genres?: { name: string; id?: number }[];
  created_by?: Item[];
  episode_run_time?: number[];
  last_episode_to_air?: { season_number: number };
  runtime?: number;
  seasons?: Season[];
  credits?: Credits;
  recommendations?: Results;
  belongs_to_collection?: Item;
  parts?: Item[];
  combined_credits?: Credits;
  biography?: string;
};
type Return = { show: Item; season: number; date: string };
const choices = {
  language: { "en-US": "English", "de-DE": "Deutsch" },
  region: {
    DE: tr("Germany"),
    AT: tr("Austria"),
    CH: tr("Switzerland"),
    GB: tr("United Kingdom"),
    US: tr("United States"),
  },
  zone: Object.fromEntries(
    ["UTC", ...Intl.supportedValuesOf("timeZone")].map((z) => [z, z]),
  ),
};
const prefs = { language: "en-US", region: "DE", zone: "Europe/Berlin" };
type Setting = keyof typeof prefs;
const settings = Object.keys(prefs) as Setting[];
for (const key of settings) {
  const saved = localStorage.getItem("tmdb." + key);
  if (saved && Object.hasOwn(choices[key], saved)) prefs[key] = saved;
}
function date(value?: string) {
  if (!value || isNaN(Date.parse(value + "T00:00:00Z")))
    return tr("Date unknown");
  return new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeZone: "UTC",
  }).format(new Date(value + "T00:00:00Z"));
}
export function Preferences({ demo = false }: { demo?: boolean }) {
  const [failed, fail] = useState(false);
  const playback = catalog.popcornSession ? nowPlaying : "Popcorn";
  return (
    <>
      <header className="row">
        <h1>{tr("Settings")}</h1>
        {!demo && !catalog.popcornSession && <Account compact />}
      </header>
      <div className="preferences">
        <form
          className="settings preference-panel"
          onSubmit={async (e) => {
            e.preventDefault();
            const form = new FormData(e.currentTarget);
            if (!demo && catalog.profile?.id.startsWith("user-")) {
              try {
                const response = await personalFetch("preferences", {
                  method: "PUT",
                  body: JSON.stringify(Object.fromEntries(form)),
                });
                if (!response.ok) throw Error();
                localStorage.setItem(
                  "caramel.preferences.owner",
                  catalog.profile.id,
                );
              } catch {
                fail(true);
                return;
              }
            }
            storeLanguage(form);
            if (!demo)
              for (const k of settings)
                localStorage.setItem("tmdb." + k, String(form.get(k)));
            location.replace(appPath("/"));
          }}
        >
          <h2>
            <Languages size={22} />
            {demo ? tr("Interface language") : tr("Language & region")}
          </h2>
          <div className="preference-fields">
            <LanguageField />
            {!demo &&
              settings.map((k) => (
                <label key={k}>
                  {
                    {
                      language: tr("Catalogue language"),
                      region: tr("Movie release region"),
                      zone: tr("Time zone"),
                    }[k]
                  }
                  <select name={k} defaultValue={prefs[k]}>
                    {Object.entries(choices[k]).map(([value, label]) => (
                      <option key={value} value={value}>
                        {label}
                      </option>
                    ))}
                  </select>
                </label>
              ))}
          </div>
          {failed && <p role="alert">{tr("Could not confirm your change.")}</p>}
          <button className="btn primary">{tr("Apply settings")}</button>
        </form>
        {!demo && (
          <div className="preference-links">
            {catalog.profile?.id !== "tmdb-demo" && (
              <section className="preference-panel">
                <h2>{tr("Personalization")}</h2>
                <Link path="/taste" label={editTaste}>
                  <SlidersHorizontal />
                  <span>
                    <b>{editTaste}</b>
                    <small>{tr("Favorite genres and dislikes")}</small>
                  </span>
                  <ChevronRight />
                </Link>
              </section>
            )}
            <section className="preference-panel">
              <h2>{catalog.popcornSession ? (german ? "Aktivität" : "Activity") : tr("Connections")}</h2>
              <Link path="/popcorn" label={playback}>
                {catalog.popcornSession ? <AudioLines /> : <Popcorn />}
                <span>
                  <b>{playback}</b>
                  <small>{tr("Live playback and title details")}</small>
                </span>
                <ChevronRight />
              </Link>
              <Link path="/trakt" label="Trakt">
                <History />
                <span>
                  <b>Trakt</b>
                  <small>{tr("Watch history, ratings and watchlist")}</small>
                </span>
                <ChevronRight />
              </Link>
            </section>
          </div>
        )}
      </div>
      {!demo && (
        <small className="schedule-note">
          {tr(
            "TV dates follow the original broadcast schedule. Regional streaming availability can differ.",
          )}
        </small>
      )}
    </>
  );
}
type ResponseState<T> = {
  path: string;
  data?: T;
  message?: string;
  stale?: boolean;
};
function Read<T>({
  path,
  children,
  delay = 0,
}: {
  path: string;
  children: (data: T) => ReactNode;
  delay?: number;
}) {
  const [state, set] = useState<ResponseState<T>>({ path: "" });
  const [attempt, retry] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const params = new URLSearchParams(prefs);
        const res = await personalFetch(
          "tmdb/" + path + (path.includes("?") ? "&" : "?") + params,
          { signal: controller.signal },
        );
        if (!res.ok) {
          const message =
            res.status === 429
              ? tr("Catalogue busy. Try again in") +
                " " +
                (res.headers.get("Retry-After") || 30) +
                " " +
                tr("seconds.")
              : res.status === 404
                ? tr("No longer available.")
                : res.status === 401 || res.status === 403
                  ? tr("TMDB rejected the server credential.")
                  : tr("Catalogue unavailable.");
          set({ path, message });
          return;
        }
        const data = await res.json();
        if (!controller.signal.aborted)
          set({ path, data, stale: res.headers.has("X-Caramel-Stale") });
      } catch {
        if (!controller.signal.aborted)
          set({ path, message: tr("Catalogue offline.") });
      }
    }, delay);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [path, attempt, delay]);
  useLayoutEffect(() => {
    if (!state.data || state.path !== path) return;
    const id = history.state?.focus;
    const el = id && document.getElementById(id);
    if (
      el &&
      (document.activeElement === document.querySelector("main") ||
        document.activeElement === document.body)
    ) {
      scrollTo(0, history.state.y || 0);
      el.focus({ preventScroll: true });
    }
  }, [state, path]);
  if (state.path !== path) return <p role="status">{tr("Loading…")}</p>;
  if (state.message)
    return (
      <div className="entry" role="alert">
        {state.message}
        <button
          className="btn"
          onClick={() => {
            set({ path: "" });
            retry((n) => n + 1);
          }}
        >
          {tr("Retry")}
        </button>
      </div>
    );
  return (
    <>
      {state.stale && (
        <small role="status">
          {tr("Showing a cached copy while TMDB is unavailable.")}
        </small>
      )}
      {children(state.data!)}
    </>
  );
}
const nameOf = (x: Item) => x.title || x.name || tr("Untitled");
const kindOf = (x: Item) => x.media_type || (x.title ? "movie" : "tv");
const keyOf = (x: Item) => kindOf(x) + "/" + x.id;
const yearOf = (x: Item) => (x.release_date || x.first_air_date)?.slice(0, 4);
const summary = (x: Item) => ({
  key: keyOf(x),
  name: nameOf(x),
  snapshot: { name: nameOf(x), poster: x.poster_path, year: yearOf(x) },
});
function Artwork({
  item,
  wide = false,
  lookup = false,
}: {
  item: Item;
  wide?: boolean;
  lookup?: boolean;
}) {
  const [failed, set] = useState(false);
  const file = wide ? item.backdrop_path : item.poster_path;
  const src = lookup
    ? posterUrl(keyOf(item), file)
    : file && /^\/[\w-]+\.(jpg|png|webp)$/.test(file)
      ? appPath("/api/v1/tmdb/image/") + (wide ? "w1280" : "w500") + file
      : undefined;
  return (
    <div className="art">
      {src && !failed ? (
        <img
          loading={wide ? "eager" : "lazy"}
          src={src}
          onError={() => set(true)}
          alt=""
        />
      ) : (
        <strong>{nameOf(item)}</strong>
      )}
    </div>
  );
}
function Card({
  item,
  prefix,
  caption,
}: {
  item: Item;
  prefix: string;
  caption?: string;
}) {
  const { seen, ratings } = useActivity();
  const key = keyOf(item);
  const match = useLibraryMatch(key);
  const imdb = match?.imdbRating;
  const local = libraryPath(match);
  return (
    <article className="card">
      <Link path={"/" + keyOf(item)} id={prefix + keyOf(item)}>
        <Artwork item={item} lookup={prefix === "saved"} />
        <CoverMarks
          target={key}
          watched={kindOf(item) === "movie" && seen.has(key)}
          rating={ratings[key]}
        />
        <b>{nameOf(item)}</b>
        {item.alternate_title && <small>{item.alternate_title}</small>}
        <small>
          {caption ||
            [
              kindOf(item) === "tv" ? "TV" : tr("Movie"),
              yearOf(item),
              item.character || (item.job ? tr(item.job) : ""),
            ]
              .filter(Boolean)
              .join(" · ")}
          {!!imdb && (
            <span className="gold">
              {" · IMDb "}{imdb.toLocaleString(locale, {
                minimumFractionDigits: 1,
                maximumFractionDigits: 1,
              })}
            </span>
          )}
          {!!item.vote_count && item.vote_average != null && (
            <span className="gold">
              {" "}
              · TMDB{" "}
              {item.vote_average.toLocaleString(locale, {
                minimumFractionDigits: 1,
                maximumFractionDigits: 1,
              })}
            </span>
          )}
        </small>
        {match && !local && <LibraryLabel />}
        {(seen.has(key) || ratings[key]) && (
          <small className="gold">
            {[
              seen.has(key)
                ? kindOf(item) === "tv"
                  ? tr("Started")
                  : tr("Watched")
                : "",
              ratings[key] ? tr("You rated") + " " + ratings[key] + "/10" : "",
            ]
              .filter(Boolean)
              .join(" · ")}
          </small>
        )}
      </Link>
      {local && (
        <a href={local} className="library-link" aria-label={`${tr("In your library")} · ${nameOf(item)}`}>
          <LibraryLabel /><ChevronRight size={13} aria-hidden="true" />
        </a>
      )}
      <Save t={summary(item)} compact />
    </article>
  );
}
function Grid({
  items,
  prefix,
  dated = false,
}: {
  items: Item[];
  prefix: string;
  dated?: boolean;
}) {
  const unique = [
    ...new Map(
      items
        .filter((x) => !x.adult && kindOf(x) !== "person")
        .map((x) => [keyOf(x), x]),
    ).values(),
  ];
  return (
    <div className="grid gap-5 posters">
      {unique.map((x) => (
        <Card
          key={keyOf(x)}
          prefix={prefix}
          item={x}
          caption={dated ? date(x.release_date || x.first_air_date) : undefined}
        />
      ))}
    </div>
  );
}
const collections = {
  movie: {
    popular: tr("Popular movies"),
    trending: tr("Trending movies"),
    rated: tr("Top rated movies"),
    latest: tr("Recently released"),
    digital: tr("New digital releases"),
    cinema: tr("In cinemas"),
    upcoming: tr("Coming to cinemas"),
  },
  tv: {
    popular: tr("Popular series"),
    trending: tr("Trending series"),
    rated: tr("Top rated series"),
    latest: tr("Latest series"),
    premieres: tr("New series"),
    airing: tr("Airing now"),
  },
};
type Media = "movie" | "tv";
const watchedOptions: [string, string][] = [
  ["", tr("All")],
  ["seen", tr("Seen")],
  ["unseen", tr("Unseen")],
];
function statusOf(params: URLSearchParams) {
  const status = params.get("status");
  return status === "seen" || status === "unseen" ? status : "";
}
function matchesStatus(item: Item, seen: Set<string>, status: string) {
  return (
    !status ||
    (kindOf(item) !== "person" && seen.has(keyOf(item)) === (status === "seen"))
  );
}
function StatusFilter({
  status,
  set,
}: {
  status: string;
  set: (value: string) => void;
}) {
  return (
    <label className="status-filter">
      {tr("Watch status")}
      <select value={status} onChange={(e) => set(e.target.value)}>
        {watchedOptions.map(([value, label]) => (
          <option key={value} value={value}>
            {label}
          </option>
        ))}
      </select>
    </label>
  );
}
const mixLabel = german ? "Film-Mixer" : "Movie mixer";

function MixLink() {
  return (
    <Link path="/mix" className="mix-link" tab="Discover">
      <Shuffle aria-hidden="true" size={21} />
      <span>
        <b>{mixLabel}</b>
        <small>{german ? "Filme kombinieren und neue entdecken" : "Pick a few films to find your next one"}</small>
      </span>
      <ArrowRight aria-hidden="true" size={18} />
    </Link>
  );
}

function MovieMixer() {
  const [movies, setMovies] = useState<Item[]>(() => history.state?.mix ?? []);
  const [input, setInput] = useState("");
  const term = input.trim();
  const field = useRef<HTMLInputElement>(null);
  function change(next: Item[]) {
    history.replaceState({ ...history.state, mix: next, focus: null, y: 0 }, "");
    setMovies(next);
    setInput("");
    field.current?.focus();
  }
  return (
    <>
      {!catalog.popcornSession && <Back />}
      <h1>{mixLabel}</h1>
      <p>{german ? "Wähle bis zu vier Filme. Gemeinsame Empfehlungen erscheinen zuerst." : "Choose up to four movies. Suggestions shared by several picks come first."}</p>
      <section className="mix-editor">
        {!!movies.length && (
          <div className="mix-seeds">
            {movies.map((movie) => (
              <button key={movie.id}
                aria-label={tr("Remove") + " " + nameOf(movie)}
                onClick={() => change(movies.filter((m) => m.id !== movie.id))}>
                <Artwork item={movie} />
                <span>{nameOf(movie)}</span>
                <X size={16} />
              </button>
            ))}
          </div>
        )}
        {movies.length < 4 && (
          <label className="field">
            <Search size={20} />
            <input ref={field} type="search" maxLength={100} value={input}
              aria-label={german ? "Film hinzufügen" : "Add a movie"}
              placeholder={german ? "Filmtitel suchen…" : "Search for a movie to add…"}
              onChange={(e) => setInput(e.target.value)} />
          </label>
        )}
        {term.length >= 2 && (
          <Read<Results> delay={300} path={"search?kind=movie&bilingual=1&q=" + encodeURIComponent(term)}>
            {({results}) => {
              const matches = results.filter((m) => !m.adult && kindOf(m) === "movie" && !movies.some((x) => x.id === m.id));
              return matches.length ? (
                <div className="mix-search">
                  {matches.slice(0, 10).map((m) => (
                    <button key={m.id} onClick={() => change([...movies, m])}>
                      <Artwork item={m} />
                      <span>{nameOf(m)} <small>{yearOf(m)}</small></span>
                      <Plus size={18} />
                    </button>
                  ))}
                </div>
              ) : <p>{german ? "Keine weiteren Treffer." : "No other matches."}</p>;
            }}
          </Read>
        )}
      </section>
      {!!movies.length && (
        <Read<{results: (Item & {reason: string})[]}> path={"mix?ids=" + movies.map((m) => m.id).join(",")}>
          {({results}) => (
            <section>
              <h2>{german ? "Dein Mix" : "Your mix"}</h2>
              {!results.length && <p>{german ? "Keine neuen Vorschläge. Versuche andere Filme." : "No new suggestions. Try another combination."}</p>}
              <div className="grid gap-5 posters">
                {results.map((movie) => (
                  <Card key={movie.id} item={movie} prefix="mix" caption={movie.reason} />
                ))}
              </div>
            </section>
          )}
        </Read>
      )}
    </>
  );
}

function Browse() {
  const { seen } = useActivity();
  const [params, change] = useState(query);
  const status = statusOf(params);
  const kind: Media = params.get("kind") === "tv" ? "tv" : "movie";
  const lists: Record<string, string> = catalog.profile?.id.startsWith("user-")
    ? { recommended: tr("Recommended for you"), ...collections[kind] }
    : collections[kind];
  const selected = params.get("list") || "popular";
  const list = Object.hasOwn(lists, selected) ? selected : "popular";
  const recommended = list === "recommended";
  const eras = ["popular", "rated", "latest", "recommended"].includes(list);
  const filters = ["genre", "decade", "score", "minutes"];
  const request = new URLSearchParams({ kind, list });
  for (const name of [...filters, "page"]) {
    const v = params.get(name);
    if (v) request.set(name, v);
  }
  function update(name: string, value: string) {
    const next = new URLSearchParams(request);
    if (status && name !== "clear") next.set("status", status);
    next.delete("page");
    if (name === "kind") {
      next.delete("genre");
      next.delete("minutes");
      if (!recommended && !Object.hasOwn(collections[value as Media], list))
        next.set("list", "popular");
    }
    if (value === "recommended") {
      next.delete("status");
      next.delete("minutes");
    }
    if (
      name === "list" &&
      !["popular", "rated", "latest", "recommended"].includes(value)
    )
      next.delete("decade");
    if (value === "trending" || name === "clear")
      for (const filter of filters) next.delete(filter);
    if (name !== "clear") {
      if (value) next.set(name, value);
      else next.delete(name);
    }
    history.replaceState(
      { ...history.state, focus: null, y: 0 },
      "",
      appPath("/discover?" + next),
    );
    change(next);
  }
  function select(name: string, label: string, options: [string, string][]) {
    return (
      <label>
        {label}
        <select
          value={request.get(name) || ""}
          onChange={(e) => update(name, e.target.value)}
        >
          {options.map(([id, text]) => (
            <option key={id} value={id}>
              {text}
            </option>
          ))}
        </select>
      </label>
    );
  }
  const decade = Math.floor(new Date().getFullYear() / 10) * 10;
  const dated = [
    "digital",
    "cinema",
    "upcoming",
    "premieres",
    "latest",
  ].includes(list);
  return (
    <>
      {!catalog.popcornSession && <MixLink />}
      <Filters
        options={["Movies", "TV"]}
        value={kind === "movie" ? "Movies" : "TV"}
        set={(v) => update("kind", v === "Movies" ? "movie" : "tv")}
      />
      <div className="browse-options">
        {select("list", tr("Collection"), Object.entries(lists))}
        {!recommended && (
          <StatusFilter status={status} set={(v) => update("status", v)} />
        )}
        {list !== "trending" && (
          <>
            <Read<{ genres: { id: number; name: string }[] }>
              path={"genres/" + kind}
            >
              {(data) =>
                select("genre", "Genre", [
                  ["", tr("All genres")],
                  ...data.genres.map(
                    (g) => [String(g.id), g.name] as [string, string],
                  ),
                ])
              }
            </Read>
            {eras &&
              select("decade", tr("Decade"), [
                ["", tr("Any decade")],
                ...Array.from(
                  { length: Math.floor((decade - 1920) / 10) + 1 },
                  (_, i) =>
                    [
                      String(decade - 10 * i),
                      String(decade - 10 * i) + (german ? "er" : "s"),
                    ] as [string, string],
                ),
              ])}
            {select("score", tr("TMDB rating"), [
              ["", tr("Any score")],
              ["6", tr("6 and up")],
              ["7", tr("7 and up")],
              ["8", tr("8 and up")],
            ])}
            {!recommended &&
              select(
                "minutes",
                kind === "movie" ? tr("Runtime") : tr("Episode length"),
                [
                  ["", tr("Any length")],
                  ...(kind === "movie" ? [90, 120, 150] : [30, 45, 60]).map(
                    (n) =>
                      [String(n), tr("Up to") + " " + n + " min"] as [
                        string,
                        string,
                      ],
                  ),
                ],
              )}
          </>
        )}
      </div>
      <div className="row browse-heading">
        <h2>{lists[list]}</h2>
        {(status || filters.some((f) => request.has(f))) && (
          <button className="gold" onClick={() => update("clear", "")}>
            {tr("Clear filters")}
          </button>
        )}
      </div>
      {recommended ? (
        <Recommendations
          full
          matches={(item) => {
            if (item.media_type !== kind) return false;
            if (
              request.has("genre") &&
              !item.genre_ids?.includes(Number(request.get("genre")))
            )
              return false;
            if (
              request.has("score") &&
              (item.vote_average ?? 0) < Number(request.get("score"))
            )
              return false;
            if (!request.has("decade")) return true;
            const year = Number(yearOf(item)),
              start = Number(request.get("decade"));
            return year >= start && year < start + 10;
          }}
        />
      ) : (
        <>
          <small className="mb-5">
            {
              {
                trending: tr("This week on TMDB"),
                rated: tr("At least 300 votes"),
                digital: tr("Last 14 days ·") + " " + prefs.region,
                cinema: tr("Last 14 days ·") + " " + prefs.region,
                upcoming: tr("Next 60 days ·") + " " + prefs.region,
                premieres: tr("First aired in the last 14 days"),
                airing: tr("Episodes aired in the last 14 days"),
                latest: tr("Newest first · At least 10 votes"),
                popular: tr("Sorted by popularity"),
              }[list]
            }
          </small>
          <Read<Results> path={"browse?" + request}>
            {(data) => {
              const titles = data.results.filter(
                (t) => !t.adult && matchesStatus(t, seen, status),
              );
              return (
                <>
                  {titles.length ? (
                    <Grid items={titles} prefix="browse" dated={dated} />
                  ) : (
                    <p>
                      {status
                        ? tr("No matches on this page.")
                        : tr(
                            "No titles found. Try a different collection or fewer filters.",
                          )}
                    </p>
                  )}
                  <Pager last={Math.min(500, data.total_pages || 1)} />
                </>
              );
            }}
          </Read>
        </>
      )}
    </>
  );
}
const shelves = [
  ["movie", "digital"],
  ["tv", "trending"],
  ["movie", "trending"],
  ["movie", "cinema"],
  ["tv", "premieres"],
  ["movie", "upcoming"],
  ["tv", "airing"],
  ["movie", "popular", tr("90 minutes or less"), "minutes=90&score=7"],
  ["tv", "rated"],
  ["movie", "rated", tr("1990s favourites"), "decade=1990"],
  ["movie", "rated"],
] as const;
function Feature({
  item,
  season,
  when,
}: {
  item: Item;
  season?: number;
  when?: string;
}) {
  const tv = kindOf(item) === "tv";
  return (
    <div className="hero">
      <Artwork item={item} wide />
      <div className="copy">
        <em>{season ? tr("Returning series") : tr("Trending this week")}</em>
        <h2 className="line-clamp-3">{nameOf(item)}</h2>
        {season && (
          <p>
            {tr("Season")} {season} · {date(when)}
          </p>
        )}
        <p className="desc line-clamp-3">{item.overview}</p>
        <div className="actions">
          <Link
            id="feature"
            className="btn primary"
            path={"/" + keyOf(item) + (season ? "?season=" + season : "")}
          >
            {tv ? tr("View series") : tr("View movie")} <ArrowRight size={18} />
          </Link>
          <Save t={summary(item)} />
        </div>
      </div>
    </div>
  );
}
function Recommendations({
  full = false,
  matches,
}: {
  full?: boolean;
  matches?: (item: Item) => boolean;
}) {
  return (
    <ForYou
      mode={full ? "all" : "home"}
      matches={matches}
      render={({ item, reason }) => (
        <Card
          item={item}
          prefix="picks"
          caption={
            (item.media_type === "tv" ? "TV" : tr("Movie")) + " · " + reason
          }
        />
      )}
    />
  );
}
function Home() {
  const [status, setStatus] = useState(() => statusOf(query()));
  return (
    <>
      <Read<{ results: Return[]; partial: boolean }> path="returns">
        {({ results, partial }) => {
          const first = results[0];
          if (!first)
            return (
              <Read<Results> path="browse?kind=movie&list=trending">
                {(data) => {
                  const pick = data.results.find(
                    (x) => !x.adult && x.backdrop_path,
                  );
                  return pick ? <Feature item={pick} /> : null;
                }}
              </Read>
            );
          return (
            <>
              <Feature
                item={first.show}
                season={first.season}
                when={first.date}
              />
              {results.slice(1).map(({ show, season, date: d }) => (
                <Link
                  className="entry"
                  key={show.id + "-" + season}
                  id={"return" + show.id + season}
                  path={"/tv/" + show.id + "?season=" + season}
                >
                  {nameOf(show)} {tr("· Season")} {season} · {date(d)}
                </Link>
              ))}
              {partial && (
                <small>{tr("Some series could not be checked.")}</small>
              )}
            </>
          );
        }}
      </Read>
      {!catalog.popcornSession && <MixLink />}
      <Recommendations />
      {!catalog.popcornSession && <Recent />}
      <div className="row mt-8">
        <h2>{tr("Collections")}</h2>
        <StatusFilter
          status={status}
          set={(value) => {
            setStatus(value);
            updateParam("status", value);
          }}
        />
      </div>
      {shelves.map(([kind, list, label, extra], i) => {
        const params =
          "kind=" + kind + "&list=" + list + (extra ? "&" + extra : "");
        const title =
          label || (collections[kind] as Record<string, string>)[list];
        return (
          <Shelf
            status={status}
            key={params}
            params={params}
            label={title}
            eager={i < 2}
            dated={["cinema", "premieres", "digital", "upcoming"].includes(
              list,
            )}
          />
        );
      })}
    </>
  );
}
function Shelf({
  status,
  params,
  label,
  dated,
  eager,
}: {
  status: string;
  params: string;
  label: string;
  dated: boolean;
  eager: boolean;
}) {
  const { seen } = useActivity();
  const wrapper = useRef<HTMLElement>(null);
  const [visible, show] = useState(eager || Boolean(history.state?.y));
  const ref = useRef<HTMLDivElement>(null);
  const attach = useCallback(
    (el: HTMLDivElement | null) => {
      ref.current = el;
      if (el) el.scrollLeft = history.state?.shelves?.[params] || 0;
    },
    [params],
  );
  useEffect(() => {
    if (visible) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) show(true);
      },
      { rootMargin: "500px" },
    );
    observer.observe(wrapper.current!);
    return () => observer.disconnect();
  }, [visible]);
  const source = "browse?" + params;
  return (
    <section ref={wrapper} className="catalogue-shelf">
      <div className="row">
        <h2>{tr(label)}</h2>
        <div className="flex items-center">
          {[-1, 1].map((n) => (
            <button
              key={n}
              className="step"
              aria-label={
                (n === 1 ? tr("Next") + " " : tr("Previous") + " ") + label
              }
              onClick={() =>
                ref.current?.scrollBy(n * ref.current.clientWidth * 0.8, 0)
              }
            >
              {n === 1 ? <ChevronRight /> : <ChevronLeft />}
            </button>
          ))}
          <Link
            className="more"
            label={tr("See all") + " " + label}
            id={"all" + params}
            path={"/discover?" + params + (status ? "&status=" + status : "")}
            tab="Discover"
          >
            {tr("See all")} <ChevronRight size={16} />
          </Link>
        </div>
      </div>
      {visible && (
        <Read<Results> path={source}>
          {({ results }) => {
            const items = results.filter(
              (t) => !t.adult && matchesStatus(t, seen, status),
            );
            return items.length ? (
              <div className="shelf" data-name={params} ref={attach}>
                {items.map((t) => (
                  <Card
                    key={t.id}
                    prefix={params}
                    item={t}
                    caption={
                      dated
                        ? date(t.release_date || t.first_air_date)
                        : undefined
                    }
                  />
                ))}
              </div>
            ) : (
              <p>
                {status
                  ? tr("No matches on this page.")
                  : tr("No releases found.")}
              </p>
            );
          }}
        </Read>
      )}
    </section>
  );
}
function SearchPage({ searchTerm }: { searchTerm: string }) {
  const { seen } = useActivity();
  const [status, setStatus] = useState(() => statusOf(query()));
  const [localTerm, type] = useState(query().get("q") || "");
  const term = catalog.popcornSession ? searchTerm : localTerm;
  const [filter, set] = useState(query().get("filter") || "All");
  const searchField = (
    <label className="field">
      <Search />
      <input
        autoFocus={!history.state?.focus}
        id="query"
        type="search"
        maxLength={100}
        aria-label={tr("Search catalogue")}
        placeholder={
          german
            ? "Deutsche oder englische Titel, Besetzung, Regie…"
            : "Titles in English or German, cast, directors…"
        }
        value={term}
        onChange={(e) => {
          type(e.target.value);
          updateParam("q", e.target.value);
        }}
      />
    </label>
  );
  return (
    <>
      {catalog.popcornSession ? (
        <div className="search-scopes" role="navigation" aria-label={german ? "Suchen in" : "Search in"}>
          <a href={paths.search(term.trim())}>{german ? "Mediathek" : "Library"}</a>
          <span aria-current="page">Caramel</span>
        </div>
      ) : searchField}
      <Filters
        options={["All", "Movies", "TV", "People"]}
        value={filter}
        set={(v) => {
          set(v);
          updateParam("filter", v);
        }}
      />
      {filter !== "People" && (
        <StatusFilter
          status={status}
          set={(value) => {
            setStatus(value);
            updateParam("status", value);
          }}
        />
      )}
      {term.trim() && (
        <Read<Results>
          path={
            "search?bilingual=1&q=" +
            encodeURIComponent(term.trim()) +
            "&page=" +
            (Number(query().get("page")) || 1) +
            ({ Movies: "&kind=movie", TV: "&kind=tv", People: "&kind=person" }[
              filter
            ] || "")
          }
          delay={250}
        >
          {(data) => {
            const list = data.results
              .filter(
                (x) =>
                  !x.adult &&
                  (filter === "People" || matchesStatus(x, seen, status)),
              )
              .map((x) =>
                filter === "People"
                  ? { ...x, media_type: "person" as const }
                  : x,
              );
            return (
              <>
                {list.length ? (
                  <>
                    <Grid items={list} prefix="result" />
                    {list
                      .filter((x) => x.media_type === "person")
                      .map((x) => (
                        <Link
                          className="entry"
                          id={keyOf(x)}
                          key={x.id}
                          path={"/" + keyOf(x)}
                        >
                          <span className="search-photo">
                            <Still file={x.profile_path} portrait />
                          </span>
                          <span>
                            {nameOf(x)}
                            <small>{x.known_for_department}</small>
                          </span>
                        </Link>
                      ))}
                  </>
                ) : (
                  <p>{tr("No matches in these results.")}</p>
                )}
                <Pager last={Math.min(500, data.total_pages || 1)} />
              </>
            );
          }}
        </Read>
      )}
    </>
  );
}
function episodeName(show: Details, season: number, e: Episode) {
  return (
    nameOf(show) + " · S" + season + " E" + e.episode_number + " · " + e.name
  );
}
function BulkWatch({
  show,
  season,
  episodes,
}: {
  show: Details;
  season?: number;
  episodes?: Episode[];
}) {
  const { plays, busy, send } = useActivity();
  const [loading, set] = useState(false);
  const [error, report] = useState("");
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);
  const dialog = useRef<HTMLDialogElement>(null);
  const [pending, preview] = useState<{ target: string; name: string }[]>([]);
  const all = season === undefined;
  const label = all
    ? german
      ? "Serie als gesehen markieren"
      : "Mark show watched"
    : german
      ? "Staffel als gesehen markieren"
      : "Mark season watched";
  async function mark() {
    const c = new AbortController();
    controller.current = c;
    set(true);
    report("");
    try {
      const today = new Intl.DateTimeFormat("sv-SE", {
        timeZone: prefs.zone,
      }).format(new Date());
      const seen = new Set(plays.map((p) => p.target));
      const list = all
        ? (show.seasons || [])
            .filter(
              (s) =>
                s.season_number > 0 &&
                s.episode_count !== 0 &&
                (!s.air_date || s.air_date <= today),
            )
            .map((s) => s.season_number)
        : [season];
      const batch: { target: string; name: string }[] = [];
      for (const n of list) {
        let items = episodes;
        if (!items) {
          const r = await personalFetch(
            "tmdb/tv/" +
              show.id +
              "/season/" +
              n +
              "?" +
              new URLSearchParams(prefs),
            { signal: c.signal },
          );
          if (!r.ok) throw Error();
          items = (await r.json()).episodes as Episode[];
        }
        for (const e of items) {
          const target = "tv/" + show.id + "/" + n + "/" + e.episode_number;
          if (!seen.has(target) && e.air_date && e.air_date <= today) {
            batch.push({ target, name: episodeName(show, n, e) });
            seen.add(target);
          }
        }
      }
      if (c.signal.aborted) return;
      if (!batch.length) {
        report(
          german
            ? "Keine weiteren ausgestrahlten Folgen mit bekanntem Datum."
            : "No unwatched episodes with a confirmed air date through today.",
        );
        return;
      }
      preview(batch);
      dialog.current?.showModal();
    } catch {
      if (!c.signal.aborted) report(tr("Catalogue unavailable."));
    } finally {
      if (!c.signal.aborted) set(false);
    }
  }
  return (
    <>
      <button disabled={busy || loading} className="btn" onClick={mark}>
        <Eye size={16} />
        {loading ? tr("Loading…") : label}
      </button>
      <dialog className="request-modal" ref={dialog} aria-label={label}>
        <em>{tr("History")}</em>
        <h2>
          {nameOf(show)}
          {!all && " · " + tr("Season") + " " + season}
        </h2>
        <b>
          {german
            ? `${pending.length} bisher ungesehene Folgen als gesehen markieren?`
            : `Mark ${pending.length} unwatched episodes as watched?`}
        </b>
        <p>
          {german
            ? "Caramel trägt die Folgen mit dem heutigen Datum ein. Zukünftige Folgen und Folgen ohne Datum werden übersprungen."
            : "Caramel will log these episodes today. Future and undated episodes are skipped."}
        </p>
        {all && (
          <small>
            {german
              ? "Nur reguläre Staffeln, ohne Specials."
              : "Regular seasons only. Specials are excluded."}
          </small>
        )}
        <div className="actions">
          <button className="btn" onClick={() => dialog.current?.close()}>
            {tr("Cancel")}
          </button>
          <button
            className="btn primary"
            disabled={busy}
            onClick={() => {
              dialog.current?.close();
              send({
                path: "history/batch",
                method: "POST",
                body: {
                  nonce: actionId(),
                  poster: show.poster_path,
                  episodes: pending,
                },
              });
            }}
          >
            {tr("Mark watched")}
          </button>
        </div>
      </dialog>
      {error && <small role="status">{error}</small>}
    </>
  );
}
function Guide({ seasons, show }: { seasons: Season[]; show: Details }) {
  const id = show.id;
  const { plays } = useActivity();
  const watched = new Set(plays.map((p) => p.target));

  const available = seasons.filter((s) => s.season_number > 0);
  const [number, select] = useState(Number(query().get("season")));
  const requestedEpisode = Number(query().get("episode"));
  const jump = useCallback((el: HTMLElement | null) => {
    if (!el || history.state?.focus) return;
    el.focus({ preventScroll: true });
    el.scrollIntoView({ block: "center" });
  }, []);
  const chosen =
    seasons.find((s) => s.season_number === number && query().has("season")) ||
    available.find(
      (s) => s.season_number === show.last_episode_to_air?.season_number,
    ) ||
    available.filter((s) => s.episode_count !== 0).at(-1) ||
    available.at(-1) ||
    seasons[0];
  if (!chosen) return <p>{tr("No seasons listed.")}</p>;
  const prefix = "tv/" + id + "/" + chosen.season_number + "/";
  return (
    <section className="guide">
      <div className="row">
        <h2 tabIndex={-1} id="episodes">
          {tr("Episodes")}
        </h2>
        <label className="season-select">
          <span className="sr-only">{tr("Season")}</span>
          <select
            value={chosen.season_number}
            onChange={(e) => {
              updateParam("episode", "");
              updateParam("season", e.target.value);
              select(Number(e.target.value));
            }}
          >
            {seasons.map((s) => (
              <option key={s.season_number} value={s.season_number}>
                {s.name} · {date(s.air_date)}
              </option>
            ))}
          </select>
        </label>
      </div>
      <Read<{ episodes: Episode[] }>
        path={"tv/" + id + "/season/" + chosen.season_number}
      >
        {({ episodes }) => {
          const count = episodes.filter((e) =>
            watched.has(prefix + e.episode_number),
          ).length;
          return episodes.length ? (
            <>
              <div className="season-progress">
                <small>{progress(count, episodes.length)}</small>
                <progress
                  aria-label={tr("Season progress")}
                  max={episodes.length}
                  value={count}
                />
              </div>
              <div className="episode-actions">
                <BulkWatch
                  key={prefix}
                  show={show}
                  season={chosen.season_number}
                  episodes={episodes}
                />
                <RequestButton
                  key={"pack" + prefix}
                  kind="tv"
                  tmdbId={id}
                  title={nameOf(show)}
                  season={chosen.season_number}
                  episode={0}
                />
              </div>
              {episodes.map((e) => {
                const target = prefix + e.episode_number;
                const name = episodeName(show, chosen.season_number, e);
                return (
                  <article
                    className="episode-row"
                    tabIndex={-1}
                    key={target}
                    ref={
                      requestedEpisode === e.episode_number ? jump : undefined
                    }
                  >
                    {e.still_path && (
                      <div className="episode-still">
                        <Still file={e.still_path} />
                      </div>
                    )}
                    <div className="episode-copy">
                      <div className="episode-name">
                        <b>
                          {e.episode_number}. {e.name}
                        </b>{" "}
                        <small>
                          {date(e.air_date)}
                          {e.runtime ? " · " + e.runtime + " min" : ""}
                          {watched.has(target) && " " + tr("· Watched")}
                        </small>
                      </div>
                      <p>{e.overview || tr("No overview available.")}</p>
                      <div className="episode-actions">
                        <Watch
                          target={target}
                          name={name}
                          poster={show.poster_path}
                        />
                        <EpisodeSave target={target} name={name} />
                        <RequestButton
                          kind="tv"
                          tmdbId={id}
                          title={nameOf(show)}
                          season={chosen.season_number}
                          episode={e.episode_number}
                        />
                      </div>
                    </div>
                  </article>
                );
              })}
            </>
          ) : (
            <p>{tr("No episodes announced.")}</p>
          );
        }}
      </Read>
    </section>
  );
}
function PersonIntro({ person }: { person: Details }) {
  const [open, expand] = useState(false);
  const bio = person.biography || "";
  return (
    <div className="person-intro">
      <div className="portrait">
        <Still file={person.profile_path} portrait />
      </div>
      <div>
        {person.known_for_department && <em>{person.known_for_department}</em>}
        <h1>{nameOf(person)}</h1>
        {bio && (
          <p>
            {!open && bio.length > 360
              ? bio.slice(0, 360).replace(/\s+\S*$/, "") + "…"
              : bio}
          </p>
        )}
        {bio.length > 360 && (
          <button
            className="gold"
            aria-expanded={open}
            onClick={() => expand(!open)}
          >
            {open ? tr("Show less") : tr("Read biography")}
          </button>
        )}
      </div>
    </div>
  );
}
function Trailer({ item }: { item: Item }) {
  const title = keyOf(item);
  const [video, setVideo] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    personalFetch("tmdb/trailer/" + title + "?language=" + prefs.language, {
      signal: controller.signal,
    })
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (!controller.signal.aborted && /^[a-zA-Z0-9_-]{11}$/.test(data?.key ?? ""))
          setVideo(data.key);
      })
      .catch(() => {}); // The search link also works without catalogue data.
    return () => controller.abort();
  }, [title]);
  const query = [nameOf(item), yearOf(item), kindOf(item) === "tv" && (german ? "Serie" : "TV series"), "trailer", german && "deutsch"].filter(Boolean).join(" ");
  const href = video
    ? "https://www.youtube.com/watch?v=" + video
    : "https://www.youtube.com/results?search_query=" + encodeURIComponent(query);
  return (
    <a className="btn" href={href} target="_blank" rel="noopener noreferrer">
      <Play size={18} /> Trailer
    </a>
  );
}

function DetailPage({ path }: { path: string }) {
  const local = libraryPath(useLibraryMatch(path));
  return (
    <>
      <Back />
      <Read<Details> path={path}>
        {(t) => {
          if (path.startsWith("collection/") && !t.parts)
            return <p>{tr("Collection unavailable.")}</p>;
          if (t.parts)
            return (
              <>
                <h1>{nameOf(t)}</h1>
                <section>
                  <Grid items={t.parts} prefix="collection" />
                </section>
              </>
            );
          if (path.startsWith("person/") && !t.combined_credits)
            return (
              <>
                <h1>{nameOf(t)}</h1>
                <p>{tr("Credits unavailable.")}</p>
              </>
            );
          if (t.combined_credits)
            return (
              <>
                <PersonIntro person={t} />
                {Object.entries({
                  Directing: t.combined_credits.crew.filter(
                    (c) => c.job === "Director",
                  ),
                  Acting: t.combined_credits.cast,
                }).map(([label, credits]) =>
                  credits.length ? (
                    <section key={label}>
                      <h2>{tr(label)}</h2>
                      <Grid
                        items={credits.sort(
                          (a, b) =>
                            Number(yearOf(b) || 0) - Number(yearOf(a) || 0),
                        )}
                        prefix={label}
                      />
                    </section>
                  ) : null,
                )}
              </>
            );
          const series = kindOf(t) === "tv";
          const directors =
            t.credits?.crew.filter((p) => p.job === "Director") || [];
          const creators =
            series && t.created_by?.length ? t.created_by : directors;
          const credits = creators.map((p) => ({
            name: nameOf(p),
            key: "person/" + p.id,
            role: creators === directors ? tr("Directed by") : tr("Created by"),
          }));
          const cast = (t.credits?.cast || []).map((p) => ({
            name: nameOf(p),
            key: "person/" + p.id,
            role: p.character,
            photo: p.profile_path,
          }));
          const collection = t.belongs_to_collection;
          return (
            <TitleView
              title={nameOf(t)}
              series={series}
              year={yearOf(t)}
              length={t.runtime || t.episode_run_time?.[0]}
              seasons={t.seasons?.filter((s) => s.season_number > 0).length}
              genres={(t.genres || []).map((g) => ({
                name: g.name,
                path: g.id
                  ? "/discover?kind=" +
                    kindOf(t) +
                    "&list=popular&genre=" +
                    g.id
                  : undefined,
              }))}
              imdbId={catalog.popcornSession ? t.imdb_id || t.external_ids?.imdb_id : undefined}
              score={t.vote_average}
              votes={t.vote_count}
              overview={t.overview}
              poster={<Artwork item={t} />}
              backdrop={t.backdrop_path ? <Artwork item={t} wide /> : undefined}
              actions={
                <>
                  {local && (
                    <a className="btn primary" href={local}>
                      <Library size={18} /> {german ? "In Mediathek öffnen" : "Open in library"}
                    </a>
                  )}
                  <Save t={summary(t)} />
                  <Trailer key={keyOf(t)} item={t} />
                  {series ? (
                    <BulkWatch show={t} />
                  ) : !local && (
                    <RequestButton
                      kind="movie"
                      tmdbId={t.id}
                      title={nameOf(t)}
                    />
                  )}
                  <Watch
                    target={keyOf(t)}
                    name={nameOf(t)}
                    poster={t.poster_path}
                    series={series}
                  />
                </>
              }
              credits={credits}
              collection={
                collection
                  ? {
                      path: "/collection/" + collection.id,
                      name: nameOf(collection),
                    }
                  : undefined
              }
            >
              {t.seasons && <Guide show={t} seasons={t.seasons} />}
              <Cast people={cast} />
              {!!t.recommendations?.results.length && (
                <section>
                  <h2>{tr("Related titles")}</h2>
                  <Grid prefix="related" items={t.recommendations.results} />
                </section>
              )}
            </TitleView>
          );
        }}
      </Read>
    </>
  );
}
function Saved() {
  const { seen, ratings, episodeSaves, plays } = useActivity();
  const [filter, choose] = useState(query().get("filter") || "All");

  const { keys } = useContext(wishlist);
  const filtered = keys.filter(
    (k) =>
      filter === "All" ||
      (filter === "Movies" && k.startsWith("movie/")) ||
      (filter === "TV" && k.startsWith("tv/")) ||
      (filter === "Unwatched" && !seen.has(k)) ||
      (filter === "Seen" && seen.has(k)) ||
      (filter === "Rated" && ratings[k]),
  );
  const episodes = Object.entries(episodeSaves || {});
  const watched = new Set(plays.map((p) => p.target));
  const visible = episodes.filter(
    ([key]) =>
      filter === "All" ||
      filter === "TV" ||
      (filter === "Seen" && watched.has(key)) ||
      (filter === "Unwatched" && !watched.has(key)) ||
      (filter === "Rated" && ratings[key]),
  );
  if (!keys.length && !episodes.length)
    return <p>{tr("Nothing saved yet.")}</p>;
  return (
    <>
      <Filters
        options={["All", "Movies", "TV", "Seen", "Unwatched", "Rated"]}
        value={filter}
        set={(v) => {
          choose(v);
          updateParam("filter", v);
        }}
      />
      {visible.length > 0 && (
        <section className="saved-episodes">
          <h2>{tr("Episodes")}</h2>
          {visible.map(([key, name]) => (
            <div key={key} className="row">
              <Link path={playPath(key)}>{name}</Link>
              <EpisodeSave target={key} name={name} />
            </div>
          ))}
        </section>
      )}
      <Read<Record<string, Snapshot>> path="saved">
        {(snapshots) => (
          <div className="grid gap-5 posters">
            {!visible.length && filtered.length === 0 && (
              <p>{tr("No saved titles match this filter.")}</p>
            )}
            {filtered.map((key) => {
              const info = snapshots[key];
              const [kind, id] = key.split("/");
              if (!info)
                return (
                  <div key={key}>
                    <Link className="gold" path={"/" + key}>
                      {tr("Open")} {kind} #{id}
                    </Link>
                    <Save t={{ key, name: key }} />
                  </div>
                );
              return (
                <Card
                  key={key}
                  prefix="saved"
                  item={{
                    id: Number(id),
                    media_type: kind as Kind,
                    name: info.name,
                    poster_path: info.poster,
                    release_date: info.year,
                  }}
                />
              );
            })}
          </div>
        )}
      </Read>
    </>
  );
}
export function Live({ searchTerm }: { searchTerm: string }) {
  const path = routePath().slice(1) || "home";
  const screens: Record<string, ReactNode> = {
    home: <Home />,
    search: <SearchPage searchTerm={searchTerm} />,
    ...(catalog.popcornSession
      ? { journal: <Journal /> }
      : { saved: <Saved />, history: <Journal /> }),
    discover: <Browse />,
  };
  return (
    <>
      {!catalog.popcornSession && path !== "search" && path !== "home" && <GlobalSearch />}
      {path === "mix" ? (
        <MovieMixer />
      ) : path === "requests" ? (
        <Requests />
      ) : path === "taste" ? (
        <ForYou mode="taste" />
      ) : path === "for-you" ? (
        <Recommendations full />
      ) : path === "trakt" ? (
        <Trakt />
      ) : path === "settings" ? (
        <Preferences />
      ) : Object.hasOwn(screens, path) ? (
        <>
          <header className={path === "home" ? "home-header" : "row"}>
            <h1 className={path === "home" ? "sr-only" : undefined}>
              {path === "journal" ? (german ? "Wiedergabekalender" : "Viewing calendar")
                : catalog.popcornSession && path === "search" && searchTerm.trim() ? `“${searchTerm.trim()}”`
                : catalog.popcornSession && path === "discover" ? (german ? "Stöbern" : "Browse")
                : tr(path[0].toUpperCase() + path.slice(1))}
            </h1>
            {!catalog.popcornSession && <Account compact />}
            {!catalog.popcornSession && path === "home" && <GlobalSearch />}
            {path === "saved" && <RequestLink />}
          </header>
          {screens[path]}
        </>
      ) : (
        <div className="detail-page">
          <DetailPage path={path} />
        </div>
      )}
      <footer lang="en">
        <a href="https://www.themoviedb.org">
          <img width="92" src={appPath("/tmdb.svg")} alt="TMDB" />
        </a>
        This application uses TMDB and the TMDB APIs but is not endorsed,
        certified, or otherwise approved by TMDB.
      </footer>
    </>
  );
}
