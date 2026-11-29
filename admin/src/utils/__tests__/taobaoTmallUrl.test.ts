import { describe, expect, it } from 'vitest';
import { classifyTaobaoTmallUrl } from '../taobaoTmallUrl';

describe('Taobao/Tmall product URL boundary', () => {
  it('requires a supported product path and identifier', () => {
    expect(classifyTaobaoTmallUrl('https://item.taobao.com/item.htm?id=123')).toBe('product_detail');
    expect(classifyTaobaoTmallUrl('https://detail.tmall.com/item.htm?id=123')).toBe('product_detail');
    expect(classifyTaobaoTmallUrl('https://world.taobao.com/item/123.htm')).toBe('product_detail');
    expect(classifyTaobaoTmallUrl('https://item.taobao.com/login')).toBe('unsupported_taobao');
    expect(classifyTaobaoTmallUrl('https://item.taobao.com/item.htm')).toBe('unsupported_taobao');
    expect(classifyTaobaoTmallUrl('https://item.taobao.com/item.htm?id=0')).toBe('unsupported_taobao');
    expect(classifyTaobaoTmallUrl('https://item.taobao.com/item.htm?id=abc')).toBe('unsupported_taobao');
    expect(classifyTaobaoTmallUrl('https://world.taobao.com/item/abc.htm')).toBe('unsupported_taobao');
    expect(classifyTaobaoTmallUrl('https://world.taobao.com/store/123.htm')).toBe('unsupported_taobao');
    expect(classifyTaobaoTmallUrl('https://user:pass@item.taobao.com/item.htm?id=123')).toBe('invalid');
  });
});
