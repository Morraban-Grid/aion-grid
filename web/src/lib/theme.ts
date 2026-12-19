import { useCallback, useEffect, useState } from 'react';

// The same key and rule as public/theme.js (ADR-0139).
const key = 'aion-theme';
const systemQuery = '(prefers-color-scheme: dark)';

function stored(): boolean | null {
  try {
    const value = localStorage.getItem(key);
    return value === 'dark' || value === 'light' ? value === 'dark' : null;
  } catch {
    return null;
  }
}

export function useTheme() {
  // null until the person picks.
  const [picked, setPicked] = useState(stored);
  const [system, setSystem] = useState(() => window.matchMedia(systemQuery).matches);
  const dark = picked ?? system;

  useEffect(() => {
    const query = window.matchMedia(systemQuery);
    const changed = (event: { matches: boolean }) => setSystem(event.matches);
    query.addEventListener('change', changed);
    return () => query.removeEventListener('change', changed);
  }, []);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
  }, [dark]);

  const toggle = useCallback(() => {
    setPicked(!dark);
    try {
      localStorage.setItem(key, dark ? 'light' : 'dark');
    } catch {
      // The choice lasts for the visit.
    }
  }, [dark]);

  return { dark, toggle };
}
