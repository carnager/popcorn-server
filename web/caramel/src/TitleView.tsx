import type { IMDbScore } from "./LibraryBadge";
import { appPath } from "./paths";
import { tr, german, locale } from "./language";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import {
  ChevronLeft,
  ChevronRight,
  Film,
  Tv,
  Star,
  Layers,
  UserRound,
} from "lucide-react";
import { Link } from "./shared";
import "./title.css";

export function Still({
  file,
  portrait = false,
}: {
  file?: string;
  portrait?: boolean;
}) {
  const [failed, fail] = useState(false);
  if (!file || failed || !/^\/[\w-]+\.(jpg|webp|png)$/.test(file))
    return portrait ? <UserRound size={32} /> : null;
  return (
    <img
      loading="lazy"
      alt=""
      src={appPath("/api/v1/tmdb/image/w500") + file}
      onError={() => fail(true)}
    />
  );
}
export type Credit = {
  key: string;
  name: string;
  role?: string;
  photo?: string;
  focus?: string;
};
type Props = {
  title: string;
  series: boolean;
  year?: number | string;
  length?: number;
  seasons?: number;
  genres: { name: string; path?: string }[];
  imdbId?: string;
  score?: number;
  votes?: number;
  overview?: string;
  poster: ReactNode;
  backdrop?: ReactNode;
  actions: ReactNode;
  credits: Credit[];
  collection?: { path: string; name: string };
  children?: ReactNode;
};
function duration(n: number) {
  return [n >= 60 ? Math.floor(n / 60) + "h" : "", n % 60 ? (n % 60) + "m" : ""]
    .filter(Boolean)
    .join(" ");
}
function Score({ label, value, votes }: { label: string; value: number; votes?: number }) {
  return (
    <div className="score">
      <Star fill="currentColor" size={17} />
      <b>{value.toLocaleString(locale, {
        minimumFractionDigits: 1,
        maximumFractionDigits: 1,
      })}/10</b>{" "}
      {label}
      {!!votes && <span>· {votes.toLocaleString(locale)} {german ? "Stimmen" : "votes"}</span>}
    </div>
  );
}

function IMDbRating({ id }: { id: string }) {
  const [score, setScore] = useState<IMDbScore>();
  useEffect(() => {
    const controller = new AbortController();
    fetch("/api/caramel/imdb/" + id, { signal: controller.signal })
      .then((response) => response.ok ? response.json() : undefined)
      .then(setScore)
      .catch(() => {}); // Ratings are optional, including when offline.
    return () => controller.abort();
  }, [id]);
  return score?.imdbRating ? (
    <Score label="IMDb" value={score.imdbRating} votes={score.imdbVotes} />
  ) : null;
}

export function TitleView({
  title,
  series,
  year,
  length,
  seasons,
  genres,
  imdbId,
  score,
  votes,
  overview,
  poster,
  backdrop,
  actions,
  credits,
  collection,
  children,
}: Props) {
  const Icon = series ? Tv : Film;
  return (
    <article className="title-view">
      <div className="cinema">
        <div className="scene" aria-hidden="true">
          {backdrop}
        </div>
        <div className="cover">{poster}</div>
        <div className="identity">
          <div className="facts">
            <span>
              <Icon size={16} />
              {series ? tr("Series") : tr("Movie")}
            </span>
            {year && <span>{year}</span>}
            {!!seasons && (
              <span>
                <button
                  className="jump"
                  onClick={() => document.getElementById("episodes")?.focus()}
                >
                  {seasons}{" "}
                  {german
                    ? seasons === 1
                      ? "Staffel"
                      : "Staffeln"
                    : seasons === 1
                      ? "season"
                      : "seasons"}
                </button>
              </span>
            )}
            {!!length && (
              <span>
                {duration(length)}
                {series ? (german ? " / Folge" : " / ep") : ""}
              </span>
            )}
          </div>
          <h1>{title}</h1>
          {imdbId && /^tt[0-9]{7,10}$/.test(imdbId) && (
            <IMDbRating key={imdbId} id={imdbId} />
          )}
          {!!votes && score != null && (
            <Score label="TMDB" value={score} votes={votes} />
          )}
        </div>
        {genres.length > 0 && (
          <div className="genre-links">
            {genres.map((g) =>
              g.path ? (
                <Link
                  key={g.name}
                  path={g.path}
                  tab="Discover"
                  id={"genre-" + g.name}
                >
                  {g.name}
                </Link>
              ) : (
                <span key={g.name}>{g.name}</span>
              ),
            )}
          </div>
        )}
        <div className="title-actions">{actions}</div>
      </div>
      <div className="story">
        {overview && (
          <div>
            <h2>{tr("Overview")}</h2>
            <p>{overview}</p>
          </div>
        )}
        {(credits.length > 0 || collection) && (
          <div className="byline">
            {credits.map((c) => (
              <div key={c.key}>
                <small>{c.role}</small>
                <Link path={"/" + c.key} id={c.focus || "by-" + c.key}>
                  {c.name}
                </Link>
              </div>
            ))}
            {collection && (
              <Link
                className="collection-link"
                id="collection"
                path={collection.path}
              >
                <Layers size={17} />
                {collection.name}
                <ChevronRight size={16} />
              </Link>
            )}
          </div>
        )}
      </div>
      {children}
    </article>
  );
}
export function Cast({ people }: { people: Credit[] }) {
  const rail = useRef<HTMLDivElement>(null);
  const [all, expand] = useState(Boolean(history.state?.fullCast));
  useLayoutEffect(() => {
    if (rail.current) rail.current.scrollLeft = history.state?.castX || 0;
  }, []);

  if (!people.length) return null;
  return (
    <section className="cast">
      <div className="row">
        <h2>{tr("Cast")}</h2>
        {people.length > 5 && (
          <div className="flex items-center">
            {!all &&
              [-1, 1].map((n) => (
                <button
                  className="step"
                  key={n}
                  aria-label={
                    n === 1
                      ? tr("Next cast members")
                      : tr("Previous cast members")
                  }
                  onClick={() =>
                    rail.current?.scrollBy(
                      n * rail.current.clientWidth * 0.85,
                      0,
                    )
                  }
                >
                  {n === 1 ? <ChevronRight /> : <ChevronLeft />}
                </button>
              ))}
            <button
              className="more"
              onClick={() => expand(!all)}
              aria-expanded={all}
            >
              {all ? tr("Show less") : tr("See all")}
            </button>
          </div>
        )}
      </div>
      <div className={"people" + (all ? " expanded" : "")} ref={rail}>
        {(all ? people : people.slice(0, 12)).map((c, i) => (
          <Link path={"/" + c.key} key={c.key + i} id={c.focus || "cast" + i}>
            <div className="portrait">
              <Still file={c.photo} portrait />
            </div>
            <b>{c.name}</b>
            <small>{c.role}</small>
          </Link>
        ))}
      </div>
    </section>
  );
}
