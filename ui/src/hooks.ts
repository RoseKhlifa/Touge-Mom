import { useEffect, useState } from 'react';

/** useNow re-renders every interval while active, for clocks that tick. */
export function useNow(active: boolean, interval = 1000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return undefined;
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), interval);
    return () => window.clearInterval(timer);
  }, [active, interval]);
  return now;
}

/** The version the service put into the page, for a window without client settings. */
export function pageVersion(): string {
  return document.querySelector<HTMLMetaElement>('meta[name="app-version"]')?.content.trim() ?? '';
}
