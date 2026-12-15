import { LibraryLabel, useLibraryMatch } from "./LibraryMatch";
import { appPath, routePath } from "./paths";
import { tr, german } from "./language";
import {
  createContext,
  useContext,
  useState,
  useRef,
  useEffect,
  type ReactNode,
} from "react";
import {
  UserRound,
  Bookmark,
  ChevronLeft,
  ChevronRight,
  Eye,
  Star,
  Undo2,
  X,
  History,
} from "lucide-react";
import { actionId, catalog, personalFetch, posterUrl } from "./catalog";
import { Link, query, updateParam } from "./shared";

type Play = {
  local?: boolean;
  id: number;
  target: string;
  name: string;
  poster: string;
  watched: string;
};
type Data = {
  episodeSaves?: Record<string, string>;
  plays: Play[];
  ratings: Record<string, number>;
};
type Action = { path: string; method: string; body?: object };
type State = Data & {
  initialStatus?: string;
  seen: Set<string>;
  busy: boolean;
  send: (action: Action, undo?: Action) => void;
};
const activity = createContext<State>({
  plays: [],
  ratings: {},
  seen: new Set(),
  busy: false,
  send: () => {},
});
export function useActivity() {
  return useContext(activity);
}
const zone = () => localStorage.getItem("tmdb.zone") || "Europe/Berlin";
const dayFormat = new Intl.DateTimeFormat("sv-SE", {
  timeZone: zone(),
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
});
const day = (stamp: string) => dayFormat.format(new Date(stamp));
const pretty = (stamp: string) =>
  new Intl.DateTimeFormat(german ? "de-DE" : "en-GB", {
    timeZone: zone(),
    day: "numeric",
    month: "short",
    year: "numeric",
  }).format(new Date(stamp));
