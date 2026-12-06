import { useEffect, useState } from 'react';

export type ThemePreference = 'light' | 'dark' | 'system';
export type AccentPalette = 'indigo' | 'vermilion' | 'emerald' | 'mono';

const THEME_KEY = 'mobius-theme-mode';
const ACCENT_KEY = 'mobius-linear-accent';

function resolveTheme(pref: ThemePreference): 'light' | 'dark' {
  if (pref === 'light' || pref === 'dark') return pref;
  if (typeof window !== 'undefined' && window.matchMedia) {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }
  return 'dark';
}

export function useTheme() {
  const [preference, setPreference] = useState<ThemePreference>(() => {
    try {
      const saved = localStorage.getItem(THEME_KEY);
      if (saved === 'light' || saved === 'dark' || saved === 'system') return saved;
    } catch {
      // ignore
    }
    return 'dark';
  });

  const [accent, setAccent] = useState<AccentPalette>(() => {
    try {
      const saved = localStorage.getItem(ACCENT_KEY);
      if (saved === 'indigo' || saved === 'vermilion' || saved === 'emerald' || saved === 'mono') {
        return saved;
      }
    } catch {
      // ignore
    }
    return 'indigo';
  });

  const [resolved, setResolved] = useState<'light' | 'dark'>(() => resolveTheme(preference));

  useEffect(() => {
    const apply = () => {
      const next = resolveTheme(preference);
      setResolved(next);
      document.documentElement.setAttribute('data-theme', next);
      document.documentElement.classList.toggle('dark', next === 'dark');
    };
    apply();
    try {
      localStorage.setItem(THEME_KEY, preference);
    } catch {
      // ignore
    }
    if (preference !== 'system' || !window.matchMedia) return;
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    mq.addEventListener('change', apply);
    return () => mq.removeEventListener('change', apply);
  }, [preference]);

  useEffect(() => {
    document.documentElement.setAttribute('data-accent', accent);
    try {
      localStorage.setItem(ACCENT_KEY, accent);
    } catch {
      // ignore
    }
  }, [accent]);

  const toggle = () => {
    setPreference(resolved === 'dark' ? 'light' : 'dark');
  };

  return { preference, resolved, accent, setPreference, setAccent, toggle };
}
