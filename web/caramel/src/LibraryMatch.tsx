import { useEffect, useState } from "react";
import { paths } from "../../app/lib/paths.js";
import { Library } from "lucide-react";
import { catalog } from "./catalog";
import { tr } from "./language";

type Kind = "movie" | "tv";
export type IMDbScore = { imdbRating?: number; imdbVotes?: number };
type LibraryMatch = IMDbScore & {
  libraryId: string;
  libraryItemId?: number;
  libraryTitle?: string;
};

export function libraryPath(match?: LibraryMatch) {
  if (!match?.libraryId) return;
  if (match.libraryItemId) return paths.item({ libraryId: match.libraryId, id: match.libraryItemId });
  if (match.libraryTitle) return paths.show(match.libraryId, match.libraryTitle);
}

type Listener = (match: LibraryMatch) => void;

// Several shelves can mount together. Share one lookup per kind and keep
// matches only for the lifetime of the cards, never across user sessions.
const pending = new Map<Kind, Map<number, Set<Listener>>>();

async function lookup(kind: Kind, batch: Map<number, Set<Listener>>) {
  pending.delete(kind);
  const ids = [...batch.keys()];
  for (let i = 0; i < ids.length; i += 500) {
    const chunk = ids.slice(i, i + 500);
    try {
      const response = await fetch("/api/caramel/library", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ kind, ids: chunk }),
      });
      if (!response.ok) continue;
      const matches = await response.json();
      for (const id of chunk) {
        if (matches[id]) batch.get(id)?.forEach((notify) => notify(matches[id]));
      }
    } catch {
      // The catalogue remains usable if the library is unavailable.
    }
  }
}

export function useLibraryMatch(target: string) {
  const [kind, rawId] = target.split("/");
  const id = Number(rawId);
  const [result, setResult] = useState<{ target: string; match: LibraryMatch }>();
  useEffect(() => {
    if (!catalog.popcornSession || (kind !== "movie" && kind !== "tv")) return;
    let batch = pending.get(kind);
    if (!batch) {
      batch = new Map();
      pending.set(kind, batch);
      setTimeout(lookup, 30, kind, batch);
    }
    const listeners = batch.get(id) ?? new Set<Listener>();
    batch.set(id, listeners);
    const notify: Listener = (match) => setResult({ target, match });
    listeners.add(notify);
    return () => {
      listeners.delete(notify);
      if (!listeners.size) batch.delete(id);
    };
  }, [kind, id, target]);
  return result?.target === target ? result.match : undefined;
}

export function LibraryLabel() {
  return (
    <span className="library-label">
      <Library size={14} aria-hidden="true" />
      {tr("In your library")}
    </span>
  );
}
