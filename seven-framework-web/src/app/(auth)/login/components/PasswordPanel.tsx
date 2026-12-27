"use client";

import ImageCaptcha from '@/components/ImageCaptcha';

import {
  GlobalOutlined,
  GithubOutlined,
  KeyOutlined,
  LoadingOutlined,
  LockOutlined,
  MoreOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { Button, Checkbox, Dropdown, Form, Input, Typography } from 'antd';
import type { MenuProps } from 'antd';
import React, { useEffect } from 'react';

import type { LoginCaptcha, PlatformLoginMethod } from '@/lib/http/types';

const { Text } = Typography;

interface PasswordPanelProps {
  initialAccount?: string;
  checkingPasswordState: boolean;
  refreshingCaptcha: boolean;
  submittingPassword: boolean;
  startingPasskey: boolean;
  rememberSession: boolean;
  captchaRequired: boolean;
  captcha?: LoginCaptcha | null;
  passwordLoginEnabled: boolean;
  passkeyLoginEnabled: boolean;
  externalLoginMethods: PlatformLoginMethod[];
  loadingLoginOptions: boolean;
  registerEnabled: boolean;
  onRememberSessionChange: (checked: boolean) => void;
  onAccountBlur: (userAccount: string) => void | Promise<void>;
  onSubmit: (values: {
    userAccount: string;
    password: string;
    captchaCode?: string;
  }) => void | Promise<void>;
  onPasskeyLogin: (userAccount: string) => void | Promise<void>;
  onExternalLogin: (method: PlatformLoginMethod) => void | Promise<void>;
  onRefreshCaptcha: (audio?: boolean) => void | Promise<boolean | undefined>;
  onRegisterClick: (userAccount?: string) => void;
}

function renderExternalLoginIcon(providerCode: string) {
  const normalizedProviderCode = providerCode.trim().toLowerCase();
  if (normalizedProviderCode === 'github') {
    return <GithubOutlined />;
  }
  return <GlobalOutlined />;
}

interface PasswordlessAction {
  key: string;
  label: string;
  icon: React.ReactNode;
  loading?: boolean;
  disabled?: boolean;
  onClick: () => void;
}

export default function PasswordPanel(props: PasswordPanelProps) {
  const {
    initialAccount,
    checkingPasswordState,
    refreshingCaptcha,
    submittingPassword,
    startingPasskey,
    rememberSession,
    captchaRequired,
    captcha,
    passwordLoginEnabled,
    passkeyLoginEnabled,
    externalLoginMethods,
    loadingLoginOptions,
    registerEnabled,
    onRememberSessionChange,
    onAccountBlur,
    onSubmit,
    onPasskeyLogin,
    onExternalLogin,
    onRefreshCaptcha,
    onRegisterClick,
  } = props;
  const [form] = Form.useForm();

  const passkeyAction: PasswordlessAction | null = passkeyLoginEnabled
    ? {
        key: 'passkey',
        label: '通行密钥',
        icon: <KeyOutlined />,
        loading: startingPasskey,
        onClick: () => {
          void (async () => {
            const values = await form.validateFields(['userAccount']);
            await onPasskeyLogin(values.userAccount?.trim() ?? '');
          })().catch(() => {
            // 账号校验失败时保持由表单自身提示。
          });
        },
      }
    : null;

  const loadingAction: PasswordlessAction | null = loadingLoginOptions && externalLoginMethods.length === 0
    ? {
        key: 'loading',
        label: '正在加载登录方式',
        icon: <LoadingOutlined />,
        loading: true,
        disabled: true,
        onClick: () => {},
      }
    : null;

  const passwordlessActions = [
    passkeyAction,
    loadingAction,
    ...externalLoginMethods.map((method): PasswordlessAction => ({
      key: `${method.providerCode}-${method.sortOrder}`,
      label: method.displayName,
      icon: renderExternalLoginIcon(method.providerCode),
      onClick: () => {
        void onExternalLogin(method);
      },
    })),
  ].filter((action): action is PasswordlessAction => Boolean(action));

  const visiblePasswordlessActions = passwordlessActions.length > 4
    ? passwordlessActions.slice(0, 3)
    : passwordlessActions;
  const overflowPasswordlessActions = passwordlessActions.length > 4
    ? passwordlessActions.slice(3)
    : [];
  const overflowMenuItems: MenuProps['items'] = overflowPasswordlessActions.map((action) => ({
    key: action.key,
    icon: action.icon,
    label: action.label,
    disabled: action.disabled,
    onClick: action.onClick,
  }));

  useEffect(() => {
    form.setFieldsValue({
      userAccount: initialAccount,
    });
  }, [form, initialAccount]);

  useEffect(() => {
    if (!captchaRequired) {
      form.setFieldValue('captchaCode', undefined);
    }
  }, [captchaRequired, form]);


  return (
    <Form
      form={form}
      layout="vertical"
      requiredMark={false}
      onFinish={(values) => {
        void onSubmit({
          userAccount: values.userAccount?.trim() ?? '',
          password: values.password ?? '',
          captchaCode: values.captchaCode?.trim() || undefined,
        });
      }}
      className="login-password-form"
    >
      {(passwordLoginEnabled || passkeyLoginEnabled) && (
        <Form.Item
          name="userAccount"
          label="账号"
          className="login-no-margin"
          rules={[
            { required: true, message: '请输入账号' },
            { min: 3, message: '账号长度至少 3 位' },
          ]}
        >
          <Input
            size="large"
            className="login-affix-input"
            prefix={<UserOutlined />}
            suffix={checkingPasswordState ? <LoadingOutlined /> : null}
            placeholder="请输入账号"
            autoComplete="username"
            autoCapitalize="none"
            autoCorrect="off"
            onBlur={(event) => {
              void onAccountBlur(event.target.value);
            }}
          />
        </Form.Item>
      )}

      {passwordLoginEnabled ? (
        <Form.Item
          name="password"
          label="密码"
          className="login-no-margin"
          rules={[
            { required: true, message: '请输入密码' },
            { min: 1, message: '请输入密码' },
          ]}
        >
          <Input.Password
            size="large"
            className="login-affix-input"
            prefix={<LockOutlined />}
            placeholder="请输入密码"
            autoComplete="current-password"
          />
        </Form.Item>
      ) : null}

      {passwordLoginEnabled && captchaRequired ? (
        <ImageCaptcha puzzle={captcha?.puzzle} audio={captcha?.audio} codeImage={captcha?.imageBase64} expiresAt={captcha?.expiresAt}
              numeric={captcha?.numeric} busy={refreshingCaptcha || checkingPasswordState || submittingPassword} onRefresh={onRefreshCaptcha} />
      ) : null}

      {passwordLoginEnabled ? (
        <div className="login-form-options">
          <Checkbox
            checked={rememberSession}
            className="login-remember"
            onChange={(event) => {
              onRememberSessionChange(event.target.checked);
            }}
          >
            保持登录
          </Checkbox>
        </div>
      ) : null}

      {passwordLoginEnabled ? (
        <Button
          htmlType="submit"
          type="primary"
          loading={submittingPassword}
          className="login-primary-button"
        >
          登录
        </Button>
      ) : null}

      {passwordlessActions.length > 0 ? (
        <div className="login-secondary-section">
          {passwordLoginEnabled && <div className="login-divider">其他登录方式</div>}
          <div className="login-secondary-grid">
            {visiblePasswordlessActions.map((action) => (
              <Button
                key={action.key}
                size="large"
                className="login-secondary-button"
                icon={action.icon}
                loading={action.loading}
                disabled={action.disabled}
                title={action.label}
                onClick={action.onClick}
              >
                {action.label}
              </Button>
            ))}
            {overflowPasswordlessActions.length > 0 ? (
              <Dropdown menu={{ items: overflowMenuItems }} trigger={['click']} placement="bottomRight">
                <Button
                  size="large"
                  className="login-secondary-button"
                  icon={<MoreOutlined />}
                  aria-label="更多登录方式"
                  title="更多登录方式"
                />
              </Dropdown>
            ) : null}
          </div>
        </div>
      ) : null}

      {registerEnabled ? (
        <div className="login-register-prompt">
          <Text className="login-register-prompt-text">没有账号？</Text>
          <Button
            type="link"
            className="login-register-link"
            onClick={() => {
              const values = form.getFieldsValue(['userAccount']);
              onRegisterClick(values.userAccount?.trim());
            }}
          >
            创建账号
          </Button>
        </div>
      ) : null}
    </Form>
  );
}
