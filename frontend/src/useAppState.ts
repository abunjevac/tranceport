import { useCallback, useEffect, useState } from 'react';

import { type AppState, api, on } from './api';

export type Progress = Record<string, { done: number; total: number }>;

export function useAppState() {
  const [state, setState] = useState<AppState | null>(null);
  const [progress, setProgress] = useState<Progress>({});

  const refresh = useCallback(async () => {
    setState(await api.GetState());
  }, []);

  useEffect(() => {
    refresh();

    const offChanged = on('changed', () => {
      refresh();
    });

    const offProgress = on('progress', (id: string, done: number, total: number) => {
      setProgress((p) => ({ ...p, [id]: { done, total } }));
    });

    const timer = setInterval(refresh, 5000); // keeps nearby devices and window expiry fresh

    return () => {
      offChanged();
      offProgress();
      clearInterval(timer);
    };
  }, [refresh]);

  return { state, progress, refresh };
}
