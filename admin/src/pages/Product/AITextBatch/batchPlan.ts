import type { CheckBatchResponse, TextGenerationOptions } from '@/services/aiProductText';

export type OperationChoice = 'title' | 'description' | 'both';
export type GenerationFields = Omit<TextGenerationOptions, 'keywords' | 'forbiddenWords'> & {
  keywords?: string;
  forbiddenWords?: string;
};

export const presets = {
  compact: { language: 'en', tone: 'concise', maxLength: 80 },
  professional: { language: 'zh', tone: 'professional', maxLength: 120 },
  friendly: { language: 'ja', tone: 'friendly', maxLength: 100 },
} as const;

export function withPreset(fields: GenerationFields, preset: keyof typeof presets, choice: OperationChoice): GenerationFields {
  const { language, tone, maxLength } = presets[preset];
  return { ...fields, language, tone, ...(choice === 'description' ? {} : { maxLength }) };
}

export function parseProductIds(search: string): string[] {
  const raw = new URLSearchParams(search).get('productIds') || '';
  return [...new Set(raw.split(',').map((id) => id.trim()).filter(Boolean))];
}

function splitTerms(value?: string) {
  return [...new Set((value || '').split(/[,，]/).map((term) => term.trim()).filter(Boolean))];
}

export function buildBatchPlan(ids: string[], choice: OperationChoice, fields: GenerationFields) {
  return {
    productIds: [...ids],
    operationTypes: choice === 'both' ? ['title', 'description'] : [choice],
    options: { ...fields, keywords: splitTerms(fields.keywords), forbiddenWords: splitTerms(fields.forbiddenWords) },
  };
}

export type BatchPlan = ReturnType<typeof buildBatchPlan>;

// The API sorts operation types. Compare the full product × operation set, not row positions.
export function checkMatchesPlan(plan: BatchPlan, result: CheckBatchResponse | null) {
  if (!result?.summary || !Array.isArray(result.items) || !result.items.length) return false;
  const { summary, items } = result;
  if (summary.productCount !== plan.productIds.length || summary.itemCount !== items.length || summary.blockedCount !== 0) return false;
  const pending = new Set(plan.productIds.flatMap((id) => plan.operationTypes.map((op) => `${id}:${op}`)));
  let warnings = 0;
  for (const row of items) {
    if (!row || !pending.delete(`${row.productId}:${row.operationType}`)) return false;
    if (row.status === 'warning') warnings++;
    else if (row.status !== 'ready') return false;
  }
  return pending.size === 0 && summary.warningCount === warnings && summary.readyCount === items.length - warnings;
}
