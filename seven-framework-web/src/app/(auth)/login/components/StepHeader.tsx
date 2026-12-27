import { ArrowLeftOutlined } from '@ant-design/icons';
import { Button } from 'antd';
import type { ReactNode } from 'react';

interface StepHeaderProps {
  title: string;
  icon: ReactNode;
  children?: ReactNode;
  onBack: () => void;
  disabled?: boolean;
  backLabel?: string;
}

export default function StepHeader({
  title, icon, children, onBack, disabled, backLabel = '返回登录',
}: StepHeaderProps) {
  return (
    <header className="login-step-header">
      <div className="login-step-toolbar">
        <span className="login-step-icon" aria-hidden="true">{icon}</span>
        <Button type="link" className="login-back-button" icon={<ArrowLeftOutlined />}
          disabled={disabled} onClick={onBack}>
          {backLabel}
        </Button>
      </div>
      <h1>{title}</h1>
      {children && <p>{children}</p>}
    </header>
  );
}
