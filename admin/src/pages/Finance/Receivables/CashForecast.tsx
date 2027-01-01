import { Alert, Button, Card, Empty, Skeleton, Typography } from 'antd';
import { ErrorAlert } from '@/components/ui';
import { useTenantRead } from '@/hooks/useTenantRead';
import { tr, trFormat } from '@/i18n';
import { amount, excludedForecastCount, readCashSummary } from '@/services/cashFlowReport';

const columns = ['today', 'seven', 'thirty'] as const;
const labels = { today: () => tr('今日到期'), seven: () => tr('截至第 7 天'), thirty: () => tr('截至第 30 天') };

async function readForecast() {
  const report = await readCashSummary();
  const excluded = report.currencies.reduce((n, s) => n + excludedForecastCount(s.incoming) + excludedForecastCount(s.outgoing), 0);
  const plan = report.currencies.filter((s) => s.incoming?.open !== '0' || s.outgoing?.open !== '0' ||
    excludedForecastCount(s.incoming) || excludedForecastCount(s.outgoing));
  return { plan, date: report.asOf.slice(0, 10), excluded };
}

export default function CashForecast({ currency }: { currency?: string }) {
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
      {[...data.plan].sort((a, b) => Number(b.currency === currency) - Number(a.currency === currency)).map((item) => <Card size="small" key={item.currency} title={`${item.currency} · ${data.date} UTC`}>
        {item.today.net == null && <Typography.Text type="warning">{tr('来源数据不完整')}</Typography.Text>}
        <div className="tm-ar-plan">{columns.map((key) => {
          const flow = item[key];
          const show = (value?: string) => amount(value, item.currency);
          return <div key={key}>
            <Typography.Text type="secondary">{labels[key]()}</Typography.Text>
            <div className="tm-ar-entry"><span>{tr('预计回款')}</span><span>{show(flow.in)}</span></div>
            <div className="tm-ar-entry"><span>{tr('计划应付')}</span><span>{show(flow.out)}</span></div>
            <div className="tm-ar-entry"><strong>{tr('收支差额')}</strong>
              <Typography.Text strong type={flow.net?.startsWith('-') ? 'danger' : undefined}>{show(flow.net)}</Typography.Text></div>
          </div>;
        })}</div>
      </Card>)}
    </>}
  </>;
}
