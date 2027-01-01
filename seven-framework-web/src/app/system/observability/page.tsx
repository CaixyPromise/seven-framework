'use client';

import { useEffect, type CSSProperties } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Alert, Badge, Button, Empty, Grid, Segmented, Select, Skeleton, Tabs } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { getObservabilityOverview } from '@/api/observabilityController';
import { useBrandColor } from '@/hooks/useBrandColor';
import { useAuthStore } from '@/store/auth';
import { formatDateTime } from './components/observabilityFormat';
import { OperationalAlerts } from './components/tabs/OperationalAlerts';
import { AlertsTab } from './components/tabs/AlertsTab';
import { EventsTab } from './components/tabs/EventsTab';
import { ExtensionsTab } from './components/tabs/ExtensionsTab';
import { JvmTab } from './components/tabs/JvmTab';
import { MiddlewareTab } from './components/tabs/MiddlewareTab';
import { OverviewTab } from './components/tabs/OverviewTab';
import { RefreshTab } from './components/tabs/RefreshTab';
import { TrafficTab } from './components/tabs/TrafficTab';
import '../../workspace.css';

const ranges = [
  { label: '1 小时', value: '1h' },
  { label: '6 小时', value: '6h' },
  { label: '24 小时', value: '24h' },
  { label: '7 天', value: '7d' },
];

