"use client";

import { useCallback, useEffect, useMemo, useState } from 'react';
import { Alert, Button, Checkbox, Form, Input, Spin, message } from 'antd';
import { LockOutlined, IdcardOutlined, UserOutlined } from '@ant-design/icons';
import AuthShell from '../AuthShell';
import { useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';

import { createSetupOwnerApi, getSetupStatusApi } from '@/api/setupController';
import type { SetupOwnerRequest, SetupOwnerResult, SetupStatus } from '@/lib/http/types';
import { buildLoginRedirectUrl, resolveSafePostLoginTarget } from '@/lib/auth/navigation';
import { CURRENT_USER_QUERY_KEY } from '@/hooks/useAuth';
import { useAuthStore } from '@/store/auth';
import { fetchCurrentUser, normalizeCurrentUser } from '@/services/auth';

const PASSWORD_POLICY_MESSAGE = '8–20 位，包含大小写字母和数字';
const PASSWORD_POLICY_PATTERN = /^(?=.*[a-z])(?=.*[A-Z])(?=.*\d).{8,20}$/;

function readSetupRedirectTarget() {
  if (typeof window === 'undefined') {
    return '/';
  }
  const redirect = new URLSearchParams(window.location.search).get('redirect');
  return resolveSafePostLoginTarget(redirect, '/');
}

function toLoginUser(owner: SetupOwnerResult) {
  return normalizeCurrentUser({
    id: owner.id,
    username: owner.username,
    nickname: owner.nickname,
    userAvatar: owner.userAvatar,
    permissions: owner.permissions,
    roleCodes: owner.roleCodes,
  });
}

export default function SetupPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const applyAccessToken = useAuthStore((state) => state.applyAccessToken);
  const setUser = useAuthStore((state) => state.setUser);
  const accessToken = useAuthStore((state) => state.accessToken);
  const currentUser = useAuthStore((state) => state.user);
  const [form] = Form.useForm<SetupOwnerRequest>();
  const [setupStatus, setSetupStatus] = useState<SetupStatus | null>(null);
  const [statusLoading, setStatusLoading] = useState(true);
  const [statusError, setStatusError] = useState('');
  const [bindGithub, setBindGithub] = useState(false);
  const [submitting, setSubmitting] = useState(false);

  const redirectTarget = useMemo(() => readSetupRedirectTarget(), []);

  const redirectAfterSetup = useCallback((target: string) => {
    if (target.startsWith('http://') || target.startsWith('https://')) {
      window.location.assign(target);
      return;
    }
    navigate(target, { replace: true });
  }, [navigate]);

  const loadSetupStatus = useCallback(async () => {
    setStatusLoading(true);
    setStatusError('');
    try {
      const response = await getSetupStatusApi();
      const nextStatus = response.data ?? null;
      setSetupStatus(nextStatus);
      if (nextStatus?.initialized) {
        if (currentUser || accessToken) {
          redirectAfterSetup(redirectTarget);
          return;
        }
        navigate(buildLoginRedirectUrl(redirectTarget), { replace: true });
      }
    } catch {
      setStatusError('暂时无法加载初始化信息');
    } finally {
      setStatusLoading(false);
    }
  }, [accessToken, currentUser, navigate, redirectAfterSetup, redirectTarget]);

  useEffect(() => {
    if (submitting) return;
    const timer = window.setTimeout(() => {
      void loadSetupStatus();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [loadSetupStatus, submitting]);

  const handleSubmit = async (values: SetupOwnerRequest) => {
    if (!setupStatus?.setupToken) {
      message.error('页面已过期，正在刷新');
      await loadSetupStatus();
      return;
    }
    setSubmitting(true);
    try {
      const response = await createSetupOwnerApi(values, setupStatus.setupToken);
      const owner = response.data;
      if (!owner?.accessToken) {
        throw new Error('账号已创建，请重新登录');
      }
      applyAccessToken({
        accessToken: owner.accessToken,
        tokenType: owner.tokenType,
        accessTtlSec: owner.accessTtlSec,
      });
      try {
        const currentUserResponse = await fetchCurrentUser({ skipAuthRedirect: true });
        setUser(currentUserResponse?.data ? normalizeCurrentUser(currentUserResponse.data) : toLoginUser(owner));
      } catch {
        setUser(toLoginUser(owner));
      }
      queryClient.invalidateQueries({ queryKey: CURRENT_USER_QUERY_KEY });
      message.success('初始化完成，正在进入系统');
      redirectAfterSetup(bindGithub ? '/account/settings?tab=security&bind=github' : redirectTarget);
    } catch (error) {
      const nextMessage = (error as { message?: string })?.message || '初始化失败，请稍后重试';
      message.error(nextMessage);
      const code = (error as { code?: number; payload?: { code?: number } })?.code
        ?? (error as { payload?: { code?: number } })?.payload?.code;
      if (code === 40101 || code === 50001) {
        await loadSetupStatus();
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <AuthShell>
      <header>
        <h1>创建首位管理员</h1>
        <p>此账号拥有全部管理权限，创建后将自动登录。</p>
      </header>
      {statusLoading ? (
        <div className="login-bootstrap"><Spin aria-label="正在加载" /></div>
      ) : statusError || !setupStatus?.setupToken ? (
        <Alert
          showIcon
          type="error"
          title={statusError || '暂时无法创建管理员'}
          action={<Button onClick={loadSetupStatus}>重试</Button>}
        />
      ) : (
        <Form<SetupOwnerRequest>
          form={form}
          layout="vertical"
          onFinish={handleSubmit}
          initialValues={{
            username: 'owner',
            nickname: 'Owner',
          }}
          requiredMark={false}
        >
          <div className="setup-identity">
            <Form.Item
              name="username"
              label="登录账号"
              rules={[{ required: true, message: '请输入登录账号' }]}
            >
              <Input prefix={<UserOutlined />} size="large" autoComplete="username" />
            </Form.Item>
            <Form.Item
              name="nickname"
              label="昵称"
              rules={[{ required: true, message: '请输入昵称' }]}
            >
              <Input prefix={<IdcardOutlined />} size="large" autoComplete="nickname" />
            </Form.Item>
          </div>
          <Form.Item
            name="password"
            label="密码"
            extra={PASSWORD_POLICY_MESSAGE}
            rules={[
              { required: true, message: '请输入密码' },
              { pattern: PASSWORD_POLICY_PATTERN, message: '密码格式不符' },
            ]}
          >
            <Input.Password
              prefix={<LockOutlined />}
              size="large"
              autoComplete="new-password"
              placeholder="设置登录密码"
            />
          </Form.Item>
          <Form.Item
            name="confirmPassword"
            label="确认密码"
            dependencies={['password']}
            rules={[
              { required: true, message: '请再次输入密码' },
              ({ getFieldValue }) => ({
                validator(_, value) {
                  if (!value || getFieldValue('password') === value) {
                    return Promise.resolve();
                  }
                  return Promise.reject(new Error('两次输入的密码不一致'));
                },
              }),
            ]}
          >
            <Input.Password prefix={<LockOutlined />} size="large" autoComplete="new-password" placeholder="再次输入密码" />
          </Form.Item>
          <Form.Item>
            <Checkbox checked={bindGithub} disabled={submitting} onChange={(e) => setBindGithub(e.target.checked)}>
              创建后继续绑定 GitHub（可稍后设置）
            </Checkbox>
          </Form.Item>
          <Button
            type="primary"
            htmlType="submit"
            size="large"
            loading={submitting}
            block
          >
            创建并进入系统
          </Button>
        </Form>
      )}
    </AuthShell>
  );
}
