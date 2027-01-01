import { useEffect, useState } from 'react';
import { createTenantReadGuard } from '@/utils/tenantAsync';

// A new request identity hides the previous result even before the effect runs.
// Keep failures independent: reloading a source never retries the other sources.
export function useTenantRead<T>(load: () => Promise<T>, enabled = true) {
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<{ load: typeof load; attempt: number; data?: T; failed: boolean }>();
  useEffect(() => {
    if (!enabled) { setState(undefined); return; }
    const guard = createTenantReadGuard();
    const current = guard.begin();
    void load().then((data) => {
      if (current()) setState({ load, attempt, data, failed: false });
    }).catch(() => {
      if (current()) setState({ load, attempt, failed: true });
    });
    return () => guard.invalidate();
  }, [load, enabled, attempt]);
  const result = enabled && state?.load === load && state.attempt === attempt ? state : undefined;
  return { data: result?.data, loading: enabled && !result, failed: !!result?.failed, retry: () => {
    if (result) setAttempt((n) => n === attempt ? n + 1 : n);
  } };
}
