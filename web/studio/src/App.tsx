import { BackgroundProgress } from "./components/BackgroundProgress";
import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Activity,
  ArrowLeft,
  CalendarDays,
  Check,
  Download,
  FileText,
  FolderEdit,
  Inbox,
  Library,
  ListChecks,
  ListTodo,
  Loader2,
  Menu,
  MonitorPlay,
  Palette,
  Radio,
  Settings,
  ShieldAlert,
  Sparkles,
  X,
} from "lucide-react";
import { api, ApiError } from "./lib/api";
import { countMissing, cx } from "./lib/format";
import { useStudioTheme } from "./lib/themes";
import type {
  InboxState,
  MediaRequest,
  ScanStatus,
  StudioCatalog,
  StorageJob,
  StudioRenameApplyResult,
  UpkeepState,
  User,
} from "./lib/types";
import { ToastProvider, useToast } from "./components/Toast";
import { Button, SectionLink } from "./components/ui";
import { LibraryView } from "./views/LibraryView";
import { InboxView } from "./views/InboxView";
import { RequestsView, type RequestPage } from "./views/RequestsView";
import { HealthView, type HygieneApplyOptions } from "./views/HealthView";
import { RenamerView } from "./views/RenamerView";
import { ExportQueue } from "./views/ExportQueue";
import { PlaybackView } from "./views/PlaybackView";
import { ActivityView } from "./views/ActivityView";
import { SettingsView, type SettingsSection } from "./views/SettingsView";
import { SetupWizard, type SetupStatus } from "./views/SetupWizard";

type StudioTab = "library" | "inbox" | RequestPage | "health" | "renamer" | "activity" | "playback" | "exports" | "settings";

function isRequestPage(tab: string): tab is RequestPage {
  return tab === "requests" || tab === "upcoming" || tab === "monitored";
}

function initialTab(): StudioTab {
  const path = window.location.pathname.replace(/^\/studio\/?/, "").split("/")[0];
  const sp = new URLSearchParams(window.location.search).get("view") || path;
  if (
    sp === "inbox" ||
    isRequestPage(sp) ||
    sp === "health" ||
    sp === "upkeep" ||
    sp === "renamer" ||
    sp === "exports" ||
    sp === "activity" ||
    sp === "playback" ||
    sp === "settings"
  ) {
    return sp === "upkeep" ? "health" : sp;
  }
  return "library";
}

