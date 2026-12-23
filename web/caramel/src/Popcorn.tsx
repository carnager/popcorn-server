import { RequestLink } from "./Requests";
import { useEffect, useState, type FormEvent } from "react";
import { AudioLines, Pause, ChevronRight, Search } from "lucide-react";
import { catalog, personalFetch } from "./catalog";
import { tr, german } from "./language";
import { Back, Link, navigate } from "./shared";

const l = (en: string, de: string) => (german ? de : en);
export const nowPlaying = l("Now playing", "Läuft gerade");
type Playing = {
  title: string;
  kind: string;
  showTitle: string;
  episodeTitle: string;
  seasonNumber: number;
  episodeNumber: number;
  tmdbId?: string;
  positionMs: number;
  durationMs: number;
  state: string;
};
type Connection = {
  configured: boolean;
  server?: string;
  name?: string;
  offline?: boolean;
  expired?: boolean;
  legacy?: boolean;
  items?: Playing[];
  revoked?: boolean;
};

export function GlobalSearch() {
  return (
    <form
      className="field global-search"
      role="search"
      onSubmit={(e) => {
        e.preventDefault();
        const term = String(
          new FormData(e.currentTarget).get("q") || "",
        ).trim();
        if (term) navigate("/search?q=" + encodeURIComponent(term), "Search");
      }}
    >
      <input
        name="q"
        id="global-query"
        type="search"
        maxLength={100}
        required
        aria-label={tr("Search catalogue")}
        placeholder={l("Titles, cast, directors…", "Titel, Besetzung, Regie…")}
      />
      <button type="submit" aria-label={tr("Search")}>
        <Search size={18} />
      </button>
    </form>
  );
}

function clock(ms: number) {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor(seconds / 60) % 60;
  const pad = (n: number) => String(n).padStart(2, "0");
  return (
    (hours ? hours + ":" + pad(minutes) : minutes) + ":" + pad(seconds % 60)
  );
}

