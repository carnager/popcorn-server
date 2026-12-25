import { appPath, routePath } from "./paths";
import { createPortal } from "react-dom";
import { Popcorn } from "./Popcorn";
import { tr, german, progress } from "./language";
import { Cast, TitleView } from "./TitleView";
import { Account, Personal } from "./Personal";
import { personalFetch } from "./catalog";
import {
  type Snapshot,
  destinations,
  wishlist,
  Link,
  Back,
  CoverMarks,
  Save,
  Filters,
  updateParam,
  navigate,
  searchPath,
  currentTab,
  query,
} from "./shared";
import { Live, Preferences } from "./Live";
import {
  useState,
  useLayoutEffect,
  useRef,
  useContext,
  type ReactNode,
} from "react";
import { catalog, type Title, type Person } from "./catalog";
import {
  Search,
  ChevronRight,
  ChevronLeft,
  Clapperboard,
  ArrowRight,
  Undo2,
  SkipForward,
  Star,
  CalendarDays,
  Compass,
  Inbox,
  Settings,
  Shuffle,
  Eye,
} from "lucide-react";

const titleFor = (key: string) => catalog.titles.find((t) => t.key === key)!;
const kind = (t: Title) => (t.seasons ? "TV" : tr("Movie"));
const watched = (t: Title) => catalog.history.some((e) => e.key === t.key);
function Art({ t }: { t: Title }) {
  const [failed, set] = useState(false);
  return (
    <div className={"art " + t.art}>
      {t.art && !failed ? (
        <img src={appPath("/" + t.art + ".webp")} alt="" onError={() => set(true)} />
      ) : (
        <strong>{t.name}</strong>
      )}
    </div>
  );
}
function Card({ t, prefix }: { t: Title; prefix: string }) {
  return (
    <article className="card">
      <Link id={prefix + t.key} path={"/" + t.key}>
        <Art t={t} />
        <CoverMarks target={t.key} watched={!t.seasons && watched(t)} />
        <b>{t.name}</b>
        <small>
          {t.year} · {t.release ? tr(t.release) : kind(t)}{" "}
          {watched(t) && (
            <span> · {t.seasons ? tr("Started") : tr("Watched")}</span>
          )}
        </small>
      </Link>
      <Save t={t} compact />
    </article>
  );
}
function Grid({ items, prefix = "grid" }: { items: Title[]; prefix?: string }) {
  return (
    <div className="grid gap-5 posters">
      {items.map((t) => (
        <Card key={t.key} t={t} prefix={prefix} />
      ))}
    </div>
  );
}
function Shelf({ items, name }: { items: Title[]; name: string }) {
  const ref = useRef<HTMLDivElement>(null);
  return (
    <section>
      <div className="row">
        <h2>{tr(name)}</h2>
        <div className="flex items-center">
          {items.length > 2 &&
            [-1, 1].map((n) => (
              <button
                key={n}
                className="step"
                aria-label={n === 1 ? tr("Next movies") : tr("Previous movies")}
                onClick={() =>
                  ref.current!.scrollBy(n * ref.current!.clientWidth * 0.8, 0)
                }
              >
                {n === 1 ? <ChevronRight /> : <ChevronLeft />}
              </button>
            ))}
          <Link
            className="more"
            path={"/search?filter=" + (name === "New movies" ? "Movies" : "TV")}
            tab="Search"
          >
            {tr("See all")} <ChevronRight size={16} />
          </Link>
        </div>
      </div>
      <div className="shelf" ref={ref}>
        {items.map((t) => (
          <Card t={t} key={t.key} prefix={name} />
        ))}
      </div>
    </section>
  );
}
function Home() {
  const t = titleFor("tv/1");
  return (
    <>
      <div className="hero">
        <Art t={t} />
        <div className="copy">
          <em>
            <i />
            {tr("Returning series")}
          </em>
          <h2>{t.name}</h2>
          <p>
            {tr("Season 2")} <span>·</span> {tr("New episode Dec 15")}
          </p>
          <p className="desc">
            {tr(
              "You’ve seen the season premiere. Catch up with Elias on the island before the next signal goes out.",
            )}
          </p>
          <div className="actions">
            <Link id="feature" className="btn primary" path="/tv/1">
              {tr("View series")} <ArrowRight size={18} />
            </Link>
            <Save t={t} />
          </div>
        </div>
      </div>
      <Shelf
        name="New movies"
        items={catalog.titles.filter((t) => t.release)}
      />
      <Shelf
        name="New series"
        items={catalog.titles.filter((t) => t.seasons && t.year === 2026)}
      />
      <section>
        <h2>{tr("This week")}</h2>
        {catalog.titles.flatMap(
          (t) =>
            t.seasons?.flatMap((s, i) =>
              s.map(([name, date], j) =>
                date >= "2026-12-14" && date <= "2026-12-20" ? (
                  <Link
                    className="entry"
                    key={t.key + date}
                    path={"/" + t.key + "?season=" + (i + 1)}
                  >
                    <CalendarDays />{" "}
                    {german
                      ? date.slice(-2) + ". Dez."
                      : "Dec " + date.slice(-2)}{" "}
                    · {t.name} · S{i + 1} E{j + 1} · {name}
                  </Link>
                ) : null,
              ),
            ) ?? [],
        )}
      </section>
    </>
  );
}
const normalize = (s: string) =>
  s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().trim();
