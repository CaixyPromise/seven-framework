import { MobileOutlined } from '@ant-design/icons';
import { Button, Input } from 'antd';
import { useEffect, useRef, useState, type ComponentRef } from 'react';
import StepHeader from './StepHeader';

interface TotpPanelProps {
  verifyingTotp: boolean;
  error: string;
  onEdit: () => void;
  onBack: () => void;
  onSubmit: (otpCode: string) => void | Promise<void>;
}

export default function TotpPanel({ verifyingTotp, error, onEdit, onBack, onSubmit }: TotpPanelProps) {
  const [code, setCode] = useState('');
  const input = useRef<ComponentRef<typeof Input.OTP>>(null);
  useEffect(() => {
    if (error && !verifyingTotp) input.current?.focus();
  }, [error, verifyingTotp]);

  return (
    <form onSubmit={(event) => {
      event.preventDefault();
      if (!verifyingTotp && /^\d{6}$/.test(code)) void onSubmit(code);
    }}>
      <StepHeader title="动态验证码" icon={<MobileOutlined />} onBack={onBack} disabled={verifyingTotp}>
        请输入身份验证器中的 6 位数字。
      </StepHeader>
      <div className="login-otp" role="group" aria-label="动态验证码">
        <Input.OTP
          ref={input}
          autoFocus
          autoComplete="one-time-code"
          inputMode="numeric"
          length={6}
          size="large"
          disabled={verifyingTotp}
          status={error ? 'error' : undefined}
          formatter={(value) => value.replace(/[^0-9]/g, '')}
          onInput={(digits) => {
            if (error) onEdit();
            setCode(digits.join(''));
          }}
        />
        {error && <div role="alert" className="login-code-error">{error}</div>}
      </div>
      <Button htmlType="submit" type="primary" disabled={code.length !== 6} loading={verifyingTotp}>
        验证并登录
      </Button>
    </form>
  );
}