function Playback({ item }: { item: Playing }) {
  const episode = item.kind === "episode";
  const title = episode ? item.showTitle || item.title : item.title;
  const path = item.tmdbId
    ? episode
      ? "/tv/" +
        item.tmdbId +
        "?season=" +
        item.seasonNumber +
        "&episode=" +
        item.episodeNumber
      : "/movie/" + item.tmdbId
    : "/search?filter=" +
      (episode ? "TV" : "Movies") +
      "&q=" +
      encodeURIComponent(title);
  const status: Record<string, string> = {
    paused: l("Paused", "Pausiert"),
    buffering: l("Buffering", "Wird geladen"),
    start: l("Starting", "Startet"),
    estimated: l("Recent playback · estimated", "Kürzlich aktiv · geschätzt"),
  };
  const Icon = item.state === "paused" ? Pause : AudioLines;
  return (
    <Link className="playing" path={path}>
      <span className="playback-icon">
        <Icon size={22} />
      </span>
      <span className="playback-copy">
        <small>{status[item.state] || l("Now playing", "Läuft gerade")}</small>
        <b>
          {title}
          {episode && (
            <>
              {" "}
              · S{item.seasonNumber}E{item.episodeNumber} ·{" "}
              {item.episodeTitle || item.title}
            </>
          )}
        </b>
      </span>
      {item.durationMs > 0 && (
        <>
          <span className="playback-time">
            {clock(item.positionMs)} <span>/ {clock(item.durationMs)}</span>
          </span>
          <progress
            value={item.positionMs}
            max={item.durationMs}
            aria-label={l("Playback progress", "Wiedergabefortschritt")}
          />
        </>
      )}
      <ChevronRight size={19} />
    </Link>
  );
}
export function Popcorn({ settings }: { settings: boolean }) {
  const signedIn = catalog.profile?.id.startsWith("user-");
  const [data, show] = useState<Connection>();
  const [error, report] = useState("");
  const [busy, lock] = useState(false);
  const [version, refresh] = useState(0);
  useEffect(() => {
    if (!signedIn || busy) return;
    const c = new AbortController();
    let timer: number | undefined;
    async function poll() {
      if (document.hidden) return;
      let again = true;
      try {
        const r = await personalFetch("popcorn", { signal: c.signal });
        if (!r.ok) throw Error();
        const state: Connection = await r.json();
        if (c.signal.aborted) return;
        show(state);
        again = !!state.name && !state.expired;
      } catch {
        if (!c.signal.aborted)
          show((prev) => ({
            configured: true,
            ...prev,
            offline: true,
            items: [],
          }));
      }
      if (!c.signal.aborted && again) timer = window.setTimeout(poll, 10000);
    }
    function visible() {
      clearTimeout(timer);
      if (!document.hidden) void poll();
    }
    void poll();
    document.addEventListener("visibilitychange", visible);
    return () => {
      c.abort();
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [signedIn, busy, version]);
  async function edit(event?: FormEvent<HTMLFormElement>) {
    event?.preventDefault();
    const form = event?.currentTarget;
    lock(true);
    report("");
    try {
      const r = await personalFetch("popcorn", {
        method: form ? "POST" : "DELETE",
        body: form
          ? JSON.stringify(Object.fromEntries(new FormData(form)))
          : undefined,
      });
      if (!r.ok) {
        report(
          r.status === 403
            ? l("Popcorn sign-in failed.", "Popcorn-Anmeldung fehlgeschlagen.")
            : l(
                "Cannot reach popcornd. Check the server address.",
                "popcornd nicht erreichbar. Prüfe die Serveradresse.",
              ),
        );
        return;
      }
      form?.reset();
      const state: Connection = await r.json();
      show(state);
      if (state.revoked === false)
        report(
          l(
            "Disconnected locally. Popcorn could not confirm logout.",
            "Lokal getrennt. Popcorn konnte die Abmeldung nicht bestätigen.",
          ),
        );
    } catch {
      report(tr("Could not reach Caramel. Try again."));
    } finally {
      lock(false);
    }
  }
  const items = data?.items?.length ? (
    <div
      className={
        settings && catalog.popcornSession ? "playback-list" : "playback-dock"
      }
    >
      {data.items.map((item, i) => (
        <Playback
          key={[
            item.kind,
            item.title,
            item.showTitle,
            item.seasonNumber,
            item.episodeNumber,
            i,
          ].join(":")}
          item={item}
        />
      ))}
    </div>
  ) : null;
  if (!settings)
    return (
      <>
        {items}
        {data?.expired && (
          <Link className="gold" path="/popcorn">
            {l("Sign in to Popcorn again", "Erneut bei Popcorn anmelden")}
          </Link>
        )}
      </>
    );
  if (catalog.popcornSession)
    return (
      <>
        <Back />
        <header className="row">
          <h1>{nowPlaying}</h1>
          <RequestLink />
        </header>
        <section className="settings popcorn-settings">
          {!data ? (
            <p>{tr("Loading…")}</p>
          ) : data.expired ? (
            <p>
              {l(
                "Session expired. Sign in again.",
                "Sitzung abgelaufen. Bitte erneut anmelden.",
              )}
            </p>
          ) : data.offline ? (
            <p>{l("Playback unavailable.", "Wiedergabe nicht verfügbar.")}</p>
          ) : (
            items || (
              <p>{l("Nothing playing right now.", "Derzeit läuft nichts.")}</p>
            )
          )}
          <button className="btn" onClick={() => refresh((v) => v + 1)}>
            {l("Refresh", "Aktualisieren")}
          </button>
        </section>
      </>
    );
  return (
    <>
      <GlobalSearch />
      <Back />
      <header className="row">
        <h1>Popcorn</h1>
        <RequestLink />
      </header>
      <section className="settings popcorn-settings">
        <p>
          {l(
            "Connect your Popcorn account to check the cast while you watch. Your password is only used to sign in.",
            "Verbinde dein Popcorn-Konto, um beim Schauen die Besetzung nachzuschlagen. Dein Passwort wird nur zur Anmeldung verwendet.",
          )}
        </p>
        {!signedIn ? (
          <p>
            {l(
              "Sign in to Caramel first.",
              "Melde dich zuerst bei Caramel an.",
            )}
          </p>
        ) : !data ? (
          <p>{tr("Loading…")}</p>
        ) : !data.configured ? (
          <p>
            {l(
              "Set POPCORND_URL on the Caramel server and restart it.",
              "Setze POPCORND_URL auf dem Caramel-Server und starte ihn neu.",
            )}
          </p>
        ) : (
          <>
            <small>{data.server}</small>
            {data.server?.startsWith("http://") &&
              !/^http:\/\/(127\.0\.0\.1|localhost|\[::1\])(:|\/|$)/.test(
                data.server,
              ) && (
                <p>
                  {l(
                    "This connection to Popcorn uses unencrypted HTTP. Only sign in on a trusted network.",
                    "Diese Verbindung zu Popcorn nutzt unverschlüsseltes HTTP. Melde dich nur in einem vertrauenswürdigen Netzwerk an.",
                  )}
                </p>
              )}
            {data.name && (
              <>
                <b>{data.name}</b>
                {data.expired ? (
                  <p>
                    {l(
                      "Session expired. Sign in again.",
                      "Sitzung abgelaufen. Bitte erneut anmelden.",
                    )}
                  </p>
                ) : data.offline ? (
                  <p>{l("Popcorn unavailable", "Popcorn nicht erreichbar")}</p>
                ) : items ? (
                  items
                ) : (
                  <p>
                    {l("Nothing playing right now.", "Derzeit läuft nichts.")}
                  </p>
                )}
                {data.legacy && (
                  <small>
                    {l(
                      "Older server. Other than live TV device reports, activity is estimated from advancing playback progress.",
                      "Älterer Server. Ohne TV-Gerätestatus wird die Wiedergabe anhand des Fortschritts geschätzt.",
                    )}
                  </small>
                )}
                <button className="btn" disabled={busy} onClick={() => edit()}>
                  {l("Disconnect", "Trennen")}
                </button>
              </>
            )}
            {(!data.name || data.expired) && data.server && (
              <form className="account-form" onSubmit={edit}>
                <label>
                  {l("Popcorn username", "Popcorn-Benutzername")}
                  <input name="username" required autoComplete="username" />
                </label>
                <label>
                  {tr("Password")}
                  <input
                    name="password"
                    type="password"
                    required
                    autoComplete="current-password"
                  />
                </label>
                <button className="btn primary" disabled={busy}>
                  {tr("Sign in")}
                </button>
              </form>
            )}
            {(data.name || data.offline) && (
              <button
                className="btn"
                disabled={busy}
                onClick={() => refresh((v) => v + 1)}
              >
                {l("Refresh", "Aktualisieren")}
              </button>
            )}
          </>
        )}
        {error && <p role="alert">{error}</p>}
      </section>
    </>
  );
}
