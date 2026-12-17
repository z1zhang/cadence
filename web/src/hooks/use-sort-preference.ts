import { useCallback, useState } from "react";

const STORAGE_PREFIX = "cadence.sort.";

/**
 * Persisted sort preference. Each page passes its own key so subscriptions
 * and equipment remember their sort choice independently across reloads.
 */
export function useSortPreference<T extends string>(
  page: string,
  fallback: T,
  options: readonly T[],
) {
  const key = STORAGE_PREFIX + page;
  const [sort, setSort] = useState<T>(() => {
    try {
      const stored = window.localStorage.getItem(key);
      if (stored && options.includes(stored as T)) return stored as T;
    } catch {
      // localStorage can be unavailable (private mode); fall back silently.
    }
    return fallback;
  });
  const update = useCallback(
    (next: T) => {
      setSort(next);
      try {
        window.localStorage.setItem(key, next);
      } catch {
        // Ignore: the preference simply will not persist.
      }
    },
    [key],
  );
  return [sort, update] as const;
}
