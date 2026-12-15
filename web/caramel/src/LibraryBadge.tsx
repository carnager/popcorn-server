import { useEffect, useState } from "react";
import { Eye } from "lucide-react";
import { catalog } from "./catalog";
import { tr } from "./language";

type Kind = "movie" | "tv";
type Listener = () => void;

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
        if (matches[id]) batch.get(id)?.forEach((notify) => notify());
      }
    } catch {
      // The catalogue remains usable if the library is unavailable.
    }
  }
}

export function LibraryBadge({ target }: { target: string }) {
  const [kind, id] = target.split("/");
  if (!catalog.popcornSession || (kind !== "movie" && kind !== "tv")) return null;
  return <Match key={kind + "/" + id} kind={kind} id={Number(id)} />;
}

function Match({ kind, id }: { kind: Kind; id: number }) {
  const [present, setPresent] = useState(false);
  useEffect(() => {
    let batch = pending.get(kind);
    if (!batch) {
      batch = new Map();
      pending.set(kind, batch);
      setTimeout(lookup, 30, kind, batch);
    }
    const listeners = batch.get(id) ?? new Set<Listener>();
    batch.set(id, listeners);
    const notify = () => setPresent(true);
    listeners.add(notify);
    return () => {
      listeners.delete(notify);
      if (!listeners.size) batch.delete(id);
    };
  }, [kind, id]);

  const label = tr("In your library");
  return present ? (
    <span className="library-badge mark mark-seen" role="img" aria-label={label} title={label}>
      <Eye size={14} aria-hidden="true" />
    </span>
  ) : null;
}
