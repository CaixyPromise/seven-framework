import { Empty } from 'antd';
import type { ObservabilityEventShare } from '@/api/observabilityController';
import { formatNumber, formatPercent } from './observabilityFormat';

export function EventMixPanel({ items }: { items: ObservabilityEventShare[] }) {
  if (!items.length) return <Empty description="暂无事件" />;
  // The API returns at most the top six types, not the total across all events.
  const total = items.reduce((sum, item) => sum + Number(item.count), 0);
  return (
    <div className="work-stack">
      {items.map((item) => {
        const share = total ? (item.count / total) * 100 : 0;
        return (
          <div key={item.eventKey}>
            <div className="work-pair">
              <strong>{item.eventName || item.eventKey}</strong>
              <span>
                {formatNumber(item.count)} 次 · {formatPercent(share)}
              </span>
            </div>
            <div className="obs-meter">
              <div style={{ width: share + '%' }} />
            </div>
          </div>
        );
      })}
    </div>
  );
}
