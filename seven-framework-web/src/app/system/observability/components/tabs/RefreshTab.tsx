import { useState } from 'react';
import { Alert, Button, Empty, Skeleton } from 'antd';
import {
  PauseCircleOutlined,
  PlayCircleOutlined,
  CheckCircleFilled,
  ReloadOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import type { EChartsOption } from 'echarts';
import { getRefreshMetrics, type RefreshSample } from '@/api/observabilityController';
import { useBrandColor } from '@/hooks/useBrandColor';
import { BaseEChart } from '../BaseEChart';
import { averageWait, successRate, usage, plotSamples } from '../refreshValues';
import './refresh.css';

const ms = (n: number | null) =>
  n === null ? '—' : n > 0 && n < 0.1 ? '<0.1 ms' : `${+n.toFixed(1)} ms`;
const percent = (n: number | null) =>
  n === null ? '—' : n > 99.9 && n < 100 ? '>99.9%' : `${+n.toFixed(1)}%`;
const clock = (at: string) => new Date(at).toLocaleTimeString('zh-CN', { hour12: false });
type Metric = 'permits' | 'queue' | 'pool' | 'success';
type Series = [string, (p: RefreshSample) => number | null];
const metrics: Record<Metric, { title: string; unit: string; series: Series[] }> = {
  permits: {
    title: '并发额度',
    unit: '个',
    series: [
      ['占用峰值', (p) => p.peak],
      ['额度上限', (p) => p.limit],
    ],
  },
  queue: {
    title: '排队耗时',
    unit: 'ms',
    series: [
      ['平均等待', averageWait],
      ['最长等待', (p) => (Number(p.waitCount) ? p.maxWaitMs : null)],
    ],
  },
  pool: {
    title: '连接池使用率',
    unit: '%',
    series: [['占用峰值', (p) => usage(p.poolPeak, p.poolLimit)]],
  },
  success: { title: '权限刷新成功率', unit: '%', series: [['接口成功率', successRate]] },
};

function History({
  points,
  interval,
  metric,
}: {
  points: RefreshSample[];
  interval: number;
  metric: Metric;
}) {
  const brand = useBrandColor();
  const { title, series, unit } = metrics[metric];
  const lines = series.map(([name, read]) => ({ name, data: plotSamples(points, interval, read) }));
  const colors = [brand, '#d97706'];
  const onlyPoint = points.length === 1 ? Date.parse(points[0].at) : undefined;
  const option: EChartsOption = {
    animation: false,
    color: colors,
    grid: { left: 8, top: 22, bottom: 8, right: 16, containLabel: true },
    tooltip: {
      trigger: 'axis',
      confine: true,
      valueFormatter: (value) => {
        const n = Array.isArray(value) ? value[1] : value;
        if (n == null) return '—';
        return unit === 'ms' ? ms(Number(n)) : unit === '%' ? percent(Number(n)) : String(n);
      },
    },
    xAxis: {
      type: 'time',
      min: onlyPoint ? onlyPoint - interval * 1000 : undefined,
      max: onlyPoint ? onlyPoint + interval * 1000 : undefined,
      splitNumber: 5,
      axisTick: { show: false },
      axisLine: { show: false },
      axisLabel: {
        hideOverlap: true,
        color: '#64748b',
        formatter: (t: number) =>
          new Date(t).toLocaleString(
            'zh-CN',
            interval >= 600
              ? { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false }
              : { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false },
          ),
      },
    },
    yAxis: {
      type: 'value',
      min: 0,
      max: unit === '%' ? 100 : undefined,
      minInterval: unit === '个' ? 1 : undefined,
      axisLabel: { color: '#64748b', formatter: `{value}${unit === '个' ? '' : unit}` },
      splitLine: { lineStyle: { color: '#e9eef5', type: 'dashed' } },
    },
    series: lines.map(({ name, data }, index) => ({
      type: 'line',
      name,
      data,
      showSymbol: points.length < 30 || metric === 'success' || metric === 'queue',
      symbol: 'circle',
      symbolSize: index ? 5 : 7,
      lineStyle: { width: 2, type: index ? 'dashed' : 'solid' },
      areaStyle: index ? undefined : { opacity: 0.07 },
    })),
  };
  return (
    <section className="work-panel">
      <header>
        <h2>{title}趋势</h2>
        <div className="rf-legend">
          {lines.map(({ name }, i) => (
            <span key={name}>
              <i style={{ background: colors[i] }} />
              {name}
            </span>
          ))}
        </div>
      </header>
      {lines.some((line) => line.data.some((pt: (number | null)[]) => pt[1] != null)) ? (
        <BaseEChart height={234} option={option} />
      ) : (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="这段时间没有可用样本" />
      )}
      <div className="rf-note">
        每 {interval < 60 ? `${interval} 秒` : `${interval / 60} 分钟`} 汇总 · 缺少采样时保留空白
      </div>
    </section>
  );
}

interface Props {
  userId?: string | number;
  range: string;
  instance: string;
  choose: (id: string) => void;
}

export function RefreshTab({ userId, range, instance, choose }: Props) {
  const [paused, setPaused] = useState(false);
  const [metric, setMetric] = useState<Metric>('permits');
  const live = useQuery({
    queryKey: ['observability', 'authorization', userId],
    queryFn: () => getRefreshMetrics(),
    refetchInterval: paused ? false : 5000,
    refetchOnWindowFocus: !paused,
    retry: 1,
  });
  const data = live.data?.data;
  const rows = data?.instances ?? [];
  const current = rows.find((r) => r.id === instance) ?? rows[0];
  const id = current?.id;
  const history = useQuery({
    queryKey: ['observability', 'authorization', userId, id, range],
    queryFn: () => getRefreshMetrics(id, range),
    enabled: !!id,
    refetchInterval: paused ? false : 30000,
    refetchOnWindowFocus: !paused,
    retry: 1,
  });
  const trend = history.data?.data;
  const p = current?.sample;
  const online = rows.filter((row) => !row.stale).length;
  const reload = () => {
    void live.refetch();
    if (id) void history.refetch();
  };
  if (live.isLoading) return <Skeleton active paragraph={{ rows: 7 }} />;
  const cards: [Metric, string, string][] = p
    ? [
        [
          'permits',
          `${p.active} / ${p.limit}`,
          `峰值 ${p.peak} · 排队 ${p.queued} / 峰值 ${p.queuePeak}`,
        ],
        ['queue', ms(averageWait(p)), `最长 ${ms(p.maxWaitMs)} · 超时或取消 ${p.rejected}`],
        [
          'pool',
          percent(usage(p.poolActive, p.poolLimit)),
          `${p.poolActive} / ${p.poolLimit || '不限'} · 峰值 ${p.poolPeak} · 等待 ${p.poolWaits} 次`,
        ],
        ['success', percent(successRate(p)), `${p.requests} 次请求 · ${p.failed} 次失败`],
      ]
    : [];
  return (
    <div className="rf-stack">
      <section className="work-panel rf-instances">
        <header>
          <div className="rf-title">
            <h2>服务实例</h2>
            <span className="rf-note">
              {online} / {rows.length} 在线
            </span>
          </div>
          <div className="rf-actions">
            <span className="rf-note">
              {paused ? '已暂停' : '每 5 秒更新'} · {data && clock(data.generatedAt)}
            </span>
            <Button
              size="small"
              icon={paused ? <PlayCircleOutlined /> : <PauseCircleOutlined />}
              onClick={() => setPaused(!paused)}
            >
              {paused ? '继续' : '暂停'}
            </Button>
            <Button
              size="small"
              aria-label="立即刷新指标"
              title="立即刷新指标"
              icon={<ReloadOutlined />}
              onClick={reload}
            />
          </div>
        </header>
        {live.isError && (
          <Alert
            type="warning"
            showIcon
            title="实时指标读取失败，已保留上次数据"
            action={
              <Button size="small" onClick={reload}>
                重试
              </Button>
            }
          />
        )}
        {data && !data.shared && (
          <Alert type="warning" showIcon title="仅显示本机采样，跨实例数据暂不可用" />
        )}
        {!rows.length && !live.isError && (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description="等待实例上报，若持续无数据请检查任务调度器"
          />
        )}
        {!!rows.length && (
          <div className="rf-grid rf-head">
            <span>实例</span>
            <span>并发占用</span>
            <span>平均排队</span>
            <span>连接池</span>
            <span>刷新成功率</span>
            <span>上次采样</span>
          </div>
        )}
        {rows.map(({ id: name, stale, sample: s }) => (
          <button
            type="button"
            className="rf-grid rf-row"
            key={name}
            onClick={() => choose(name)}
            aria-pressed={id === name}
          >
            <span className="rf-node">
              {id === name ? <CheckCircleFilled /> : <i />}
              {name}
              <em className={stale ? 'work-neutral' : 'work-ok'}>{stale ? '已过期' : '在线'}</em>
            </span>
            <span data-label="并发占用">
              {s.active} / {s.limit}
            </span>
            <span data-label="平均排队">{ms(averageWait(s))}</span>
            <span data-label="连接池">{percent(usage(s.poolActive, s.poolLimit))}</span>
            <span data-label="刷新成功率" className={Number(s.failed) ? 'rf-fail' : ''}>
              {percent(successRate(s))}
            </span>
            <span data-label="上次采样" title={new Date(s.at).toLocaleString()}>
              {clock(s.at)}
            </span>
          </button>
        ))}
      </section>
      {p && (
        <>
          <div className="rf-title">
            <h2>{id}</h2>
            <span className="rf-note">
              {current.stale ? '采样已过期 · ' : ''}
              {new Date(p.at).toLocaleString('zh-CN', { hour12: false })} · 最近 60 秒
            </span>
          </div>
          <div className="rf-cards">
            {cards.map(([key, value, note]) => (
              <button
                type="button"
                key={key}
                aria-pressed={key === metric}
                onClick={() => setMetric(key)}
              >
                <span>{metrics[key].title}</span>
                <strong className={key === 'success' && Number(p.failed) ? 'rf-fail' : ''}>
                  {value}
                </strong>
                <small>{note}</small>
              </button>
            ))}
          </div>
          {history.isError && (
            <Alert
              type="warning"
              showIcon
              title="历史指标暂时不可用"
              action={
                <Button size="small" onClick={() => history.refetch()}>
                  重试
                </Button>
              }
            />
          )}
          {history.isLoading && <Skeleton active paragraph={{ rows: 4 }} />}
          {trend && <History points={trend.trend} interval={trend.interval} metric={metric} />}
          <details>
            <summary>统计口径</summary>
            并发额度由 SSE
            建连、权限摘要、未读数、用户和菜单读取共享。平均等待含即时通过的请求。并发和连接池显示当前占用，峰值取最近
            60 秒的采样。连接池使用率按整个实例已用连接与上限计算。成功率按 /auth/me 和 /auth/menus
            的单次请求分别计算，HTTP 和业务码均成功才计入。无请求时显示横线。趋势每 30 秒更新。
          </details>
        </>
      )}
    </div>
  );
}
