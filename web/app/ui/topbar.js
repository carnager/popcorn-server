import { html, useState, useEffect, useRef, cx } from "../lib/html.js";
import { Link, navigate, replaceQuery, useLocation } from "../lib/router.js";
import { paths } from "../lib/paths.js";
import { Icon } from "./icons.js";
import { TopBarFrame } from "./topbar-frame.js";

// Typing starts a search with one history entry; further keystrokes replace
// it, so Back leaves search in one step instead of one per letter.
function SearchBox() {
  const loc = useLocation();
  const onSearch = loc.parts[0] === "search";
  const [value, setValue] = useState(onSearch ? loc.query.get("q") || "" : "");
  const inputRef = useRef(null);
  const timer = useRef(0);

  useEffect(() => {
    if (!onSearch) setValue("");
  }, [onSearch]);

  useEffect(() => {
    const onKey = (e) => {
      const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || "");
      if (e.key === "/" && !typing) {
        e.preventDefault();
        inputRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const update = (text) => {
    setValue(text);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => {
      if (window.location.pathname.endsWith("/search")) replaceQuery({ q: text.trim() });
      else if (text.trim()) navigate(paths.search(text.trim()));
    }, 160);
  };

  return html`<label class=${cx("search", value && "has-value")}>
    <${Icon} name="search" size=${18} />
    <input ref=${inputRef} type="search" placeholder="Search" aria-label="Search the library" value=${value}
      onInput=${(e) => update(e.currentTarget.value)}
      onKeyDown=${(e) => { if (e.key === "Escape") { update(""); e.currentTarget.blur(); } }} />
    <kbd>/</kbd>
  </label>`;
}

export function TopBar({ user, overlay = false }) {
  const loc = useLocation();
  const section = loc.parts[0] === "library"
    ? `library:${loc.parts[1]}`
    : (loc.parts[0] || "home");
  return html`<${TopBarFrame} user=${user} overlay=${overlay} section=${section}
    Link=${Link} search=${html`<${SearchBox} />`} />`;
}
