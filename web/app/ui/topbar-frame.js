// Top navigation: brand, sections, search, user menu.
import { html, useState, useEffect, useRef, cx } from "../lib/html.js";
import { useResource } from "../lib/cache.js";
import { R } from "../lib/resources.js";
import { paths } from "../lib/paths.js";
import { api, setToken } from "../lib/api.js";
import { clearAll } from "../lib/cache.js";
import { Icon } from "./icons.js";

function Brand({ Link }) {
  return html`<${Link} href="/" class="brand" aria-label="Cinnamon home">
    <svg class="brand-mark" viewBox="0 0 48 48" aria-hidden="true"><path d="M39.3 35.1a18.5 18.5 0 1 1 0-22.2"/><path d="M34.5 30.8a12.5 12.5 0 1 1 0-13.6"/><path d="M29.8 26.6a6.4 6.4 0 1 1 0-5.2"/></svg>
    <span>Cinnamon</span>
  <//>`;
}

function UserMenu({ user, Link, onLogout }) {
  const [open, setOpen] = useState(false);
  const ref = useRef(null);
  useEffect(() => {
    if (!open) return undefined;
    const close = (e) => { if (!e.composedPath().includes(ref.current)) setOpen(false); };
    const esc = (e) => { if (e.key === "Escape") setOpen(false); };
    document.addEventListener("pointerdown", close);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("pointerdown", close);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);

  const logout = async () => {
    await api("/api/auth/logout", { method: "POST" }).catch(() => {});
    setToken("");
    clearAll();
    if (onLogout) onLogout();
    else location.href = "/";
  };

  const initial = (user?.displayName || user?.username || "?").slice(0, 1).toUpperCase();
  return html`<div class="usermenu" ref=${ref}>
    <button type="button" class="avatar" aria-label=${user?.displayName || user?.username || "Account"} aria-haspopup="menu" aria-expanded=${open} onClick=${() => setOpen(!open)}>
      ${user?.avatar ? html`<img src=${`/api/users/${user.id}/avatar?v=${encodeURIComponent(user.avatar)}`} alt="" />` : initial}
    </button>
    ${open && html`<div class="menu" role="menu">
      <div class="menu-head"><strong>${user?.displayName || user?.username}</strong><span>${user?.isAdmin ? "Admin" : "User"}</span></div>
      <${Link} role="menuitem" href=${paths.history()} onClick=${() => setOpen(false)}><${Icon} name="history" size=${18} /> Watch history<//>
      <${Link} role="menuitem" href=${paths.settings("playback")} onClick=${() => setOpen(false)}><${Icon} name="play" size=${18} /> Playback<//>
      <${Link} role="menuitem" href=${paths.settings()} onClick=${() => setOpen(false)}><${Icon} name="settings" size=${18} /> Settings<//>
      <button type="button" role="menuitem" onClick=${logout}><${Icon} name="logout" size=${18} /> Sign out</button>
    </div>`}
  </div>`;
}

export function TopBarFrame({ user, overlay = false, section, Link = "a", search, onLogout }) {
  const { data: libraries } = useResource(R.libraries());
  const sections = useRef(null);
  useEffect(() => {
    const nav = sections.current;
    const reveal = () => {
      const current = nav.querySelector('[aria-current="page"]');
      if (!current) return;
      const bounds = nav.getBoundingClientRect();
      const item = current.getBoundingClientRect();
      if (item.left < bounds.left) nav.scrollLeft += item.left - bounds.left;
      else if (item.right > bounds.right) nav.scrollLeft += item.right - bounds.right;
    };
    reveal();
    const observer = new ResizeObserver(reveal);
    observer.observe(nav);
    return () => observer.disconnect();
  }, [section, libraries, user?.caramel]);
  const [scrolled, setScrolled] = useState(false);
  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 8);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);
  const links = [
    { key: "home", label: "Home", href: "/" },
    ...(libraries || []).map((l) => ({ key: `library:${l.id}`, label: l.name, href: paths.library(l.id) })),
    { key: "discover", label: "Discover", href: paths.discover() },
    ...(user?.caramel ? [{ key: "caramel", label: "Caramel", href: "/caramel/", external: true }] : []),
    { key: "watchlist", label: "Watchlist", href: paths.watchlist() },
    ...(user?.isAdmin ? [{ key: "manage", label: "Studio", href: "/studio", external: true }] : []),
  ];
  return html`<header class=${cx("topbar", overlay && "is-overlay", scrolled && "is-scrolled")}>
    <${Brand} Link=${Link} />
    <nav ref=${sections} class="sections" aria-label="Sections">
      ${links.map((l) => html`<${l.external ? "a" : Link} key=${l.key} href=${l.href}
        class=${cx("section-link", section === l.key && "is-active")}
        aria-current=${section === l.key ? "page" : undefined}>${l.label}<//>`)}
    </nav>
    <div class="topbar-end">
      ${search}
      <${UserMenu} Link=${Link} user=${user} onLogout=${onLogout} />
    </div>
  </header>`;
}
