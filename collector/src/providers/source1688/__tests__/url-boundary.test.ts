import { describe, expect, it, vi } from 'vitest';
import { isLikelyOfferPath } from '../alibaba-1688.js';
import { assert1688PageCollectible, is1688ChallengeUrl } from '../access-guard.js';

describe('1688 offer URL boundary', () => {
  it('accepts offer details and rejects non-offer pages on the same host', () => {
    expect(isLikelyOfferPath('https://detail.1688.com/offer/1048021652334.html')).toBe(true);
    expect(isLikelyOfferPath('https://detail.1688.com/page/index.html')).toBe(false);
    expect(isLikelyOfferPath('https://detail.1688.com/offer/0.html')).toBe(false);
    expect(isLikelyOfferPath('https://user:pass@detail.1688.com/offer/123.html')).toBe(false);
    expect(isLikelyOfferPath('https://detail.1688.com/offer/not-an-id.html')).toBe(false);
    expect(isLikelyOfferPath('https://www.example.com/offer/123.html')).toBe(false);
  });
});


describe('1688 authentication and challenge URL boundary', () => {
  it('detects 1688 challenge markers without treating ordinary offers as blocked', () => {
    expect(is1688ChallengeUrl('https://detail.1688.com/offer/1.html?x5secdata=abc')).toBe(true);
    expect(is1688ChallengeUrl('https://passport.1688.com/login.htm')).toBe(true);
    expect(is1688ChallengeUrl('https://detail.1688.com/offer/1.html')).toBe(false);
  });
});


describe('1688 anonymous and profile access boundary', () => {
  it('allows visible public product fields even when a login prompt is also present', async () => {
    const page = {
      url: () => 'https://detail.1688.com/offer/1048021652334.html',
      evaluate: vi.fn()
        .mockResolvedValueOnce({
          loggedInHit: false,
          notLoggedInHit: true,
          verificationHit: false,
          pageAnomaly: false,
          pageTitle: 'Offer detail',
          pageHref: 'https://detail.1688.com/offer/1048021652334.html',
          bodySnippet: 'Please log in',
        })
        .mockResolvedValueOnce(true),
    };
    await expect(assert1688PageCollectible(page as never)).resolves.toBeUndefined();
  });

  it('classifies a login wall without visible product fields as login-required', async () => {
    const page = {
      url: () => 'https://detail.1688.com/offer/1048021652334.html',
      evaluate: vi.fn()
        .mockResolvedValueOnce({
          loggedInHit: false,
          notLoggedInHit: true,
          verificationHit: false,
          pageAnomaly: false,
          pageTitle: 'Offer detail',
          pageHref: 'https://detail.1688.com/offer/1048021652334.html',
          bodySnippet: 'Please log in',
        })
        .mockResolvedValueOnce(false),
    };
    await expect(assert1688PageCollectible(page as never)).rejects.toThrow('LOGIN_REQUIRED:1688_login_required');
  });
});
