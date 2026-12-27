'use client';

import { ApartmentOutlined, AreaChartOutlined, ClockCircleOutlined } from '@ant-design/icons';
import type { ObservabilityPlatform } from '@/api/observabilityController';
import { ClientActivityPanel } from '@/app/system/observability/components/ClientActivityPanel';
import { EventMixPanel } from '@/app/system/observability/components/EventMixPanel';
import { ObservabilityTrendChart } from '@/app/system/observability/components/ObservabilityTrendChart';
import { SectionShell } from '@/app/system/observability/components/ObservabilitySurface';

interface EventsTabProps {
  platform: ObservabilityPlatform;
  isWide: boolean;
}

function hasTokenOutput(points: ObservabilityPlatform['timeline']) {
  return (points || []).some((point) => (point.tokenIssuedCount || 0) > 0);
}

export function EventsTab({ platform, isWide }: EventsTabProps) {
  const timeline = platform.timeline || [];

  return (
    <div style={{ display: 'grid', gap: 18, paddingTop: 8 }}>
      <SectionShell
        title="主要事件分布"
        icon={<AreaChartOutlined />}
      >
        <EventMixPanel items={platform.eventShares || []} />
      </SectionShell>

      <div style={{ display: 'grid', gridTemplateColumns: isWide ? 'repeat(2, minmax(0, 1fr))' : '1fr', gap: 18 }}>
        <SectionShell
          title="登录与风险事件"
          icon={<ClockCircleOutlined />}
        >
          <ObservabilityTrendChart
            points={timeline}
            series={[
              { key: 'loginSuccessCount', label: '密码登录成功', color: '#0284c7', fill: 'rgba(2, 132, 199, 0.12)' },
              { key: 'loginFailureCount', label: '密码登录失败', color: '#dc2626' },
              { key: 'riskEventCount', label: '风险事件', color: '#d97706' },
            ]}
            yValueFormatter={(value) => `${Math.round(value)}`}
            height={260}
          />
        </SectionShell>

        {hasTokenOutput(timeline) ? (
          <SectionShell
            title="令牌事件趋势"
            icon={<AreaChartOutlined />}
          >
            <ObservabilityTrendChart
              points={timeline}
              series={[{ key: 'tokenIssuedCount', label: '令牌事件', color: '#0f766e', fill: 'rgba(15, 118, 110, 0.12)' }]}
              yValueFormatter={(value) => `${Math.round(value)}`}
              height={260}
            />
          </SectionShell>
        ) : null}
      </div>

      <SectionShell
        title="来源活跃度"
        icon={<ApartmentOutlined />}
      >
        <ClientActivityPanel items={platform.topClients || []} />
      </SectionShell>
    </div>
  );
}
