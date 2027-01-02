import { useCallback, useEffect, useRef, useState } from 'react';

/** Ignore late responses after navigation or a newer refresh. Retries are manual. */
export function useSettingsRead<T>(read: () => Promise<T>) {
  const [data, setData] = useState<T>();
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const sequence = useRef(0);

  const reload = useCallback(async () => {
    const request = ++sequence.current;
    setLoading(true);
    setFailed(false);
    try {
      const result = await read();
      if (request === sequence.current) setData(result);
    } catch {
      if (request === sequence.current) setFailed(true);
    } finally {
      if (request === sequence.current) setLoading(false);
    }
  }, [read]);

  useEffect(() => {
    void reload();
    return () => { sequence.current += 1; };
  }, [reload]);

  return { data, setData, loading, failed, reload };
}
