import { Button, Modal } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { supportsPasskey } from '@/lib/security/webauthn';
import { getMfaStatus } from '@/api/mfaController';
import { useAuthStore } from '@/store/auth';
import { registerEnrollmentPresenter } from '@/lib/http/challenge-orchestrator';

export default function EnrollmentPrompt() {
  const client = useQueryClient();
  const [open, setOpen] = useState(false);
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef<((ready: boolean) => void) | null>(null);
  const userId = useAuthStore((s) => s.user?.id);

  function close(ready = false) {
    pending.current?.(ready);
    pending.current = null;
    setOpen(false);
    setChecking(false);
  }

  useEffect(() => {
    const unregister = registerEnrollmentPresenter(() => new Promise<boolean>((resolve) => {
      if (pending.current || !userId) return resolve(false);
      pending.current = resolve;
      setError('');
      setOpen(true);
    }));
    return () => {
      unregister();
      pending.current?.(false);
      pending.current = null;
    };
  }, [userId]);

  async function check() {
    const current = pending.current;
    if (!current || checking) return;
    setChecking(true);
    setError('');
    try {
      const { data } = await getMfaStatus({ skipGlobalChallenge: true });
      if (current !== pending.current) return;
      if (data?.subjectIdentifier !== 'user:' + userId || useAuthStore.getState().user?.id !== userId) {
        setError('账号状态已变化，请关闭后重新操作。');
      } else if (!data.otpBound && !(supportsPasskey() && data.passkeyBound)) {
        setError('还没检测到新设备，请先完成绑定。');
      } else {
        client.setQueryData(['account-settings', 'mfa-status', userId], { code: 0, data });
        void client.invalidateQueries({ queryKey: ['account-settings', 'passkeys', userId] });
        close(true);
      }
    } catch {
      if (current === pending.current) setError('暂时无法确认绑定状态，请重试。');
    } finally {
      if (current === pending.current) setChecking(false);
    }
  }

  return (
    <Modal open={open} title="先添加验证方式" onCancel={() => close()} zIndex={5100}
      centered width={420} mask={{ closable: false }} footer={null}>
      <p>在新标签页绑定身份验证器{supportsPasskey() && '或通行密钥'}，然后回到这里继续。当前填写的内容会保留。</p>
      <Button block type="primary" size="large" style={{ marginTop: 16 }}
        href="/account/settings?tab=security" target="_blank" rel="noopener noreferrer">
        打开账号安全
      </Button>
      <Button block type="link" style={{ marginTop: 8 }} loading={checking} onClick={check}>
        已绑定，继续验证
      </Button>
      {error && <p role="alert">{error}</p>}
    </Modal>
  );
}
