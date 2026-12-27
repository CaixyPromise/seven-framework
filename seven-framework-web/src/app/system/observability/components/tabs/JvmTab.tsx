'use client';

import type { ReactNode } from 'react';
import { ClockCircleOutlined, DatabaseOutlined } from '@ant-design/icons';
import { Empty, Typography } from 'antd';
import type {
  ObservabilityPlatform,
  ObservabilityResourceTrendPoint,
} from '@/api/observabilityController';
import { ObservabilityTrendChart } from '@/app/system/observability/components/ObservabilityTrendChart';
import { InsightCard, SectionShell } from '@/app/system/observability/components/ObservabilitySurface';
import {
  formatBytes,
  formatBytesInUnit,
  formatBytesPerSecond,
  formatDurationMs,
  formatNumber,
  resolveByteUnit,
} from '@/app/system/observability/components/observabilityFormat';

const { Text } = Typography;

interface JvmTabProps {
  platform: ObservabilityPlatform;
  isDesktop: boolean;
  isWide: boolean;
}

function ChartSlot({ title, chart }: { title: string; chart: ReactNode }) {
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

function getLastPoint(points: ObservabilityResourceTrendPoint[]) {
  return points.at(-1);
}

function hasNetworkMetrics(points: ObservabilityResourceTrendPoint[]) {
  return points.some((point) => point.networkMetricsAvailable);
}

function hasDiskIoMetrics(points: ObservabilityResourceTrendPoint[]) {
  return points.some((point) => point.diskIoMetricsAvailable);
}

export function JvmTab({ platform, isDesktop, isWide }: JvmTabProps) {
  const points = (platform.resourceTrends || []).filter(
    (p) => p.heapUsedBytes || p.liveThreadCount || p.networkMetricsAvailable || p.diskIoMetricsAvailable,
  );
  const lastPoint = getLastPoint(points);
  const jvm = platform.jvmSnapshot;
  const memoryUnit = resolveByteUnit(Math.max(0, ...points.map((p) => p.heapCommittedBytes)));
  const maxNetworkBytes = Math.max(
    0,
    ...points.flatMap((point) => [
      Number(point.networkReceiveBytesPerSecond || 0),
      Number(point.networkTransmitBytesPerSecond || 0),
    ]),
  );
  const networkUnit = resolveByteUnit(maxNetworkBytes);
  const maxDiskIoBytes = Math.max(
    0,
    ...points.flatMap((point) => [
      Number(point.diskReadBytesPerSecond || 0),
      Number(point.diskWriteBytesPerSecond || 0),
    ]),
  );
  const diskIoUnit = resolveByteUnit(maxDiskIoBytes);

  return (
    <div style={{ display: 'grid', gap: 18, paddingTop: 8 }}>
      <SectionShell title="Go 运行状态" icon={<DatabaseOutlined />}>
        {jvm ? (
          <div className="obs-resources">
            <InsightCard
              label="堆内存"
              value={formatBytes(jvm.heapUsedBytes)}
              detail={`已分配 ${formatBytes(jvm.heapCommittedBytes)}`}
              accent="#0284c7"
            />
            <InsightCard
              label="协程数"
              value={formatNumber(jvm.liveThreadCount)}
              detail="当前运行实例"
              accent="#0f766e"
            />
            <InsightCard
              label="垃圾回收次数"
              value={formatNumber(jvm.gcPauseCount)}
              detail={`累计暂停 ${formatDurationMs(jvm.gcPauseTimeMs)}`}
              accent="#7c3aed"
            />
          </div>
        ) : (
          <Empty description="暂无运行数据" />
        )}
      </SectionShell>
      <SectionShell title="资源趋势" icon={<ClockCircleOutlined />}>
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: isWide ? 'repeat(2, minmax(0, 1fr))' : 'minmax(0,1fr)',
            gap: 14,
          }}
        >
          <ChartSlot
            title="堆内存"
            chart={
              <ObservabilityTrendChart
                points={points}
                series={[
                  { key: 'heapUsedBytes', label: '已用', color: '#0284c7', fill: 'rgba(2,132,199,.10)' },
                  { key: 'heapCommittedBytes', label: '已分配', color: '#0f766e' },
                ]}
                yValueFormatter={(v) => formatBytesInUnit(v, memoryUnit)}
                height={232}
              />
            }
          />
          <ChartSlot
            title="协程"
            chart={
              <ObservabilityTrendChart
                points={points}
                series={[
                  {
                    key: 'liveThreadCount',
                    label: '协程数',
                    color: '#6659cb',
                    fill: 'rgba(102,89,203,.10)',
                  },
                ]}
                height={232}
              />
            }
          />
          {hasNetworkMetrics(points) ? (
            <ChartSlot
              title="网络吞吐"
              chart={
                <div style={{ display: 'grid', gap: 12 }}>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: isDesktop ? 'repeat(2, minmax(0, 1fr))' : '1fr',
                      gap: 12,
                    }}
                  >
                    <InsightCard
                      label="最近接收"
                      value={formatBytesPerSecond(lastPoint?.networkReceiveBytesPerSecond)}
                      detail="最近一个采样桶的平均入站吞吐"
                      accent="#0284c7"
                    />
                    <InsightCard
                      label="最近发送"
                      value={formatBytesPerSecond(lastPoint?.networkTransmitBytesPerSecond)}
                      detail="最近一个采样桶的平均出站吞吐"
                      accent="#0f766e"
                    />
                  </div>
                  <ObservabilityTrendChart
                    points={points}
                    series={[
                      {
                        key: 'networkReceiveBytesPerSecond',
                        label: '接收吞吐',
                        color: '#0284c7',
                        fill: 'rgba(2, 132, 199, 0.10)',
                      },
                      { key: 'networkTransmitBytesPerSecond', label: '发送吞吐', color: '#0f766e' },
                    ]}
                    yValueFormatter={(value) => `${formatBytesInUnit(value, networkUnit)}/s`}
                    height={232}
                  />
                </div>
              }
            />
          ) : null}

          {hasDiskIoMetrics(points) ? (
            <ChartSlot
              title="磁盘吞吐"
              chart={
                <div style={{ display: 'grid', gap: 12 }}>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: isDesktop ? 'repeat(2, minmax(0, 1fr))' : '1fr',
                      gap: 12,
                    }}
                  >
                    <InsightCard
                      label="最近读取"
                      value={formatBytesPerSecond(lastPoint?.diskReadBytesPerSecond)}
                      detail="最近一个采样桶的平均读吞吐"
                      accent="#111827"
                    />
                    <InsightCard
                      label="最近写入"
                      value={formatBytesPerSecond(lastPoint?.diskWriteBytesPerSecond)}
                      detail="最近一个采样桶的平均写吞吐"
                      accent="#d97706"
                    />
                  </div>
                  <ObservabilityTrendChart
                    points={points}
                    series={[
                      {
                        key: 'diskReadBytesPerSecond',
                        label: '读取吞吐',
                        color: '#111827',
                        fill: 'rgba(15, 23, 42, 0.08)',
                      },
                      { key: 'diskWriteBytesPerSecond', label: '写入吞吐', color: '#d97706' },
                    ]}
                    yValueFormatter={(value) => `${formatBytesInUnit(value, diskIoUnit)}/s`}
                    height={232}
                  />
                </div>
              }
            />
          ) : null}
        </div>
      </SectionShell>
    </div>
  );
}
