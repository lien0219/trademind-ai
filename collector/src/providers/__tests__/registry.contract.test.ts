import { describe, expect, it } from 'vitest';
import contract from '../../../../tests/contracts/collector-providers.json';
import { listProviderPublicMetas } from '../registry.js';

describe('Collector provider catalogue contract', () => {
  it('matches the canonical cross-service provider metadata', () => {
    expect(listProviderPublicMetas()).toEqual(contract);
  });

  it('keeps advertised price capability conservative when price is only diagnostic or unavailable', () => {
    const providers = Object.fromEntries(listProviderPublicMetas().map((provider) => [provider.source, provider]));

    expect(providers['1688'].features).not.toContain('price');
    expect(providers.aliexpress.features).not.toContain('price');
    expect(providers.pinduoduo.features).toContain('price');
    expect(providers.taobao_tmall.features).toContain('price');
    expect(providers.shein_temu).toMatchObject({ status: 'planned', features: [] });
  });
});