function changed() {
  sessionStorage.removeItem("lastSearch");
  sessionStorage.removeItem("lastDiscover");
  localStorage.setItem("caramel-profile-change", actionId());
  location.replace(appPath("/"));
}
export function Account({ compact = false }: { compact?: boolean }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [signup, mode] = useState(false),
    [error, report] = useState(""),
    [busy, lock] = useState(false);
  const profile = catalog.profile!;
  const guest = profile.id === "tmdb-demo";
  const displayName = guest && german ? "Gast" : profile.name;
  async function submit(action: string, form?: FormData) {
    lock(true);
    report("");
    try {
      if (catalog.popcornSession) {
        const res = await fetch("/api/auth/" + action, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: form ? JSON.stringify(Object.fromEntries(form)) : undefined,
        });
        if (!res.ok) {
          report(
            res.status === 401 || res.status === 403
              ? german
                ? "Popcorn-Anmeldung fehlgeschlagen."
                : "Popcorn sign-in failed."
              : tr("Could not reach Caramel. Try again."),
          );
          return;
        }
        // Cinnamon prefers a stored bearer token over its shared session cookie.
        localStorage.removeItem("popcornToken");
        if (catalog.loginRequired) {
          localStorage.setItem("caramel-profile-change", actionId());
          location.reload();
        } else changed();
        return;
      }
      const res = await personalFetch(action, {
        method: "POST",
        body: form ? JSON.stringify(Object.fromEntries(form)) : undefined,
      });
      if (!res.ok) {
        report(tr((await res.json()).error));
        return;
      }
      if (catalog.loginRequired) location.reload();
      else changed();
    } catch {
      report(tr("Could not reach Caramel. Try again."));
    } finally {
      lock(false);
    }
  }
  const credentials = (
    <form
      className="account-form"
      onSubmit={(e) => {
        e.preventDefault();
        submit(signup ? "register" : "login", new FormData(e.currentTarget));
      }}
    >
      <label>
        {tr("Account name")}
        <input
          name={catalog.popcornSession ? "username" : "name"}
          autoComplete="username"
          required
          minLength={catalog.popcornSession ? undefined : 2}
          maxLength={catalog.popcornSession ? undefined : 32}
        />
      </label>
      <label>
        {tr("Password")}
        <input
          type="password"
          autoComplete={signup ? "new-password" : "current-password"}
          name="password"
          required
          minLength={catalog.popcornSession ? undefined : 12}
        />
      </label>
      {signup && (
        <small>
          {tr("Use at least 12 characters. Accounts are local to this server.")}
        </small>
      )}
      <button className="btn primary" disabled={busy}>
        {signup ? tr("Create account") : tr("Sign in")}
      </button>
      {!catalog.loginRequired && (
        <button
          type="button"
          className="gold"
          disabled={busy}
          onClick={() => {
            mode(!signup);
            report("");
          }}
        >
          {signup
            ? tr("Already registered? Sign in")
            : tr("Create a local account")}
        </button>
      )}
    </form>
  );
  if (catalog.loginRequired)
    return (
      <div className="signin">
        <section>
          <h1>Caramel</h1>
          {catalog.popcornSession && (
            <p>
              {german
                ? "Mit deinem Popcorn-Konto anmelden"
                : "Sign in with your Popcorn account"}
            </p>
          )}
          {credentials}
          {error && <p role="alert">{error}</p>}
        </section>
      </div>
    );
  return (
    <>
      <button
        className={compact ? "btn profile-small" : "demo account"}
        aria-label={tr("Profile ·") + " " + displayName}
        onClick={() => {
          report("");
          dialog.current?.showModal();
        }}
      >
        <UserRound size={19} />
        {!compact && <span>{displayName}</span>}
      </button>
      <dialog
        aria-label={catalog.popcornSession ? "Popcorn" : tr("Local account")}
        ref={dialog}
        onClose={() => {
          dialog.current?.querySelector("form")?.reset();
          mode(false);
        }}
      >
        <div className="row">
          <h2>
            {guest
              ? signup
                ? tr("Create account")
                : tr("Sign in")
              : profile.name}
          </h2>
          <button
            aria-label={tr("Close")}
            onClick={() => dialog.current?.close()}
          >
            <X />
          </button>
        </div>
        {guest ? (
          <>
            <p>
              {tr(
                "Guest activity is shared on this server. Create a local account for your own Saved list, ratings and history. Guest items stay with Guest.",
              )}
            </p>
            {credentials}
          </>
        ) : (
          <>
            <p>
              {tr(
                "Your viewing history, ratings and saves are stored on this server.",
              )}
            </p>
            {catalog.popcornSession && (
              <a className="btn" href="/">
                Cinnamon
              </a>
            )}
            <a className="btn" href={appPath("/trakt")}>
              Trakt
            </a>
            <button
              className="btn"
              disabled={busy}
              onClick={() => submit("logout")}
            >
              {tr("Sign out")}
            </button>
          </>
        )}
        {error && <p role="alert">{error}</p>}
      </dialog>
    </>
  );
}
class ReadError extends Error {
  constructor(readonly status: number) {
    super();
  }
}

async function load(signal?: AbortSignal): Promise<Data> {
  const delays = [400, 1200];
  for (let attempt = 0; ; attempt++) {
    signal?.throwIfAborted();
    try {
      const res = await personalFetch("history", { signal });
      if (!res.ok) throw new ReadError(res.status);
      const data = await res.json();
      if (!Array.isArray(data?.plays) || !data.ratings) throw new Error();
      return data;
    } catch (error) {
      if (
        signal?.aborted ||
        attempt >= delays.length ||
        (error instanceof ReadError &&
          error.status < 500 &&
          error.status !== 408)
      )
        throw error;
      await new Promise((resolve) => setTimeout(resolve, delays[attempt]));
    }
  }
}

function readMessage(error: unknown) {
  const message = tr("Could not load your activity.");
  if (!(error instanceof ReadError)) return message;
  if (error.status === 401) return tr("Session expired. Reload to continue.");
  if (error.status === 409) return tr("Profile changed. Reload to continue.");
  return message + " (HTTP " + error.status + ")";
}

