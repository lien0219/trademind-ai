import { Link } from '@umijs/max';
import { Alert, Card, Skeleton, Space } from 'antd';
import { useCallback } from 'react';
import { usePermission } from '@/hooks/usePermission';
import { useTenantRead } from '@/hooks/useTenantRead';
import { tr } from '@/i18n';
import { amount, delta, readCash, utcDate } from '@/services/cashFlowReport';
import { PERMISSIONS as P } from '@/utils/permission';

export default function CashPeriod({ start, end, platform, shopId }: { start: string; end: string; platform?: string; shopId?: string }) {
  const { user, can, role } = usePermission();
  const enabled = user?.tenantId !== 0 && ((can(P.SETTLEMENT_VIEW) && can(P.RECEIVABLE_VIEW)) ||
    (!platform && !shopId && role === 'admin' && can(P.PROCUREMENT_VIEW) && can(P.PAYABLE_VIEW)));
  const last = end > utcDate() ? utcDate() : end;
  const load = useCallback(() => readCash({ start, end: last, platform, shopId, view: 'summary' }), [start, last, platform, shopId]);
  const { data, failed, loading } = useTenantRead(load, enabled && start <= last);
  if (!enabled) return null;
  if (failed || start > last) return <Alert type="warning" message={tr('收支查询失败')} />;
  if (loading) return <Skeleton active paragraph={{ rows: 1 }} />;
  return <>{data?.currencies.map((s) => {
    const code = s.currency;
    const params = new URLSearchParams({ start, end: last, currency: code });
    if (shopId) params.set('shopId', shopId);
    if (platform) params.set('platform', platform);
    const gap = s.seven.net == null ? undefined : s.seven.net.startsWith('-') ? s.seven.net.slice(1) : '0';
    const partial = [s.incoming, s.outgoing].some((v) => v && v.missing + v.unconfirmed + v.blocked + v.review > 0);
    return <Card key={code} size="small"><Space wrap size="large">
      <Link to={`/finance/cash-flow?${params}`}>{tr('经营现金流')} · {start} – {last} UTC</Link>
      {(['in', 'out', 'net'] as const).map((k) => <div key={k}>
        {k === 'in' ? tr('销售回款') : k === 'out' ? tr('采购付款') : tr('净现金流')} <strong>{amount(s.current[k], code)}</strong>
        {!partial && <div>Δ {delta(s.current[k], s.previous[k], code)}</div>}
      </div>)}
      <span>{tr('回款逾期')} {amount(s.incoming?.count ? s.incoming.overdue : undefined, code)}</span>
      <span>{tr('采购付款逾期')} {amount(s.outgoing?.count ? s.outgoing.overdue : undefined, code)}</span>
      <span>{tr('已确认收支缺口（今日及未来 7 天）')} {amount(gap, code)}</span>
    </Space>{partial && <Alert type="warning" message={tr('凭据不完整，无法比较。')} />}</Card>;
  })}</>;
}
