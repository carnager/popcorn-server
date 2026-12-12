import type { MissingCounts } from "./types";

export function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return "—";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let val = bytes;
  let u = 0;
  while (val >= 1024 && u < units.length - 1) {
    val /= 1024;
    u++;
  }
  return `${val.toFixed(val >= 100 || u === 0 ? 0 : 1)} ${units[u]}`;
}

export function resolutionTag(w?: number, h?: number): string {
  if (!w && !h) return "";
  if ((h || 0) >= 2000 || (w || 0) >= 3200) return "4K";
  if ((h || 0) >= 1000 || (w || 0) >= 1800) return "1080p";
  if ((h || 0) >= 700 || (w || 0) >= 1200) return "720p";
  return h ? `${h}p` : "";
}

export function countMissing(m?: MissingCounts): number {
  if (!m) return 0;
  return (
    (m.nfo || 0) +
    (m.poster || 0) +
    (m.fanart || 0) +
    (m.logo || 0) +
    (m.theme || 0) +
    (m.trailer || 0) +
    (m.actors || 0) +
    (m.seasons || 0) +
    (m.stills || 0)
  );
}

export const EXTRA_KINDS: Array<[keyof MissingCounts, string, string]> = [
  ["nfo", "NFO files", "NFO file"],
  ["theme", "Theme songs", "theme song"],
  ["trailer", "Trailers", "trailer"],
  ["poster", "Posters", "poster"],
  ["fanart", "Backdrops", "backdrop"],
  ["logo", "Logos", "logo"],
  ["seasons", "Season posters", "season poster"],
  ["stills", "Episode stills", "episode still"],
  ["actors", "Actor portraits", "actor portrait"],
];

export function formatMissingSummary(m?: MissingCounts): string {
  if (!m) return "";
  const parts: string[] = [];
  for (const [k, plural, singular] of EXTRA_KINDS) {
    const n = m[k] || 0;
    if (n > 0) parts.push(`${n.toLocaleString()} ${n === 1 ? singular : plural.toLowerCase()}`);
  }
  return parts.join(" · ");
}

export function cx(...cls: Array<string | false | null | undefined>): string {
  return cls.filter(Boolean).join(" ");
}

export function formatRelTime(iso?: string): string {
  if (!iso) return "";
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  const sec = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (sec < 60) return "just now";
  const min = Math.round(sec / 60);
  if (min < 60) return `${min}m ago`;
  const hr = Math.round(min / 60);
  if (hr < 24) return `${hr}h ago`;
  return `${Math.round(hr / 24)}d ago`;
}
