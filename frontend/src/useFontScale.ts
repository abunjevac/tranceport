import { useCallback, useEffect, useRef, useState } from 'react';

import { api, type Settings } from './api';

export const MIN_SCALE = 50;
export const MAX_SCALE = 300;

const DEFAULT_SCALE = 100;
const STEP = 10;

const clamp = (n: number) => Math.min(MAX_SCALE, Math.max(MIN_SCALE, n));

// useFontScale applies a persisted UI zoom (percent) and handles Ctrl +/-/0 and Ctrl+wheel.
export function useFontScale(settings: Settings | undefined) {
  const [scale, setScale] = useState(DEFAULT_SCALE);
  const loaded = useRef(false);

  useEffect(() => {
    if (settings && !loaded.current) {
      loaded.current = true;
      setScale(settings.fontScale || DEFAULT_SCALE);
    }
  }, [settings]);

  const change = useCallback((next: number) => {
    const value = clamp(next);

    setScale(value);
    api.SetFontScale(value).catch(() => undefined);
  }, []);

  useEffect(() => {
    document.documentElement.style.zoom = String(scale / 100);
  }, [scale]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey)) {
        return;
      }

      if (e.key === '+' || e.key === '=') {
        e.preventDefault();
        change(scale + STEP);
      } else if (e.key === '-') {
        e.preventDefault();
        change(scale - STEP);
      } else if (e.key === '0') {
        e.preventDefault();
        change(DEFAULT_SCALE);
      }
    };

    const onWheel = (e: WheelEvent) => {
      if (e.ctrlKey || e.metaKey) {
        e.preventDefault();
        change(scale + (e.deltaY < 0 ? STEP : -STEP));
      }
    };

    window.addEventListener('keydown', onKey);
    window.addEventListener('wheel', onWheel, { passive: false });

    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('wheel', onWheel);
    };
  }, [scale, change]);

  return { scale, change };
}
