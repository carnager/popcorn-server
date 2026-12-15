import { useContext, useEffect, useRef, useState, type ReactNode } from "react";
import {
  ChevronLeft,
  ChevronRight,
  Heart,
  ThumbsDown,
  SlidersHorizontal,
} from "lucide-react";
import { catalog, personalFetch } from "./catalog";
import { tr, locale } from "./language";
import {
  Back,
  Link,
  wishlist,
  Filters,
  Pager,
  query,
  updateParam,
} from "./shared";
import { useActivity } from "./Personal";
import {
  rank,
  signals,
  itemKey,
  titleKey,
  local,
  type Genre,
  type Media,
  type Pick,
  type Taste,
} from "./picks";
import type { Item } from "./Live";

export const forYou = local("For you", "Für dich");
export const editTaste = local("Tune recommendations", "Empfehlungen anpassen");
const labels = local(
  "Favorite genres & dislikes",
  "Lieblingsgenres und Abneigungen",
);
type Genres = Record<Media, Genre[]>;
const kinds = ["movie", "tv"] as const;
const language =
  localStorage.getItem("tmdb.language") === "de-DE" ? "de-DE" : "en-US";
async function get<T>(path: string, signal: AbortSignal): Promise<T> {
  const res = await personalFetch(
    "tmdb/" + path + (path.includes("?") ? "&" : "?") + "language=" + language,
    { signal },
  );
  if (!res.ok) throw Error();
  return res.json();
}
export function ForYou({
  mode,
  matches,
  render,
}: {
  mode: "home" | "all" | "taste";
  matches?: (item: Item) => boolean;
  render?: (pick: Pick) => ReactNode;
}) {
  const { plays, ratings, busy } = useActivity();
  const { keys } = useContext(wishlist);
  const [taste, setTaste] = useState<Taste>();
  const [genres, setGenres] = useState<Genres>();
  const [pool, setPool] = useState<Pick[]>();
  const [saving, lock] = useState(false);
  const [error, report] = useState(false);
  const [undo, setUndo] = useState("");
  const [attempt, retry] = useState(0);
  const guest = catalog.profile?.id === "tmdb-demo";
  const editing = mode === "taste";
  const full = mode === "all";
  const options = ["All", "Movies", "TV"];
  const initial = query().get("filter") || "All";
  const [filter, choose] = useState(
    options.includes(initial) ? initial : "All",
  );
  const [sources, setSources] = useState<ReturnType<typeof signals>>();
  useEffect(() => {
    if (!guest && !editing && !busy && !sources)
      setSources(
        kinds.flatMap((kind) => {
          const matches = (target: string) => target.startsWith(kind + "/");
          return signals(
            plays.filter((p) => matches(p.target)),
            Object.fromEntries(
              Object.entries(ratings).filter(([key]) => matches(key)),
            ),
            keys.filter(matches),
          ).slice(0, 4);
        }),
      );
  }, [guest, editing, busy, sources, plays, ratings, keys]);
  useEffect(() => {
    if (guest) return;
    const c = new AbortController();
    const signal = c.signal;
    personalFetch("taste", { signal })
      .then(async (res) => {
        if (!res.ok) throw Error();
        const data = await res.json();
        if (!signal.aborted) setTaste(data);
      })
      .catch(() => {
        if (!signal.aborted) report(true);
      });
    Promise.all(
      kinds.map((kind) => get<{ genres: Genre[] }>("genres/" + kind, signal)),
    )
      .then(([movie, tv]) => {
        if (!signal.aborted)
          setGenres({ movie: movie.genres || [], tv: tv.genres || [] });
      })
      .catch(() => {
        if (!signal.aborted) report(true);
      });
    return () => c.abort();
  }, [attempt, guest]);
  const shelf = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!undo) return;
    const timer = setTimeout(() => setUndo(""), 7000);
    return () => clearTimeout(timer);
  }, [undo]);
  const affinity = taste?.genres;
  useEffect(() => {
    if (!genres || !sources || !affinity) return;
    const c = new AbortController();
    const signal = c.signal;
    const requests: Promise<Pick[]>[] = [];
    for (const kind of kinds) {
      const favorites = genres[kind]
        .filter((g) => affinity[g.id] === 1)
        .map((g) => g.id);
      const paths = [
        "popular",
        ...(favorites.length
          ? [
              "rated&favorites=" + favorites.join(","),
              "popular&favorites=" + favorites.join(","),
            ]
          : ["rated"]),
      ];
      for (const list of paths) {
        const reason = list.startsWith("rated")
          ? local("Top rated", "Bestbewertet")
          : local("Popular now", "Jetzt beliebt");
        requests.push(
          get<{ results: Item[] }>(
            "browse?kind=" + kind + "&list=" + list,
            signal,
          ).then((data) =>
            data.results.map((x) => ({
              item: { ...x, media_type: kind },
              reason,
              weight: 1,
            })),
          ),
        );
      }
    }
    for (const source of sources) {
      requests.push(
        get<Item & { recommendations?: { results: Item[] } }>(
          source.key,
          signal,
        ).then((data) =>
          (data.recommendations?.results || []).map((x) => ({
            item: { ...x, media_type: source.key.split("/")[0] as Media },
            weight: source.weight,
            reason: source.reason(data.title || data.name || source.key),
          })),
        ),
      );
    }
    Promise.allSettled(requests).then((results) => {
      if (signal.aborted) return;
      const lists = results.flatMap((r) =>
        r.status === "fulfilled" ? [r.value] : [],
      );
      if (!lists.length) report(true);
      setPool(lists.flat());
    });
    return () => c.abort();
  }, [affinity, genres, sources]);
  async function change(edit: object, hidden = "") {
    lock(true);
    try {
      const res = await personalFetch("taste", {
        method: "PUT",
        body: JSON.stringify(edit),
      });
      if (!res.ok) throw Error();
      const updated: Taste = await res.json();
      setTaste((old) =>
        old && !editing ? { ...old, hidden: updated.hidden } : updated,
      );
      setUndo(hidden);
    } catch {
      report(true);
    } finally {
      lock(false);
    }
  }
  if (guest)
    return mode === "home" ? null : (
      <>
        <Back />
        <p>
          {local(
            "Sign in to personalize recommendations.",
            "Melde dich für persönliche Empfehlungen an.",
          )}
        </p>
      </>
    );
  const names = new Map(
    [...(genres?.movie || []), ...(genres?.tv || [])].map((g) => [
      g.id,
      g.name,
    ]),
  );
  const exclude = new Set([
    ...keys,
    ...plays.map((p) => titleKey(p.target)),
    ...Object.keys(ratings).map(titleKey),
  ]);
  const selected =
    filter === "Movies" ? "movie" : filter === "TV" ? "tv" : null;
  const picks =
    pool && taste
      ? rank(
          matches
            ? pool.filter((p) => matches(p.item))
            : selected
              ? pool.filter((p) => p.item.media_type === selected)
              : pool,
          taste,
          names,
          exclude,
        )
      : [];
  const size = 12;
  const last = Math.max(1, Math.ceil(picks.length / size));
  const requested = Number(query().get("page"));
  const page =
    full && Number.isInteger(requested)
      ? Math.max(1, Math.min(last, requested))
      : 1;
  const start = (page - 1) * size;
  function restore(title: string) {
    return change({ title, hide: false });
  }
  return (
    <>
      {mode !== "home" && !matches && <Back />}
      <section className="picks">
        <div className="row">
          {matches ? (
            <small>
              {local(
                "Unseen picks based on your activity and preferences.",
                "Ungesehene Titel passend zu deinem Verlauf und deinen Vorlieben.",
              )}
            </small>
          ) : editing ? (
            <h1>{labels}</h1>
          ) : full ? (
            <h1>{forYou}</h1>
          ) : (
            <h2>{forYou}</h2>
          )}
          <div className="actions">
            {editing ? (
              <Link path="/for-you" className="btn primary">
                {forYou}
                <ChevronRight size={16} />
              </Link>
            ) : (
              <Link path="/taste" className="btn">
                <SlidersHorizontal size={16} />
                {editTaste}
              </Link>
            )}
            {mode === "home" && picks.length > 5 && (
              <div className="flex">
                {[-1, 1].map((n) => (
                  <button
                    key={n}
                    className="step"
                    aria-label={
                      (n === 1 ? tr("Next") : tr("Previous")) + " " + forYou
                    }
                    onClick={() =>
                      shelf.current?.scrollBy(
                        n * shelf.current.clientWidth * 0.8,
                        0,
                      )
                    }
                  >
                    {n === 1 ? <ChevronRight /> : <ChevronLeft />}
                  </button>
                ))}
              </div>
            )}
            {mode === "home" && (
              <Link
                path={
                  filter === "All" ? "/for-you" : "/for-you?filter=" + filter
                }
                className="more"
                label={tr("See all") + " " + forYou}
              >
                {tr("See all")}
                <ChevronRight size={16} />
              </Link>
            )}
          </div>
        </div>
        {!editing && !matches && (
          <Filters
            options={options}
            value={filter}
            set={(value) => {
              choose(value);
              updateParam("filter", value === "All" ? "" : value);
              if (shelf.current) shelf.current.scrollLeft = 0;
            }}
          />
        )}
        {error && (
          <div role="alert" className="actions">
            {local(
              "Could not update recommendations.",
              "Empfehlungen konnten nicht aktualisiert werden.",
            )}
            <button
              className="btn"
              onClick={() => {
                report(false);
                retry((i) => i + 1);
              }}
            >
              {tr("Retry")}
            </button>
          </div>
        )}
        {(!taste || !genres || (!editing && !pool)) && !error && (
          <p role="status">{tr("Loading…")}</p>
        )}
        {editing && taste && (
          <>
            <p>
              {local(
                "Heart a genre for more like it. Thumbs down excludes it from For you. Tap again to clear. Changes save automatically to this profile.",
                "Herz für mehr aus einem Genre, Daumen runter zum Ausblenden unter „Für dich“. Erneut tippen zum Zurücksetzen. Änderungen werden automatisch im Profil gespeichert.",
              )}
            </p>
            <div className="genre-taste">
              {[...names]
                .sort((a, b) => a[1].localeCompare(b[1], locale))
                .map(([id, name]) => (
                  <div className="row" key={id}>
                    <b>{name}</b>
                    <div className="flex">
                      {([1, -1] as const).map((value) => {
                        const Icon = value === 1 ? Heart : ThumbsDown;
                        const label =
                          (value === 1
                            ? local("Favorite", "Bevorzugen")
                            : local("Dislike", "Ausschließen")) +
                          " · " +
                          name;
                        const active = taste.genres[id] === value;
                        return (
                          <button
                            key={value}
                            title={label}
                            aria-label={label}
                            aria-pressed={active}
                            disabled={saving}
                            onClick={() =>
                              change({
                                genre: id,
                                affinity: active ? 0 : value,
                              })
                            }
                          >
                            <Icon
                              size={18}
                              fill={active ? "currentColor" : "none"}
                            />
                          </button>
                        );
                      })}
                    </div>
                  </div>
                ))}
            </div>
            {!!Object.keys(taste.hidden).length && (
              <>
                <h2>{local("Hidden titles", "Ausgeblendete Titel")}</h2>
                {Object.entries(taste.hidden).map(([key, name]) => (
                  <div key={key} className="row">
                    <Link path={"/" + key}>{name}</Link>
                    <button
                      className="btn"
                      disabled={saving}
                      onClick={() => restore(key)}
                    >
                      {local("Restore", "Einblenden")}
                    </button>
                  </div>
                ))}
              </>
            )}
          </>
        )}
        {!editing && pool && taste && (
          <>
            {!picks.length && !error && (
              <p>
                {matches
                  ? local(
                      "No picks match these filters. Try fewer filters or adjust your preferences.",
                      "Keine passenden Empfehlungen. Entferne Filter oder passe deine Vorlieben an.",
                    )
                  : local(
                      "No new matches. Try adjusting your genres.",
                      "Keine neuen Treffer. Passe deine Genres an.",
                    )}
              </p>
            )}
            <div
              className={full ? "grid gap-5 posters" : "shelf"}
              ref={shelf}
              data-name="for-you"
            >
              {picks.slice(start, full ? start + size : 10).map((p) => {
                const title = itemKey(p.item),
                  name = p.item.title || p.item.name || title;
                return (
                  <div key={title} className="pick">
                    {render?.(p)}
                    <button
                      disabled={saving}
                      className="dismiss"
                      aria-label={
                        local("Not interested", "Kein Interesse") + " · " + name
                      }
                      onClick={() => change({ title, name, hide: true }, title)}
                    >
                      <ThumbsDown size={14} />
                      {local("Not interested", "Kein Interesse")}
                    </button>
                  </div>
                );
              })}
            </div>
            {full && <Pager page={page} last={last} />}
            {undo && (
              <div role="status" className="toast">
                {local("Hidden", "Ausgeblendet")} · {taste.hidden[undo]}
                <button disabled={saving} onClick={() => restore(undo)}>
                  {tr("Undo")}
                </button>
              </div>
            )}
          </>
        )}
      </section>
    </>
  );
}