export function Personal({ children }: { children: ReactNode }) {
  const [loaded, set] = useState<Data>();
  const data = loaded ?? { plays: [], ratings: {} };
  const [busy, lock] = useState(true),
    [error, report] = useState(""),
    [undo, offer] = useState<Action>(),
    [retry, again] = useState<Action>();
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    load(signal)
      .then((d) => {
        if (!signal.aborted) set(d);
      })
      .catch((error) => {
        if (!signal.aborted) report(readMessage(error));
      })
      .finally(() => {
        if (!signal.aborted) lock(false);
      });
    function sync(e: StorageEvent) {
      if (
        e.key === "caramel-profile-change" ||
        (catalog.popcornSession && e.key === "popcornToken")
      ) {
        sessionStorage.removeItem("lastSearch");
        sessionStorage.removeItem("lastDiscover");
        location.replace(appPath("/"));
      }
    }
    function restore(e: PageTransitionEvent) {
      if (e.persisted) location.reload();
    }
    addEventListener("pageshow", restore);
    addEventListener("storage", sync);
    return () => {
      controller.abort();
      removeEventListener("pageshow", restore);
      removeEventListener("storage", sync);
    };
  }, []);
  useEffect(() => {
    if (!undo) return;
    const timer = setTimeout(() => offer(undefined), 6500);
    return () => clearTimeout(timer);
  }, [undo]);
  async function send(action: Action, reverse?: Action) {
    if (busy || !loaded) return;
    lock(true);
    report("");
    offer(undefined);
    again(undefined);
    try {
      const r = await personalFetch(action.path, {
        method: action.method,
        body: JSON.stringify(action.body),
      });
      if (!r.ok) {
        report(tr((await r.json()).error));
        return;
      }
      // A confirmed write must never be resubmitted because a refresh failed.
      try {
        set(await load());
      } catch (error) {
        report(readMessage(error));
        return;
      }
      if (
        action.path === "history/batch" &&
        action.body &&
        "nonce" in action.body
      ) {
        offer({ path: "history/batch/" + action.body.nonce, method: "DELETE" });
      } else if (action.path === "history") {
        const added = await r.json();
        offer({ path: "history/" + added.id, method: "DELETE" });
      } else offer(reverse);
    } catch {
      report(tr("Could not confirm your change."));
      again(action);
    } finally {
      lock(false);
    }
  }
  const seen = new Set(
    data.plays.map((p) => p.target.split("/").slice(0, 2).join("/")),
  );
  return (
    <activity.Provider
      value={{
        ...data,
        busy: busy || !loaded,
        send,
        seen,
        initialStatus: loaded ? undefined : error || tr("Loading…"),
      }}
    >
      {children}
      {error && (loaded || routePath() !== "/history") ? (
        <div className="toast" role="alert">
          {error}
          <button onClick={() => (retry ? send(retry) : location.reload())}>
            {retry ? tr("Retry") : tr("Reload")}
          </button>
        </div>
      ) : (
        undo && (
          <div className="toast" role="status">
            {undo.path === "ratings"
              ? tr("Rating updated")
              : tr("Watch logged")}
            <button onClick={() => send(undo)}>
              <Undo2 size={16} />
              {tr("Undo")}
            </button>
          </div>
        )
      )}
    </activity.Provider>
  );
}
function rate(target: string, score: number) {
  return { path: "ratings", method: "PUT", body: { target, score } };
}
export function Watch({
  target,
  name,
  poster,
  series = false,
}: {
  target: string;
  name: string;
  poster?: string;
  series?: boolean;
}) {
  const { plays, ratings, busy, send } = useActivity();
  const seen = plays.filter((p) => p.target === target);
  const score = ratings[target] || 0;
  return (
    <div className="watch">
      {!series && (
        <button
          disabled={busy}
          className="btn"
          onClick={() =>
            send({
              path: "history",
              method: "POST",
              body: { target, name, poster, nonce: actionId() },
            })
          }
        >
          <Eye size={18} />
          {seen.length ? tr("Log rewatch") : tr("Mark watched")}
        </button>
      )}
      <label className="rating">
        <Star size={16} />
        <select
          aria-label={tr("Your rating for") + " " + name}
          disabled={busy}
          value={score}
          onChange={(e) =>
            send(rate(target, +e.target.value), rate(target, score))
          }
        >
          <option value={0}>{score ? tr("Clear rating") : tr("Rate")}</option>
          {Array.from({ length: 10 }, (_, i) => (
            <option key={i} value={10 - i}>
              {10 - i}/10
            </option>
          ))}
        </select>
      </label>
      {!!seen.length && (
        <small className="basis-full">
          {seen.length === 1
            ? tr("Watched")
            : german
              ? seen.length + " Mal gesehen · Zuletzt am"
              : "Watched " + seen.length + " times · Last on"}{" "}
          {pretty(seen[0].watched)}
        </small>
      )}
    </div>
  );
}
function Poster({ file, target }: { file: string; target: string }) {
  const [failed, set] = useState(false);
  return (
    <div className="art">
      {!failed ? (
        <img
          alt=""
          loading="lazy"
          src={posterUrl(target, file)}
          onError={() => set(true)}
        />
      ) : (
        <History />
      )}
    </div>
  );
}
export function playPath(target: string) {
  const [kind, id, season, episode] = target.split("/");
  return (
    "/" +
    kind +
    "/" +
    id +
    (season ? "?season=" + season + "&episode=" + episode : "")
  );
}

