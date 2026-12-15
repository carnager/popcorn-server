import { appPath } from "./paths";
import { useEffect, useState } from "react";
import { catalog, personalFetch } from "./catalog";
import { german, locale, tr } from "./language";
import { Back } from "./shared";
import { Account } from "./Personal";

type State = {
  configured: boolean;
  code?: string;
  verification: string;
  interval: number;
  name?: string;
  phase: string;
  page: number;
  plays: number;
  ratings: number;
  saved: number;
  skipped: number;
  conflicts: number;
  last: number;
  queued: number;
  failed: number;
};
const label = (en: string, de: string) => (german ? de : en);
export function Trakt() {
  const guest = catalog.profile?.id === "tmdb-demo";
  const [s, set] = useState<State>();
  const [error, report] = useState("");
  const [busy, lock] = useState(false);
  const [running, run] = useState(false);
  const paging = !!s?.phase && s.phase !== "preview";
  async function request(action: string) {
    lock(true);
    report("");
    try {
      const res = await personalFetch("trakt/" + action, {
        method: action === "status" ? "GET" : "POST",
      });
      const data = await res.json();
      if (!res.ok) throw Error(data.error);
      if (action === "apply") {
        location.replace(appPath("/trakt"));
        return;
      }
      set(data);
      run(
        (action === "start" || action === "next") && data.phase !== "preview",
      );
    } catch (e) {
      run(false);
      report(e instanceof Error ? e.message : tr("Retry"));
    } finally {
      lock(false);
    }
  }
  useEffect(() => {
    if (!guest) void request("status");
  }, [guest]);
  useEffect(() => {
    if (!s || busy || error) return;
    const action = s.code
      ? "poll"
      : running && paging
        ? "next"
        : s.queued
          ? "status"
          : "";
    if (!action) return;
    const timer = setTimeout(
      () => void request(action),
      action === "poll" ? s.interval * 1000 : action === "next" ? 300 : 4000,
    );
    return () => clearTimeout(timer);
  }, [s, busy, error, running, paging]);
  function button(
    action: string,
    text: string,
    primary = false,
    confirm?: string,
  ) {
    return (
      <button
        className={primary ? "btn primary" : "btn"}
        disabled={busy}
        onClick={() => {
          if (!confirm || window.confirm(confirm)) void request(action);
        }}
      >
        {text}
      </button>
    );
  }
  return (
    <>
      <Back />
      <h1>Trakt</h1>
      <section className="settings trakt">
        <p>
          {catalog.popcornSession
            ? label(
                "Caramel uses the Trakt account linked to Popcorn. Import your history, ratings and watchlist here. Changes to Saved also update your Trakt watchlist.",
                "Caramel nutzt das mit Popcorn verknüpfte Trakt-Konto. Importiere hier deinen Verlauf, deine Bewertungen und deine Merkliste. Änderungen an der Merkliste werden auch an Trakt gesendet.",
              )
            : label(
                "Import your viewing history, ratings and watchlist. Once connected, saving or removing a title here also updates your Trakt watchlist.",
                "Importiere Verlauf, Bewertungen und Merkliste. Sobald du verbunden bist, werden Änderungen an deiner Merkliste auch an Trakt gesendet.",
              )}
        </p>
        {guest ? (
          <>
            <p>
              {label(
                "Sign in to a local profile first.",
                "Melde dich zuerst mit einem lokalen Profil an.",
              )}
            </p>
            <Account compact />
          </>
        ) : !s ? null : !s.configured ? (
          <p>
            {label(
              "Set TRAKT_CLIENT_ID on the server and restart Caramel.",
              "Setze TRAKT_CLIENT_ID auf dem Server und starte Caramel neu.",
            )}
          </p>
        ) : s.code ? (
          <>
            <p>
              {label(
                "Enter this code on Trakt and approve access. This page will update automatically.",
                "Gib diesen Code bei Trakt ein und bestätige den Zugriff. Diese Seite aktualisiert sich automatisch.",
              )}
            </p>
            <strong className="text-3xl tracking-widest text-center gold">
              {s.code}
            </strong>
            <a
              className="btn primary"
              href={s.verification}
              target="_blank"
              rel="noopener noreferrer"
            >
              {s.verification.replace("https://", "")} ↗
            </a>
            {button("cancel", tr("Cancel"))}
          </>
        ) : !s.name ? (
          catalog.popcornSession ? (
            <a className="btn primary" href="/settings/trakt">
              {label("Manage Trakt in Popcorn", "Trakt in Popcorn verwalten")}
            </a>
          ) : (
            button("connect", label("Connect Trakt", "Trakt verbinden"), true)
          )
        ) : (
          <>
            <h2>
              {label("Connected as", "Verbunden als")} {s.name}
            </h2>
            {!!s.last && (
              <p>
                {label("Last import", "Letzter Import")} ·{" "}
                {new Date(s.last * 1000).toLocaleString(locale)}
              </p>
            )}
            {!!s.queued && (
              <p role="status">
                {label("Pending watchlist changes", "Ausstehende Änderungen")} ·{" "}
                {s.queued}{" "}
                {!!s.failed &&
                  label(
                    "· Retrying automatically. Reconnect if this persists.",
                    "· Automatischer Neuversuch. Verbinde Trakt bei Bedarf erneut.",
                  )}
              </p>
            )}
            {s.phase === "preview" ? (
              <>
                <h3>{label("Import preview", "Importvorschau")}</h3>
                <dl>
                  {[
                    [label("New plays", "Neue Wiedergaben"), s.plays],
                    [label("New ratings", "Neue Bewertungen"), s.ratings],
                    [label("New saves", "Neue Merkeinträge"), s.saved],
                    [
                      label(
                        "Conflicts · local rating kept",
                        "Konflikte · lokale Bewertung bleibt",
                      ),
                      s.conflicts,
                    ],
                    [
                      label(
                        "Unsupported or unmatched",
                        "Nicht unterstützt oder ohne Zuordnung",
                      ),
                      s.skipped,
                    ],
                  ].map(([k, v]) => (
                    <div key={k} className="row">
                      <dt>{k}</dt>
                      <dd>{v}</dd>
                    </div>
                  ))}
                </dl>
                {button(
                  "apply",
                  label("Apply import", "Import übernehmen"),
                  true,
                )}
              </>
            ) : paging ? (
              <>
                <p role="status">
                  {tr(
                    (
                      {
                        history: "History",
                        ratings: "Ratings",
                        watchlist: "Saved",
                      } as Record<string, string>
                    )[s.phase],
                  )}{" "}
                  · {label("Page", "Seite")} {s.page}
                </p>
                {running ? (
                  <button
                    className="btn"
                    onClick={() => run(false)}
                    disabled={busy}
                  >
                    {label("Pause", "Anhalten")}
                  </button>
                ) : (
                  button(
                    "next",
                    label("Resume import", "Import fortsetzen"),
                    true,
                  )
                )}
              </>
            ) : (
              <>
                {button(
                  "start",
                  label("Preview import", "Import vorbereiten"),
                  true,
                )}
                {button(
                  "upload",
                  label(
                    "Send existing saves to Trakt",
                    "Merkliste an Trakt senden",
                  ),
                  false,
                  label(
                    "Add all your current saves to your Trakt watchlist?",
                    "Alle gemerkten Titel zur Trakt-Merkliste hinzufügen?",
                  ),
                )}
              </>
            )}
            {s.phase &&
              button("discard", label("Discard import", "Import verwerfen"))}
            {catalog.popcornSession ? (
              <a className="btn" href="/settings/trakt">
                {label("Manage Trakt in Popcorn", "Trakt in Popcorn verwalten")}
              </a>
            ) : (
              <div className="actions">
                {button("connect", label("Reconnect", "Neu verbinden"))}
                {button(
                  "disconnect",
                  label("Disconnect", "Trennen"),
                  false,
                  label(
                    "Disconnect and discard pending changes? Imported data stays here. You can revoke access in Trakt settings.",
                    "Verbindung trennen und ausstehende Änderungen verwerfen? Importierte Daten bleiben hier. Du kannst den Zugriff in Trakt widerrufen.",
                  ),
                )}
              </div>
            )}
          </>
        )}
        {error && (
          <>
            <p role="alert">{error}</p>
            {catalog.popcornSession && (
              <a className="btn" href="/settings/trakt">
                {label("Manage Trakt in Popcorn", "Trakt in Popcorn verwalten")}
              </a>
            )}
            {button("status", tr("Retry"))}
          </>
        )}
      </section>
    </>
  );
}
