'use client';

import { ApartmentOutlined, DatabaseOutlined } from '@ant-design/icons';
import type { ObservabilityMiddlewarePanel, ObservabilityPlatform } from '@/api/observabilityController';
import { DependencyMatrixPanel } from '@/app/system/observability/components/DependencyMatrixPanel';
import { SectionShell } from '@/app/system/observability/components/ObservabilitySurface';
import {
  formatBytes,
  formatNumber,
  toFiniteNumber,
} from '@/app/system/observability/components/observabilityFormat';

interface MiddlewareTabProps {
  platform: ObservabilityPlatform;
}

function renderMetricValue(_panel: ObservabilityMiddlewarePanel, value: string, unit?: string) {
  if (unit === 'bytes') {
    return formatBytes(Number(value));
  }
  if (/^-?\d+(\.\d+)?$/.test(value)) {
    const numeric = toFiniteNumber(value);
    return unit
      ? `${formatNumber(numeric, Number.isInteger(numeric) ? 0 : 2)} ${unit}`
      : formatNumber(numeric, Number.isInteger(numeric) ? 0 : 2);
  }
  if (unit) {
    return `${value} ${unit}`;
  }
  return value;
}

export function MiddlewareTab({ platform }: MiddlewareTabProps) {
  return (
    <div className="work-stack">
      <SectionShell title="依赖服务" icon={<DatabaseOutlined />}>
        <DependencyMatrixPanel items={platform.dependencyMatrix ?? []} />
      </SectionShell>
      <div className="obs-resources">
        {platform.middlewarePanels?.map((panel) => (
          <SectionShell
            title={panel.title === 'HTTP' ? 'HTTP 请求' : panel.title}
            icon={<ApartmentOutlined />}
            key={panel.panelKey}
          >
            <div>
              <div className="work-pair">
                <span>状态</span>
                <strong>{panel.statusLabel || '未知'}</strong>
              </div>
              {panel.metrics?.map((metric) => (
                <div className="work-pair" key={metric.key}>
                  <span>
                    {metric.key === '4xx'
                      ? '客户端错误'
                      : metric.key === '5xx'
                        ? '服务端错误'
                        : metric.label}
                  </span>
                  <strong>{renderMetricValue(panel, metric.value, metric.unit)}</strong>
                </div>
              ))}
              {panel.detailLines?.map((line) => (
                <p key={line}>{line}</p>
              ))}
            </div>
          </SectionShell>
        ))}
      </div>
    </div>
  );
}
