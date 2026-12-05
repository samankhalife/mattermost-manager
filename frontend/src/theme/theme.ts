export type ThemePreference = "light" | "dark" | "system";

const storageKey = "mattermost-manager.theme";
let media: MediaQueryList | null = null;
let listener: ((event: MediaQueryListEvent) => void) | null = null;

export function getStoredTheme(): ThemePreference {
  const value = localStorage.getItem(storageKey);
  return value === "light" || value === "dark" || value === "system"
    ? value
    : "system";
}

export function applyTheme(preference: ThemePreference) {
  localStorage.setItem(storageKey, preference);
  stopSystemListener();
  const resolved = resolveTheme(preference);
  setResolvedTheme(resolved);
  if (preference === "system") {
    media = window.matchMedia("(prefers-color-scheme: dark)");
    listener = (event) => setResolvedTheme(event.matches ? "dark" : "light");
    media.addEventListener("change", listener);
  }
}

export function resolveTheme(preference: ThemePreference): "light" | "dark" {
  if (preference !== "system") return preference;
  return window.matchMedia("(prefers-color-scheme: dark)").matches
    ? "dark"
    : "light";
}

function setResolvedTheme(theme: "light" | "dark") {
  document.documentElement.dataset.theme = theme;
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute("content", theme === "dark" ? "#08090b" : "#f4f7fb");
}

function stopSystemListener() {
  if (media && listener) media.removeEventListener("change", listener);
  media = null;
  listener = null;
}
