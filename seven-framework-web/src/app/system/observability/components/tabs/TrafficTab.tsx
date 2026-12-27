'use client';

import type { ReactNode } from 'react';
import { AreaChartOutlined, WarningOutlined } from '@ant-design/icons';
import { Typography } from 'antd';
import type { ObservabilityEndpointInsight, ObservabilityPlatform } from '@/api/observabilityController';
import { ObservabilityTrendChart } from '@/app/system/observability/components/ObservabilityTrendChart';
import { InsightCard, SectionShell } from '@/app/system/observability/components/ObservabilitySurface';
import { formatDurationMs, formatNumber, formatPercent } from '@/app/system/observability/components/observabilityFormat';

const { Paragraph, Text } = Typography;

interface TrafficTabProps {
  platform: ObservabilityPlatform;
  isDesktop: boolean;
  isWide: boolean;
}

function resolveEndpointTone(severity: string) {
  switch (severity) {
    case 'critical':
      return { border: 'rgba(248, 113, 113, 0.36)', background: 'rgba(254, 242, 242, 0.92)', tag: '#dc2626' };
    case 'warning':
      return { border: 'rgba(251, 191, 36, 0.36)', background: 'rgba(255, 251, 235, 0.94)', tag: '#d97706' };
    default:
      return { border: 'rgba(125, 211, 252, 0.36)', background: 'rgba(240, 249, 255, 0.94)', tag: '#0284c7' };
  }
}

function buildTrafficSummary(platform: ObservabilityPlatform) {
  const trends = platform.trafficTrends || [];
  const latest = trends.at(-1);
  const maxRequestCount = Math.max(0, ...trends.map((item) => item.requestCount || 0));
  const maxQps = Math.max(0, ...trends.map((item) => item.qps || 0));
  const maxP95 = Math.max(0, ...trends.map((item) => item.p95LatencyMs || 0));
  const max5xx = Math.max(0, ...trends.map((item) => item.error5xxRate || 0));
  return {
    latestRequestCount: latest?.requestCount || 0,
    latestQps: latest?.qps || 0,
    maxRequestCount,
    maxQps,
    maxP95,
    max5xx,
  };
}

function ChartSlot({
  title,
  chart,
}: {
  title: string;
  chart: ReactNode;
}) {
  return (
    <div
      style={{
        display: 'grid',
        gap: 12,
        padding: '16px 16px 18px',
        borderRadius: 24,
        border: '1px solid rgba(203, 213, 225, 0.78)',
        background: 'linear-gradient(180deg, rgba(255,255,255,0.96) 0%, rgba(248,250,252,0.98) 100%)',
      }}
    >
      <div style={{ display: 'grid', gap: 4 }}>
        <Text style={{ color: '#0f172a', fontSize: 16, fontWeight: 700 }}>{title}</Text>
      </div>
      {chart}
    </div>
  );
}

