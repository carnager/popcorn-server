import { useCallback, useEffect, useState } from "react";

export type StudioThemeId = "cinema" | "catppuccin" | "nord" | "gruvbox" | "noir" | "paper";

export interface StudioTheme {
  id: StudioThemeId;
  name: string;
  tagline: string;
  scheme: "dark" | "light";
  swatches: [string, string, string]; // [canvas, surface, accent]
}

export const STUDIO_THEMES: StudioTheme[] = [
  {
    id: "cinema",
    name: "Cinema",
    tagline: "Deep slate & amber",
    scheme: "dark",
    swatches: ["#06090d", "#131b24", "#f47b35"],
  },
  {
    id: "catppuccin",
    name: "Catppuccin",
    tagline: "Mocha velvet & mauve",
    scheme: "dark",
    swatches: ["#11111b", "#1e1e2e", "#cba6f7"],
  },
  {
    id: "nord",
    name: "Nord",
    tagline: "Arctic slate & frost",
    scheme: "dark",
    swatches: ["#1e222a", "#2e3440", "#88c0d0"],
  },
  {
    id: "gruvbox",
    name: "Gruvbox",
    tagline: "Warm darkroom & gold",
    scheme: "dark",
    swatches: ["#1d2021", "#282828", "#fe8019"],
  },
  {
    id: "noir",
    name: "OLED Noir",
    tagline: "True black & crimson",
    scheme: "dark",
    swatches: ["#000000", "#111115", "#f43f5e"],
  },
  {
    id: "paper",
    name: "Paper",
    tagline: "Warm daylight light",
    scheme: "light",
    swatches: ["#f4f3ef", "#ffffff", "#d95d18"],
  },
];

export const STUDIO_THEME_KEY = "popcorn.studio.theme";

export function isStudioThemeId(v: string | null | undefined): v is StudioThemeId {
  return STUDIO_THEMES.some((t) => t.id === v);
}

export function getStoredTheme(): StudioThemeId {
  try {
    const raw = window.localStorage.getItem(STUDIO_THEME_KEY);
    if (isStudioThemeId(raw)) return raw;
  } catch {
    /* ignore storage errors */
  }
  return "cinema";
}

export function applyStudioTheme(id: StudioThemeId): void {
  const def = STUDIO_THEMES.find((t) => t.id === id) || STUDIO_THEMES[0];
  const root = document.documentElement;
  if (def.id === "cinema") {
    root.removeAttribute("data-theme");
  } else {
    root.setAttribute("data-theme", def.id);
  }
  root.classList.toggle("dark", def.scheme === "dark");
  root.style.colorScheme = def.scheme;
  try {
    window.localStorage.setItem(STUDIO_THEME_KEY, def.id);
  } catch {
    /* ignore */
  }
}

export function useStudioTheme() {
  const [themeId, setThemeId] = useState<StudioThemeId>(getStoredTheme);

  useEffect(() => {
    applyStudioTheme(themeId);
  }, [themeId]);

  const setTheme = useCallback((next: StudioThemeId) => {
    applyStudioTheme(next);
    setThemeId(next);
  }, []);

  const current = STUDIO_THEMES.find((t) => t.id === themeId) || STUDIO_THEMES[0];
  return { themeId, current, setTheme, themes: STUDIO_THEMES };
}
