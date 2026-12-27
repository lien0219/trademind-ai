import { getJSON, postJSON, putJSON } from './request';

export type McpTool = {
  name: string;
  mode: 'read' | 'draft' | 'job';
  description: string;
  module?: string;
  risk?: string;
  steps?: string[];
  permissions?: string[];
  adminOnly?: boolean;
  example?: object;
  outputExample?: object;
  inputSchema?: object;
  outputSchema?: object;
  heavy?: boolean;
};
export type McpPolicy = {
  version: number;
  enabled: boolean;
  rpm: number;
  tools: string[];
  dailyLimit: number;
  concurrency: number;
  heavyLimit: number;
  batchLimit: number;
  aiBudget: number;
  aiReserve: number;
  retentionDays: number;
};
export type McpGrant = {
  name: string;
  tools: string[];
  redirect?: string;
  days: number;
  rpm?: number;
  dailyLimit?: number;
  note?: string;
};
export type McpClient = Omit<McpGrant, 'days'> & {
  id: string;
  owner: string;
  expiresAt: string;
  revokedAt?: string;
  mine: boolean;
  revision: number;
  paused: boolean;
  state: string;
  lastNetwork?: string;
  lastUsedAt?: string;
  tokenUntil?: string;
};
export type McpReview = {
  id: string;
  clientId: string;
  tool: string;
  status: string;
  createdAt: string;
  resultId?: string;
  payload?: Record<string, unknown>;
  reservation?: number;
};
export type McpEvent = {
  id: string;
  owner: string;
  clientId: string;
  action: string;
  status: string;
  createdAt: string;
  reviewId?: string;
  durationMs: number;
  traceId?: string;
  errorCode?: string;
  summary?: string;
  kind?: string;
};
export type McpOverview = {
  policy: McpPolicy;
  clients: McpClient[];
  events: McpEvent[];
  reviews: McpReview[];
  tools: McpTool[];
  canManage: boolean;
  canCreate: boolean;
  endpoint: string;
  oauth: boolean;
  stopped: boolean;
  schemaVersion: string;
};
type Bucket = { key: string; count: number; failures: number };
export type McpStats = {
  today: {
    calls: number;
    active: number;
    success: number;
    failed: number;
    p95: number | null;
    average: number | null;
    heavy: number;
    stuck: number;
  };
  limited: number;
  reserved?: number;
  asOf: string;
  trend: Bucket[];
  action: Bucket[];
  error_code: Bucket[];
};
export type McpPreview = {
  productId?: string;
  beforeTitle?: string;
  beforeDescription?: string;
  title?: string;
  description?: string;
  imageId?: string;
  operation?: string;
  offerId?: string;
  warehouse?: string;
  currency?: string;
  stale: boolean;
  lines?: {
    lineId: string;
    sku: string;
    productTitle: string;
    supplier: string;
    quantity: number;
    currency: string;
    minOrderQty: number;
    unitCostMinor: string;
    subtotalMinor: string;
    blocked: boolean;
    status: string;
  }[];
  totals?: Record<string, string>;
  policyVersion?: number;
  reserveCents?: number;
  budgetCents?: number;
};
export type McpChange = 'pause' | 'resume' | 'rotate' | 'edit';
type Credential = { client: McpClient; token: string };
const path = '/api/v1/tenant/mcp';
export const getMcp = () => getJSON<McpOverview>(path);
export const getStats = () => getJSON<McpStats>(`${path}/stats`);
export const getEvents = (query: string) =>
  getJSON<{ total: number; list: McpEvent[] }>(`${path}/events?${query}`);
export const diagnoseMcp = (id?: string) =>
  getJSON<{ enabled: boolean; tools: string[]; jobs: boolean; version: string }>(
    `${path}/diagnostics${id ? `?clientId=${encodeURIComponent(id)}` : ''}`,
  );
export const savePolicy = (body: McpPolicy) => putJSON<McpPolicy>(`${path}/policy`, body);
export const issueClient = (body: McpGrant) => postJSON<Credential>(`${path}/clients`, body);
export const changeClient = (client: McpClient, action: McpChange, grant?: McpGrant) =>
  postJSON<Credential>(`${path}/clients/${encodeURIComponent(client.id)}/manage`, {
    action,
    revision: client.revision,
    grant,
  });
export const revokeClient = (id: string) => postJSON(`${path}/clients/${encodeURIComponent(id)}/revoke`, {});
export const previewReview = (id: string) =>
  getJSON<McpPreview>(`${path}/reviews/${encodeURIComponent(id)}/preview`);
export const reconcileReview = (id: string) =>
  postJSON<{ status: string }>(`${path}/reviews/${encodeURIComponent(id)}/reconcile`, {});
export const decideReview = (id: string, decision: 'approve' | 'reject', policyVersion?: number) =>
  postJSON<{ status: string }>(`${path}/reviews/${encodeURIComponent(id)}/decide`, {
    decision,
    policyVersion,
  });
export const grantConsent = (input: Record<string, string>) =>
  postJSON<{ location: string }>(`${path}/consent`, input);
