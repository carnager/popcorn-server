import { html } from "../lib/html.js";
import { useResource } from "../lib/cache.js";
import { api } from "../lib/api.js";
import { playTrailer } from "../lib/play.js";
import { Icon } from "./icons.js";

export function Trailer({ item, kind = item.kind, local }) {
  const title = `${kind}/${item.tmdbId}`;
  const { data } = useResource(!local && /^(movie|tv)\/[1-9]\d{0,8}$/.test(title) ? {
    key: `trailer:${title}`,
    fetch: () => api(`/caramel/api/v1/tmdb/trailer/${title}`),
    maxAge: 600_000,
  } : null);
  const label = html`<${Icon} name="film" size=${18} /> Trailer`;
  if (local) return html`<button type="button" class="btn btn-ghost" onClick=${() => playTrailer(item)}>${label}</button>`;
  const query = [item.showTitle || item.title, item.year, kind === "tv" && "TV series", "trailer"].filter(Boolean).join(" ");
  const href = /^[a-zA-Z0-9_-]{11}$/.test(data?.key ?? "")
    ? `https://www.youtube.com/watch?v=${data.key}`
    : `https://www.youtube.com/results?search_query=${encodeURIComponent(query)}`;
  return html`<a class="btn btn-ghost" href=${href} target="_blank" rel="noopener noreferrer">${label}</a>`;
}
