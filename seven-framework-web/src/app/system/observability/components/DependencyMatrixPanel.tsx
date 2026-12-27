import { Empty } from 'antd';
import type { ObservabilityDependencyHealth } from '@/api/observabilityController';
import { formatBytes } from './observabilityFormat';

interface DependencyMatrixPanelProps {
  items: ObservabilityDependencyHealth[];
}

function formatDependencyDetail(detail?: string) {
  if (!detail) {
    return '';
  }
  return detail
    .split(' · ')
    .map((segment) => {
      const [rawKey, rawValue] = segment.split('=');
      if (!rawKey || rawValue === undefined) {
        return segment;
      }
      const key = rawKey.trim();
      const numericValue = Number(rawValue);
      if (
        ['total', 'free', 'threshold', 'usableSpace', 'totalSpace', 'freeSpace'].includes(key) &&
        Number.isFinite(numericValue)
      ) {
        const label =
          key === 'total' || key === 'totalSpace'
            ? '总量'
            : key === 'free' || key === 'freeSpace'
              ? '剩余'
              : key === 'threshold'
                ? '阈值'
                : '可用';
        return `${label} ${formatBytes(numericValue)}`;
      }
      if (key === 'version') {
        return `版本 ${rawValue}`;
      }
      if (key === 'database') {
        return `数据库 ${rawValue}`;
      }
      if (key === 'validationQuery') {
        return `校验 ${rawValue}`;
      }
      return segment;
    })
    .join(' · ');
}

export function DependencyMatrixPanel({ items }: DependencyMatrixPanelProps) {
  if (!items.length) return <Empty description="暂无服务状态" />;
  return (
    <div>
      {items.map((item) => {
        const status = item.status?.toLowerCase();
        const detail = item.detail?.match(/^mode=(\S+) configured=(true|false) ping=(true|false)$/);
        const text = detail
          ? [
              detail[1] === 'single' ? '单机' : detail[1],
              detail[2] === 'true' ? '已配置' : '未配置',
              detail[3] === 'true' ? '连接正常' : '连接失败',
            ].join(' · ')
          : item.detail === 'redis cache layer disabled'
            ? '未启用'
            : item.detail === 'cache manager unavailable'
              ? '缓存服务不可用'
              : [
                    'datasource ping sampled by observability recorder',
                    'runtime log file readable when configured',
                  ].includes(item.detail ?? '')
                ? ''
                : formatDependencyDetail(item.detail);
        return (
          <div className="work-pair" key={item.dependencyKey}>
            <div>
              <strong>{item.dependencyName === 'Storage' ? '文件存储' : item.dependencyName}</strong>
              {text && <small className="obs-time">{text}</small>}
            </div>
            <span
              className={
                status === 'up'
                  ? 'work-ok'
                  : status === 'down' || status === 'out_of_service'
                    ? 'work-bad'
                    : 'work-neutral'
              }
            >
              {item.statusLabel || '未知'}
            </span>
          </div>
        );
      })}
    </div>
  );
}
