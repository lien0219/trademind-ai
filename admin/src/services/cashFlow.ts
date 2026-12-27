import { getWithParams, postJSON } from './request';

export type Side = 'in' | 'out';
export type Amounts = Partial<Record<Side | 'net', string>>;
export type Dimension = { direction: Side; currency: string; platform?: string; party?: string; partyId?: string; warehouse?: string; warehouseId?: string };
export type Stats = {
  count: number; unconfirmed: number; blocked: number; review: number; missing: number;
  settled: number; partial: number; unpaid: number; dueCount: number; lateCount: number; lateDays: number;
  confirmed: string; paid: string; open: string; excess: string; dueAmount: string; overdue: string;
  today: string; seven: string; thirty: string; period: string; prior: string; aging: string[];
  early: number; onTime: number; late: number; samples: number; days: number; maxDays: number | null;
  weight: string; weightedDays: string; closedSamples: number; closedDays: number; excluded: number;
};
export type Group = Dimension & Stats;
export type Summary = {
  currency: string; scale: number; current: Amounts; previous: Amounts; today: Amounts; seven: Amounts; thirty: Amounts;
  incoming?: Stats; outgoing?: Stats; trend: (Amounts & { date: string })[];
};
export type Detail = Dimension & {
  id: string; number: string; state: string; first?: string; last?: string; due?: string; confirmed?: string; open?: string; excess?: string; adjusted?: string; creditSince?: string;
  entryId?: string; reference?: string; actor?: string; amount?: string; occurredOn?: string; createdAt?: string; reversal?: string; cycle?: number;
};
export type CashReport = {
  asOf: string; start: string; end: string; basis: string; enterprise: boolean; currencies: Summary[]; groups: Group[]; rows: Detail[]; total: number;
};
export type CashParams = {
  start: string; end: string; basis?: string; interval?: string; currency?: string; platform?: string; shopId?: string;
  supplierId?: string; warehouseId?: string; direction?: string; group?: string; page?: number; view?: string;
};
export type Forecast = { id: string; createdBy: string; createdAt: string; start: string; end: string; currency: string; rule: string };
export type ForecastSource = Detail & {
  expected?: string; actual?: string; added?: boolean; changed?: boolean; adjustment?: boolean; reversed?: boolean; stillOpen?: string; early?: number; delayed?: number;
};
export type Comparison = Forecast & {
  status: 'ongoing' | 'incomplete' | 'complete'; expected: Amounts; gap: string; actual?: Amounts; actualGap?: string; delta?: Amounts;
  blocked: number; review: number; unconfirmed: number; sources: ForecastSource[]; total: number;
};
const path = '/api/v1/finance/cash-flow';
const snapshots = `${path}/snapshots`;
export const queryCashFlow = (params: CashParams) => getWithParams<CashReport>(path, params);
export const listForecasts = (page: number) => getWithParams<Forecast[]>(snapshots, { page });
export const compareForecast = (id: string, page: number) => getWithParams<Comparison>(`${snapshots}/${encodeURIComponent(id)}`, { page });
export const saveForecast = (body: { currency: string; days: number; idempotencyKey: string }) => postJSON<Forecast>(snapshots, body);
