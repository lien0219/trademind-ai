import { tr } from '@/i18n';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { ImageProviderCapability } from '@/constants/imageProviders';
import { isProviderSelectable, providersForTask } from '@/constants/imageProviders';
import { fetchImageProviders } from '@/services/imageProviders';

export function useImageProviders(enabled = true) {
  const generation = useRef(0);
  const [caps, setCaps] = useState<ImageProviderCapability[]>([]);
  const [loading, setLoading] = useState(false);

  const reload = useCallback(async () => {
    if (!enabled) return;
    const request = ++generation.current;
    setLoading(true);
    try {
      const list = await fetchImageProviders();
      if (request === generation.current) setCaps(list);
    } catch {
      if (request === generation.current) setCaps([]);
    } finally {
      if (request === generation.current) setLoading(false);
    }
  }, [enabled]);

  useEffect(() => {
    if (enabled) void reload();
    else {
      setCaps([]);
      setLoading(false);
    }
    return () => { ++generation.current; };
  }, [enabled, reload]);

  const optionsForTask = useCallback(
    (taskType: string, includeDefault = true) => {
      const matched = providersForTask(caps, taskType);
      const base = matched.map((c) => ({
        value: c.provider,
        label: c.displayName,
        disabled: !isProviderSelectable(c),
      }));
      if (includeDefault) {
        return [{ value: '', label: tr("默认（跟随「图片 AI」设置）") }, ...base];
      }
      return base;
    },
    [caps],
  );

  return { caps, loading, reload, optionsForTask };
}
