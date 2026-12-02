/** Preserve upstream 429 as a distinct fail-closed result; callers must not retry automatically. */
export function throwIfUpstreamRateLimited(status: number | undefined, source: string): void {
  if (status === 429) {
    throw new Error(`RATE_LIMITED:${source}_upstream_http_429`);
  }
}
