import { describe, expect, it } from 'vitest';
import { throwIfUpstreamRateLimited } from '../http-status.js';

describe('upstream HTTP rate-limit classification', () => {
  it('preserves a distinct non-retryable rate-limit code for HTTP 429', () => {
    expect(() => throwIfUpstreamRateLimited(429, '1688'))
      .toThrowError('RATE_LIMITED:1688_upstream_http_429');
  });

  it.each([undefined, 200, 401, 403, 500])('does not classify status %s as rate-limited', (status) => {
    expect(() => throwIfUpstreamRateLimited(status, '1688')).not.toThrow();
  });
});