export default function ObservabilityPage() {
  const [params, setParams] = useSearchParams();
  const screens = Grid.useBreakpoint();
  const brand = useBrandColor();
  const userId = useAuthStore((s) => s.user?.id);
  const platformKey = params.get('platform')?.trim();
  const range =
    ranges.find((item) => item.value === params.get('range'))?.value ??
    (params.get('view') === 'authorization' ? '1h' : '24h');
  const refreshView = params.get('view') === 'authorization';
  const alertView = params.get('view') === 'alerts';
  const rules = alertView && params.get('source') !== 'security';
  const standalone = refreshView || rules;
  const query = useQuery({
    queryKey: ['observability', 'overview', userId, platformKey, range],
    queryFn: () => getObservabilityOverview({ platform: platformKey || undefined, range }),
    staleTime: 60000,
    refetchInterval: 60000,
    enabled: !standalone,
  });
  const overview = query.data?.data;
  const platforms = overview?.platforms ?? [];
  const platform =
    platforms.find((item) => item.platformKey === (overview?.selectedPlatformKey || platformKey)) ??
    platforms[0];

  useEffect(() => {
    document.title = '可观测中心 - Seven Framework';
  }, []);

  function update(change: Record<string, string>) {
    const next = new URLSearchParams(params);
    next.set('range', range);
    if (platform) next.set('platform', platform.platformKey);
    Object.entries(change).forEach(([key, value]) => next.set(key, value));
    setParams(next, { replace: true });
  }

  const props = { isDesktop: !!screens.lg, isWide: !!screens.xl };
  const alerts = platform?.alerts?.length ?? 0;
  const loading = query.isLoading ? <Skeleton active paragraph={{ rows: 8 }} /> : null;
  const views = [
    {
      key: 'overview',
      label: '总览',
      children:
        overview && platform ? (
          <OverviewTab
            overview={overview}
            platform={platform}
            open={(view) => update(view === 'alerts' ? { view, source: 'security' } : { view })}
          />
        ) : (
          loading
        ),
    },
    {
      key: 'traffic',
      label: '请求分析',
      children: platform ? <TrafficTab platform={platform} {...props} /> : loading,
    },
    {
      key: 'authorization',
      label: '权限刷新',
      children: (
        <RefreshTab
          range={range}
          userId={userId}
          instance={params.get('instance') ?? ''}
          choose={(instance) => update({ instance })}
        />
      ),
    },
    {
      key: 'jvm',
      label: '资源使用',
      children: platform ? <JvmTab platform={platform} {...props} /> : loading,
    },
    {
      key: 'middleware',
      label: '依赖服务',
      children: platform ? <MiddlewareTab platform={platform} {...props} /> : loading,
    },
    {
      key: 'events',
      label: '事件来源',
      children: platform ? <EventsTab platform={platform} isWide={props.isWide} /> : loading,
    },
    {
      key: 'alerts',
      label: <span>告警 {alerts > 0 && <Badge count={alerts} size="small" />}</span>,
      children: (
        <div className="rf-stack">
          <div>
            <Segmented
              aria-label="告警来源"
              options={[
                { label: '运行告警', value: 'refresh' },
                { label: '安全事件', value: 'security' },
              ]}
              value={rules ? 'refresh' : 'security'}
              onChange={(source) => update({ source })}
            />
          </div>
          {rules ? (
            <OperationalAlerts
              userId={userId}
              inspect={(instance) => update({ view: 'authorization', instance })}
            />
          ) : platform ? (
            <AlertsTab platform={platform} {...props} />
          ) : (
            loading
          )}
        </div>
      ),
    },
    ...(platform?.extensionPanels?.length
      ? [{ key: 'extensions', label: '扩展指标', children: <ExtensionsTab platform={platform} /> }]
      : []),
  ];
  const active = views.find((v) => v.key === params.get('view')) ?? views[0];
  const status = platform?.status?.toLowerCase();
  const healthy = status === 'healthy' || status === 'up';
  const unknown = !status || status === 'unknown';
  return (
    <div className="workspace obs-page" style={{ '--brand': brand } as CSSProperties}>
      <header className="obs-tools">
        <div className="obs-identity">
          {rules ? (
            <strong>告警中心</strong>
          ) : refreshView ? (
            <strong>权限刷新监控</strong>
          ) : platforms.length > 1 ? (
            <Select
              aria-label="选择平台"
              value={platform?.platformKey}
              options={platforms.map((p) => ({ label: p.platformName, value: p.platformKey }))}
              onChange={(key) => update({ platform: key })}
            />
          ) : (
            <strong>{platform?.platformName || '平台监控'}</strong>
          )}
          {!standalone && platform && (
            <span className={unknown ? 'work-neutral' : healthy ? 'work-ok' : 'work-bad'}>
              {unknown ? '状态未知' : healthy ? '运行正常' : platform.statusLabel || '需要关注'}
            </span>
          )}
        </div>
        <div className="obs-options">
          {!standalone && overview?.generatedAt && (
            <span className="obs-time">{formatDateTime(overview.generatedAt)} 更新</span>
          )}
          {!rules && (
            <Segmented
              aria-label="统计范围"
              options={ranges}
              value={range}
              onChange={(value) => update({ range: value })}
            />
          )}
          {refreshView && (
            <Button onClick={() => update({ view: 'alerts', source: 'refresh' })}>告警规则</Button>
          )}
          {!standalone && (
            <Button
              aria-label="刷新数据"
              title="刷新数据"
              loading={query.isFetching}
              icon={<ReloadOutlined />}
              onClick={() => query.refetch()}
            />
          )}
        </div>
      </header>
      {!standalone && query.isError && (
        <Alert
          showIcon
          type="warning"
          title={overview ? '更新失败，正在显示上次的数据' : '暂时无法加载监控数据'}
          action={
            <Button size="small" onClick={() => query.refetch()}>
              重试
            </Button>
          }
        />
      )}
      {screens.xs ? (
        <>
          <Select
            aria-label="监控视图"
            value={active.key}
            onChange={(view) => update({ view })}
            options={views.map(({ key, label }) => ({ value: key, label }))}
          />
          {active.children}
        </>
      ) : (
        <Tabs
          activeKey={active.key}
          onChange={(view) => update({ view })}
          items={views}
          destroyOnHidden
        />
      )}
      {!standalone && !query.isError && !query.isLoading && !platform && (
        <Empty description="暂无监控数据" />
      )}
    </div>
  );
}
