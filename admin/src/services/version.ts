import { getWithParams } from './request';

export async function getLatestVersion(signal: AbortSignal): Promise<string> {
  const data = await getWithParams<{ version: string }>('/api/v1/version/latest', undefined, signal);
  if (typeof data?.version !== 'string' || data.version.length > 48 || !/^\d+\.\d+\.\d+$/.test(data.version)) {
    throw new Error('Invalid release version');
  }
  return data.version;
}
