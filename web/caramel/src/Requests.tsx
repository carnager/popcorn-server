import { useEffect, useRef, useState } from "react";
import { Inbox, Send, X, RefreshCw } from "lucide-react";
import { catalog, personalFetch } from "./catalog";
import { tr, german } from "./language";
import { Back, Link } from "./shared";

const l = (en: string, de: string) => (german ? de : en);
const inbox = l("My requests", "Meine Anfragen");
const messages: Record<string, string> = {
  signin: l(
    "Sign in to Caramel to request titles.",
    "Melde dich für Anfragen bei Caramel an.",
  ),
  connect: l(
    "Connect your Popcorn account first.",
    "Verbinde zuerst dein Popcorn-Konto.",
  ),
  disabled: l("Popcorn is not configured.", "Popcorn ist nicht eingerichtet."),
  offline: l(
    "Cannot reach Popcorn. Try again later.",
    "Popcorn ist nicht erreichbar. Versuche es später erneut.",
  ),
  busy: l("The search service is busy.", "Der Suchdienst ist ausgelastet."),
  conflict: l(
    "Another request is active for this show.",
    "Für diese Serie läuft bereits eine andere Anfrage.",
  ),
  expired: l(
    "This check expired. Check again before requesting.",
    "Prüfung abgelaufen. Bitte erneut prüfen.",
  ),
  unsupported: l(
    "Popcorn cannot process this selection.",
    "Popcorn unterstützt diese Auswahl nicht.",
  ),
  unreachable: l(
    "The search service is unavailable.",
    "Der Suchdienst ist nicht erreichbar.",
  ),
  uncertain: l(
    "Delivery is uncertain. Check your requests before trying again.",
    "Versand unklar. Prüfe vor einem neuen Versuch deine Anfragen.",
  ),
  available: l("Matching release found", "Passende Veröffentlichung gefunden"),
  missing: l(
    "No release yet. You can request it for later.",
    "Noch keine Veröffentlichung. Du kannst sie für später anfragen.",
  ),
  filtered: l(
    "No release meets the filters. You can request it for later.",
    "Keine passende Veröffentlichung. Du kannst sie für später anfragen.",
  ),
};
const statuses: Record<string, string> = {
  pending: l("Awaiting approval", "Wartet auf Freigabe"),
  upcoming: l("Upcoming", "Demnächst"),
  approved: l("Approved", "Freigegeben"),
  searching: l("Searching", "Suche läuft"),
  downloading: l("Downloading", "Download läuft"),
  copying: l("Copying", "Wird kopiert"),
  importing: l("Importing", "Wird importiert"),
  available: l("Available", "Verfügbar"),
  declined: l("Declined", "Abgelehnt"),
  failed: l("Failed", "Fehlgeschlagen"),
};
type Target = {
  kind: "movie" | "tv";
  tmdbId: number;
  title: string;
  season?: number;
  episode?: number;
};
type Result = {
  state?: string;
  quality?: string;
  autoApprove?: boolean;
  retryAfter?: number;
  receipt?: string;
  status?: string;
  existing?: boolean;
  partial?: boolean;
};
type Entry = Omit<Target, "season"> & { seasons?: number[]; status: string };
function coverage(season?: number, episode?: number) {
  return season === undefined
    ? ""
    : episode
      ? " · S" + season + "E" + episode
      : " · " + tr("Season") + " " + season + " " + l("(pack)", "(Paket)");
}
export function RequestLink() {
  return (
    <Link className="btn request-link" path="/requests">
      <Inbox size={18} />
      {inbox}
    </Link>
  );
}
function Issue({ code }: { code: string }) {
  return (
    <>
      <p role="alert">{messages[code] || messages.offline}</p>
      {code === "connect" && (
        <Link className="gold" path="/popcorn">
          Popcorn
        </Link>
      )}
      {code === "signin" && (
        <Link className="gold" path="/settings">
          {tr("Settings")}
        </Link>
      )}
    </>
  );
}
function SearchCooldown({
  seconds,
  retry,
}: {
  seconds: number;
  retry: () => void;
}) {
  const [until] = useState(() => Date.now() + seconds * 1000);
  const [left, update] = useState(seconds);
  useEffect(() => {
    const timer = window.setInterval(() => {
      const remaining = Math.max(0, Math.ceil((until - Date.now()) / 1000));
      update(remaining);
      if (!remaining) window.clearInterval(timer);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [until]);
  if (!left)
    return (
      <button className="gold" onClick={retry}>
        <RefreshCw size={16} />
        {l("Check again", "Erneut prüfen")}
      </button>
    );
  const minutes = Math.floor(left / 60);
  return (
    <small className="mt-2 tabular-nums">
      {l("Search again in ", "Nächste Suche in ")}
      {minutes > 0 && minutes + l(" min ", " Min. ")}
      {(left % 60) + l(" sec", " Sek.")}
    </small>
  );
}

export function RequestButton(target: Target) {
  const dialog = useRef<HTMLDialogElement>(null);
  const active = useRef<AbortController | null>(null);
  const [result, set] = useState<Result>({});
  const [pending, wait] = useState("");
  const [error, report] = useState("");
  useEffect(() => () => active.current?.abort(), []);
  const season = target.season;
  if (season === 0) return null;
  const label =
    target.kind === "movie"
      ? l("Check & request", "Prüfen & anfragen")
      : target.episode
        ? l("Request episode", "Folge anfragen")
        : l("Request season pack", "Staffelpaket anfragen");
  async function run(receipt?: string) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    wait(
      receipt
        ? l("Sending…", "Wird gesendet…")
        : l("Checking availability…", "Verfügbarkeit wird geprüft…"),
    );
    report("");
    set({});
    try {
      const r = await personalFetch(
        "popcorn/requests" + (receipt ? "" : "/check"),
        {
          method: "POST",
          body: JSON.stringify(receipt ? { receipt } : target),
          signal: controller.signal,
        },
      );
      const data = await r.json();
      if (controller.signal.aborted) return;
      if (!r.ok) report(data.error || "offline");
      else set(data);
    } catch {
      if (!controller.signal.aborted) report(receipt ? "uncertain" : "offline");
    } finally {
      if (active.current === controller) {
        active.current = null;
        wait("");
      }
    }
  }
  return (
    <>
      <button
        className="btn request-action"
        onClick={() => {
          dialog.current?.showModal();
          void run();
        }}
      >
        <Send size={16} />
        {label}
      </button>
      <dialog
        className="request-modal"
        ref={dialog}
        aria-label={label}
        onClose={() => {
          active.current?.abort();
          active.current = null;
          set({});
        }}
      >
        <div className="row">
          <em>{catalog.popcornSession ? l("Request", "Anfrage") : "Popcorn"}</em>
          <button
            aria-label={tr("Close")}
            onClick={() => dialog.current?.close()}
          >
            <X size={20} />
          </button>
        </div>
        <h2>
          {target.title}
          {coverage(season, target.episode)}
        </h2>
        <div role="status">
          {pending}
          {error && <Issue code={error} />}
          {result.state && (
            <>
              <b>
                {result.state === "busy" && result.retryAfter
                  ? l(
                      "Search limit reached. Availability is unknown.",
                      "Suchlimit erreicht. Verfügbarkeit unbekannt.",
                    )
                  : messages[result.state] || messages.unsupported}
                {result.quality ? " · " + result.quality : ""}
              </b>
              {result.partial && result.state !== "busy" && (
                <small>
                  {l("Partial results", "Unvollständige Ergebnisse")}
                </small>
              )}
            </>
          )}
          {result.status && (
            <>
              <b>
                {result.existing
                  ? l("Already requested", "Bereits angefragt")
                  : l("Request sent", "Anfrage gesendet")}
              </b>
              <p>{statuses[result.status] || result.status}</p>
            </>
          )}
        </div>
        {!!result.retryAfter && (
          <SearchCooldown seconds={result.retryAfter} retry={() => run()} />
        )}
        {result.receipt && (
          <p>
            {result.autoApprove
              ? l(
                  "Automatic approval. Acquisition may start immediately.",
                  "Automatische Freigabe. Der Download kann sofort starten.",
                )
              : l(
                  "An administrator must approve this request.",
                  "Diese Anfrage muss freigegeben werden.",
                )}
          </p>
        )}
        <div className="actions">
          {result.receipt ? (
            <>
              <button className="btn" onClick={() => dialog.current?.close()}>
                {tr("Cancel")}
              </button>
              <button
                className="btn primary"
                onClick={() => run(result.receipt)}
              >
                {result.state === "available"
                  ? l("Confirm request", "Anfrage bestätigen")
                  : result.state === "busy"
                    ? l("Request anyway", "Trotzdem anfragen")
                    : l("Request for later", "Für später anfragen")}
              </button>
            </>
          ) : (
            !pending && (
              <>
                {(error === "expired" ||
                  (result.state === "busy" && !result.retryAfter)) && (
                  <button className="btn" onClick={() => run()}>
                    {l("Check again", "Erneut prüfen")}
                  </button>
                )}
                <RequestLink />
              </>
            )
          )}
        </div>
      </dialog>
    </>
  );
}
export function Requests() {
  const [rows, set] = useState<Entry[]>();
  const [error, report] = useState("");
  const [version, refresh] = useState(0);
  useEffect(() => {
    const c = new AbortController();
    report("");
    set(undefined);
    async function load() {
      try {
        const r = await personalFetch("popcorn/requests", { signal: c.signal });
        const data = await r.json();
        if (!c.signal.aborted) {
          if (r.ok) set(data);
          else report(data.error || "offline");
        }
      } catch {
        if (!c.signal.aborted) report("offline");
      }
    }
    void load();
    return () => c.abort();
  }, [version]);
  return (
    <>
      {!catalog.popcornSession && <Back />}
      <header className="row">
        <h1>{inbox}</h1>
        <button className="btn" onClick={() => refresh((v) => v + 1)}>
          <RefreshCw size={17} />
          {l("Refresh", "Aktualisieren")}
        </button>
      </header>
      {error ? (
        <Issue code={error} />
      ) : !rows ? (
        <p>{tr("Loading…")}</p>
      ) : !rows.length ? (
        <p>{l("No requests yet.", "Noch keine Anfragen.")}</p>
      ) : (
        rows.map((entry, i) => {
          const season =
            entry.seasons?.length === 1 ? entry.seasons[0] : undefined;
          const path =
            "/" +
            entry.kind +
            "/" +
            entry.tmdbId +
            (season
              ? "?season=" +
                season +
                (entry.episode ? "&episode=" + entry.episode : "")
              : "");
          return (
            <Link className="entry request-entry" key={i} path={path}>
              <b>
                {entry.title}
                {coverage(season, entry.episode)}
              </b>
              <small>{statuses[entry.status] || entry.status}</small>
            </Link>
          );
        })
      )}
    </>
  );
}
