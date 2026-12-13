// Notices finished library scans (any client or popcorn-watch can start one)
// and refreshes what is on screen, without a reload.
import { api } from "./api.js";
import { invalidate } from "./cache.js";
import { loadUserState } from "./userstate.js";

const POLL_MS = 10_000;
const LIBRARY_DATA = ["lib:", "home", "genres:", "decades:", "alphabet:", "show:", "seasons:", "episodes:", "item:", "search:", "watchlist", "actor:"];
let timer = 0;
let active = false;
let last = "";

export function scanSignature(statuses) {
  return (statuses || [])
    .filter((s) => s?.finishedAt)
    .map((s) => [s.libraryId, s.finishedAt, s.status, s.mediaFound || 0, s.itemsImported || 0, s.errors || 0].join(":"))
    .sort()
    .join("|");
}

export const scanRunning = (statuses) => (statuses || []).some((s) => s?.status === "running");

export function refreshLibraryData() {
  for (const prefix of LIBRARY_DATA) invalidate(prefix);
  loadUserState({ force: true }).catch(() => {});
}

function scheduleNext() {
  clearTimeout(timer);
  timer = 0;
  if (!active || document.hidden) return;
  timer = setTimeout(poll, POLL_MS);
}

async function poll() {
  timer = 0;
  if (!active || document.hidden) return;
  try {
    const statuses = await api("/api/scan").catch(() => null);
    if (!active || !statuses || scanRunning(statuses)) return;
    const signature = scanSignature(statuses);
    if (!signature) return;
    if (last && signature !== last) refreshLibraryData();
    last = signature;
  } finally {
    scheduleNext();
  }
}

function onVisibilityChange() {
  if (!active) return;
  if (document.hidden) {
    clearTimeout(timer);
    timer = 0;
  } else if (!timer) {
    poll();
  }
}

export function startScanPolling() {
  if (active) return;
  active = true;
  document.addEventListener("visibilitychange", onVisibilityChange);
  poll();
}

export function stopScanPolling() {
  active = false;
  document.removeEventListener("visibilitychange", onVisibilityChange);
  clearTimeout(timer);
  timer = 0;
  last = "";
}
