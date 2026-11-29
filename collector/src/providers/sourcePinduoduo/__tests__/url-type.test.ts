import { describe, expect, it } from 'vitest';
import { classifyPinduoduoUrl, unsupportedPinduoduoUrlMessage,
  wholesaleLoginSuggestion,
  wholesaleUrlHint,
} from '../url-type.js';

describe('Pinduoduo access guidance', () => {
  it('marks ordinary mobile consumer detail pages as unsupported', () => {
    expect(unsupportedPinduoduoUrlMessage('goods_detail')).toContain('当前未支持');
  });

  it('recognizes only Pifa detail URLs with a numeric product id', () => {
    expect(classifyPinduoduoUrl('https://pifa.pinduoduo.com/goods/detail/?gid=123')).toBe('wholesale_detail');
    expect(classifyPinduoduoUrl('https://pifa.pinduoduo.com/goods/detail/')).toBe('unknown');
    expect(classifyPinduoduoUrl('https://pifa.pinduoduo.com/goods/detail/?gid=0')).toBe('unknown');
    expect(classifyPinduoduoUrl('https://pifa.pinduoduo.com/goods/list/?gid=123')).toBe('unknown');
  });

  it('keeps login recovery within the implemented wholesale detail scope', () => {
    expect(wholesaleLoginSuggestion()).toContain('批发商品详情页');
    expect(wholesaleLoginSuggestion()).not.toContain('普通商品');
    expect(wholesaleUrlHint()).not.toContain('普通商品详情页');
  });
});
