import React, { useEffect, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  CheckCircle2,
  Film,
  FolderOpen,
  KeyRound,
  Palette,
  Plus,
  Rocket,
  Trash2,
  Tv,
  UserPlus,
  XCircle,
} from "lucide-react";
import { api, q, setToken } from "../lib/api";
import { cx } from "../lib/format";
import { useStudioTheme } from "../lib/themes";
import type { AdminLibrariesResponse, BrowseResponse, User } from "../lib/types";
import { Button } from "../components/ui";
import { useToast } from "../components/Toast";

export interface SetupStatus {
  needsSetup: boolean;
  inProgress: boolean;
  hasLibraries: boolean;
  librariesLockedByEnv: boolean;
  effectiveActorsDir: string;
  tmdbConfigured: boolean;
}

const inputCls =
  "h-8 w-full rounded-md border border-line-strong bg-panel px-2.5 text-xs text-ink outline-none focus:border-accent disabled:opacity-50";

const STEPS = [
  { id: 1, label: "Admin Account", icon: UserPlus },
  { id: 2, label: "Studio Theme", icon: Palette },
  { id: 3, label: "Libraries", icon: FolderOpen },
  { id: 4, label: "Metadata & Launch", icon: Rocket },
] as const;

function suggestActorsDir(paths: string[]): string {
  const cleaned = paths.map((p) => p.replace(/\/+$/, "")).filter(Boolean);
  if (cleaned.length === 0) return "";
  const parents = cleaned.map((p) => {
    const idx = p.lastIndexOf("/");
    return idx > 0 ? p.slice(0, idx) : "";
  });
  if (parents[0] && parents.every((p) => p === parents[0])) {
    return `${parents[0]}/.actors`;
  }
  return "";
}

