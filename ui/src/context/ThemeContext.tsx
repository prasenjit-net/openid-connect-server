// Light/dark/auto theming. The effective theme is stamped onto
// <html data-theme="…">, which the CSS custom properties key off.
// Priority: the visitor's saved choice > the server's default_theme
// ([ui] in config.yaml) > "auto" (follow the OS setting live).
//
// The colours, <html data-palette="…">, work the same way: the visitor's saved
// choice, or else ui.theme from config.yaml.
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { useConfig } from "./ConfigContext";
import { isPalette, type PaletteId } from "../lib/palettes";
import { readPreference } from "../lib/preferences";

export type ThemeMode = "light" | "dark" | "auto";

const STORAGE_KEY = "openid-connect-server-theme";
const PALETTE_KEY = "openid-connect-server-palette";

interface ThemeContextValue {
  mode: ThemeMode;
  resolved: "light" | "dark";
  setMode: (mode: ThemeMode) => void;
  palette: PaletteId;
  /** Saves the colours in this browser. Choosing the server's own forgets the choice. */
  setPalette: (palette: PaletteId) => void;
}

const ThemeContext = createContext<ThemeContextValue | null>(null);

const prefersDark = () => window.matchMedia("(prefers-color-scheme: dark)");

const resolve = (mode: ThemeMode): "light" | "dark" =>
  mode === "auto" ? (prefersDark().matches ? "dark" : "light") : mode;

export function ThemeProvider({ children }: { children: ReactNode }) {
  const config = useConfig();
  const [mode, setModeState] = useState<ThemeMode>(() => {
    const saved = readPreference(STORAGE_KEY);
    if (saved === "light" || saved === "dark" || saved === "auto") return saved;
    const fallback = config.ui.defaultTheme;
    return fallback === "light" || fallback === "dark" ? fallback : "auto";
  });
  const [resolved, setResolved] = useState<"light" | "dark">(() => resolve(mode));

  useEffect(() => {
    const apply = () => setResolved(resolve(mode));
    apply();
    if (mode !== "auto") return;
    const media = prefersDark();
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [mode]);

  useEffect(() => {
    document.documentElement.dataset.theme = resolved;
  }, [resolved]);

  const serverPalette = config.ui.theme ?? "petrol";
  const [chosen, setChosen] = useState(() => localStorage.getItem(PALETTE_KEY));
  const palette = isPalette(chosen) ? chosen : serverPalette;
  useEffect(() => {
    document.documentElement.dataset.palette = palette;
  }, [palette]);

  const setPalette = useCallback((next: PaletteId) => {
    setChosen(next);
    if (next === serverPalette) localStorage.removeItem(PALETTE_KEY);
    else localStorage.setItem(PALETTE_KEY, next);
  }, [serverPalette]);

  const setMode = useCallback((next: ThemeMode) => {
    setModeState(next);
    localStorage.setItem(STORAGE_KEY, next);
  }, []);

  const value = useMemo(() => ({ mode, resolved, setMode, palette, setPalette }), [mode, resolved, setMode, palette, setPalette]);

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error("useTheme must be used inside <ThemeProvider>");
  return ctx;
}