type SeasonTitles = Map<number, string>;
const seasons = new Map<string, Promise<SeasonTitles>>();
function seasonTitles(id: string, season: string) {
  const language =
    localStorage.getItem("tmdb.language") === "de-DE" ? "de-DE" : "en-US";
  const path = "tmdb/tv/" + id + "/season/" + season + "?language=" + language;
  const cached = seasons.get(path);
  if (cached) return cached;
  const request = personalFetch(path)
    .then(async (response) => {
      if (!response.ok) throw Error();
      const data: { episodes: { episode_number: number; name: string }[] } =
        await response.json();
      return new Map(data.episodes.map((e) => [e.episode_number, e.name]));
    })
    .catch(() => {
      seasons.delete(path);
      return new Map<number, string>();
    });
  if (seasons.size >= 64) seasons.delete(seasons.keys().next().value!);
  seasons.set(path, request);
  return request;
}
function PlayTitle({ play }: { play: Play }) {
  const [, id, season, episode] = play.target.split("/");
  const label = useRef<HTMLSpanElement>(null);
  const [title, setTitle] = useState("");
  const marker = " · S" + season + " E" + episode + " · ";
  const [name, stored] = play.name.split(marker);
  useEffect(() => {
    if (!episode || stored || !label.current) return;
    let active = true;
    const observer = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting)) return;
        observer.disconnect();
        seasonTitles(id, season).then((titles) => {
          if (active) setTitle(titles.get(Number(episode)) || "");
        });
      },
      { rootMargin: "400px" },
    );
    observer.observe(label.current);
    return () => {
      active = false;
      observer.disconnect();
    };
  }, [id, season, episode, stored]);
  if (!episode) return <b>{play.name || play.target}</b>;
  const subtitle = stored || title;
  return (
    <>
      <b>{name || "TV #" + id}</b>
      <span ref={label} className="episode-label">
        <strong>
          S{season.padStart(2, "0")}E{episode.padStart(2, "0")}
        </strong>
        {subtitle && " · " + subtitle}
      </span>
    </>
  );
}
function RecentAvailability({ target }: { target: string }) {
  return useLibraryMatch(target) ? <LibraryLabel /> : null;
}

