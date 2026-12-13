import { useCallback, useEffect, useState } from "react";

export type StudioThemeId =
  | "cinema"
  | "macos-dark"
  | "catppuccin"
  | "solarized-dark"
  | "nord"
  | "gruvbox"
  | "noir"
  | "macos-light"
  | "solarized-light"
  | "gruvbox-light"
  | "latte"
  | "paper";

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
    id: "macos-dark",
    name: "macOS Dark",
    tagline: "Apple graphite & blue",
    scheme: "dark",
    swatches: ["#1c1c1e", "#2c2c2e", "#0a84ff"],
  },
  {
    id: "catppuccin",
    name: "Catppuccin Mocha",
    tagline: "Velvet dark & mauve",
    scheme: "dark",
    swatches: ["#11111b", "#1e1e2e", "#cba6f7"],
  },
  {
    id: "solarized-dark",
    name: "Solarized Dark",
    tagline: "Deep teal & cyan",
    scheme: "dark",
    swatches: ["#00212b", "#073642", "#2aa198"],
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
    name: "Gruvbox Dark",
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
    id: "macos-light",
    name: "macOS Light",
    tagline: "Native silver & blue",
    scheme: "light",
    swatches: ["#ececef", "#ffffff", "#007aff"],
  },
  {
    id: "solarized-light",
    name: "Solarized Light",
    tagline: "Warm parchment & ochre",
    scheme: "light",
    swatches: ["#eee8d5", "#fdf6e3", "#cb4b16"],
  },
  {
    id: "gruvbox-light",
    name: "Gruvbox Sand",
    tagline: "Tinted sepia & rust",
    scheme: "light",
    swatches: ["#dfd3b6", "#f2e5bc", "#af3a03"],
  },
  {
    id: "latte",
    name: "Catppuccin Latte",
    tagline: "Soft stone & mauve",
    scheme: "light",
    swatches: ["#dce0e8", "#eff1f5", "#8839ef"],
  },
  {
    id: "paper",
    name: "Paper",
    tagline: "Crisp alabaster & amber",
    scheme: "light",
    swatches: ["#f2f1ec", "#ffffff", "#d95d18"],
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
