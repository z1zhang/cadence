export type ThemeMode = "light" | "dark" | "system";

const STORAGE_KEY = "subtrack_theme";

function systemPrefersDark(): boolean {
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

function apply(mode: ThemeMode) {
  const dark = mode === "dark" || (mode === "system" && systemPrefersDark());
  document.documentElement.classList.toggle("dark", dark);
}

export function initTheme(): ThemeMode {
  const stored = localStorage.getItem(STORAGE_KEY);
  const mode: ThemeMode =
    stored === "light" || stored === "dark" || stored === "system"
      ? stored
      : "system";
  apply(mode);
  // React to OS changes while in system mode.
  window
    .matchMedia("(prefers-color-scheme: dark)")
    .addEventListener("change", () => {
      if (getTheme() === "system") apply("system");
    });
  return mode;
}

export function getTheme(): ThemeMode {
  const stored = localStorage.getItem(STORAGE_KEY);
  return stored === "light" || stored === "dark" || stored === "system"
    ? stored
    : "system";
}

export function setTheme(mode: ThemeMode) {
  localStorage.setItem(STORAGE_KEY, mode);
  apply(mode);
}
