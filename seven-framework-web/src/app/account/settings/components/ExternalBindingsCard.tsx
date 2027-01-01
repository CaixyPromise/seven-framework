'use client';

import { SettingsRow, LoadError } from './SettingsRow';
import { useRuntimeFeatures } from '@/hooks/useRuntimeFeatures';
import { isRuntimeFeatureEnabled, RUNTIME_FEATURE_CODES } from '@/lib/navigation/runtimeFeaturePolicy';
import { useAuthStore } from '@/store/auth';
import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { isChallengeRetryError } from '@/lib/http/challenge-orchestrator';
import { Alert, App, Button, Popconfirm, Skeleton, Space, Tag } from 'antd';
import {
  GithubOutlined,
  GoogleOutlined,
  LinkOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  listCurrentExternalBindings,
  startGitHubBinding,
  updateMyBinding,
  type CurrentExternalBinding,
} from '@/api/externalLoginController';
import PixelAvatar from '@/components/user/PixelAvatar';

function providerIcon(providerCode: string) {
  if (providerCode === 'github') {
    return <GithubOutlined />;
  }
  if (providerCode === 'google') {
    return <GoogleOutlined />;
  }
  return <LinkOutlined />;
}

function formatTime(value?: string | null) {
  if (!value) {
    return '尚未使用';
  }
  return new Date(value).toLocaleString();
}

function buildBindUrl(item: CurrentExternalBinding) {
  const base = item.bindUrl || `/external-login/me/${item.providerCode}/start`;
  const normalized = base.startsWith('/api/') ? base : `/api${base.startsWith('/') ? base : `/${base}`}`;
  const url = new URL(normalized, window.location.origin);
  url.searchParams.set('redirectAfterLogin', '/account/settings?tab=security');
  return `${url.pathname}${url.search}`;
}

function BindingActions({ item, refresh, bind, binding }: {
  item: CurrentExternalBinding;
  refresh: () => void;
  bind: () => void;
  binding: boolean;
}) {
  const { message } = App.useApp();
  const [busy, setBusy] = useState<'check' | 'unlink'>();
  const [expired, setExpired] = useState(Boolean(item.needsAuthorization));
  if (!item.bound) {
    return <Button loading={binding} disabled={!item.bindEnabled} onClick={bind}>
      {item.bindEnabled ? '绑定账号' : '暂不可用'}
    </Button>;
  }
  const id = item.identityId;
  if (!id || !['github', 'google'].includes(item.providerCode)) return <Tag color="success">已绑定</Tag>;
  const run = async (action: 'check' | 'unlink') => {
    setBusy(action);
    try {
      const result = await updateMyBinding(id, action);
      if (action === 'unlink' && result.unlinked) {
        message.success('已解除绑定');
        refresh();
      } else if (action === 'check') {
        setExpired(result.valid === false);
        if (result.valid) message.success('授权有效');
      }
    } catch (error) {
      if (!isChallengeRetryError(error, 'CHALLENGE_CANCELLED')) {
        message.error(error instanceof Error ? error.message : '操作未完成，请重试');
      }
    } finally {
      setBusy(undefined);
    }
  };
  return (
    <Space size={4} wrap>
      {expired ? (
        <Button type="primary" loading={binding} disabled={!!busy} onClick={bind}>
          重新授权
        </Button>
      ) : (
        <Button type="link" loading={busy === 'check'} disabled={!!busy} onClick={() => void run('check')}>
          检查授权
        </Button>
      )}
      <Popconfirm title={`解除 ${item.displayName || item.providerCode} 绑定？`}
        description="通过此账号登录的设备将退出。重新绑定后可再次使用。"
        okText="解除绑定" cancelText="取消" okButtonProps={{ danger: true }}
        onConfirm={() => { void run('unlink'); }}>
        <Button danger type="text" loading={busy === 'unlink'} disabled={!!busy || binding}>解绑</Button>
      </Popconfirm>
    </Space>
  );
}

export default function ExternalBindingsCard() {
  const userId = useAuthStore((s) => s.user?.id);
  const features = useRuntimeFeatures();
  const enabled = Boolean(userId) &&
    isRuntimeFeatureEnabled(features.data, RUNTIME_FEATURE_CODES.EXTERNAL_LOGIN);
  const { data = [], isLoading, isError, refetch } = useQuery({
    queryKey: ['account-settings', 'external-bindings', userId],
    queryFn: listCurrentExternalBindings,
    enabled,
  });
  const { message } = App.useApp();
  const [params, setParams] = useSearchParams();
  const setup = params.get('tab') === 'security' && params.get('bind') === 'github';
  const github = data.find((item) => item.providerCode === 'github');
  const started = useRef(false);
  const { mutate: bindGitHub, isPending: binding } = useMutation({
    mutationFn: () => startGitHubBinding(),
    onError: (error) => message.error(error.message || '暂时无法绑定 GitHub'),
  });
  useEffect(() => {
    if (!setup || !enabled || isError || started.current || !github?.bindEnabled) return;
    started.current = true;
    const next = new URLSearchParams(params);
    next.delete('bind');
    setParams(next, { replace: true });
    if (!github.bound) bindGitHub();
  }, [setup, enabled, isError, github, params, setParams, bindGitHub]);

  if (features.isError && !features.data) {
    return <LoadError name="第三方账号" retry={features.refetch} />;
  }
  if (!enabled) {
    return setup && features.data && userId ? (
      <Alert type="info" title="第三方登录尚未启用" description="启用第三方登录后，可以在账号安全中绑定 GitHub。" />
    ) : null;
  }
  if (isLoading) return <Skeleton active paragraph={false} />;
  if (isError) return <LoadError name="第三方账号" retry={refetch} />;
  if (!data.length && !setup) return null;

  return (
    <section className="settings-external">
      <h3>第三方账号</h3>
      {setup && !github?.bound && !github?.bindEnabled && (
        <Alert type="info" title="GitHub 尚未启用"
          description={<a href="/system/external-login-provider">配置 GitHub 应用后，回到账号安全完成绑定</a>} />
      )}
      {data.map((item) => (
        <SettingsRow key={item.providerCode}
          icon={item.bound && item.avatarUrl
            ? <PixelAvatar size={36} src={item.avatarUrl} seed={item.externalLogin || item.providerCode} />
            : providerIcon(item.providerCode)}
          title={item.displayName || item.providerCode}
          detail={item.bound ? (
            <>
              {item.providerCode === 'google' && item.externalEmail ? item.externalEmail : item.externalLogin || item.externalEmail}
              {item.emailVerified && <span> · 邮箱已验证</span>}
              {(item.lastVerifiedAt || item.lastLoginAt) &&
                <div>最近同步 {formatTime(item.lastVerifiedAt || item.lastLoginAt)}</div>}
            </>
          ) : undefined}>
          <BindingActions key={`${userId}-${item.identityId}-${item.lastVerifiedAt}-${item.needsAuthorization}`} item={item}
            binding={item.providerCode === 'github' && binding}
            bind={() => item.providerCode === 'github' ? bindGitHub() : window.location.assign(buildBindUrl(item))}
            refresh={() => { void refetch(); }} />
        </SettingsRow>
      ))}
    </section>
  );
}
