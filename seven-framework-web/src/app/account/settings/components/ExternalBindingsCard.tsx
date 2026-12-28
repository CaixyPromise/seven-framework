'use client';

import { SettingsRow, LoadError } from './SettingsRow';
import { useRuntimeFeatures } from '@/hooks/useRuntimeFeatures';
import { isRuntimeFeatureEnabled, RUNTIME_FEATURE_CODES } from '@/lib/navigation/runtimeFeaturePolicy';
import { useAuthStore } from '@/store/auth';
import { Button, Skeleton, Tag } from 'antd';
import {
  GithubOutlined,
  GoogleOutlined,
  LinkOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  listCurrentExternalBindings,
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
  if (features.isError && !features.data) {
    return <LoadError name="第三方账号" retry={features.refetch} />;
  }
  if (!enabled) return null;
  if (isLoading) return <Skeleton active paragraph={false} />;
  if (isError) return <LoadError name="第三方账号" retry={refetch} />;
  if (!data.length) return null;

  return (
    <section className="settings-external">
      <h3>第三方账号</h3>
      {data.map((item) => (
        <SettingsRow key={item.providerCode}
          icon={item.bound && item.avatarUrl
            ? <PixelAvatar size={36} src={item.avatarUrl} seed={item.externalLogin || item.providerCode} />
            : providerIcon(item.providerCode)}
          title={item.displayName || item.providerCode}
          detail={item.bound ? (
            <>
              {item.externalLogin || item.externalEmail}
              {item.emailVerified && <span> · 邮箱已验证</span>}
              {(item.lastVerifiedAt || item.lastLoginAt) &&
                <div>最近同步 {formatTime(item.lastVerifiedAt || item.lastLoginAt)}</div>}
            </>
          ) : undefined}>
          {item.bound ? <Tag color="success">已绑定</Tag> : (
            <Button disabled={!item.bindEnabled} onClick={() => window.location.assign(buildBindUrl(item))}>
              {item.bindEnabled ? '绑定账号' : '暂不可用'}
            </Button>
          )}
        </SettingsRow>
      ))}
    </section>
  );
}
