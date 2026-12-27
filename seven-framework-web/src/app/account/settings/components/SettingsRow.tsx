import type { ReactNode } from 'react';
import { Button } from 'antd';

export function SettingsRow({ icon, title, detail, children }: {
  icon: ReactNode;
  title: string;
  detail?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="settings-row">
      <span className="settings-icon" aria-hidden="true">{icon}</span>
      <div className="settings-label">
        <strong>{title}</strong>
        {detail && <div>{detail}</div>}
      </div>
      <div className="settings-actions">{children}</div>
    </div>
  );
}

export function LoadError({ name, retry }: { name: string; retry: () => void }) {
  return (
    <div className="settings-retry" role="alert">
      无法加载{name}<Button onClick={retry}>重试</Button>
    </div>
  );
}
