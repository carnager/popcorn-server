import { catalog } from "./catalog";
import { appPath, routePath } from "./paths";
import { tr, german } from "./language";
import { createContext, useContext, type ReactNode } from "react";
import {
  House,
  Settings,
  Compass,
  Search,
  Bookmark,
  Check,
  History,
  ArrowLeft,
  ChevronLeft,
  ChevronRight,
} from "lucide-react";
const destinations = [
  ["Home", House],
  ["Discover", Compass],
  ["Search", Search],
  ["Saved", Bookmark],
  ["History", History],
  ["Settings", Settings],
] as const;
export type Snapshot = { name: string; year?: string; poster?: string };
const wishlist = createContext({
  keys: [] as string[],
  busy: false,
  toggle: (_key: string, _snapshot?: Snapshot) => {},
});
const url = () => routePath() + location.search;
const query = () => new URLSearchParams(location.search);
history.scrollRestoration = "manual";
const searchPath = () => sessionStorage.getItem("lastSearch") || "/search";
const currentTab = () =>
  history.state?.tab ??
  destinations.find(
    ([d]) => routePath() === "/" + d.toLowerCase(),
  )?.[0] ??
  "Home";
function remember() {
  if (routePath() === "/search")
    sessionStorage.setItem("lastSearch", url());
  if (routePath() === "/discover")
    sessionStorage.setItem("lastDiscover", url());
  const focused = document.activeElement;
  history.replaceState(
    {
      ...history.state,
      tab: currentTab(),
      y: scrollY,
      fullCast: !!document.querySelector(".people.expanded"),
      castX: document.querySelector(".people")?.scrollLeft,
      focus: focused?.id,
      shelves: Object.fromEntries(
        Array.from(
          document.querySelectorAll<HTMLElement>(".shelf[data-name]"),
          (el) => [el.dataset.name, el.scrollLeft],
        ),
      ),
      rows: Array.from(
        document.querySelectorAll(".shelf"),
        (e) => e.scrollLeft,
      ),
    },
    "",
    appPath(url()),
  );
}
function navigate(path: string, tab = currentTab()) {
  remember();
  history.pushState({ tab, from: url() }, "", appPath(path));
  window.dispatchEvent(new PopStateEvent("popstate"));
}
function Link({
  path,
  id,
  children,
  className = "",
  tab,
  label,
  current,
}: {
  path: string;
  id?: string;
  children: ReactNode;
  className?: string;
  tab?: string;
  label?: string;
  current?: boolean;
}) {
  return (
    <a
      href={appPath(path)}
      id={id}
      className={className}
      aria-label={label}
      aria-current={current ? "page" : undefined}
      onClick={(e) => {
        if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || e.button !== 0)
          return;
        e.preventDefault();
        e.currentTarget.focus({ preventScroll: true });
        if (!current) navigate(path, tab);
      }}
    >
      {children}
    </a>
  );
}
function Back() {
  return (
    <button
      className="back"
      onClick={() =>
        history.state?.from ? history.back() : navigate("/", "Home")
      }
    >
      <ArrowLeft size={18} />
      {history.state?.from ? tr("Back") : catalog.popcornSession ? "Caramel" : tr("Home")}
    </button>
  );
}
export function CoverMarks({
  target,
  watched,
  rating,
}: {
  target: string;
  watched: boolean;
  rating?: number;
}) {
  const saved = useContext(wishlist).keys.includes(target);
  return (
    <div className="marks">
      {watched ? (
        <span className="mark mark-seen" title={tr("Watched")}>
          <Check size={14} aria-hidden="true" />
        </span>
      ) : saved && (
        <span className="mark mark-watchlist" title={tr("Saved")}>
          <Bookmark size={13} fill="currentColor" aria-hidden="true" />
        </span>
      )}
      {!!rating && (
        <span className="mark mark-rating" title={tr("You rated")}>★ {rating}</span>
      )}
    </div>
  );
}

function Save({
  t,
  compact = false,
}: {
  t: { key: string; name: string; snapshot?: Snapshot };
  compact?: boolean;
}) {
  const { keys, busy, toggle } = useContext(wishlist),
    saved = keys.includes(t.key);
  const button = (
    <button
      aria-pressed={saved}
      aria-label={(saved ? tr("Remove") + " " : tr("Save") + " ") + t.name}
      disabled={busy}
      className={compact ? "pin quick" + (saved ? " is-active" : "") : "btn"}
      onClick={() => toggle(t.key, t.snapshot)}
    >
      <Bookmark size={compact ? 18 : 20} fill={saved ? "currentColor" : "none"} />
      {!compact && (catalog.popcornSession
        ? (german ? "Merkliste" : "Watchlist")
        : saved ? (german ? "Gemerkt" : "Saved") : tr("Save"))}
    </button>
  );
  return compact ? (
    <div className="cover-actions">
      <div className="card-actions">{button}</div>
    </div>
  ) : button;
}
function Filters({
  options,
  value,
  set,
}: {
  options: string[];
  value: string;
  set: (v: string) => void;
}) {
  return (
    <div className="actions filters">
      {options.map((o) => (
        <button key={o} aria-pressed={o === value} onClick={() => set(o)}>
          {tr(o)}
        </button>
      ))}
    </div>
  );
}
function updateParam(key: string, value: string) {
  const params = query();
  if (value === "") params.delete(key);
  else params.set(key, value);
  if (key === "q" || key === "filter" || key === "status")
    params.delete("page");
  history.replaceState(
    { ...history.state, y: 0, focus: null },
    "",
    location.pathname + (params.size ? "?" + params : ""),
  );
}
export {
  destinations,
  wishlist,
  Link,
  Back,
  Save,
  Filters,
  updateParam,
  navigate,
  searchPath,
  currentTab,
  query,
};

export function Pager({
  page = Number(query().get("page")) || 1,
  last,
}: {
  page?: number;
  last: number;
}) {
  if (last <= 1 && page === 1) return null;
  function link(n: number) {
    const params = query();
    params.set("page", String(n));
    return routePath() + "?" + params;
  }
  return (
    <div className="pagination">
      {page > 1 && (
        <Link
          id="previous"
          className="btn"
          path={link(page - 1)}
          label={tr("Previous page")}
        >
          <ChevronLeft size={18} />
          {tr("Prev")}
        </Link>
      )}
      <small>
        {tr("Page")} {page} {german ? "von" : "of"} {last}
      </small>
      {page < last && (
        <Link
          id="next"
          className="btn primary"
          path={link(page + 1)}
          label={tr("Next page")}
        >
          {tr("Next")}
          <ChevronRight size={18} />
        </Link>
      )}
    </div>
  );
}
