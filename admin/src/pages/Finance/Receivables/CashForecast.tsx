import { Alert, Button, Card, Empty, Skeleton, Typography } from 'antd';
import { ErrorAlert } from '@/components/ui';
import { useTenantRead } from '@/hooks/useTenantRead';
import { tr, trFormat } from '@/i18n';
import { getPayableRegister } from '@/services/payables';
import { currencyMinorExponent } from '@/services/profitability';
import { getReceivables } from '@/services/receivables';
import { comparePlans, formatCash, type CashPeriod } from '@/utils/cashPlan';

const columns: Record<CashPeriod, () => string> = {
  today: () => tr('今日到期'), nextSeven: () => tr('截至第 7 天'), nextThirty: () => tr('截至第 30 天'),
};

async function readForecast() {
  const [ar, ap] = await Promise.all([getReceivables({ mode: 'summary' }), getPayableRegister({ mode: 'forecast' })]);
  const plan = comparePlans(ar, ap, currencyMinorExponent);
  if (!plan || !Array.isArray(ar.rows) || ar.rows.length || !Array.isArray(ap.orders) || ap.orders.length) throw new Error('Invalid forecast');
  const ignored = [ar.counts.unconfirmed, ar.counts.blocked, ar.counts.review, ap.counts.unconfirmed, ap.counts.blocked];
  return { plan, date: ar.asOf.slice(0, 10), excluded: ignored.reduce((sum, n) => sum + n, 0) };
}

export default function CashForecast() {
  const { data, failed, retry, loading } = useTenantRead(readForecast);
  return <>
    <div className="tm-ar-heading">
      <Typography.Text>{tr('按全企业已确认到期金额累计，不含逾期、期初现金及其他收支。')}</Typography.Text>
      <Button loading={loading} onClick={retry}>{tr('刷新')}</Button>
    </div>
    {failed && <ErrorAlert title={tr('资金预测不可用，请核对权限和查询范围。')} />}
    {loading && <Skeleton active />}
    {data && <>
      {data.excluded > 0 && <Alert type="warning" showIcon message={trFormat('未计入 {count} 笔待确认、待复核或异常单据', { count: data.excluded })} />}
      {!data.plan.length && <Empty description={tr('暂无已确认的未结余额')} />}
      {data.plan.map((item) => <Card size="small" key={item.currency} title={`${item.currency} · ${data.date} UTC`}>
        <div className="tm-ar-plan">{(Object.keys(columns) as CashPeriod[]).map((key) => {
          const flow = item[key];
          const show = (value: bigint) => formatCash(value, item.currency, item.scale);
          return <div key={key}>
            <Typography.Text type="secondary">{columns[key]()}</Typography.Text>
            <div className="tm-ar-entry"><span>{tr('预计回款')}</span><span>{show(flow.received)}</span></div>
            <div className="tm-ar-entry"><span>{tr('计划应付')}</span><span>{show(flow.paid)}</span></div>
            <div className="tm-ar-entry"><strong>{tr('收支差额')}</strong>
              <Typography.Text strong type={flow.difference < 0n ? 'danger' : undefined}>{show(flow.difference)}</Typography.Text></div>
          </div>;
        })}</div>
      </Card>)}
    </>}
  </>;
}
