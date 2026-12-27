import { useState } from 'react';
import { supportsPasskey } from '@/lib/security/webauthn';
import { useNavigate } from 'react-router-dom';
import { useLogoutMutation } from '@/hooks/useAuth';
import { App, Button, Popconfirm, Skeleton } from 'antd';
import { KeyOutlined, MobileOutlined, LockOutlined, SafetyOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  getMfaStatus, listMfaPasskeys, deleteMfaOtpBinding, deleteMfaPasskey, MFA_ACTIONS,
  type MfaBusinessAction,
} from '@/api/mfaController';
import { getCurrentUserProfile } from '@/api/userProfileController';
import { useGlobalChallengeActions } from '@/components/providers/globalChallengeContext';
import { useAuthStore } from '@/store/auth';
import { isChallengeRetryError } from '@/lib/http/challenge-orchestrator';
import PasswordChangeModal from './PasswordChangeModal';
import ExternalBindingsCard from './ExternalBindingsCard';
import { LoadError, SettingsRow } from './SettingsRow';

function date(value?: string) {
  if (!value || Number.isNaN(Date.parse(value))) return '';
  return new Date(value).toLocaleDateString('zh-CN');
}

export default function SecuritySection({ onRegenerate, regenerating, onRecoveryCodes }: {
  onRegenerate: () => void;
  regenerating: boolean;
  onRecoveryCodes: (codes: string[]) => void;
}) {
  const [passwordOpen, setPasswordOpen] = useState(false);
  const userId = useAuthStore((s) => s.user?.id);
  const client = useQueryClient();
  const logout = useLogoutMutation({ alreadyRevoked: true });
  const navigate = useNavigate();
  const { message } = App.useApp();
  const { startChallenge } = useGlobalChallengeActions();
  const profile = useQuery({
    queryKey: ['account-settings', 'profile', userId],
    queryFn: () => getCurrentUserProfile(),
  });
  const status = useQuery({
    queryKey: ['account-settings', 'mfa-status', userId],
    queryFn: () => getMfaStatus(),
  });
  const keys = useQuery({
    queryKey: ['account-settings', 'passkeys', userId],
    queryFn: () => listMfaPasskeys(),
  });
  const mfa = status.data?.data;
  const passkeys = keys.data?.data;
  const canUsePasskey = supportsPasskey();
  const count = mfa?.availableRecoveryCodeCount;
  const changed = date(profile.data?.data?.passwordChangedAt ?? undefined);

  const reportError = (error: unknown) => {
    if (!isChallengeRetryError(error, 'CHALLENGE_CANCELLED')) message.error('操作未完成，请重试');
  };
  const challenge = useMutation({
    mutationFn: (action: MfaBusinessAction) => startChallenge({ action, onRecoveryCodes }),
    onError: reportError,
  });
  const remove = useMutation({
    mutationFn: (target: { keyId: string } | 'otp') =>
      target === 'otp' ? deleteMfaOtpBinding() : deleteMfaPasskey(target.keyId),
    onSuccess: async (_, target) => {
      message.success(target === 'otp' ? '已解绑身份验证器' : '已移除通行密钥');
      await Promise.all([
        client.invalidateQueries({ queryKey: ['account-settings', 'mfa-status', userId] }),
        target !== 'otp' && client.invalidateQueries({ queryKey: ['account-settings', 'passkeys', userId] }),
      ]);
    },
    onError: reportError,
  });
  const busy = challenge.isPending || remove.isPending || regenerating;
  return (
    <>
      <SettingsRow icon={<LockOutlined />} title="登录密码"
        detail={changed ? '上次修改于 ' + changed : undefined}>
        <Button onClick={() => setPasswordOpen(true)}>修改密码</Button>
      </SettingsRow>
      {status.isLoading ? <Skeleton active paragraph={{ rows: 3 }} /> : status.isError || !mfa ? (
        <LoadError name="安全设置" retry={status.refetch} />
      ) : (
        <>
          <SettingsRow icon={<MobileOutlined />} title="身份验证器"
            detail={mfa.otpBound ? '已绑定' : '使用动态验证码验证身份'}>
            {mfa.otpBound && (
              <Popconfirm title="解绑身份验证器？" description="解绑后将无法使用此验证器生成的动态码。"
                okText="解绑" cancelText="取消" okButtonProps={{ danger: true }}
                onConfirm={() => remove.mutate('otp')}>
                <Button danger type="text" disabled={busy}>解绑</Button>
              </Popconfirm>
            )}
            <Button disabled={busy} onClick={() => challenge.mutate(mfa.otpBound ? MFA_ACTIONS.OTP_SWITCH : MFA_ACTIONS.OTP_BIND)}>
              {mfa.otpBound ? '更换设备' : '绑定验证器'}
            </Button>
          </SettingsRow>
          <SettingsRow icon={<KeyOutlined />} title="通行密钥"
            detail={!canUsePasskey ? '当前浏览器不支持通行密钥' : keys.isError ? undefined : passkeys?.length ? `已绑定 ${passkeys.length} 个设备` : '通过指纹、面容或设备密码登录'}>
            <Button disabled={busy || !canUsePasskey} onClick={() => challenge.mutate(mfa.passkeyBound ? MFA_ACTIONS.PASSKEY_SWITCH : MFA_ACTIONS.PASSKEY_BIND)}>
              {mfa.passkeyBound ? '更换通行密钥' : '添加设备'}
            </Button>
          </SettingsRow>
          {keys.isLoading ? <Skeleton active paragraph={false} /> : keys.isError ? (
            <LoadError name="通行密钥" retry={keys.refetch} />
          ) : passkeys?.map((key, index) => (
            <div className="settings-device" key={key.credentialIdentifier ?? index}>
              <div className="settings-label">
                <strong>{key.displayName || `设备 ${index + 1}`}</strong>
                <div>{[key.createdAt && '添加于 ' + date(key.createdAt),
                  key.lastUsedAt ? '最近使用 ' + date(key.lastUsedAt) : '尚未使用'].filter(Boolean).join(' · ')}</div>
              </div>
              <Popconfirm title="移除通行密钥？" description="移除后，这把密钥将无法用于登录。"
                okText="移除" cancelText="取消" okButtonProps={{ danger: true }}
                onConfirm={() => key.credentialIdentifier && remove.mutate({ keyId: key.credentialIdentifier })}>
                <Button type="text" danger disabled={busy || !canUsePasskey || !key.credentialIdentifier}>移除</Button>
              </Popconfirm>
            </div>
          ))}
          <SettingsRow icon={<SafetyOutlined />} title="恢复码"
            detail={count ? `剩余 ${count} 个可用。验证会消耗一个恢复码。` : '绑定或更换验证设备后可获得新恢复码。'}>
            {!!count && <Button type="text" disabled={busy} onClick={() => challenge.mutate(MFA_ACTIONS.RECOVERY_VERIFY)}>验证</Button>}
            {!!count && <Popconfirm title="生成新的恢复码？" description="原有恢复码将立即失效。"
              okText="确认生成" cancelText="取消" onConfirm={onRegenerate}>
              <Button loading={regenerating} disabled={busy}>重新生成</Button>
            </Popconfirm>}
          </SettingsRow>
        </>
      )}
      <ExternalBindingsCard />
      {passwordOpen && (
        <PasswordChangeModal open onCancel={() => setPasswordOpen(false)} onSuccess={async () => {
          await logout.mutateAsync();
          navigate('/login', { replace: true });
        }} />
      )}
    </>
  );
}
