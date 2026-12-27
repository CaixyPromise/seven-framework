import { useEffect, useRef, useState } from 'react';
import { Button, ConfigProvider, Form, Modal, Typography } from 'antd';
import { useBrandColor } from '@/hooks/useBrandColor';
import { createPasskeyAssertionPayload, createPasskeyRegistrationPayload } from '@/lib/security/webauthn';
import { runPasskeyInLocalhostBridge } from '@/lib/security/passkeyBridge';
import { shouldSwitchPasskeyToLocalhostDomain } from '@/lib/security/passkeyDomain';
import { MethodSelector } from './components/MethodSelector';
import { OtpForm } from './components/OtpForm';
import { PasswordForm } from './components/PasswordForm';
import { RecoveryCodeForm } from './components/RecoveryCodeForm';
import { PasskeyForm } from './components/PasskeyForm';
import ImageCaptcha from '@/components/ImageCaptcha';
import { FailureAlert } from './components/FailureAlert';
import { resolveStepLabel, resolveStepIcon, type ChallengeFlowAdapter } from './challenge.types';

export type { ChallengeFlowAdapter };

interface Props {
  challengeFlow: ChallengeFlowAdapter;
  currentUserAccount?: string;
  onCancel: () => void;
}

function isReplacement(step: ChallengeFlowAdapter['currentStep']) {
  const excluded = step?.userInterfaceHints?.excludeCredentialIds;
  return step?.challengeType === 'WEBAUTHN_PASSKEY_REGISTRATION'
    && Array.isArray(excluded) && excluded.length > 0;
}

function useSecondsUntil(deadline: number) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!deadline) return;
    const tick = () => setNow(Date.now());
    tick();
    const timer = window.setInterval(() => {
      tick();
      if (Date.now() >= deadline) window.clearInterval(timer);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [deadline]);
  return deadline ? Math.max(0, Math.ceil((deadline - now) / 1000)) : 0;
}

function failureMessage(type: string | undefined, message: string) {
  if (message.includes('验证码错误')) {
    if (type === 'PASSWORD_VERIFICATION') return '密码不正确';
    if (type === 'RECOVERY_CODE_VERIFICATION') return '恢复码无效或已使用';
    if (type?.startsWith('WEBAUTHN')) return '通行密钥验证失败';
    return '验证码不正确';
  }
  return message;
}

export default function GlobalChallengeModal(props: Props) {
  const color = useBrandColor();
  const flow = props.challengeFlow;
  return (
    <ConfigProvider theme={{ token: { colorPrimary: color, colorBorder: '#d6deea', borderRadius: 8 } }}>
      <VerificationDialog key={flow.challenge?.challengeIdentifier} {...props} color={color} />
    </ConfigProvider>
  );
}

function VerificationDialog({ challengeFlow: flow, color, ...props }: Props & { color: string }) {
  const [choosing, setChoosing] = useState(false);
  const step = flow.currentStep;
  const type = step?.challengeType;
  const state = flow.lastResponse?.challengeState ?? flow.challenge?.challengeState;
  const expires = Date.parse(flow.challenge?.expiresAt ?? '') || 0;
  const remaining = useSecondsUntil(expires);
  const expired = state === 'EXPIRED' || (expires > 0 && !remaining && !flow.busy);
  const committing = flow.busy && step?.stepPurpose === 'REGISTER_NEW';
  const reason = expired ? '验证已过期，请关闭后重新操作。'
    : state === 'FAILED' ? '验证次数已用完，请稍后重新操作。'
    : !step && flow.challenge?.steps.some((s) => s.stepState === 'IN_PROGRESS' && s.challengeType?.startsWith('WEBAUTHN_'))
      ? '请在支持通行密钥的浏览器中打开此页面。'
    : !step ? '暂无可用的验证方式，请稍后重试。' : '';
  const title = reason ? '无法继续验证' : choosing ? '选择验证方式'
    : isReplacement(step) ? '更换通行密钥' : resolveStepLabel(type);
  const alternatives = flow.availableSteps.filter((s) => s.switchable !== false);
  const canSwitch = step?.switchable !== false && alternatives.length > 1;
  return (
    <Modal title={<span style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
      <span style={{ color, display: 'inline-flex' }}>{resolveStepIcon(reason || choosing ? undefined : type)}</span>
      {title}
    </span>}
      open={flow.isActive} closable={!committing} keyboard={!committing} zIndex={5000} onCancel={props.onCancel} centered
      mask={{ closable: false }} footer={null} width={420}
      styles={{ body: { paddingTop: 14 } }}>
      {reason ? (
        <>
          <Typography.Paragraph role="alert">{reason}</Typography.Paragraph>
          <Button type="primary" block size="large" onClick={props.onCancel}>关闭</Button>
        </>
      ) : choosing ? (
        <MethodSelector steps={alternatives} onSelect={(id) => {
          flow.switchStep(id);
          setChoosing(false);
        }} />
      ) : (
        <VerificationForm key={step?.stepIdentifier} {...props} challengeFlow={flow}
          onSwitch={canSwitch ? () => setChoosing(true) : undefined} />
      )}
    </Modal>
  );
}

