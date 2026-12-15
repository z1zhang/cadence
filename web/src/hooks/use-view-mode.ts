import { useCallback, useState } from "react";

export type ViewMode = "list" | "cards" | "gantt";

const STORAGE_PREFIX = "cadence.view-mode.";

function read(key: string, fallback: ViewMode): ViewMode {
  try {
    const stored = window.localStorage.getItem(key);
    if (stored === "list" || stored === "cards" || stored === "gantt") return stored;
  } catch {
    // localStorage can be unavailable (private mode); fall back silently.
  }
  return fallback;
}

/**
 * Persisted list/card/gantt preference. Each page passes its own key so the
 * subscription list and the equipment list remember their own layout across
 * reloads.
 */
export function useViewMode(page: string, fallback: ViewMode = "list") {
  const key = STORAGE_PREFIX + page;
  const [mode, setMode] = useState<ViewMode>(() => read(key, fallback));
  const update = useCallback(
    (next: ViewMode) => {
      setMode(next);
      try {
        window.localStorage.setItem(key, next);
      } catch {
        // Ignore: the preference simply will not persist.
      }
    },
    [key],
  );
  return [mode, update] as const;
}
