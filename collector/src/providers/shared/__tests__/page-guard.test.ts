import { describe, expect, it, vi } from 'vitest';
import type { Page } from 'playwright';
import { assertGenericPageCollectible, isCaptchaRedirectUrl, isLoginRedirectUrl, isVerificationPlaceholderTitle } from '../page-guard.js';

describe('provider-neutral page guard', () => {
  it('classifies generic login and verification routes without platform-specific host rules', () => {
    expect(isCaptchaRedirectUrl('https://shop.example.com/verify/challenge')).toBe(true);
    expect(isLoginRedirectUrl('https://login.example.com/sign-in')).toBe(true);
    expect(isCaptchaRedirectUrl('https://detail.1688.com/offer/123.html?x5secdata=abc123')).toBe(false);
    expect(isCaptchaRedirectUrl('https://shop.example.com/product/123?captcha=required')).toBe(true);
  });

  it('keeps generic placeholder-title detection free of 1688-only titles', () => {
    expect(isVerificationPlaceholderTitle('Security verification')).toBe(true);
    expect(isVerificationPlaceholderTitle('\u0031\u0036\u0038\u0038\u9996\u9875')).toBe(false);
    expect(isVerificationPlaceholderTitle('Product detail')).toBe(false);
  });
});


describe('generic page access decision', () => {
  it('rejects a titled verification page even when price-like product content is present', async () => {
    const page = {
      url: () => 'https://shop.example.com/product/123',
      evaluate: vi.fn().mockResolvedValue({
        title: 'Security verification',
        body: 'Verify your identity. Price: $19.99',
        hasPrice: true,
        hasGallery: true,
      }),
    };
    await expect(assertGenericPageCollectible(page as unknown as Page)).rejects.toThrow(
      'PAGE_BLOCKED_OR_VERIFY_REQUIRED:verification_page_title',
    );
  });

  it('accepts a regular product page with a non-placeholder title and product evidence', async () => {
    const page = {
      url: () => 'https://shop.example.com/product/123',
      evaluate: vi.fn().mockResolvedValue({
        title: 'Cotton bedding set',
        body: 'Cotton bedding set Price $19.99',
        hasPrice: true,
        hasGallery: true,
      }),
    };
    await expect(assertGenericPageCollectible(page as unknown as Page)).resolves.toBeUndefined();
  });
});
