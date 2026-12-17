import { appPath } from "./paths";
export type Title = {
  key: string;
  name: string;
  year: number;
  genre: string;
  art?: string;
  minutes: number;
  story: string;
  actor: number;
  director: number;
  role: string;
  reason?: string;
  original?: string;
  release?: string;
  seasons?: [string, string, boolean, boolean][][];
};
export type Person = { key: string; name: string };
const preferenceKeys = {
  ui: "caramel.ui",
  language: "tmdb.language",
  region: "tmdb.region",
  zone: "tmdb.zone",
} as const;
type Preferences = Record<keyof typeof preferenceKeys, string>;
type Catalog = {
  loginRequired?: boolean;
  popcornSession?: boolean;
  preferences?: Partial<Preferences>;
  provider?: string;
  profile?: { id: string; name: string };
  titles: Title[];
  people: Person[];
  history: { key: string; day: number; rating?: number; episode?: string }[];
};
export let catalog: Catalog;

export function personalFetch(path: string, options: RequestInit = {}) {
  const headers = new Headers(options.headers);
  if (catalog?.profile) headers.set("X-Caramel-Profile", catalog.profile.id);
  if (options.body) headers.set("Content-Type", "application/json");
  return fetch(appPath("/api/v1/") + path, { ...options, headers });
}
async function load(path: string) {
  const r = await personalFetch(path);
  if (!r.ok) throw Error();
  return r.json();
}

export async function initialize(): Promise<string[]> {
  catalog = await load("catalog");
  if (catalog.loginRequired) return [];
  if (catalog.profile?.id.startsWith("user-")) {
    const keys = Object.keys(preferenceKeys) as (keyof Preferences)[];
    if (
      !catalog.preferences &&
      keys.some((k) => localStorage.getItem(preferenceKeys[k]) !== null) &&
      !localStorage.getItem("caramel.preferences.owner")
    ) {
      const prefs = {
        ui: "en",
        language: "en-US",
        region: "DE",
        zone: "Europe/Berlin",
      };
      for (const k of keys)
        prefs[k] = localStorage.getItem(preferenceKeys[k]) || prefs[k];
      const res = await personalFetch("preferences", {
        method: "PUT",
        headers: { "If-None-Match": "*" },
        body: JSON.stringify(prefs),
      });
      if (res.status === 412) catalog = await load("catalog");
      if (catalog.loginRequired) return [];
      if (res.ok) catalog.preferences = prefs;
    }
    if (catalog.preferences) {
      // Popcorn may supply just the inherited catalogue language.
      for (const k of keys) {
        const value = catalog.preferences[k];
        if (value) localStorage.setItem(preferenceKeys[k], value);
      }
      localStorage.setItem("caramel.preferences.owner", catalog.profile!.id);
    }
  }
  return load("wishlist");
}

export function posterUrl(target: string, file?: string) {
  if (file && /^\/[\w-]+\.(jpg|webp|png)$/.test(file))
    return appPath("/api/v1/tmdb/image/w500") + file;
  const title = target.split("/").slice(0, 2).join("/");
  const language =
    localStorage.getItem("tmdb.language") === "de-DE" ? "de-DE" : "en-US";
  return appPath("/api/v1/tmdb/poster/") + title + "?language=" + language + "&v=2";
}

// randomUUID is restricted to secure contexts. LAN HTTP still provides getRandomValues.
export function actionId() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
    byte.toString(16).padStart(2, "0"),
  ).join("");
}