function EndpointInsightList({ items }: { items: ObservabilityEndpointInsight[] }) {
  if (!items.length) {
    return (
      <div
        style={{
          padding: '20px 18px',
          borderRadius: 22,
          border: '1px dashed rgba(191, 219, 254, 0.8)',
          color: '#64748b',
        }}
      >
        当前窗口还没有足够的请求样本。
      </div>
    );
  }

  return (
    <div style={{ display: 'grid', gap: 12 }}>
      {items.map((item) => {
        const tone = resolveEndpointTone(item.severity);
        return (
          <div
            key={item.insightKey}
            style={{
              display: 'grid',
              gap: 12,
              padding: '16px 18px',
              borderRadius: 22,
              border: `1px solid ${tone.border}`,
              background: tone.background,
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', gap: 16, flexWrap: 'wrap' }}>
              <div style={{ display: 'grid', gap: 6 }}>
                <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                  <span
                    style={{
                      minHeight: 28,
                      padding: '0 10px',
                      borderRadius: 999,
                      display: 'inline-flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      background: `${tone.tag}18`,
                      color: tone.tag,
                      fontWeight: 700,
                      fontSize: 12,
                    }}
                  >
                    {item.severityLabel}
                  </span>
                  <Text style={{ color: '#0f172a', fontWeight: 700 }}>
                    {item.method} {item.uri}
                  </Text>
                </div>
                <Paragraph style={{ marginBottom: 0, color: '#475569' }}>{item.summary}</Paragraph>
              </div>
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(3, minmax(0, max-content))',
                  gap: 12,
                  justifyContent: 'end',
                }}
              >
                <div style={{ display: 'grid', gap: 4 }}>
                  <Text style={{ color: '#64748b', fontSize: 12 }}>平均</Text>
                  <Text style={{ color: '#0f172a', fontWeight: 700 }}>{formatDurationMs(item.averageLatencyMs)}</Text>
                </div>
                <div style={{ display: 'grid', gap: 4 }}>
                  <Text style={{ color: '#64748b', fontSize: 12 }}>峰值</Text>
                  <Text style={{ color: '#0f172a', fontWeight: 700 }}>{formatDurationMs(item.maxLatencyMs)}</Text>
                </div>
                <div style={{ display: 'grid', gap: 4 }}>
                  <Text style={{ color: '#64748b', fontSize: 12 }}>错误占比</Text>
                  <Text style={{ color: '#0f172a', fontWeight: 700 }}>{formatPercent(item.errorRate)}</Text>
                </div>
              </div>
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function TrafficTab({ platform, isDesktop, isWide }: TrafficTabProps) {
  const summary = buildTrafficSummary(platform);
  const chartColumns = isWide ? 'repeat(2, minmax(0, 1fr))' : '1fr';

  return (
    <div style={{ display: 'grid', gap: 18, paddingTop: 8 }}>
      <SectionShell
        title="流量与延迟趋势"
        icon={<AreaChartOutlined />}
      >
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: isWide ? 'repeat(4, minmax(0, 1fr))' : isDesktop ? 'repeat(2, minmax(0, 1fr))' : '1fr',
            gap: 12,
          }}
        >
          <InsightCard
            label="最近请求量"
            value={formatNumber(summary.latestRequestCount)}
            detail={`窗口峰值 ${formatNumber(summary.maxRequestCount)}`}
            accent="#0284c7"
          />
          <InsightCard
            label="最近 QPS"
            value={summary.latestQps.toFixed(2)}
            detail={`窗口峰值 ${summary.maxQps.toFixed(2)}`}
            accent="#111827"
          />
          <InsightCard
            label="窗口最高 P95"
            value={formatDurationMs(summary.maxP95)}
            detail="请求响应时间"
            accent="#0f766e"
          />
          <InsightCard
            label="窗口最高 5xx"
            value={formatPercent(summary.max5xx)}
            detail="服务端错误占比"
            accent="#dc2626"
          />
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: chartColumns, gap: 14 }}>
          <ChartSlot
            title="请求量趋势"
            chart={
              <ObservabilityTrendChart
                points={platform.trafficTrends || []}
                series={[{ key: 'requestCount', label: '请求量', color: '#0284c7', fill: 'rgba(2, 132, 199, 0.10)' }]}
                yValueFormatter={(value) => formatNumber(Math.round(value))}
                height={220}
              />
            }
          />
          <ChartSlot
            title="QPS 趋势"
            chart={
              <ObservabilityTrendChart
                points={platform.trafficTrends || []}
                series={[{ key: 'qps', label: 'QPS', color: '#111827', fill: 'rgba(15, 23, 42, 0.08)' }]}
                yValueFormatter={(value) => value.toFixed(value >= 10 ? 1 : 2)}
                height={220}
              />
            }
          />
          <ChartSlot
            title="尾延迟趋势"
            chart={
              <ObservabilityTrendChart
                points={platform.trafficTrends || []}
                series={[
                  { key: 'p95LatencyMs', label: 'P95 延迟', color: '#0f766e', fill: 'rgba(15, 118, 110, 0.10)' },
                  { key: 'p99LatencyMs', label: 'P99 延迟', color: '#0f172a' },
                ]}
                yValueFormatter={(value) => formatDurationMs(value)}
                height={220}
              />
            }
          />
          <ChartSlot
            title="错误率趋势"
            chart={
              <ObservabilityTrendChart
                points={platform.trafficTrends || []}
                series={[
                  { key: 'error4xxRate', label: '4xx 占比', color: '#d97706', fill: 'rgba(217, 119, 6, 0.08)' },
                  { key: 'error5xxRate', label: '5xx 占比', color: '#dc2626' },
                ]}
                yValueFormatter={(value) => formatPercent(value)}
                height={220}
              />
            }
          />
        </div>
      </SectionShell>

      {!!platform.endpointInsights?.length && (
        <SectionShell title="接口诊断" icon={<WarningOutlined />}>
          <EndpointInsightList items={platform.endpointInsights} />
        </SectionShell>
      )}
    </div>
  );
}
