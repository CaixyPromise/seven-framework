import { useQuery } from '@tanstack/react-query';
import { getDeliveryOverview } from '@/api/notificationController';
import { usePermissionFlags } from '@/hooks/auth';
import { NOTIFICATION_PERMISSIONS } from '@/lib/auth/permissionCodes';
import { useAuthStore } from '@/store/auth';
import { useState } from 'react';
import { useBrandColor } from '@/hooks/useBrandColor';
import { ObservabilityTrendChart } from '../ObservabilityTrendChart';
import { ArrowRightOutlined, CheckCircleOutlined } from '@ant-design/icons';
import { Button, Segmented } from 'antd';
import type { ObservabilityOverview, ObservabilityPlatform } from '@/api/observabilityController';
import { SignalTimelineChart } from '../SignalTimelineChart';
import { formatDateTime } from '../observabilityFormat';

interface OverviewTabProps {
  overview: ObservabilityOverview;
  platform: ObservabilityPlatform;
  open: (view: string) => void;
}

const labels: Record<string, string> = {
  loginSuccess: '密码登录成功',
  failureRate: '密码登录失败率',
  requestTotal: '累计请求',
  enabledClients: '启用应用',
  tokenIssued: '令牌事件',
};

export function OverviewTab({ overview, platform, open }: OverviewTabProps) {
  const user = useAuthStore((s) => s.user?.id);
  const { allowed } = usePermissionFlags({ allowed: NOTIFICATION_PERMISSIONS.DELIVERY_LIST });
  const { data: deliveries } = useQuery({
    queryKey: ['delivery-summary', user],
    queryFn: getDeliveryOverview,
    enabled: !!user && allowed,
    refetchInterval: 30000,
    retry: false,
  });
  const [trend, setTrend] = useState('tokens');
  const brand = useBrandColor();
  const completed = platform.eventShares?.find(
    (event) => event.eventKey.toLowerCase() === 'interactive_login_completed',
  );
  const metrics = overview.headlineMetrics?.map((metric) =>
    metric.key === 'loginSuccess' && completed
      ? { key: 'sso', label: '统一登录完成', value: String(completed.count), unit: '' }
      : metric,
  );
  const dependencies = platform.dependencyMatrix ?? [];
  const alerts = platform.alerts ?? [];
  const health = platform.healthSummary;
  const isUp = (status?: string) => status?.toLowerCase() === 'up';
  const healthy = dependencies.filter((d) => isUp(d.status)).length;
  return (
    <div className="work-stack">
      {!!metrics?.length && (
        <section className="work-panel work-stats" aria-label="核心指标">
          {metrics.map((metric) => (
            <div key={metric.key} className="work-stat">
              <span>{labels[metric.key] || metric.label}</span>
              <strong>
                {metric.value ?? '—'}
                {metric.unit}
              </strong>
            </div>
          ))}
        </section>
      )}
      {allowed && deliveries && (
        <section className="work-panel work-stats" aria-label="通知投递">
          {([['等待发送', deliveries.waiting, 'PENDING'], ['发送中', deliveries.sending, 'SENDING'], ['投递失败', deliveries.failed, 'FAILED'], ['待核对', deliveries.unknown, 'UNKNOWN']] as const).map(([label, count, status]) => (
            <div key={label} className="work-stat">
              <a href={`/system/notification?status=${status}#deliveries`}>{label} <ArrowRightOutlined /></a>
              <strong>{count}</strong>
            </div>
          ))}
        </section>
      )}
      <div className="work-columns">
        <section className="work-panel">
          <header>
            <h2>访问趋势</h2>
            <Segmented
              aria-label="趋势指标"
              options={[
                { label: '令牌', value: 'tokens' },
                { label: '请求', value: 'requests' },
                { label: '登录', value: 'login' },
              ]}
              value={trend}
              onChange={setTrend}
            />
          </header>
          {trend === 'tokens' ? (
            <ObservabilityTrendChart
              points={platform.timeline ?? []}
              series={[{ key: 'tokenIssuedCount', label: '令牌事件', color: brand, fill: brand + '20' }]}
              height={260}
            />
          ) : trend === 'requests' ? (
            <ObservabilityTrendChart
              points={platform.trafficTrends ?? []}
              series={[{ key: 'requestCount', label: '请求次数', color: brand, fill: brand + '20' }]}
              height={260}
            />
          ) : (
            <SignalTimelineChart points={platform.timeline ?? []} />
          )}
        </section>
        <aside className="work-stack">
          <section className="work-panel">
            <header>
              <h2>依赖服务</h2>
              <Button type="link" size="small" onClick={() => open('middleware')}>
                查看详情 <ArrowRightOutlined />
              </Button>
            </header>
            {dependencies.length ? (
              <>
                <div className="obs-count">
                  <strong>{healthy}</strong> / {dependencies.length} 正常
                </div>
                {dependencies.map((item) => {
                  const up = isUp(item.status);
                  const unknown = !item.status || item.status.toLowerCase() === 'unknown';
                  return (
                    <div className="work-pair" key={item.dependencyKey}>
                      <strong>
                        {item.dependencyName === 'Storage' ? '文件存储' : item.dependencyName}
                      </strong>
                      <span className={unknown ? 'work-neutral' : up ? 'work-ok' : 'work-bad'}>
                        {unknown ? '未知' : up ? '正常' : item.statusLabel || '异常'}
                      </span>
                    </div>
                  );
                })}
              </>
            ) : (
              '暂无服务状态'
            )}
          </section>
          <section className="work-panel">
            <header>
              <h2>近期告警</h2>
              <Button type="link" size="small" onClick={() => open('alerts')}>
                全部告警 <ArrowRightOutlined />
              </Button>
            </header>
            {alerts.length ? (
              alerts.slice(0, 3).map((item) => (
                <div key={String(item.id ?? item.createdAt) + item.title} className="work-pair">
                  <strong className="work-bad">{item.title}</strong>
                  <time>{formatDateTime(item.createdAt)}</time>
                </div>
              ))
            ) : (
              <div className="obs-clear">
                <CheckCircleOutlined /> 所选时段内暂无告警
              </div>
            )}
          </section>
        </aside>
      </div>
      {health && (
        <details className="work-panel">
          <summary>运行信息 · 已运行 {health.uptimeLabel || '—'}</summary>
          <div className="work-pair">
            <span>服务存活</span>
            {health.livenessStatus || '—'}
          </div>
          <div className="work-pair">
            <span>服务就绪</span>
            {health.readinessStatus || '—'}
          </div>
          {health.version && (
            <div className="work-pair">
              <span>版本</span>
              {health.version}
            </div>
          )}
          {health.gitCommit && (
            <div className="work-pair">
              <span>提交</span>
              {health.gitCommit}
            </div>
          )}
        </details>
      )}
    </div>
  );
}