export function Recent() {
  const { plays } = useActivity();
  const seen = new Set<string>();
  const recent = plays
    .filter((p) => {
      const title = p.target.split("/").slice(0, 2).join("/");
      if (seen.has(title)) return false;
      seen.add(title);
      return true;
    })
    .slice(0, 5);
  if (!recent.length) return null;
  return (
    <section>
      <div className="row">
        <h2>{tr("Recently watched")}</h2>
        <Link path="/history" tab="History" className="more">
          {tr("History")} <ChevronRight size={16} />
        </Link>
      </div>
      <div className="shelf">
        {recent.map((p) => (
          <article className="card" key={p.id}>
            <Link path={playPath(p.target)} id={"recent" + p.id}>
              <Poster file={p.poster} target={p.target} />
              <PlayTitle play={p} />
              <small>{pretty(p.watched)}</small>
              <RecentAvailability target={p.target} />
            </Link>
          </article>
        ))}
      </div>
    </section>
  );
}
function MonthGrid({
  month,
  groups,
}: {
  month: string;
  groups: Record<string, Play[]>;
}) {
  const start = new Date(month + "-01T00:00:00Z");
  const offset = (start.getUTCDay() + 6) % 7;
  start.setUTCMonth(start.getUTCMonth() + 1, 0);
  return (
    <div className="calendar" aria-label={tr("Viewing days")}>
      {(german
        ? ["Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"]
        : ["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"]
      ).map((d) => (
        <small key={d}>{d}</small>
      ))}
      {Array.from({ length: start.getUTCDate() }, (_, i) => {
        const d = month + "-" + String(i + 1).padStart(2, "0");
        const style = i === 0 ? { gridColumnStart: offset + 1 } : undefined;
        return groups[d] ? (
          <button
            key={d}
            style={style}
            aria-label={
              d + " · " + groups[d].length + (german ? " Einträge" : " plays")
            }
            onClick={() => document.getElementById("day" + d)?.focus()}
          >
            {i + 1}
          </button>
        ) : (
          <span key={d} style={style}>
            {i + 1}
          </span>
        );
      })}
    </div>
  );
}
export function Journal() {
  const { plays, ratings, busy, send, initialStatus } = useActivity();
  const now = day(new Date().toISOString()).slice(0, 7);
  const requested = query().get("month") || "";
  const [month, select] = useState(
    /^\d{4}-(0[1-9]|1[0-2])$/.test(requested) ? requested : now,
  );
  const [confirm, ask] = useState<number>();
  if (initialStatus)
    return (
      <div className="row journal" role="status">
        <p>{initialStatus}</p>
        {initialStatus !== tr("Loading…") && (
          <button className="btn" onClick={() => location.reload()}>
            {tr("Reload")}
          </button>
        )}
      </div>
    );
  const cursor = new Date(month + "-01T00:00:00Z");
  const heading = cursor.toLocaleString(german ? "de-DE" : "en-GB", {
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  });
  function move(delta: number) {
    cursor.setUTCMonth(cursor.getUTCMonth() + delta);
    const next = cursor.toISOString().slice(0, 7);
    select(next);
    updateParam("month", next);
    ask(undefined);
  }
  const events = plays.filter((p) => day(p.watched).startsWith(month));
  const groups: Record<string, Play[]> = {};
  for (const event of events) (groups[day(event.watched)] ??= []).push(event);
  const first = new Map(plays.map((p) => [p.target, p.id]));
  const unique = new Set(events.map((p) => p.target)).size;
  return (
    <>
      <div className="row journal">
        <button aria-label={tr("Previous month")} onClick={() => move(-1)}>
          <ChevronLeft />
        </button>
        <h2>{heading}</h2>
        <button
          aria-label={tr("Next month")}
          disabled={month >= now}
          onClick={() => move(1)}
        >
          <ChevronRight />
        </button>
      </div>
      {events.length ? (
        <>
          <small>
            {german ? (
              <>
                {events.length} {events.length === 1 ? "Eintrag" : "Einträge"} ·{" "}
                {unique}{" "}
                {unique === 1
                  ? "Titel oder Folge"
                  : "verschiedene Titel und Folgen"}{" "}
                · {Object.keys(groups).length}{" "}
                {Object.keys(groups).length === 1 ? "Tag" : "Tage"}
              </>
            ) : (
              <>
                {" "}
                {events.length} {events.length === 1 ? "play" : "plays"} ·{" "}
                {unique} unique{" "}
                {unique === 1 ? "title or episode" : "titles or episodes"} ·{" "}
                {Object.keys(groups).length} viewing{" "}
                {Object.keys(groups).length === 1 ? "day" : "days"}
              </>
            )}
          </small>
          <MonthGrid month={month} groups={groups} />
          {Object.entries(groups).map(([d, items]) => (
            <section key={d}>
              <h2 tabIndex={-1} id={"day" + d}>
                {new Date(d + "T00:00:00Z").toLocaleDateString(
                  german ? "de-DE" : "en-GB",
                  {
                    weekday: "long",
                    day: "numeric",
                    month: "short",
                    timeZone: "UTC",
                  },
                )}
              </h2>
              {items!.map((p) => {
                const score = ratings[p.target];
                return (
                  <div key={p.id} className="play">
                    <Link
                      id={"play" + p.id}
                      className="entry"
                      path={playPath(p.target)}
                    >
                      <Poster file={p.poster} target={p.target} />
                      <div>
                        <PlayTitle play={p} />
                        <small>
                          {new Date(p.watched).toLocaleTimeString(
                            german ? "de-DE" : "en-GB",
                            {
                              timeZone: zone(),
                              hour: "2-digit",
                              minute: "2-digit",
                            },
                          )}
                          {first.get(p.target) !== p.id
                            ? " " + tr("· Rewatch")
                            : ""}
                          {score
                            ? " " + tr("· Your rating") + " " + score + "/10"
                            : ""}
                        </small>
                      </div>
                    </Link>
                    {p.local ? <small>Popcorn</small> : confirm === p.id ? (
                      <div className="flex gap-2">
                        <button
                          className="gold"
                          disabled={busy}
                          onClick={() => {
                            send({ path: "history/" + p.id, method: "DELETE" });
                            ask(undefined);
                          }}
                        >
                          {tr("Remove play")}
                        </button>
                        <button onClick={() => ask(undefined)}>
                          {tr("Cancel")}
                        </button>
                      </div>
                    ) : (
                      <button
                        aria-label={
                          tr("Remove play of") +
                          " " +
                          (p.name || p.target) +
                          (p.target.startsWith("tv/") &&
                          !p.name.includes(" · S")
                            ? " S" +
                              p.target.split("/")[2] +
                              " E" +
                              p.target.split("/")[3]
                            : "")
                        }
                        onClick={() => ask(p.id)}
                      >
                        <X size={18} />
                      </button>
                    )}
                  </div>
                );
              })}
            </section>
          ))}
        </>
      ) : (
        <p className="my-5">
          {busy
            ? tr("Loading…")
            : tr(
                "No watches this month. Mark a movie or episode watched to add it here.",
              )}
        </p>
      )}
    </>
  );
}

export function EpisodeSave({
  target,
  name,
}: {
  target: string;
  name: string;
}) {
  const { episodeSaves, busy, send } = useActivity();
  const saved = !!episodeSaves?.[target];
  const label = saved
    ? german
      ? "Folge entfernen"
      : "Remove episode"
    : german
      ? "Folge merken"
      : "Save episode";
  return (
    <button
      className="btn episode-save"
      disabled={busy}
      aria-pressed={saved}
      title={german ? "Lokale Merkliste in Caramel" : "Local Caramel watchlist"}
      onClick={() =>
        send({
          path: "episode-saves",
          method: "PUT",
          body: { target, name, saved: !saved },
        })
      }
    >
      <Bookmark size={16} fill={saved ? "currentColor" : "none"} />
      {label}
    </button>
  );
}
