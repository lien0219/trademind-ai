export type CashWindow = Record<'today' | 'nextSeven' | 'nextThirty' | 'overdue', string>;
export type CashPlan = Record<string, CashWindow>;