function Find() {
  const [term, type] = useState(query().get("q") || ""),
    [filter, set] = useState(query().get("filter") || "All");
  const q = normalize(term);
  const match = (s: string) => normalize(s).includes(q);
  const rank = (a: Person, b: Person) =>
    Number(normalize(b.name) === q) - Number(normalize(a.name) === q);
  const titles = catalog.titles
    .filter(
      (t) =>
        (filter === "All" ||
          filter === kind(t) ||
          (filter === "Movies" && !t.seasons)) &&
        (match(t.name) || (t.original && match(t.original))),
    )
    .sort(rank);
  const people = catalog.people
    .filter(
      (p) => match(p.name) && ["All", "Actors", "Directors"].includes(filter),
    )
    .sort(rank);
  return (
    <>
      <label className="field">
        <Search />
        <input
          autoFocus={!history.state?.focus}
          id="query"
          type="search"
          aria-label={tr("Search catalogue")}
          placeholder={tr("Movies, series or people")}
          value={term}
          onChange={(e) => {
            type(e.target.value);
            updateParam("q", e.target.value);
          }}
        />
      </label>
      <Filters
        options={["All", "Movies", "TV", "Actors", "Directors"]}
        value={filter}
        set={(v) => {
          set(v);
          updateParam("filter", v);
        }}
      />
      {titles.length > 0 && <Grid items={titles} />}
      {people.length > 0 && (
        <section>
          <h2>{tr("People")}</h2>
          {people.map((p) => (
            <Link className="entry" key={p.key} id={p.key} path={"/" + p.key}>
              {p.name}
              <small>{tr("Actor · Director")}</small>
              <ChevronRight />
            </Link>
          ))}
        </section>
      )}
      {!titles.length && !people.length && (
        <p>{tr("No matches. Try a different name or filter.")}</p>
      )}
    </>
  );
}
function PersonPage({ p }: { p: Person }) {
  const id = Number(p.key.split("/")[1]);
  const [recent, set] = useState(true);
  return (
    <>
      <Back />
      <div className="row">
        <h1>{p.name}</h1>
        <button className="btn" onClick={() => set(!recent)}>
          {recent ? tr("Newest first") : tr("Oldest first")}
        </button>
      </div>
      {(["director", "actor"] as const).map((role) => (
        <section key={role}>
          <h2>{role === "director" ? tr("Directing") : tr("Acting")}</h2>
          <div className="grid gap-5 posters">
            {catalog.titles
              .filter((t) => t[role] === id)
              .sort((a, b) => (a.year - b.year) * (recent ? -1 : 1))
              .map((t) => (
                <div key={t.key}>
                  <Card t={t} prefix={role} />
                  <small>
                    {role === "actor"
                      ? tr("As") + " " + t.role
                      : tr("Director")}
                  </small>
                </div>
              ))}
          </div>
        </section>
      ))}
    </>
  );
}
function Guide({ t }: { t: Title }) {
  const seasons = t.seasons!;
  const n = Number(query().get("season"));
  const [season, set] = useState(seasons[n - 1] ? n : seasons.length);
  const episodes = seasons[season - 1];
  const [simulate, mode] = useState(false),
    [target, choose] = useState(""),
    [result, confirm] = useState("");
  const dialog = useRef<HTMLDialogElement>(null);
  function preview(ep: number) {
    choose(
      t.name +
        " " +
        tr("· Season") +
        " " +
        season +
        " · " +
        (ep
          ? tr("Episode") + " " + ep + " — " + episodes[ep - 1][0]
          : tr("Full season pack")),
    );
    dialog.current!.showModal();
  }
  return (
    <section>
      <h2 id="episodes" tabIndex={-1}>
        {tr("Episodes")}
      </h2>
      <Filters
        options={seasons.map((_, i) => tr("Season") + " " + (i + 1))}
        value={tr("Season") + " " + season}
        set={(s) => {
          const num = s.split(" ")[1];
          set(+num);
          updateParam("season", num);
          confirm("");
        }}
      />
      <p>{progress(episodes.filter((e) => e[2]).length, episodes.length)}</p>
      <label className="flex items-center gap-3 my-4">
        <input
          type="checkbox"
          checked={simulate}
          onChange={() => {
            mode(!simulate);
            confirm("");
          }}
        />
        {tr("Simulate Popcorn requests")}
      </label>
      {simulate && (
        <button className="btn" onClick={() => preview(0)}>
          {tr("Preview season pack")}
        </button>
      )}
      <p role="status">{result}</p>
      {episodes.map(([name, date, seen, owned], i) => (
        <div className="entry" key={name}>
          <div>
            <b>
              {i + 1}. {name}
            </b>
            <small>{date}</small>
          </div>
          <div className="ml-auto">
            <small>{seen ? tr("Watched") : tr("Unwatched")}</small>
            <small>{owned ? tr("Owned") : tr("Not owned")}</small>
          </div>
          {simulate && (
            <button className="btn" onClick={() => preview(i + 1)}>
              {tr("Preview E")}
              {i + 1}
            </button>
          )}
        </div>
      ))}
      <dialog ref={dialog}>
        <h2>{tr("Simulated Popcorn request")}</h2>
        <p>{target}</p>
        <p>{tr("Demo only. No request will be sent.")}</p>
        <div className="actions">
          <button className="btn" onClick={() => dialog.current!.close()}>
            {tr("Cancel")}
          </button>
          <button
            className="btn primary"
            onClick={() => {
              confirm(tr("Simulated request confirmed for") + " " + target);
              dialog.current!.close();
            }}
          >
            {tr("Confirm simulation")}
          </button>
        </div>
      </dialog>
    </section>
  );
}
function Details({ t, discover = false }: { t: Title; discover?: boolean }) {
  const person = (n: number) =>
    catalog.people.find((p) => p.key === "person/" + n)!;
  const events = catalog.history.filter((e) => e.key === t.key);
  if (discover)
    return (
      <div className="detail">
        <Art t={t} />
        <div>
          <em>{tr("For you")}</em>
          <h1>{t.name}</h1>
          <p>
            {t.year} · {kind(t)} · {t.genre} · {t.minutes} min
          </p>
          <p>{t.story}</p>
          <p className="gold">{t.reason}</p>
          <div className="actions">
            <Save t={t} />
            <Link id="details" className="btn primary" path={"/" + t.key}>
              {tr("Details")} <ArrowRight size={16} />
            </Link>
          </div>
        </div>
      </div>
    );
  return (
    <div className="detail-page">
      <Back />
      <TitleView
        title={t.name}
        series={!!t.seasons}
        year={t.year}
        length={t.minutes}
        seasons={t.seasons?.length}
        genres={[{ name: t.genre }]}
        overview={t.story}
        poster={<Art t={t} />}
        backdrop={t.art ? <Art t={t} /> : null}
        credits={[
          { ...person(t.director), role: tr("Directed by"), focus: "director" },
        ]}
        actions={
          <>
            <Save t={t} />
            {events.length > 0 && (
              <small>
                <Eye className="inline" size={18} /> {tr("Watched")}{" "}
                {events
                  .map((e) => (german ? e.day + ". Dez." : "Dec " + e.day))
                  .join(", ")}
                {events[0].rating &&
                  " " + tr("· Your rating") + " " + events[0].rating + "/10"}
              </small>
            )}
          </>
        }
      >
        {t.seasons && <Guide t={t} />}
        <Cast people={[{ ...person(t.actor), role: t.role, focus: "actor" }]} />
        <section>
          <h2>
            {tr("More from")} {person(t.director).name}
          </h2>
          <Grid
            items={catalog.titles.filter(
              (x) => x.director === t.director && x !== t,
            )}
          />
        </section>
      </TitleView>
    </div>
  );
}
function Discover() {
  const { keys } = useContext(wishlist);
  const [skip, set] = useState<string[]>(() =>
    JSON.parse(sessionStorage.skips || "[]"),
  );
  function change(next: string[]) {
    sessionStorage.skips = JSON.stringify(next);
    set(next);
  }
  const t = catalog.titles.find(
    (t) => t.reason && !skip.includes(t.key) && !keys.includes(t.key),
  );
  return (
    <>
      {t ? (
        <Details key={t.key} t={t} discover />
      ) : (
        <p>{tr("You’re all caught up.")}</p>
      )}
      <div className="actions">
        {t && (
          <button className="btn" onClick={() => change([...skip, t.key])}>
            <SkipForward size={18} />
            {tr("Skip")}
          </button>
        )}
        {skip.length > 0 && (
          <button className="btn" onClick={() => change(skip.slice(0, -1))}>
            <Undo2 size={18} />
            {tr("Undo skip")}
          </button>
        )}
      </div>
    </>
  );
}
function Journal() {
  return (
    <>
      <h2>{tr("December 2026")}</h2>
      {catalog.history.map((e, i) => {
        const t = titleFor(e.key);
        return (
          <Link
            key={e.day}
            id={"play" + i}
            className="entry"
            path={"/" + t.key}
          >
            <b>{german ? e.day + ". Dez." : "Dec " + e.day}</b>
            <Art t={t} />
            <div>
              {t.name}
              <small>
                {e.episode ||
                  (catalog.history.slice(i + 1).some((x) => x.key === e.key)
                    ? tr("Rewatch")
                    : t.year)}
              </small>
            </div>
            {e.rating && (
              <span className="gold flex items-center gap-1 ml-auto">
                <Star size={16} />
                {e.rating}/10
              </span>
            )}
          </Link>
        );
      })}
    </>
  );
}
function Screen() {
  const { keys } = useContext(wishlist);
  const path = routePath().slice(1),
    t = titleFor(path),
    p = catalog.people.find((p) => p.key === path);
  if (path === "settings") return <Preferences demo />;
  if (t) return <Details t={t} />;
  if (p) return <PersonPage p={p} />;
  const screens: Record<string, ReactNode> = {
    home: <Home />,
    discover: <Discover />,
    search: <Find />,
    saved: keys.length ? (
      <Grid items={keys.map(titleFor)} />
    ) : (
      <p>
        {tr("Nothing saved yet.")}{" "}
        <Link className="gold" path="/discover" tab="Discover">
          {tr("Explore suggestions")}
        </Link>
      </p>
    ),
    history: <Journal />,
  };
  const name = path || "home";
  return screens[name] ? (
    <>
      <header className={name === "home" ? "sr-only" : "row"}>
        <h1>{tr(name[0].toUpperCase() + name.slice(1))}</h1>
      </header>
      {screens[name]}
    </>
  ) : (
    <>
      <Back />
      {tr("Page not found")}
    </>
  );
}
function Sidebar() {
  return (
    <aside>
      <div className="brand">
        <Clapperboard />
        Caramel
      </div>
      <nav>
        {destinations.map(([d, Icon]) => (
          <Link
            key={d}
            tab={d}
            path={
              d === "Home"
                ? "/"
                : d === "Search"
                  ? searchPath()
                  : d === "Discover" &&
                      catalog.provider === "tmdb" &&
                      routePath() !== "/discover"
                    ? sessionStorage.getItem("lastDiscover") || "/discover"
                    : "/" + d.toLowerCase()
            }
            className={currentTab() === d ? "active" : ""}
          >
            <Icon size={21} />
            <span>{tr(d)}</span>
            {d === "Search" && <kbd aria-hidden="true">/</kbd>}
          </Link>
        ))}
      </nav>
      {catalog.profile ? (
        <Account />
      ) : (
        <div className="demo">
          <b>D</b>
          {tr("Demo profile")}
        </div>
      )}
    </aside>
  );
}

