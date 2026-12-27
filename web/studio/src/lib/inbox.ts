import type { InboxState, InboxSummary, JobView } from "./types";
import { formatBytes } from "./format";

export function activeJob(inbox: InboxState | null, releaseId: string): JobView | undefined {
  return inbox?.jobs.find((j) => j.releaseId === releaseId && (j.status === "queued" || j.status === "running"));
}

/** Why the newest import of this release failed, if it did. Jobs come newest first. */
export function importError(inbox: InboxState | null, releaseId: string): string | undefined {
  const last = inbox?.jobs.find((j) => j.releaseId === releaseId);
  return last?.status === "failed" ? last.error || "unknown error" : undefined;
}

export function isShow(r: InboxSummary): boolean {
  return (r.match?.kind || r.kind) === "tv" || (!r.match && ["episode", "season", "series"].includes(r.kind));
}

/** Server stages in order, each with the share of the bar reached when it starts. */
const STAGES: Array<[prefix: string, label: string, from: number, to: number]> = [
  ["Checking video", "Checking the video", 10, 85],
  ["Checking", "Getting ready", 0, 3],
  ["Fetching metadata", "Getting title details", 3, 10],
  ["Extracting", "Unpacking", 10, 85],
  ["Moving", "Moving", 10, 85],
  ["Copying", "Copying", 10, 85],
  ["Writing metadata", "Saving artwork", 85, 94],
  ["Publishing", "Adding to your library", 94, 97],
  ["Updating library", "Adding to your library", 97, 100],
];

/** One label and one bar for the whole import, so it never restarts between stages. */
export function importProgress(j: JobView): { label: string; pct: number; final: boolean } {
  if (j.status === "queued") return { label: "Waiting to start", pct: 0, final: false };
  const raw = j.stage || "";
  const stage = STAGES.find(([prefix]) => raw.startsWith(prefix));
  if (!stage) return { label: "Importing", pct: 0, final: false };
  const [prefix, text, from, to] = stage;
  const part = raw.match(/\((\d+) of (\d+)\)/);
  const [file, files] = part ? [Number(part[1]), Number(part[2])] : [1, 1];
  const within = prefix === "Checking video" ? 1 : j.total ? Math.min(1, (j.done || 0) / j.total) : 0;
  const perFile = from === 10;
  const pct = perFile ? from + ((to - from) * (file - 1 + within)) / files : from;
  let label = text;
  if (part) label += ` file ${file} of ${files}`;
  if (j.total) label += ` · ${j.done ? formatBytes(j.done) : "0"} of ${formatBytes(j.total)}`;
  return { label, pct: Math.round(pct), final: from >= 94 };
}

const languageNames = new Intl.DisplayNames(["en"], { type: "language" });

function languageName(code?: string): string {
  if (!code || code === "und") return "Unknown";
  try {
    return languageNames.of(code) || code.toUpperCase();
  } catch {
    return code.toUpperCase();
  }
}

/** Track languages once each, in track order. */
export function trackLanguages(tracks?: Array<{ language?: string }>): string {
  return [...new Set((tracks || []).map((t) => languageName(t.language)))].join(", ");
}

export function formatRuntime(minutes?: number): string {
  if (!minutes) return "";
  const h = Math.floor(minutes / 60);
  return [h ? `${h}h` : "", minutes % 60 ? `${minutes % 60}m` : ""].filter(Boolean).join(" ");
}
