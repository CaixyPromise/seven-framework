import { LockOutlined, ReloadOutlined } from '@ant-design/icons';
import { Button } from 'antd';
import { useEffect, useRef, useState } from 'react';
import StepHeader from './StepHeader';

interface LockedPanelProps {
  expiresAt: number;
  checking: boolean;
  onCheck: () => void;
  onBack: () => void;
}

export default function LockedPanel({ expiresAt, checking, onCheck, onBack }: LockedPanelProps) {
  const [now, setNow] = useState(Date.now);
  const checked = useRef<number | null>(null);
  const seconds = Math.max(0, Math.ceil((expiresAt - now) / 1000));
  const remaining = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map((value) => String(value).padStart(2, '0')).join(':');

  useEffect(() => {
    if (!expiresAt) return;
    if (seconds > 0) {
      const timer = window.setTimeout(() => setNow(Date.now()), 1000);
      return () => window.clearTimeout(timer);
    }
    // A server may still report the same deadline. Check it only once.
    if (!checking && checked.current !== expiresAt) {
      checked.current = expiresAt;
      onCheck();
    }
  }, [checking, expiresAt, onCheck, seconds, now]);

  return (
    <>
      <StepHeader title="账号已锁定" icon={<LockOutlined />} onBack={onBack}
        disabled={checking} backLabel="切换账号">
        {seconds > 0 ? '请稍后再试，也可以联系管理员。' : '如需解锁，请联系管理员。'}
      </StepHeader>
      {seconds > 0 && (
        <div className="login-status">
          <span>预计解锁还需</span>
          <strong role="timer">{remaining}</strong>
        </div>
      )}
      <Button type="primary" loading={checking} onClick={onCheck} icon={<ReloadOutlined />}>
        检查解锁状态
      </Button>
    </>
  );
}
