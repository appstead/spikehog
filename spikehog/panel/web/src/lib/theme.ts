export type Theme = 'light' | 'dark';

const key = 'spikehog.theme';

/** The theme the user picked, or null to follow the system. */
export function storedTheme(): Theme | null {
  let v: string | null;
  try {
    v = localStorage.getItem(key);
  } catch {
    return null;
  }

  return v === 'light' || v === 'dark' ? v : null;
}

export function effectiveTheme(): Theme {
  return storedTheme() ?? (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
}

export function applyTheme(theme: Theme | null): void {
  if (theme === null) {
    delete document.documentElement.dataset.theme;
  } else {
    document.documentElement.dataset.theme = theme;
  }
}

/** Switches to the other theme and remembers the choice in this browser. */
export function toggleTheme(): Theme {
  const next: Theme = effectiveTheme() === 'dark' ? 'light' : 'dark';
  try {
    localStorage.setItem(key, next);
  } catch {
    // private mode: the choice lasts until the page reloads
  }
  applyTheme(next);

  return next;
}
