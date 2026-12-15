import type { Item } from "./Live";
import { german } from "./language";

export type Taste = {
  genres: Record<number, number>;
  hidden: Record<string, string>;
};
export type Genre = { id: number; name: string };
export type Media = "movie" | "tv";
type Source = { key: string; weight: number; reason: (name: string) => string };
export type Pick = { item: Item; reason: string; weight: number };
export const local = (en: string, de: string) => (german ? de : en);
export const titleKey = (target: string) =>
  target.split("/").slice(0, 2).join("/");
export const itemKey = (item: Item) => item.media_type + "/" + item.id;

// Sample several independent signals, so a long TV binge doesn't crowd out movies.
export function signals(
  plays: { target: string }[],
  ratings: Record<string, number>,
  saved: string[],
) {
  const counts = new Map<string, number>();
  const scores = new Map<string, number>();
  const seeds = new Map<string, Source>();
  for (const p of plays) {
    const key = titleKey(p.target);
    counts.set(key, (counts.get(key) || 0) + 1);
  }
  for (const [target, score] of Object.entries(ratings)) {
    const key = titleKey(target);
    scores.set(key, ratings[key] ?? Math.max(score, scores.get(key) || 0));
  }
  function add(key: string, weight: number, reason: Source["reason"]) {
    if ((scores.get(key) ?? 10) <= 5 || seeds.has(key)) return;
    seeds.set(key, { key, weight, reason });
  }
  for (const [key, score] of [...scores].sort((a, b) => b[1] - a[1])) {
    if (score >= 8 && seeds.size < 2)
      add(key, score * 3, (name) =>
        ratings[key]
          ? local(
              `You rated ${name} ${score}/10`,
              `Du hast ${name} mit ${score}/10 bewertet`,
            )
          : local(
              `You rated an episode of ${name} ${score}/10`,
              `Eine Folge von ${name} bekam von dir ${score}/10`,
            ),
      );
  }
  for (const [key, n] of counts) {
    if (n >= 2 && !seeds.has(key)) {
      add(
        key,
        21,
        key.startsWith("movie/")
          ? (name) =>
              local(`You rewatched ${name}`, `Du hast ${name} erneut gesehen`)
          : (name) => local(`You watched ${name}`, `Du hast ${name} gesehen`),
      );
      if (seeds.has(key)) break;
    }
  }
  for (const key of saved) {
    if (!seeds.has(key)) {
      add(key, 17, (name) =>
        local(`You saved ${name}`, `Du hast ${name} gemerkt`),
      );
      if (seeds.has(key)) break;
    }
  }
  for (const key of counts.keys()) {
    if (seeds.size >= 5) break;
    add(key, 12, (name) =>
      local(`You watched ${name}`, `Du hast ${name} gesehen`),
    );
  }
  return [...seeds.values()];
}

// Keep the strongest explanation for each title and reward independent matches.
export function rank(
  pool: Pick[],
  taste: Taste,
  names: Map<number, string>,
  exclude: Set<string>,
) {
  const candidates = new Map<string, Pick>();
  for (const pick of pool) {
    const { item } = pick,
      key = itemKey(item);
    const genres = item.genre_ids || [];
    if (
      !item.id ||
      item.adult ||
      exclude.has(key) ||
      taste.hidden[key] ||
      genres.some((id) => taste.genres[id] === -1)
    )
      continue;
    const matches = genres.filter((id) => taste.genres[id] === 1);
    const favorite = matches
      .map((id) => names.get(id))
      .filter(Boolean)
      .join(" · ");
    const reason = [favorite, pick.reason].filter(Boolean).join(" · ");
    const weight =
      pick.weight + matches.length * 32 + Math.min(item.vote_average || 0, 10);
    const prev = candidates.get(key);
    if (!prev || weight > prev.weight)
      candidates.set(key, { item, reason, weight: weight + (prev ? 3 : 0) });
    else prev.weight += 3;
  }
  const sorted = [...candidates.values()].sort((a, b) => b.weight - a.weight);
  const result: Pick[] = [];
  while (sorted.length) {
    const last = result.at(-1)?.item.media_type;
    const different =
      last && result.at(-2)?.item.media_type === last
        ? sorted.findIndex((p) => p.item.media_type !== last)
        : 0;
    result.push(sorted.splice(Math.max(0, different), 1)[0]);
  }
  return result;
}