function VerificationForm({ challengeFlow: flow, currentUserAccount, onCancel, onSwitch }:
  Props & { onSwitch?: () => void }) {
  const [form] = Form.useForm();
  const [error, setError] = useState<string>();
  const [waiting, setWaiting] = useState(false);
  const [edited, setEdited] = useState(false);
  const controller = useRef<AbortController | null>(null);
  const area = useRef<HTMLDivElement>(null);
  const step = flow.currentStep;
  const type = step?.challengeType;
  const hints = step?.userInterfaceHints;
  const hint = (name: string) => typeof hints?.[name] === 'string' ? hints[name] : undefined;
  const needsEmail = type === 'EMAIL_ONE_TIME_PASSWORD' && hint('deliveryState') === 'NOT_SENT';
  const retry = useSecondsUntil(step?.retryAt ?? 0);
  const resend = useSecondsUntil(step?.resendAt ?? 0);
  const busy = waiting || flow.busy;
  const [refreshing, setRefreshing] = useState(false);
  const registration = type === 'WEBAUTHN_PASSKEY_REGISTRATION';
  const assertion = type === 'WEBAUTHN_PASSKEY_ASSERTION';
  const feedback = error || (!edited && flow.lastResponse?.message);

  useEffect(() => () => controller.current?.abort(), []);
  useEffect(() => {
    if (busy) return;
    const frame = requestAnimationFrame(() => area.current?.querySelector('input')?.focus());
    return () => cancelAnimationFrame(frame);
  }, [busy]);

  async function refresh(audio = false) {
    if (busy || controller.current) return;
    setError(undefined);
    setRefreshing(true);
    try {
      await flow.refreshCurrentStep(audio);
      form.resetFields();
      setEdited(false);
    } catch (err) {
      const message = (err as Error).message;
      setError(/[\u4e00-\u9fff]/.test(message) ? message : '获取验证码失败，请重试');
    } finally {
      setRefreshing(false);
    }
  }

  async function submit(values: Record<string, string>) {
    if (busy || retry || needsEmail || controller.current) return;
    const request = new AbortController();
    controller.current = request;
    setError(undefined);
    setEdited(false);
    try {
      let payload: Record<string, unknown>;
      if (registration || assertion) {
        setWaiting(true);
        const userName = currentUserAccount || 'user';
        const displayName = values.displayName?.trim();
        const result = shouldSwitchPasskeyToLocalhostDomain()
          ? await runPasskeyInLocalhostBridge(registration
            ? { mode: 'registration', hints, userName, displayName }
            : { mode: 'assertion', hints }, request.signal)
          : registration
            ? await createPasskeyRegistrationPayload(hints, userName, displayName, request.signal)
            : await createPasskeyAssertionPayload(hints, request.signal);
        if (request.signal.aborted) return;
        payload = { ...result };
      } else if (type === 'PASSWORD_VERIFICATION') {
        payload = { password: values.password, userAccount: currentUserAccount };
      } else if (type === 'IMAGE_CAPTCHA') {
        payload = { captchaCode: values.captchaCode.trim() };
      } else if (type === 'RECOVERY_CODE_VERIFICATION') {
        payload = { recoveryCode: values.recoveryCode.trim() };
      } else {
        payload = { oneTimePassword: values.oneTimePassword };
      }
      await flow.submitCurrentStep({ payload });
      if (!request.signal.aborted && !registration) form.resetFields();
    } catch (err) {
      if (request.signal.aborted) return;
      const message = (err as Error).message;
      setError(registration && (err as Error).name === 'InvalidStateError'
        ? '这台设备已绑定，请选择其他设备或安全密钥。'
        : (err as Error).name === 'NotAllowedError' ? '验证已取消或超时，可以重试。'
        : message && /[\u4e00-\u9fff]/.test(message) ? message : '验证未完成，请重试');
    } finally {
      controller.current = null;
      setWaiting(false);
    }
  }

  function fields() {
    switch (type) {
      case 'IMAGE_CAPTCHA':
        return <ImageCaptcha expiresAt={hint('captchaExpiresAt')}
          numeric={typeof hints?.captchaNumeric === 'boolean' ? hints.captchaNumeric : undefined}
          puzzle={hints?.puzzle} audio={hint('audio')} codeImage={hint('codeImage')} busy={busy} onRefresh={refresh} />;
      case 'PASSWORD_VERIFICATION': return <PasswordForm />;
      case 'TIME_BASED_ONE_TIME_PASSWORD':
        return <OtpForm mode="totp" otpauthUrl={hint('otpauthUrl')} secret={hint('secret')} busy={busy} />;
      case 'EMAIL_ONE_TIME_PASSWORD':
        return <OtpForm mode="email" targetEmail={hint('emailMasked') || hint('targetEmail')}
          busy={busy} needsEmail={needsEmail} sending={refreshing} cooldownSeconds={resend} onSendCode={() => refresh()} />;
      case 'WEBAUTHN_PASSKEY_ASSERTION': return <PasskeyForm mode="assertion" busy={busy} />;
      case 'WEBAUTHN_PASSKEY_REGISTRATION': return <PasskeyForm mode="registration" busy={busy} />;
      case 'RECOVERY_CODE_VERIFICATION': return <RecoveryCodeForm />;
      default: return null;
    }
  }

  const content = fields();
  return (
    <div ref={area}>
      <Form form={form} layout="vertical" requiredMark={false} disabled={busy}
        initialValues={registration ? { displayName: '我的设备 ' + new Date().toLocaleDateString() } : {}}
        onValuesChange={() => {
          setEdited(true);
          setError(undefined);
          if (form.getFieldError('oneTimePassword').length) {
            form.setFields([{ name: 'oneTimePassword', errors: [] }]);
          }
        }}
        onFinish={submit}>
        {isReplacement(step) && <Typography.Paragraph>请在新设备上添加通行密钥。完成后，原通行密钥和旧恢复码会失效。</Typography.Paragraph>}
        {content ?? '当前版本暂不支持此验证方式。'}
        {feedback && <FailureAlert message={failureMessage(type, feedback)}
          remaining={error ? undefined : flow.lastResponse?.remainingAttemptCount} />}
        {content && !needsEmail && (
          <Button type="primary" block size="large" htmlType="submit" style={{ marginTop: 20 }}
            loading={busy && !refreshing} disabled={busy || retry > 0}>
            {retry ? retry + ' 秒后可重试' : waiting ? '请在设备上确认'
              : isReplacement(step) ? '更换通行密钥' : registration ? '添加通行密钥' : assertion ? '开始验证' : '确认验证'}
          </Button>
        )}
      </Form>
      {onSwitch && (
        <Button block type="link" style={{ marginTop: 8 }} disabled={flow.busy}
          onClick={onSwitch}>换一种方式</Button>
      )}
      {waiting && !flow.busy && <Button block type="text" onClick={onCancel}>取消验证</Button>}
    </div>
  );
}
