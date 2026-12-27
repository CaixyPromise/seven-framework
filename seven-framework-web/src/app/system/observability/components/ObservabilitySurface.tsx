import type { ReactNode } from 'react';
import { formatNumber } from './observabilityFormat';

function formatDisplayValue(value: string) {
  if (/^-?\d+(\.\d+)?$/.test(value)) {
    const numeric = Number(value);
    return formatNumber(numeric, Number.isInteger(numeric) ? 0 : 2);
  }
  return value;
}

export function InsightCard({
  label,
  value,
  detail,
  accent,
}: {
  label: string;
  value: string;
  detail: string;
  accent: string;
}) {
  return (
    <div className="work-panel obs-insight">
      <span>
        <i style={{ background: accent }} />
        {label}
      </span>
      <strong>{formatDisplayValue(value)}</strong>
      {detail && <small>{detail}</small>}
    </div>
  );
}

export function SectionShell({
  title,
  icon,
  children,
}: {
  title: string;
  icon: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="work-panel obs-section">
      <header>
        <h2>
          {icon} {title}
        </h2>
      </header>
      {children}
    </section>
  );
}
