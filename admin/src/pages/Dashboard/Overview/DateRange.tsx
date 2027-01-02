import { SwapRightOutlined } from '@ant-design/icons';
import { ConfigProvider, DatePicker, Grid } from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { tr } from '@/i18n';
import type { ReportingWindow } from './report';

const format = 'YYYY-MM-DD';

export default function DateRange({ period, change }: {
  period: ReportingWindow;
  change: (next: { analysisDays?: string; start?: string; end?: string }) => void;
}) {
  const { from, through, today, valid, preset } = period;
  const wide = Grid.useBreakpoint().xl;
  const presets = [['1', tr('今日')], ['7', tr('近 7 天')], ['30', tr('近 30 天')]];
  const quick = (analysisDays: string) => change({ analysisDays, start: undefined, end: undefined });
  const custom = (start: string, end: string) => change({ start, end, analysisDays: undefined });
  const maxDate = dayjs(today);
  const selectDay = (side: 'start' | 'end', date: Dayjs | null) => {
    if (!date) return quick('7');
    const next = date.format(format);
    if (side === 'start') custom(next, valid && through >= next ? through : next);
    else custom(valid && from <= next ? from : next, next);
  };
  return <>
    <div className="tm-dash-presets" role="group" aria-label={tr('统计周期')}>
      {presets.map(([value, label]) => <button key={value} type="button" aria-pressed={preset === value}
        onClick={() => quick(value)}>{label}</button>)}
    </div>
    <div className="tm-dash-dates" role="group" aria-label={tr('自定义日期')}>
      {wide ? <DatePicker.RangePicker
        aria-label={tr('下单日期范围')} format={format} maxDate={maxDate}
        placeholder={[tr('开始日期'), tr('结束日期')]}
        value={valid ? [dayjs(from), dayjs(through)] : null}
        onChange={(range, [start, end]) => range ? custom(start, end) : quick('7')}
      /> : <ConfigProvider theme={{ components: { DatePicker: { cellWidth: 40 } } }}>
        <DatePicker aria-label={tr('开始日期')} placeholder={tr('开始日期')} inputReadOnly
          value={valid ? dayjs(from) : null} maxDate={maxDate}
          onChange={(date) => selectDay('start', date)} />
        <SwapRightOutlined aria-hidden />
        <DatePicker aria-label={tr('结束日期')} placeholder={tr('结束日期')} inputReadOnly
          value={valid ? dayjs(through) : null} maxDate={maxDate}
          onChange={(date) => selectDay('end', date)} />
      </ConfigProvider>}
    </div>
  </>;
}
