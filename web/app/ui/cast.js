import { html, useState } from "../lib/html.js";
import { Link } from "../lib/router.js";
import { paths } from "../lib/paths.js";
import { Shelf } from "./shelf.js";

function initials(name) {
  const parts = String(name || "").trim().split(/\s+/).filter(Boolean);
  return ((parts[0]?.[0] || "?") + (parts.length > 1 ? parts[parts.length - 1][0] : "")).toUpperCase();
}

export function ActorPhoto({ name, src, class: className }) {
  const url = src || `/api/actors/image?name=${encodeURIComponent(name)}`;
  const [failedUrl, setFailedUrl] = useState(null);
  return html`<span class=${className} aria-hidden="true">
    ${failedUrl === url ? initials(name) : html`<img key=${url} src=${url} alt="" onError=${() => setFailedUrl(url)} />`}
  </span>`;
}

export function Cast({ actors }) {
  const people = (actors || []).filter((a) => a?.name).slice(0, 28);
  if (!people.length) return null;
  return html`<${Shelf} title="Cast" count=${people.length} class="shelf-cast">
    ${people.map((a) => html`<${Link} key=${a.name} class="person" href=${paths.actor(a.name)}>
      <${ActorPhoto} class="person-photo" name=${a.name} src=${a.thumb} />
      <strong>${a.name}</strong>${a.role && html`<span>${a.role}</span>`}
    <//>`)}
  <//>`;
}