export function SetupWizard({
  initialStep,
  status,
  onAdminCreated,
  onFinished,
}: {
  initialStep: 1 | 2;
  status: SetupStatus;
  onAdminCreated: (user: User) => void;
  onFinished: () => void;
}) {
  const { toast } = useToast();
  const { themeId, setTheme, themes } = useStudioTheme();
  const [step, setStep] = useState<number>(initialStep);

  // Step 1: Admin user
  const [username, setUsername] = useState("admin");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [creatingAdmin, setCreatingAdmin] = useState(false);
  const [adminError, setAdminError] = useState("");

  // Step 3: Libraries & shared actors folder
  const [libsResp, setLibsResp] = useState<AdminLibrariesResponse | null>(null);
  const [libName, setLibName] = useState("Movies");
  const [libType, setLibType] = useState<"movies" | "tv">("movies");
  const [libPath, setLibPath] = useState("");
  const [addingLib, setAddingLib] = useState(false);
  const [actorsDir, setActorsDir] = useState("");
  const [actorsDirty, setActorsDirty] = useState(false);
  const [savingStep3, setSavingStep3] = useState(false);

  // Folder browser modal
  const [browseTarget, setBrowseTarget] = useState<"lib" | "actors" | null>(null);
  const [browseData, setBrowseData] = useState<BrowseResponse | null>(null);
  const [browsing, setBrowsing] = useState(false);

  // Step 4: TMDb + finish
  const [tmdbKey, setTmdbKey] = useState("");
  const [testingTmdb, setTestingTmdb] = useState(false);
  const [tmdbTest, setTmdbTest] = useState<{ ok: boolean; detail: string } | null>(null);
  const [startScan, setStartScan] = useState(true);
  const [finishing, setFinishing] = useState(false);

  const loadLibraries = async () => {
    try {
      const res = await api<AdminLibrariesResponse>("/api/admin/libraries");
      setLibsResp(res);
      if (!actorsDirty && !actorsDir && res.libraries.length > 0) {
        const suggested = suggestActorsDir(res.libraries.map((l) => l.path));
        if (suggested) setActorsDir(suggested);
      }
    } catch {
      /* ignore before admin session exists */
    }
  };

  useEffect(() => {
    if (step >= 3) {
      void loadLibraries();
    }
  }, [step]);

  const submitAdmin = async (e: React.FormEvent) => {
    e.preventDefault();
    setAdminError("");
    if (username.trim().length === 0) {
      setAdminError("Username is required.");
      return;
    }
    if (password.length < 6) {
      setAdminError("Password must be at least 6 characters.");
      return;
    }
    if (password !== confirmPassword) {
      setAdminError("Passwords do not match.");
      return;
    }
    setCreatingAdmin(true);
    try {
      const res = await api<{ token: string; user: User }>("/api/setup/admin", {
        method: "POST",
        body: {
          username: username.trim(),
          displayName: displayName.trim(),
          password,
        },
      });
      setToken(res.token);
      onAdminCreated(res.user);
      toast(`Admin account "${res.user.username}" created`, "ok");
      setStep(2);
    } catch (err) {
      setAdminError((err as Error).message || "Could not create admin account");
    } finally {
      setCreatingAdmin(false);
    }
  };

  const openBrowser = async (target: "lib" | "actors", startPath = "") => {
    setBrowseTarget(target);
    setBrowsing(true);
    try {
      const res = await api<BrowseResponse>(q("/api/inbox/browse", { path: startPath || undefined }));
      setBrowseData(res);
    } catch (err) {
      toast(`Could not browse server: ${(err as Error).message}`, "error");
      setBrowseTarget(null);
    } finally {
      setBrowsing(false);
    }
  };

  const addLibrary = async () => {
    if (!libName.trim() || !libPath.trim()) {
      toast("Library name and folder path are required", "error");
      return;
    }
    setAddingLib(true);
    try {
      const next = await api<AdminLibrariesResponse>("/api/admin/libraries", {
        method: "POST",
        body: { name: libName.trim(), type: libType, path: libPath.trim() },
      });
      setLibsResp(next);
      setLibPath("");
      // Suggest the next logical library type after adding Movies.
      if (libType === "movies" && !next.libraries.some((l) => l.type === "tv")) {
        setLibType("tv");
        setLibName("TV Shows");
      } else {
        setLibName("");
      }
      if (!actorsDirty) {
        const suggested = suggestActorsDir(next.libraries.map((l) => l.path));
        if (suggested) setActorsDir(suggested);
      }
      toast("Library added", "ok");
    } catch (err) {
      toast((err as Error).message, "error");
    } finally {
      setAddingLib(false);
    }
  };

  const removeLibrary = async (id: string) => {
    try {
      const next = await api<AdminLibrariesResponse>(`/api/admin/libraries/${encodeURIComponent(id)}`, {
        method: "DELETE",
      });
      setLibsResp(next);
      toast("Library removed", "info");
    } catch (err) {
      toast((err as Error).message, "error");
    }
  };

  const continueFromLibraries = async () => {
    if (actorsDir.trim()) {
      setSavingStep3(true);
      try {
        await api("/api/admin/settings", {
          method: "PUT",
          body: { actorsDir: actorsDir.trim() },
        });
      } catch (err) {
        toast(`Could not save actors folder: ${(err as Error).message}`, "error");
        setSavingStep3(false);
        return;
      } finally {
        setSavingStep3(false);
      }
    }
    setStep(4);
  };

  const testTMDb = async () => {
    setTestingTmdb(true);
    try {
      const val = tmdbKey.trim();
      const isJwt = val.split(".").length === 3 && val.length > 60;
      const res = await api<{ ok: boolean; detail: string }>("/api/admin/settings/test", {
        method: "POST",
        body: isJwt ? { target: "tmdb", token: val } : { target: "tmdb", value: val },
      });
      setTmdbTest(res);
    } catch (err) {
      setTmdbTest({ ok: false, detail: (err as Error).message });
    } finally {
      setTestingTmdb(false);
    }
  };

  const finishSetup = async () => {
    setFinishing(true);
    try {
      const val = tmdbKey.trim();
      if (val) {
        const isJwt = val.split(".").length === 3 && val.length > 60;
        await api("/api/admin/settings", {
          method: "PUT",
          body: {
            integrations: isJwt ? { tmdbReadAccessToken: val } : { tmdbApiKey: val },
          },
        });
      }
      const res = await api<{ ok: boolean; scanStarted?: boolean }>("/api/setup/complete", {
        method: "POST",
        body: { startScan: startScan && (libsResp?.libraries.length || 0) > 0 },
      });
      if (res.scanStarted) {
        toast("Setup complete — initial library scan started", "ok");
      } else {
        toast("Setup complete — welcome to Cinnamon Studio", "ok");
      }
      onFinished();
    } catch (err) {
      toast((err as Error).message, "error");
    } finally {
      setFinishing(false);
    }
  };

  const libs = libsResp?.libraries || [];
  const libsLocked = Boolean(libsResp?.lockedByEnv || status.librariesLockedByEnv);

  return (
    <div className="flex h-full w-full items-center justify-center overflow-y-auto bg-canvas p-4 sm:p-8">
      <div className="w-full max-w-2xl rounded-xl border border-line-strong bg-surface shadow-2xl overflow-hidden flex flex-col">
        {/* Header + stepper */}
        <div className="border-b border-line bg-rail px-6 py-4">
          <div className="flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <svg
                className="h-5 w-5 shrink-0 fill-none stroke-accent"
                strokeWidth={3.6}
                strokeLinecap="round"
                viewBox="0 0 48 48"
              >
                <path d="M39.3 35.1a18.5 18.5 0 1 1 0-22.2" />
                <path d="M34.5 30.8a12.5 12.5 0 1 1 0-13.6" />
                <path d="M29.8 26.6a6.4 6.4 0 1 1 0-5.2" />
              </svg>
              <div>
                <h1 className="font-display text-sm font-bold text-ink leading-none">popcornd setup</h1>
                <p className="text-[12.5px] text-ink-3 mt-0.5">Configure your server in a few quick steps</p>
              </div>
            </div>
            <span className="text-[12.5px] font-medium text-ink-3 tabular-nums">
              Step {step} of {STEPS.length}
            </span>
          </div>

          <div className="mt-4 grid grid-cols-4 gap-2">
            {STEPS.map((s) => {
              const Icon = s.icon;
              const done = step > s.id;
              const active = step === s.id;
              return (
                <div
                  key={s.id}
                  className={cx(
                    "flex items-center gap-1.5 rounded-md border px-2 py-1.5 text-[12.5px] font-medium transition-colors",
                    active
                      ? "border-accent/50 bg-accent-soft text-accent"
                      : done
                        ? "border-ok/30 bg-ok/10 text-ok"
                        : "border-line bg-panel text-ink-3",
                  )}
                >
                  {done ? <Check className="h-3.5 w-3.5 shrink-0" /> : <Icon className="h-3.5 w-3.5 shrink-0" />}
                  <span className="truncate">{s.label}</span>
                </div>
              );
            })}
          </div>
        </div>

        {/* Step body */}
        <div className="p-6">
          {step === 1 && (
            <form onSubmit={submitAdmin} className="flex flex-col gap-4">
              <div>
                <h2 className="font-display text-base font-bold text-ink">Create your administrator account</h2>
                <p className="mt-0.5 text-xs text-ink-2">
                  This account manages libraries, metadata scrapers, users, and Cinnamon Studio.
                </p>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <label className="flex flex-col gap-1">
                  <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">Username</span>
                  <input
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    autoComplete="username"
                    required
                    autoFocus
                    className={inputCls}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                    Display Name (optional)
                  </span>
                  <input
                    value={displayName}
                    onChange={(e) => setDisplayName(e.target.value)}
                    placeholder="e.g. Alex"
                    className={inputCls}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                    Password (min 6 characters)
                  </span>
                  <input
                    type="password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    autoComplete="new-password"
                    required
                    minLength={6}
                    className={inputCls}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                    Confirm Password
                  </span>
                  <input
                    type="password"
                    value={confirmPassword}
                    onChange={(e) => setConfirmPassword(e.target.value)}
                    autoComplete="new-password"
                    required
                    minLength={6}
                    className={inputCls}
                  />
                </label>
              </div>

              {adminError && (
                <div className="rounded-md border border-danger/40 bg-danger/10 px-3 py-2 text-xs text-danger">
                  {adminError}
                </div>
              )}

              <div className="flex justify-end pt-2 border-t border-line">
                <Button type="submit" size="md" variant="primary" loading={creatingAdmin}>
                  Create Admin &amp; Continue
                  <ArrowRight className="h-3.5 w-3.5" />
                </Button>
              </div>
            </form>
          )}

          {step === 2 && (
            <div className="flex flex-col gap-4">
              <div>
                <h2 className="font-display text-base font-bold text-ink">Choose your Cinnamon Studio theme</h2>
                <p className="mt-0.5 text-xs text-ink-2">
                  Pick a dark or light workspace palette — previews live as you click, and you can switch anytime from the sidebar.
                </p>
              </div>

              {(["dark", "light"] as const).map((scheme) => {
                const group = themes.filter((t) => t.scheme === scheme);
                return (
                  <div key={scheme} className="flex flex-col gap-2">
                    <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                      {scheme === "dark" ? "Dark Themes" : "Light Themes"}
                    </span>
                    <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
                      {group.map((t) => {
                        const active = t.id === themeId;
                        return (
                          <button
                            key={t.id}
                            type="button"
                            onClick={() => setTheme(t.id)}
                            className={cx(
                              "flex flex-col gap-2 rounded-lg border p-2.5 text-left transition-colors cursor-pointer",
                              active
                                ? "border-accent bg-accent-soft"
                                : "border-line bg-panel hover:border-line-strong",
                            )}
                          >
                            <div
                              className="flex h-7 w-full items-center justify-between rounded border border-black/15 px-2"
                              style={{ backgroundColor: t.swatches[0] }}
                            >
                              <span
                                className="h-3 w-8 rounded-sm"
                                style={{ backgroundColor: t.swatches[1] }}
                              />
                              <span
                                className="h-3 w-3 rounded-full"
                                style={{ backgroundColor: t.swatches[2] }}
                              />
                            </div>
                            <div className="flex items-center justify-between gap-1">
                              <div className="min-w-0">
                                <div className={cx("truncate text-xs font-semibold", active ? "text-accent" : "text-ink")}>
                                  {t.name}
                                </div>
                                <div className="truncate text-[11.5px] text-ink-3">{t.tagline}</div>
                              </div>
                              {active && <Check className="h-3.5 w-3.5 shrink-0 text-accent" />}
                            </div>
                          </button>
                        );
                      })}
                    </div>
                  </div>
                );
              })}

              <div className="flex justify-end pt-2 border-t border-line">
                <Button size="md" variant="primary" onClick={() => setStep(3)}>
                  Continue to Libraries
                  <ArrowRight className="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>
          )}

          {step === 3 && (
            <div className="flex flex-col gap-4">
              <div>
                <h2 className="font-display text-base font-bold text-ink">Add your media folders</h2>
                <p className="mt-0.5 text-xs text-ink-2">
                  Point popcornd at your Movies and TV Shows folders. You can add or change libraries later in Settings.
                </p>
              </div>

              {/* Existing / added libraries */}
              <div className="rounded-lg border border-line bg-panel divide-y divide-line">
                {libs.length === 0 ? (
                  <div className="px-4 py-5 text-center text-xs text-ink-3">
                    No libraries added yet — add at least one folder below.
                  </div>
                ) : (
                  libs.map((l) => (
                    <div key={l.id} className="flex items-center justify-between gap-3 px-3 py-2.5 text-xs">
                      <div className="flex items-center gap-2.5 min-w-0">
                        <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-surface border border-line text-accent">
                          {l.type === "tv" ? <Tv className="h-3.5 w-3.5" /> : <Film className="h-3.5 w-3.5" />}
                        </span>
                        <div className="min-w-0">
                          <div className="font-semibold text-ink truncate">
                            {l.name}{" "}
                            <span className="ml-1 text-[11.5px] font-normal uppercase text-ink-3">
                              {l.type === "tv" ? "TV Shows" : "Movies"}
                            </span>
                          </div>
                          <div className="truncate font-mono text-[12.5px] text-ink-3">{l.path}</div>
                        </div>
                      </div>
                      {!libsLocked && (
                        <Button size="xs" variant="ghost" onClick={() => void removeLibrary(l.id)}>
                          <Trash2 className="h-3.5 w-3.5" />
                        </Button>
                      )}
                    </div>
                  ))
                )}
              </div>

              {!libsLocked && (
                <div className="rounded-lg border border-line bg-panel p-3 flex flex-col gap-2.5">
                  <div className="grid grid-cols-1 sm:grid-cols-12 gap-2 items-end">
                    <label className="sm:col-span-3 flex flex-col gap-1">
                      <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">Name</span>
                      <input
                        value={libName}
                        onChange={(e) => setLibName(e.target.value)}
                        placeholder="Movies"
                        className={inputCls}
                      />
                    </label>
                    <label className="sm:col-span-3 flex flex-col gap-1">
                      <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">Type</span>
                      <select
                        value={libType}
                        onChange={(e) => {
                          const next = e.target.value as "movies" | "tv";
                          setLibType(next);
                          if (!libName || libName === "Movies" || libName === "TV Shows") {
                            setLibName(next === "tv" ? "TV Shows" : "Movies");
                          }
                        }}
                        className={inputCls}
                      >
                        <option value="movies">Movies</option>
                        <option value="tv">TV Shows</option>
                      </select>
                    </label>
                    <label className="sm:col-span-6 flex flex-col gap-1">
                      <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                        Server Folder Path
                      </span>
                      <div className="flex gap-1.5">
                        <input
                          value={libPath}
                          onChange={(e) => setLibPath(e.target.value)}
                          placeholder="/media/Movies"
                          className={cx(inputCls, "font-mono")}
                        />
                        <Button size="xs" variant="secondary" onClick={() => void openBrowser("lib", libPath)}>
                          <FolderOpen className="h-3.5 w-3.5" />
                          Browse
                        </Button>
                      </div>
                    </label>
                  </div>
                  <div className="flex justify-end">
                    <Button size="xs" variant="secondary" loading={addingLib} onClick={() => void addLibrary()}>
                      <Plus className="h-3.5 w-3.5" />
                      Add Library
                    </Button>
                  </div>
                </div>
              )}

              {/* Shared actors folder */}
              <div className="rounded-lg border border-line bg-panel p-3 flex flex-col gap-1.5">
                <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                  Shared Actor Portraits Folder (optional)
                </span>
                <p className="text-[12.5px] text-ink-3">
                  Store all cast photos in one shared folder instead of duplicating per movie. Leave empty to default to{" "}
                  <span className="font-mono">{status.effectiveActorsDir || "actors/"}</span>.
                </p>
                <div className="flex gap-1.5 mt-1">
                  <input
                    value={actorsDir}
                    onChange={(e) => {
                      setActorsDir(e.target.value);
                      setActorsDirty(true);
                    }}
                    placeholder={status.effectiveActorsDir || "/media/.actors"}
                    className={cx(inputCls, "font-mono")}
                  />
                  <Button
                    size="xs"
                    variant="secondary"
                    onClick={() => void openBrowser("actors", actorsDir || status.effectiveActorsDir)}
                  >
                    <FolderOpen className="h-3.5 w-3.5" />
                    Browse
                  </Button>
                </div>
              </div>

              <div className="flex items-center justify-between pt-2 border-t border-line">
                <Button size="sm" variant="ghost" onClick={() => setStep(2)}>
                  <ArrowLeft className="h-3.5 w-3.5" />
                  Back
                </Button>
                <Button size="md" variant="primary" loading={savingStep3} onClick={() => void continueFromLibraries()}>
                  {libs.length > 0 ? "Continue" : "Skip for now"}
                  <ArrowRight className="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>
          )}

          {step === 4 && (
            <div className="flex flex-col gap-4">
              <div>
                <h2 className="font-display text-base font-bold text-ink">Metadata &amp; finish</h2>
                <p className="mt-0.5 text-xs text-ink-2">
                  Optional: add a free TMDb API key so popcornd can automatically fetch titles, plots, artwork, trailers, and cast portraits for folders without `.nfo` files.
                </p>
              </div>

              <div className="rounded-lg border border-line bg-panel p-3.5 flex flex-col gap-2">
                <span className="text-[11.5px] font-semibold uppercase tracking-wider text-ink-3 flex items-center gap-1.5">
                  <KeyRound className="h-3 w-3 text-accent" />
                  TMDb API Key or Read Access Token (optional)
                </span>
                {status.tmdbConfigured ? (
                  <div className="flex items-center gap-1.5 text-xs text-ok">
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    Already configured via server config / environment.
                  </div>
                ) : (
                  <>
                    <div className="flex gap-1.5">
                      <input
                        type="password"
                        value={tmdbKey}
                        onChange={(e) => {
                          setTmdbKey(e.target.value);
                          setTmdbTest(null);
                        }}
                        placeholder="Paste TMDb v3 API key or v4 Read Access Token…"
                        className={cx(inputCls, "font-mono")}
                      />
                      <Button
                        size="xs"
                        variant="secondary"
                        loading={testingTmdb}
                        disabled={!tmdbKey.trim()}
                        onClick={() => void testTMDb()}
                      >
                        Test
                      </Button>
                    </div>
                    {tmdbTest && (
                      <div
                        className={cx(
                          "flex items-center gap-1.5 rounded-md border px-2.5 py-1.5 text-[12.5px]",
                          tmdbTest.ok
                            ? "border-ok/35 bg-ok/10 text-ok"
                            : "border-danger/35 bg-danger/10 text-danger",
                        )}
                      >
                        {tmdbTest.ok ? (
                          <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
                        ) : (
                          <XCircle className="h-3.5 w-3.5 shrink-0" />
                        )}
                        <span className="truncate">{tmdbTest.detail}</span>
                      </div>
                    )}
                    <p className="text-[12.5px] text-ink-3">
                      Free at <span className="font-mono">themoviedb.org/settings/api</span>. You can also configure Fanart.tv, OMDb, Trakt, and yt-dlp later in Settings.
                    </p>
                  </>
                )}
              </div>

              {libs.length > 0 && (
                <label className="flex items-center gap-2 rounded-lg border border-line bg-panel px-3.5 py-2.5 text-xs text-ink cursor-pointer">
                  <input
                    type="checkbox"
                    checked={startScan}
                    onChange={(e) => setStartScan(e.target.checked)}
                    className="accent-accent"
                  />
                  <span>
                    Start scanning my {libs.length} {libs.length === 1 ? "library" : "libraries"} now
                  </span>
                </label>
              )}

              <div className="flex items-center justify-between pt-2 border-t border-line">
                <Button size="sm" variant="ghost" onClick={() => setStep(3)}>
                  <ArrowLeft className="h-3.5 w-3.5" />
                  Back
                </Button>
                <Button size="md" variant="primary" loading={finishing} onClick={() => void finishSetup()}>
                  <Rocket className="h-3.5 w-3.5" />
                  Finish &amp; Open Studio
                </Button>
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Server Folder Browser Modal */}
      {browseTarget && browseData && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <div className="w-full max-w-xl rounded-xl border border-line-strong bg-surface shadow-2xl overflow-hidden flex flex-col max-h-[80vh]">
            <div className="flex items-center justify-between border-b border-line bg-panel px-4 py-2.5">
              <div className="min-w-0">
                <div className="text-xs font-semibold text-ink">Choose server folder</div>
                <div className="font-mono text-[12.5px] text-ink-3 truncate">{browseData.path}</div>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                {browseData.parent && (
                  <Button
                    size="xs"
                    variant="secondary"
                    loading={browsing}
                    onClick={() => void openBrowser(browseTarget, browseData.parent!)}
                  >
                    Up
                  </Button>
                )}
                <Button
                  size="xs"
                  variant="primary"
                  onClick={() => {
                    if (browseTarget === "lib") {
                      setLibPath(browseData.path);
                      const base = browseData.path.split("/").filter(Boolean).pop() || "";
                      if (base && (!libName || libName === "Movies" || libName === "TV Shows")) {
                        setLibName(base);
                      }
                    } else {
                      setActorsDir(browseData.path);
                      setActorsDirty(true);
                    }
                    setBrowseTarget(null);
                  }}
                >
                  Use this folder
                </Button>
                <Button size="xs" variant="ghost" onClick={() => setBrowseTarget(null)}>
                  Close
                </Button>
              </div>
            </div>
            {(browseData.roots?.length || 0) > 0 && (
              <div className="flex flex-wrap items-center gap-1.5 border-b border-line bg-panel/60 px-3 py-1.5">
                {Array.from(new Set([...(browseData.roots || []), "/"])).map((root) => (
                  <button
                    key={root}
                    type="button"
                    onClick={() => void openBrowser(browseTarget, root)}
                    className={cx(
                      "rounded border px-2 py-0.5 font-mono text-[11.5px] cursor-pointer",
                      browseData.path === root
                        ? "border-accent bg-accent-soft text-accent"
                        : "border-line bg-surface text-ink-2 hover:text-ink",
                    )}
                  >
                    {root}
                  </button>
                ))}
              </div>
            )}
            <div className="overflow-y-auto divide-y divide-line p-1">
              {browseData.entries
                .filter((e) => e.dir)
                .map((e) => (
                  <button
                    key={e.path}
                    type="button"
                    onClick={() => void openBrowser(browseTarget, e.path)}
                    className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-left text-xs text-ink hover:bg-surface-2 cursor-pointer"
                  >
                    <FolderOpen className="h-3.5 w-3.5 text-accent shrink-0" />
                    <span className="truncate font-mono">{e.name}</span>
                  </button>
                ))}
              {(browseData.entries || []).filter((e) => e.dir).length === 0 && (
                <div className="px-4 py-6 text-center text-xs text-ink-3">No subfolders here</div>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
