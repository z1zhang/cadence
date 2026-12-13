import { useEffect, useState } from "react";

/**
 * Debounces a rapidly changing value (search boxes). Keeps requests tied to
 * a settled input instead of firing one per keystroke.
 */
export function useDebouncedValue<T>(value: T, delayMs = 250): T {
  const [debounced, setDebounced] = useState(value);

  useEffect(() => {
    const id = window.setTimeout(() => setDebounced(value), delayMs);
    return () => window.clearTimeout(id);
  }, [value, delayMs]);

  return debounced;
}
