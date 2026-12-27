import { describe, expect, it } from 'vitest';
import { connectionTemplate } from './templates';
import { cents, checkTools, toolOptions } from './labels';

describe('MCP tool selection', () => {
  it('requires every underlying tool for a workflow', async () => {
    await expect(checkTools(['run_operations_review', 'get_profit_analysis'])).rejects.toThrow();
    await expect(checkTools(['batch_check_product_readiness'])).rejects.toThrow();
    await expect(
      checkTools([
        'run_operations_review',
        'get_profit_analysis',
        'list_order_exceptions',
        'get_inventory_turnover',
      ]),
    ).resolves.toBeUndefined();
  });
  it('does not invent ungranted tools', () => {
    const groups = toolOptions([{ name: 'get_order', description: 'Order', mode: 'read' }]);
    expect(groups.map(({ options }) => options.map(({ value }) => value))).toEqual([['get_order']]);
  });
});

describe('MCP connection and approval formatting', () => {
  it('keeps exact procurement hundredths beyond the JS integer limit', () => {
    expect(cents('9007199254740993')).toBe('90071992547409.93');
    expect(cents('-1')).toBe('-0.01');
    expect(cents(undefined)).toBe('—');
  });
  it('uses a client-managed credential placeholder only', () => {
    for (const target of ['Cursor', 'Claude Code', 'JSON', 'Codex'] as const) {
      for (const local of [true, false]) {
        const result = connectionTemplate(target, 'https://erp.example.test/api/mcp', local);
        expect(result).toContain('TRADEMIND_MCP_TOKEN');
        expect(result).not.toContain('tm1_');
        if (target !== 'Codex') expect(JSON.parse(result).mcpServers.trademind).toBeDefined();
      }
    }
  });
});
