'use client';

import { Form, Input, QRCode, Button, Typography } from 'antd';

interface OtpFormProps {
  mode: 'totp' | 'email';
  /** Email OTP 才需要：目标邮箱（脱敏后） */
  targetEmail?: string;
  /** TOTP 注册场景：otpauth URL */
  otpauthUrl?: string;
  /** TOTP 注册场景：密钥 */
  secret?: string;
  busy: boolean;
  sending?: boolean;
  needsEmail?: boolean;
  onSendCode?: () => Promise<void>;
  /** 冷却时间（秒），外部控制 */
  cooldownSeconds?: number;
}

export function OtpForm({
  mode,
  targetEmail,
  otpauthUrl,
  secret,
  busy,
  sending,
  needsEmail,
  onSendCode,
  cooldownSeconds: countdown = 0,
}: OtpFormProps) {
  return (
    <div onKeyDownCapture={(event) => {
      // After paste, focus can move before the last digit has been selected.
      const input = event.target;
      if (event.key === 'Backspace' && input instanceof HTMLInputElement && input.value
        && input.selectionStart === 0 && input.selectionEnd === 0) {
        input.select();
      }
    }}>
      {mode === 'totp' && otpauthUrl && (
        <div style={{ textAlign: 'center', marginBottom: 16 }}>
          <QRCode value={otpauthUrl} size={160} style={{ margin: '0 auto 10px' }} />
          <p>用身份验证器扫码，输入生成的 6 位数字。</p>
          {secret && (
            <details style={{ marginTop: 8, overflowWrap: 'anywhere' }}>
              <summary style={{ cursor: 'pointer' }}>无法扫码？手动添加密钥</summary>
              <Typography.Text copyable code>{secret}</Typography.Text>
            </details>
          )}
        </div>
      )}
      {mode === 'totp' && !otpauthUrl && (
        <p style={{ marginBottom: 16 }}>请输入身份验证器中的 6 位数字。</p>
      )}
      {mode === 'email' && (
        <p style={{ textAlign: 'center', marginBottom: 16, overflowWrap: 'anywhere' }}>
          {targetEmail ? <>接收邮箱 <strong>{targetEmail}</strong></> : '请输入邮箱中的 6 位验证码。'}
        </p>
      )}
      {!needsEmail && <Form.Item
        className="challenge-otp-form-item"
        name="oneTimePassword"
        trigger="onInput"
        validateTrigger={[]}
        getValueFromEvent={(digits: string[]) => digits.join('')}
        rules={[{ required: true, pattern: /^\d{6}$/, message: '请输入 6 位验证码' }]}
        style={{ marginBottom: 0 }}
      >
        <Input.OTP aria-label="6 位验证码" className="challenge-otp-input" length={6} size="large" inputMode="numeric"
          autoComplete="one-time-code" disabled={busy} formatter={(value) => value.replace(/\D/g, '')} />
      </Form.Item>}
      {mode === 'email' && onSendCode && (
        <div style={{ textAlign: 'center', marginTop: 8 }}>
          <Button type={needsEmail ? "primary" : "link"} block={needsEmail} size={needsEmail ? "large" : "middle"} loading={sending} disabled={busy || countdown > 0} onClick={onSendCode}>
            {countdown > 0 ? `${countdown} 秒后重新发送` : '获取验证码'}
          </Button>
        </div>
      )}
    </div>
  );
}