function CatalogueNavigation() {
  const path = routePath();
  const sections = [
    ["/", german ? "Highlights" : "Featured", Compass],
    ["/discover", german ? "Stöbern" : "Browse", Clapperboard],
    ["/mix", german ? "Film-Mixer" : "Movie mixer", Shuffle, "Mixer"],
    ["/requests", german ? "Meine Anfragen" : "My requests", Inbox, german ? "Anfragen" : "Requests"],
    ["/settings", tr("Settings"), Settings],
  ] as const;
  if (!sections.some(([url]) => url === path)) return null;
  return (
    <nav className="catalogue-tabs" aria-label="Caramel">
      {sections.map(([url, label, Icon, short]) => (
        <Link
          key={url}
          path={url === "/discover" && path !== url ? sessionStorage.getItem("lastDiscover") || url : url}
          current={path === url}
          label={label}
        >
          <Icon size={16} aria-hidden="true" />
          <span className={short ? "long-label" : undefined}>{label}</span>
          {short && <span className="short-label">{short}</span>}
        </Link>
      ))}
    </nav>
  );
}

function catalogueQuery() {
  return routePath() === "/search" ? query().get("q") || "" : "";
}

export function App({ initial }: { initial: string[] }) {
  const [term, setTerm] = useState(catalogueQuery);
  const [page, show] = useState(0),
    [keys, set] = useState(initial),
    [busy, lock] = useState(false),
    [error, report] = useState(false);
  useLayoutEffect(() => {
    function pop() {
      setTerm(catalogueQuery());
      show((n) => n + 1);
    }
    function shortcut(e: KeyboardEvent) {
      if (
        e.key === "/" &&
        !(e.target instanceof Element && e.target.matches("input, textarea, select, [contenteditable]")) &&
        !document.querySelector("dialog[open]")
      ) {
        e.preventDefault();
        if (catalog.popcornSession || routePath() === "/search")
          document.getElementById("query")?.focus();
        else if (catalog.provider === "tmdb")
          document.getElementById("global-query")?.focus();
        else navigate(searchPath(), "Search");
      }
    }
    addEventListener("popstate", pop);
    addEventListener("keydown", shortcut);
    return () => {
      removeEventListener("popstate", pop);
      removeEventListener("keydown", shortcut);
    };
  }, []);
  useLayoutEffect(() => {
    const state = history.state;
    if (catalog.popcornSession && routePath() === "/search" && !state?.focus) {
      document.getElementById("query")?.focus({ preventScroll: true });
    }
    document
      .querySelectorAll(".shelf")
      .forEach((el, i) => (el.scrollLeft = state?.rows?.[i] || 0));
    scrollTo(0, state?.y || 0);
    if (state?.focus)
      document.getElementById(state.focus)?.focus({ preventScroll: true });
    else if (routePath() !== "/search")
      document.querySelector("main")?.focus({ preventScroll: true });
  }, [page]);
  async function toggle(key: string, snapshot?: Snapshot) {
    const saved = keys.includes(key);
    lock(true);
    report(false);
    try {
      const r = await personalFetch("wishlist/" + key, {
        method: saved ? "DELETE" : "PUT",
        body: !saved && snapshot ? JSON.stringify(snapshot) : undefined,
      });
      if (!r.ok) throw Error();
      set(saved ? keys.filter((k) => k !== key) : [key, ...keys]);
    } catch {
      report(true);
    } finally {
      lock(false);
    }
  }
  return (
    <wishlist.Provider value={{ keys, busy, toggle }}>
      {catalog.popcornSession && createPortal(
        <label className={term ? "search has-value" : "search"}>
          <Search size={18} />
          <input
            id="query"
            type="search"
            maxLength={100}
            aria-label={tr("Search catalogue")}
            placeholder={tr("Search catalogue")}
            value={term}
            onChange={(event) => {
              const text = event.target.value;
              setTerm(text);
              if (routePath() === "/search") updateParam("q", text);
              else if (text.trim()) navigate("/search?q=" + encodeURIComponent(text), "Search");
            }}
            onKeyDown={(event) => {
              if (event.key === "Escape") {
                setTerm("");
                if (routePath() === "/search") updateParam("q", "");
                event.currentTarget.blur();
              }
            }}
          />
          <kbd aria-hidden="true">/</kbd>
        </label>,
        document.getElementById("popcorn-nav")!,
      )}
      {catalog.popcornSession ? <CatalogueNavigation /> : <Sidebar />}
      <main tabIndex={-1}>
        {error && <p role="alert">{tr("Couldn’t update Saved. Try again.")}</p>}
        {catalog.provider === "tmdb" ? (
          <Personal>
            <Popcorn settings={routePath() === "/popcorn"} />
            {routePath() !== "/popcorn" && <Live key={page} searchTerm={term} />}
          </Personal>
        ) : (
          <Screen key={page} />
        )}
      </main>
    </wishlist.Provider>
  );
}