function ThemeSwitcher() {
  const { themeId, current, setTheme, themes } = useStudioTheme();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return undefined;
    const onPointerDown = (e: PointerEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-haspopup="menu"
        className={cx(
          "flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-2 text-xs transition-colors cursor-pointer",
          open ? "bg-surface text-ink" : "text-ink-3 hover:bg-surface hover:text-ink",
        )}
      >
        <span className="flex items-center gap-2 min-w-0">
          <Palette className="h-3.5 w-3.5 shrink-0" />
          <span className="truncate">{current.name}</span>
        </span>
        <span className="flex items-center -space-x-1 shrink-0" aria-hidden="true">
          {current.swatches.map((hex, i) => (
            <span
              key={i}
              className="h-2.5 w-2.5 rounded-full ring-1 ring-rail"
              style={{ backgroundColor: hex }}
            />
          ))}
        </span>
      </button>

      {open && (
        <div
          role="menu"
          className="absolute bottom-full left-0 mb-1.5 z-50 w-60 max-h-[75vh] overflow-y-auto rounded-xl border border-line-strong bg-surface p-1.5 shadow-2xl"
        >
          {(["dark", "light"] as const).map((scheme, idx) => {
            const group = themes.filter((t) => t.scheme === scheme);
            return (
              <div key={scheme} className={idx > 0 ? "mt-1.5 pt-1.5 border-t border-line" : ""}>
                <div className="px-2 py-1 text-[11.5px] font-semibold uppercase tracking-wider text-ink-3">
                  {scheme === "dark" ? "Dark Themes" : "Light Themes"}
                </div>
                <div className="flex flex-col gap-0.5">
                  {group.map((t) => {
                    const active = t.id === themeId;
                    return (
                      <button
                        key={t.id}
                        type="button"
                        role="menuitemradio"
                        aria-checked={active}
                        onClick={() => {
                          setTheme(t.id);
                          setOpen(false);
                        }}
                        className={cx(
                          "flex items-center justify-between gap-2 rounded-lg px-2 py-1.5 text-left transition-colors cursor-pointer",
                          active ? "bg-accent-soft text-accent" : "text-ink hover:bg-surface-2",
                        )}
                      >
                        <span className="flex items-center gap-2.5 min-w-0">
                          <span
                            className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md border border-line-strong overflow-hidden"
                            style={{ backgroundColor: t.swatches[0] }}
                          >
                            <span
                              className="h-2.5 w-2.5 rounded-full"
                              style={{ backgroundColor: t.swatches[2] }}
                            />
                          </span>
                          <span className="min-w-0">
                            <span className="block text-xs font-medium leading-tight">{t.name}</span>
                            <span
                              className={cx(
                                "block text-[11.5px] leading-tight mt-0.5",
                                active ? "text-accent/80" : "text-ink-3",
                              )}
                            >
                              {t.tagline}
                            </span>
                          </span>
                        </span>
                        {active && <Check className="h-3.5 w-3.5 shrink-0" />}
                      </button>
                    );
                  })}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

function useVisibilityPoll(enabled: boolean, intervalMs: number, fn: () => Promise<void> | void) {
  const fnRef = useRef(fn);
  fnRef.current = fn;
  useEffect(() => {
    if (!enabled) return undefined;
    let cancelled = false;
    let timer: number | undefined;
    let running = false;

    const schedule = () => {
      if (cancelled || document.hidden) return;
      timer = window.setTimeout(tick, intervalMs);
    };

    const tick = async () => {
      timer = undefined;
      if (cancelled || document.hidden || running) return;
      running = true;
      try {
        await fnRef.current();
      } finally {
        running = false;
        schedule();
      }
    };

    const onVisibility = () => {
      if (document.hidden) {
        if (timer !== undefined) {
          window.clearTimeout(timer);
          timer = undefined;
        }
      } else if (timer === undefined && !running) {
        void tick();
      }
    };

    document.addEventListener("visibilitychange", onVisibility);
    schedule();
    return () => {
      cancelled = true;
      document.removeEventListener("visibilitychange", onVisibility);
      if (timer !== undefined) window.clearTimeout(timer);
    };
  }, [enabled, intervalMs]);
}

function StudioShell() {
  const { toast } = useToast();
  const [user, setUser] = useState<User | null | undefined>(undefined);
  const [setupStatus, setSetupStatus] = useState<SetupStatus | null>(null);
  const [bootError, setBootError] = useState<string>("");
  const [menuOpen, setMenuOpen] = useState(false);
  const [draft, setDraft] = useState(false);
  useEffect(() => {
    if (!menuOpen) return;
    const dismiss = (e: KeyboardEvent) => { if (e.key === "Escape") setMenuOpen(false); };
    window.addEventListener("keydown", dismiss);
    return () => window.removeEventListener("keydown", dismiss);
  }, [menuOpen]);
  const [tab, setTab] = useState<StudioTab>(initialTab);
  const [catalog, setCatalog] = useState<StudioCatalog | null>(null);
  const [catalogLoading, setCatalogLoading] = useState(false);
  const [inbox, setInbox] = useState<InboxState | null>(null);
  const [upkeep, setUpkeep] = useState<UpkeepState | null>(null);
  const [scans, setScans] = useState<ScanStatus[]>([]);
  const [pendingRequests, setPendingRequests] = useState<number>(0);
  const [storageJob, setStorageJob] = useState<StorageJob | null>(null);
  const storageSeq = useRef(0);
  const [storageOffline, setStorageOffline] = useState(false);
  const [pulseOffline, setPulseOffline] = useState(false);
  const [openStorage, setOpenStorage] = useState(false);
  const [focusTitleId, setFocusTitleId] = useState<string>("");
  const [renameScope, setRenameScope] = useState<string[]>([]);
  const [renameModalIds, setRenameModalIds] = useState<string[] | null>(null);
  const [inspectorRefreshKey, setInspectorRefreshKey] = useState(0);
  const [idRemap, setIdRemap] = useState<Record<string, string>>({});
  const [settingsSection, setSettingsSection] = useState<SettingsSection | undefined>(undefined);

  useEffect(() => {
    if (!renameModalIds) return undefined;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setRenameModalIds(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [renameModalIds]);

  const catalogRef = useRef<StudioCatalog | null>(null);
  catalogRef.current = catalog;
  const tabRef = useRef<StudioTab>(tab);
  tabRef.current = tab;

  const switchTab = (next: StudioTab, section?: SettingsSection) => {
    setMenuOpen(false);
    setSettingsSection(section);
    setTab(next);
    if (next === "activity") {
      void loadScans();
    }
    const target = next === "library" ? "/studio" : `/studio/${next}` + (section ? "?section=" + section : "");
    if (window.location.pathname + window.location.search !== target) {
      window.history.pushState(null, "", target);
    }
  };

  useEffect(() => {
    const onPopState = () => {
      setMenuOpen(false);
      setTab(initialTab());
      setSettingsSection(undefined);
    };
    window.addEventListener("popstate", onPopState);
    return () => window.removeEventListener("popstate", onPopState);
  }, []);

  useEffect(() => {
    const label = tab === "monitored" ? "Monitored shows" : tab === "inbox" ? "Downloads" : tab.charAt(0).toUpperCase() + tab.slice(1);
    document.title = `Cinnamon Studio · ${label}`;
  }, [tab]);

  const loadCatalog = useCallback(async (fresh = false) => {
    setCatalogLoading(true);
    try {
      const c = await api<StudioCatalog>(fresh ? "/api/v1/studio/titles?fresh=1" : "/api/v1/studio/titles");
      setCatalog(c);
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 401)) {
        toast(`Could not load library: ${(e as Error).message}`, "error");
      }
    } finally {
      setCatalogLoading(false);
    }
  }, [toast]);

  // When the server returned an instant SQLite-indexed catalog while probing
  // SMB/NAS folders in the background, silently swap in the full snapshot once ready.
  useEffect(() => {
    if (!catalog?.probing) return;
    let alive = true;
    const id = window.setTimeout(async () => {
      try {
        const next = await api<StudioCatalog>("/api/v1/studio/titles");
        if (alive) setCatalog(next);
      } catch {
        /* ignore transient */
      }
    }, 1500);
    return () => {
      alive = false;
      window.clearTimeout(id);
    };
  }, [catalog]);

  const ensureCatalog = useCallback(() => {
    if (!catalogRef.current) void loadCatalog();
  }, [loadCatalog]);

  const loadInbox = useCallback(async () => {
    try {
      const s = await api<InboxState>("/api/inbox");
      setInbox(s);
    } catch {
      /* ignore transient */
    }
  }, []);

  const loadUpkeep = useCallback(async () => {
    try {
      const u = await api<UpkeepState>("/api/inbox/upkeep");
      setUpkeep(u);
    } catch {
      /* ignore transient */
    }
  }, []);

  const loadScans = useCallback(async () => {
    try {
      const list = await api<ScanStatus[]>("/api/v1/scan");
      setScans(Array.isArray(list) ? list : []);
    } catch {
      /* ignore transient */
    }
  }, []);

  const loadPendingRequests = useCallback(async () => {
    try {
      const list = await api<MediaRequest[]>("/api/requests?status=pending");
      setPendingRequests(Array.isArray(list) ? list.length : 0);
    } catch {
      /* ignore transient */
    }
  }, []);

  const triggerScan = useCallback(async () => {
    try {
      await api("/api/v1/scan", { method: "POST" });
      toast("Library scan started", "ok");
      void loadScans();
      window.setTimeout(() => {
        void loadScans();
      }, 400);
    } catch (e) {
      toast((e as Error).message, "error");
    }
  }, [loadScans, toast]);

  // Auth + first-time setup boot
  const bootAuth = useCallback(() => {
    setBootError("");
    setUser(undefined);
    Promise.all([
      api<SetupStatus>("/api/setup/status").catch(() => null),
      api<{ user?: User } | User>("/api/auth/me")
        .then((res) => ({ ok: true as const, user: "user" in res && res.user ? res.user : (res as User) }))
        .catch((err) => ({ ok: false as const, err })),
    ]).then(([st, me]) => {
      setSetupStatus(st);
      if (me.ok) {
        setUser(me.user);
      } else if (st?.needsSetup) {
        setUser(null);
      } else if (me.err instanceof ApiError && (me.err.status === 401 || me.err.status === 403)) {
        setUser(null);
      } else {
        setBootError((me.err as Error)?.message || "Could not reach popcornd server");
        setUser(null);
      }
    });
  }, []);

  useEffect(() => {
    bootAuth();
  }, [bootAuth]);

  const showSetup = Boolean(
    setupStatus && (setupStatus.needsSetup || (setupStatus.inProgress && user?.isAdmin)),
  );

  // Initial data load once admin verified and not inside setup wizard.
  // Only fetch the full library catalog eagerly when landing on the library tab;
  // non-library tabs (e.g. /studio/requests, /studio/inbox) load it on demand.
  useEffect(() => {
    if (!user?.isAdmin || showSetup) return;
    void loadInbox();
    void loadUpkeep();
    void loadScans();
    if (!isRequestPage(tabRef.current)) {
      void loadPendingRequests();
    }
  }, [user?.isAdmin, showSetup, loadCatalog, loadInbox, loadUpkeep, loadScans, loadPendingRequests]);

  useEffect(() => {
    if (tab === "library" && user?.isAdmin && !showSetup && !catalogRef.current) void loadCatalog();
  }, [tab, user?.isAdmin, showSetup, loadCatalog]);

  const [startingScan, setStartingScan] = useState(false);
  const rescanSeason = async (id: string, season: number) => {
    setStartingScan(true);
    try {
      const initial = await api<UpkeepState>("/api/inbox/upkeep/season-scan", { method: "POST", body: { id, season } });
      setUpkeep(initial);
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setStartingScan(false);
    }
  };

  const postUpkeep = useCallback(
    async (action: string, body: unknown = {}) => {
      try {
        await api(`/api/inbox/upkeep/${action}`, { method: "POST", body });
        await loadUpkeep();
        setTimeout(() => {
          void loadUpkeep();
        }, 300);
      } catch (e) {
        toast((e as Error).message, "error");
      }
    },
    [loadUpkeep, toast],
  );

  const fillTitles = useCallback(
    (ids: string[], kinds?: string[]) => {
      void postUpkeep("extras", { ids, ...(kinds?.length ? { kinds } : {}) });
      toast(`Started filling ${ids.length} title${ids.length === 1 ? "" : "s"}…`);
    },
    [postUpkeep, toast],
  );

  const batchRescrape = useCallback(
    async (ids: string[], sections: string[]) => {
      try {
        await api("/api/v1/studio/title/rescrape", { method: "POST", body: { ids, sections } });
        const verb = sections.length === 1 && sections[0] === "cast" ? "refreshing cast for" : "re-scraping";
        toast(`Started ${verb} ${ids.length.toLocaleString()} title${ids.length === 1 ? "" : "s"}…`, "ok");
        await loadUpkeep();
        window.setTimeout(() => {
          void loadUpkeep();
        }, 300);
      } catch (e) {
        toast(`Batch re-scrape failed: ${(e as Error).message}`, "error");
      }
    },
    [loadUpkeep, toast],
  );

  const loadStorage = async (activeOnly = false) => {
    const seq = ++storageSeq.current;
    try {
      const job = await api<StorageJob | null>("/api/studio/hygiene/progress" + (activeOnly ? "?active=1" : ""), { signal: AbortSignal.timeout(8000) });
      if (seq !== storageSeq.current) return;
      setStorageOffline(false);
      if (storageJob?.running && !job?.running) {
        const name = storageJob.applying ? "Storage cleanup" : "Storage inspection";
        if (!storageJob.id) toast("Request unconfirmed. Check the latest job in Activity before retrying.", "error");
        else if (!job || job.id !== storageJob.id) toast("Storage task no longer available. Inspect again to check the current files.", "error");
        else if (job.error) toast(job.error, "error");
        else if (job.result?.errors?.length) toast(name + " finished with errors", "error");
        else toast(name + " finished", "ok");
      }
      setStorageJob(job);
    } catch { if (seq === storageSeq.current) setStorageOffline(true); }
  };

  useEffect(() => {
    if (!user?.isAdmin || showSetup) return;
    if (tab !== "health") setOpenStorage(false);
    if (!storageJob?.running && (tab === "health" || tab === "activity" || !storageSeq.current)) {
      void loadStorage(tab !== "health" && tab !== "activity");
    }
  }, [tab, user?.isAdmin, showSetup]);

  useVisibilityPoll(Boolean(storageJob?.running && (storageJob.id || storageOffline) && user?.isAdmin) && !showSetup, 750, loadStorage);

  const startStorage = async (opts?: HygieneApplyOptions) => {
    if (storageJob?.running) return;
    ++storageSeq.current;
    setStorageOffline(false);
    setStorageJob({ id: "", applying: Boolean(opts), running: true });
    try {
      const job = await api<StorageJob>(`/api/studio/hygiene/${opts ? "apply" : "scan"}?background=1`, {
        method: "POST",
        signal: AbortSignal.timeout(15000),
        body: opts ? { ...opts, fingerprint: storageJob?.report?.fingerprint } : undefined,
      });
      setStorageJob(job);
    } catch (e) {
      if (!(e instanceof ApiError)) {
        toast("No confirmation from popcornd. Checking job status…", "error");
        setStorageOffline(true);
        return;
      }
      toast(e.message, "error");
      setStorageJob(storageJob);
      void loadStorage();
    }
  };

  // Poll while inbox, upkeep, or library scan is busy (visibility-aware, non-overlapping)
  const upkeepBusy = Boolean(upkeep?.task?.running || upkeep?.audit?.auditing);
  const inboxBusy = Boolean(
    inbox?.scanning ||
      inbox?.matching ||
      (inbox?.jobs || []).some((j) => j.status === "queued" || j.status === "running"),
  );
  const runningScans = scans.filter((s) => s.status === "running");
  const scanBusy = runningScans.length > 0;
  const inboxSettling = (inbox?.counts?.busy || 0) > 0;

  useVisibilityPoll(upkeepBusy && !showSetup, 750, loadUpkeep);
  useVisibilityPoll(inboxBusy && !showSetup, 1500, loadInbox);
  useVisibilityPoll(scanBusy && !showSetup, 1500, loadScans);
  useVisibilityPoll(inboxSettling && !inboxBusy && !showSetup, 5000, loadInbox);

  // Watch /api/inbox/pulse (and /api/scan) so background scans and _incoming drops appear live
  const [exportConflicts, setExportConflicts] = useState(0);
  const pulseRev = useRef<number | null>(null);
  useVisibilityPoll(Boolean(user?.isAdmin) && !showSetup, 4000, async () => {
    try {
      const [{ revision, exportConflicts: conflicts, storageRunning }] = await Promise.all([
        api<{ revision: number; exportConflicts?: number; storageRunning?: number }>("/api/inbox/pulse", { signal: AbortSignal.timeout(8000) }),
        scanBusy ? Promise.resolve() : loadScans(),
      ]);
      setPulseOffline(false);
      if (storageRunning && !storageJob?.running) void loadStorage();
      if (conflicts !== undefined) setExportConflicts(conflicts);
      if (pulseRev.current !== null && revision !== pulseRev.current) {
        void loadInbox();
        void loadUpkeep();
        if (catalogRef.current) void loadCatalog();
      }
      pulseRev.current = revision;
    } catch {
      setPulseOffline(true);
    }
  });

  const handleRenamed = useCallback(
    (res: StudioRenameApplyResult) => {
      if (res.idMap && Object.keys(res.idMap).length > 0) {
        setIdRemap((prev) => ({ ...prev, ...res.idMap }));
      } else {
        setInspectorRefreshKey((v) => v + 1);
      }
      void loadCatalog();
      void loadScans();
      window.setTimeout(() => {
        void loadScans();
      }, 350);
      window.setTimeout(() => {
        void loadCatalog();
      }, 1200);
    },
    [loadCatalog, loadScans],
  );

  // Say how each import ended, on whichever page you are
  const lastImport = useRef(0);
  const activeImports = useRef(new Set<number>());
  useEffect(() => {
    const jobs = inbox?.jobs || [];
    for (const j of jobs) {
      if (!activeImports.current.has(j.id)) continue;
      if (j.status === "done") toast(`${j.title} is in your library`, "ok");
      else if (j.status === "failed") toast(`Could not import ${j.title}: ${j.error || "unknown error"}`, "error");
    }
    activeImports.current = new Set(jobs.filter((j) => j.status === "queued" || j.status === "running").map((j) => j.id));
    if (activeImports.current.size > 0) lastImport.current = Date.now();
  }, [inbox, toast]);

  // Refresh catalog whenever a library scan finishes
  const prevScanBusy = useRef(false);
  useEffect(() => {
    if (prevScanBusy.current && !scanBusy) {
      void loadCatalog();
      setInspectorRefreshKey((v) => v + 1);
      const failed = scans.filter((s) => s.status === "failed");
      if (failed.length > 0) {
        toast(`Library scan failed: ${failed[0].message || failed[0].libraryId}`, "error");
      } else if (Date.now() - lastImport.current > 10_000) { // an import announces its own result
        const imported = scans.reduce((acc, s) => acc + (s.itemsImported || 0), 0);
        toast(
          imported > 0
            ? `Library scan finished · ${imported.toLocaleString()} item${imported === 1 ? "" : "s"} imported`
            : "Library scan finished",
          "ok",
        );
      }
    }
    prevScanBusy.current = scanBusy;
  }, [scanBusy, scans, loadCatalog, toast]);

  // Refresh catalog whenever an inbox import job finishes
  const prevInboxBusy = useRef(false);
  useEffect(() => {
    if (prevInboxBusy.current && !inboxBusy) {
      void loadCatalog();
      void loadUpkeep();
    }
    prevInboxBusy.current = inboxBusy;
  }, [inboxBusy, loadCatalog, loadUpkeep]);

  // Refresh catalog whenever an upkeep audit or fill task finishes
  const prevBusy = useRef(false);
  useEffect(() => {
    if (prevBusy.current && !upkeepBusy) {
      void loadCatalog();
      const t = upkeep?.task;
      if (t && !t.running && !t.cancelled && !t.dry) {
        if (t.error) toast(t.error, "error");
        else if (t.kind === "season-scan") {
          setInspectorRefreshKey(v => v + 1);
          toast(`Rescan finished · ${t.subject}`, "ok");
        } else if (t.kind === "extras") {
          const added = t.added || 0;
          const unavail = t.unavailable || 0;
          const failed = t.failed || 0;
          toast(
            `${added.toLocaleString()} file${added === 1 ? "" : "s"} added${unavail ? ` · ${unavail.toLocaleString()} unavailable` : ""}${failed ? ` · ${failed.toLocaleString()} failed` : ""}`,
            failed ? "error" : "ok",
          );
        } else if (t.kind === "ratings") {
          toast(`${(t.changed || 0).toLocaleString()} ratings updated`, "ok");
        } else if (t.kind === "rescrape") {
          const updated = t.changed || 0;
          const failed = t.failed || 0;
          toast(
            `Updated ${updated.toLocaleString()} title${updated === 1 ? "" : "s"}${failed ? ` · ${failed.toLocaleString()} failed` : ""}`,
            failed ? "error" : "ok",
          );
        }
      }
    }
    prevBusy.current = upkeepBusy;
  }, [upkeepBusy, upkeep?.task, loadCatalog, toast]);

  if (user === undefined) {
    return (
      <div className="flex h-full items-center justify-center gap-2 text-xs text-ink-3">
        <Loader2 className="h-4 w-4 animate-spin text-accent" />
        Loading Cinnamon Studio…
      </div>
    );
  }

  if (bootError) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center">
        <ShieldAlert className="h-9 w-9 text-warn" />
        <h1 className="font-display text-xl font-bold text-ink">Could not reach popcornd</h1>
        <p className="max-w-sm text-xs text-ink-3">{bootError}</p>
        <Button variant="primary" size="md" onClick={bootAuth}>
          Retry
        </Button>
      </div>
    );
  }

  if (showSetup && setupStatus) {
    return (
      <SetupWizard
        initialStep={setupStatus.needsSetup ? 1 : 2}
        status={setupStatus}
        onAdminCreated={(u) => {
          setUser(u);
          setSetupStatus((prev) => (prev ? { ...prev, needsSetup: false, inProgress: true } : prev));
        }}
        onFinished={() => {
          setSetupStatus((prev) => (prev ? { ...prev, needsSetup: false, inProgress: false } : null));
          if (window.location.pathname === "/studio/setup") {
            window.history.replaceState(null, "", "/studio");
          }
          setTab("library");
        }}
      />
    );
  }

  if (!user || !user.isAdmin) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center">
        <ShieldAlert className="h-9 w-9 text-accent" />
        <h1 className="font-display text-xl font-bold text-ink">Admin access required</h1>
        <p className="max-w-sm text-xs text-ink-3">
          Sign in with an administrator account in Cinnamon to use Cinnamon Studio.
        </p>
        <a href="/">
          <Button variant="primary" size="md">
            Go to Cinnamon
          </Button>
        </a>
      </div>
    );
  }

  const inboxBadge = (inbox?.counts?.new || 0) + (inbox?.counts?.partial || 0) + (inbox?.counts?.review || 0);
  const healthBadge = (upkeep?.audit?.list || []).filter((t) => countMissing(t.missing) > 0).length;
  const hygieneBusy = Boolean(storageJob?.running);
  const activeJobsCount =
    (inbox?.jobs || []).filter((j) => j.status === "queued" || j.status === "running").length +
    (upkeep?.task?.running ? 1 : 0) +
    (upkeep?.audit?.auditing ? 1 : 0) +
    runningScans.length +
    (hygieneBusy ? 1 : 0);

  const navItems: Array<{
    id: StudioTab;
    label: string;
    icon: React.ReactNode;
    badge?: number;
    pulse?: boolean;
  }> = [
    { id: "library", label: "Library", icon: <Library className="h-4 w-4" />, badge: catalog?.titles?.length },
    { id: "inbox", label: "Inbox", icon: <Inbox className="h-4 w-4" />, badge: inboxBadge + pendingRequests || undefined },
    { id: "health", label: "Maintenance", icon: <Sparkles className="h-4 w-4" />, badge: healthBadge || undefined },

    {
      id: "activity",
      label: "Activity",
      icon: <Activity className="h-4 w-4" />,
      badge: activeJobsCount || undefined,
      pulse: activeJobsCount > 0,
    },
    { id: "settings", label: "Settings", icon: <Settings className="h-4 w-4" /> },
  ];

  const group = isRequestPage(tab) ? "inbox"
    : tab === "renamer" ? "health"
    : tab === "exports" || tab === "playback" ? "activity"
    : tab;
  const groupLabel = navItems.find(item => item.id === group)?.label;
  const pages: Array<{
    id: StudioTab;
    label: string;
    icon: typeof Inbox;
    count?: number;
    countLabel?: string;
  }> =
    group === "inbox" ? [
      { id: "inbox", label: "Downloads", icon: Download, count: inboxBadge, countLabel: "ready or needing review" },
      { id: "requests", label: "Requests", icon: ListChecks, count: pendingRequests, countLabel: "pending approval" },
      { id: "upcoming", label: "Upcoming", icon: CalendarDays },
      { id: "monitored", label: "Monitored shows", icon: Radio },
    ] : group === "health" ? [
      { id: "health", label: "Library health", icon: ShieldAlert },
      { id: "renamer", label: "Rename files", icon: FolderEdit },
    ] : group === "activity" ? [
      { id: "activity", label: "Jobs", icon: ListTodo },
      { id: "playback", label: "Playback", icon: MonitorPlay },
      { id: "exports", label: "NFO synchronization", icon: FileText },
    ] : [];

  return (
    <div className="studio-shell flex h-full w-full overflow-hidden bg-canvas">
      <div className="studio-mobile-bar">
        <button type="button" className="flex items-center gap-2" onClick={() => setMenuOpen(true)} aria-expanded={menuOpen}>
          <Menu size={18} /> {groupLabel}
        </button>
        <span className="font-semibold text-ink-2">Cinnamon Studio</span>
      </div>
      {menuOpen && <button className="fixed inset-0 z-40 bg-black/50" aria-label="Close menu" onClick={() => setMenuOpen(false)} />}
      {/* Left workstation rail */}
      <aside data-open={menuOpen} className="studio-rail flex w-[204px] shrink-0 flex-col border-r border-line bg-rail select-none">
        <div className="flex items-center gap-2.5 border-b border-line px-3.5 py-3">
          <svg className="h-5 w-5 shrink-0 fill-none stroke-accent" strokeWidth={3.6} strokeLinecap="round" viewBox="0 0 48 48">
            <path d="M39.3 35.1a18.5 18.5 0 1 1 0-22.2" />
            <path d="M34.5 30.8a12.5 12.5 0 1 1 0-13.6" />
            <path d="M29.8 26.6a6.4 6.4 0 1 1 0-5.2" />
          </svg>
          <div className="min-w-0">
            <div className="font-display text-sm font-bold leading-none text-ink">Cinnamon</div>
            <div className="text-[11.5px] font-semibold uppercase tracking-widest text-accent mt-0.5">Studio</div>
          </div>
        </div>

        <nav className="flex flex-1 flex-col gap-0.5 p-2">
          {navItems.map((item) => {
            const on = group === item.id;
            return (
              <button
                key={item.id}
                type="button"
                aria-current={on ? "page" : undefined}
                onClick={() => { if (item.id === group) setMenuOpen(false); else switchTab(item.id); }}
                className={cx(
                  "flex min-w-0 items-center justify-between gap-1.5 rounded-md px-2 py-2 text-xs font-medium transition-colors cursor-pointer",
                  on
                    ? "bg-accent-soft text-accent"
                    : "text-ink-2 hover:bg-surface hover:text-ink",
                )}
              >
                <span className="flex min-w-0 items-center gap-2 [&>svg]:shrink-0">
                  {item.icon}
                  <span className="truncate" title={item.label}>{item.label}{item.id === "library" && draft && <span className="text-warn"> · Draft</span>}</span>
                </span>
                {item.badge !== undefined && (
                  <span
                    className={cx(
                      "shrink-0 whitespace-nowrap rounded-full px-1.5 py-0.5 text-[11.5px] font-semibold tabular-nums leading-none",
                      item.pulse
                        ? "bg-accent text-accent-ink animate-pulse"
                        : on
                          ? "bg-accent/20 text-accent"
                          : "bg-surface-2 text-ink-3",
                    )}
                  >
                    {item.badge.toLocaleString()}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        {/* Bottom status & Back to Cinnamon */}
        <div className="border-t border-line p-2 flex flex-col gap-1.5">
          <ThemeSwitcher />
          <a
            href="/"
            className="flex items-center gap-2 rounded-md px-2.5 py-2 text-xs text-ink-3 hover:bg-surface hover:text-ink transition-colors"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            <span>Back to Cinnamon</span>
          </a>
        </div>
      </aside>

      {/* Active workspace view */}
      <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
        {exportConflicts > 0 && tab !== "exports" && (
          <button type="button" className="shrink-0 cursor-pointer bg-warn/10 px-4 py-2 text-left text-xs font-medium text-warn"
            onClick={() => switchTab("exports")}>
            {exportConflicts} NFO {exportConflicts === 1 ? "conflict" : "conflicts"} · Review files →
          </button>
        )}
        {pages.length > 0 && (
          <nav aria-label={groupLabel} className={cx(
            "shrink-0 gap-2 border-b border-line bg-rail px-3 py-2.5 sm:flex sm:flex-wrap sm:px-4",
            group === "inbox" ? "grid grid-cols-2" : "flex flex-wrap",
          )}>
            {pages.map(({ id, label, icon: Icon, count, countLabel }) => (
              <SectionLink key={id} href={`/studio/${id}`} current={tab === id} onSelect={() => switchTab(id)}>
                <Icon size={16} />
                {label}
                {!!count && (
                  <span className="rounded-full bg-accent/15 px-1.5 text-[11.5px] tabular-nums text-ink" title={countLabel}>
                    {count.toLocaleString()}<span className="sr-only"> {countLabel}</span>
                  </span>
                )}
              </SectionLink>
            ))}
          </nav>
        )}
        {/* The inbox shows its own progress, and a banner here would push it down. */}
        {tab !== "inbox" && <BackgroundProgress storage={storageJob} upkeep={upkeep} scans={runningScans} libraries={catalog?.libraries}
          inbox={inbox} disconnected={hygieneBusy ? storageOffline : pulseOffline}
          onJobs={tab === "activity" ? undefined : () => switchTab("activity")} />}
        <div className="studio-page min-h-0 flex-1">
        {(tab === "library" || catalog) && (
          <div className="h-full" hidden={tab !== "library"} inert={tab !== "library"}>
          <LibraryView
            active={tab === "library" && !renameModalIds && !menuOpen}
            onDraftChange={setDraft}
            onFocusConsumed={() => setFocusTitleId("")}
            catalog={catalog}
            loading={catalogLoading}
            externalSelectedId={focusTitleId}
            idRemap={idRemap}
            onConsumeIdRemap={(oldId) => {
              setIdRemap((prev) => {
                if (!(oldId in prev)) return prev;
                const next = { ...prev };
                delete next[oldId];
                return next;
              });
            }}
            refreshKey={inspectorRefreshKey}
            onReload={loadCatalog}
            onRescanSeason={rescanSeason}
            scanDisabled={startingScan || upkeepBusy}
            onFillTitles={fillTitles}
            onBatchRescrape={batchRescrape}
            onSendToRenamer={(ids) => {
              setRenameModalIds(ids);
            }}
          />
          </div>
        )}
        {tab === "inbox" && <InboxView inbox={inbox} disconnected={pulseOffline} onReload={loadInbox} />}
        {isRequestPage(tab) && (
          <RequestsView
            page={tab}
            catalog={catalog}
            onNeedCatalog={ensureCatalog}
            onPendingCountChange={setPendingRequests}
            onRequestsChanged={() => void loadPendingRequests()}
            onOpenAcquisitionSettings={() => {
              switchTab("settings", "acquisition");
            }}
          />
        )}
        {tab === "health" && (
          <HealthView
            openStorage={openStorage}
            upkeep={upkeep}
            storageJob={storageJob}
            onMetadataChanged={() => { void loadCatalog(); setInspectorRefreshKey(n => n + 1); }}
            onScanHygiene={() => startStorage()}
            onApplyHygiene={startStorage}
            onPostUpkeep={postUpkeep}
            onOpenTitle={(id) => {
              setFocusTitleId(id);
              switchTab("library");
            }}
            onOpenCookiesSettings={() => {
              switchTab("settings", "transcode");
            }}
          />
        )}
        {tab === "renamer" && (
          <RenamerView
            scopedIds={renameScope}
            onClearScope={() => setRenameScope([])}
            onRenamed={handleRenamed}
          />
        )}
        {tab === "exports" && <ExportQueue
          onSettings={() => switchTab("settings", "libraries")}
          onChanged={() => { setExportConflicts(n => Math.max(0, n - 1)); void loadCatalog(); setInspectorRefreshKey(v => v + 1); }}
        />}
        {tab === "playback" && <PlaybackView />}
        {tab === "activity" && (
          <ActivityView
            onViewStorage={() => { setOpenStorage(true); switchTab("health"); }}
            inbox={inbox}
            upkeep={upkeep}
            scans={scans}
            libraries={catalog?.libraries}
            storageJob={storageJob}
            onReload={() => {
              if (storageJob?.id !== "") void loadStorage();
              void loadInbox();
              void loadScans();
            }}
            onTriggerScan={triggerScan}
            onCancelUpkeep={() => void postUpkeep("cancel", {})}
          />
        )}
        {tab === "settings" && (
          <SettingsView
            me={user}
            initialSection={settingsSection}
            onLibrariesChanged={() => {
              void loadCatalog(true);
              void loadInbox();
              void loadUpkeep();
              void loadScans();
            }}
          />
        )}
        </div>
      </main>

      {/* Scoped Renamer modal overlay so Library stays open underneath */}
      {renameModalIds && renameModalIds.length > 0 && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-4"
          onClick={() => setRenameModalIds(null)}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-label="Rename files and folders"
            onClick={(e) => e.stopPropagation()}
            className="flex h-[84vh] w-full max-w-5xl flex-col overflow-hidden rounded-lg border border-line-strong bg-canvas shadow-2xl"
          >
            <div className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-rail px-4 py-2.5">
              <div className="flex items-center gap-2 min-w-0">
                <FolderEdit className="h-4 w-4 shrink-0 text-accent" />
                <span className="truncate text-sm font-semibold text-ink">
                  {renameModalIds.length === 1
                    ? (() => {
                        const hit = catalog?.titles.find((t) => t.id === renameModalIds[0]);
                        return hit ? `Rename · ${hit.title}${hit.year ? ` (${hit.year})` : ""}` : "Rename title";
                      })()
                    : `Rename · ${renameModalIds.length.toLocaleString()} selected titles`}
                </span>
              </div>
              <button
                type="button"
                onClick={() => setRenameModalIds(null)}
                className="rounded p-1 text-ink-3 hover:bg-surface-2 hover:text-ink cursor-pointer"
                title="Close (Esc)"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="min-h-0 flex-1 overflow-hidden">
              <RenamerView
                scopedIds={renameModalIds}
                modal
                onClearScope={() => setRenameModalIds(null)}
                onRenamed={handleRenamed}
              />
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export default function App() {
  return (
    <ToastProvider>
      <StudioShell />
    </ToastProvider>
  );
}
