"use client";

import {
  UserAddOutlined,
  IdcardOutlined,
  MailOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  UserOutlined,
  LockOutlined,
} from '@ant-design/icons';
import { Button, Form, Input } from 'antd';
import { useEffect, useState } from 'react';
import StepHeader from './StepHeader';

import type { LoginCaptcha, LoginRegisterEmailCodeResult } from '@/lib/http/types';

function normalizeCaptchaImage(source?: string | null) {
  if (!source) {
    return '';
  }
  const normalizedSource = source.trim();
  if (
    normalizedSource.startsWith('data:')
    || normalizedSource.startsWith('http://')
    || normalizedSource.startsWith('https://')
    || normalizedSource.startsWith('/')
  ) {
    return normalizedSource;
  }
  if (normalizedSource.startsWith('<svg')) {
    return `data:image/svg+xml;utf8,${encodeURIComponent(normalizedSource)}`;
  }
  if (normalizedSource.startsWith('PHN2Zy') || normalizedSource.startsWith('PD94bWwg')) {
    return `data:image/svg+xml;base64,${normalizedSource}`;
  }
  return `data:image/png;base64,${normalizedSource}`;
}

interface RegisterPanelProps {
  initialAccount?: string;
  loadingState: boolean;
  submitting: boolean;
  captcha?: LoginCaptcha | null;
  sessionResetKey?: number;
  onBack: () => void;
  onAccountBlur: (userAccount: string) => void | Promise<void>;
  onRefreshCaptcha: (userAccount: string) => void | Promise<void>;
  onSubmit: (values: {
    userAccount: string;
    userName: string;
    userEmail: string;
    password: string;
    confirmPassword: string;
    emailCode: string;
  }) => void | Promise<void>;
  onSendEmailCode: (values: {
    userAccount: string;
    userEmail: string;
    captchaCode: string;
  }) => Promise<LoginRegisterEmailCodeResult | null>;
}

export default function RegisterPanel(props: RegisterPanelProps) {
  const {
    initialAccount,
    loadingState,
    submitting,
    captcha,
    sessionResetKey,
    onBack,
    onAccountBlur,
    onRefreshCaptcha,
    onSubmit,
    onSendEmailCode,
  } = props;
  const [form] = Form.useForm();
  const [sendingEmailCode, setSendingEmailCode] = useState(false);
  const [emailCountdown, setEmailCountdown] = useState(0);
  const [lastRecipient, setLastRecipient] = useState('');
  const email = Form.useWatch('userEmail', form);
  const coolingDown = emailCountdown > 0 && lastRecipient === email?.trim().toLowerCase();
  const [emailCodeSent, setEmailCodeSent] = useState(false);

  useEffect(() => {
    form.setFieldsValue({ userAccount: initialAccount });
  }, [form, initialAccount]);

  useEffect(() => {
    form.setFieldValue('captchaCode', undefined);
  }, [captcha?.challengeIdentifier, captcha?.stepIdentifier, form]);

  useEffect(() => {
    if (!captcha?.challengeIdentifier) {
      return;
    }
    setEmailCodeSent(false);
    form.setFieldValue('emailCode', undefined);
  }, [captcha?.challengeIdentifier, form]);

  useEffect(() => {
    setEmailCodeSent(false);
    form.setFieldValue('captchaCode', undefined);
    form.setFieldValue('emailCode', undefined);
  }, [form, sessionResetKey]);

  useEffect(() => {
    if (emailCountdown <= 0) {
      return undefined;
    }
    const timer = window.setTimeout(() => {
      setEmailCountdown((value) => Math.max(0, value - 1));
    }, 1000);
    return () => window.clearTimeout(timer);
  }, [emailCountdown]);

  const refreshCaptcha = async () => {
    try {
      const { userAccount } = await form.validateFields(['userAccount']);
      await onRefreshCaptcha(userAccount.trim());
    } catch {
      form.getFieldInstance('userAccount')?.focus();
    }
  };

  const editAccount = () => {
    setEmailCodeSent(false);
    form.setFieldsValue({ emailCode: '', captchaCode: '' });
    void onRefreshCaptcha(form.getFieldValue('userAccount').trim());
  };

  const busy = sendingEmailCode || submitting;
  return (
    <>
      <StepHeader title={emailCodeSent ? '验证邮箱' : '创建账号'} icon={<UserAddOutlined />}
        onBack={onBack} disabled={busy}>
        {emailCodeSent && <>验证码已发送至 <bdi>{form.getFieldValue('userEmail')}</bdi></>}
      </StepHeader>
      <Form
        form={form}
        layout="vertical"
        requiredMark={false}
        disabled={busy}
        scrollToFirstError={{ focus: true }}
        onFinish={async () => {
          // Ant Design preserves the account fields while the verification step is visible.
          const values = form.getFieldsValue(true);
          const userAccount = values.userAccount.trim();
          const userEmail = values.userEmail.trim();
          if (!emailCodeSent) {
            if (coolingDown || busy || loadingState) return;
            setSendingEmailCode(true);
            try {
              const result = await onSendEmailCode({
                userAccount, userEmail, captchaCode: values.captchaCode.trim(),
              });
              if (result?.sent) {
                setEmailCodeSent(true);
                setLastRecipient(userEmail.toLowerCase());
                setEmailCountdown(result.cooldownSeconds ?? 60);
              }
            } finally {
              setSendingEmailCode(false);
            }
            return;
          }
          await onSubmit({
            userAccount, userEmail, userName: values.userName.trim(),
            password: values.password, confirmPassword: values.confirmPassword,
            emailCode: values.emailCode,
          });
        }}
      >
        {!emailCodeSent ? (
          <div className="login-register-grid" key="profile">
            <Form.Item name="userAccount" label="登录账号" validateTrigger="onBlur" rules={[
              { required: true, message: '请输入账号' },
              { pattern: /^[a-zA-Z][a-zA-Z0-9]{4,15}$/, message: '以字母开头，使用 5–16 位字母或数字' },
            ]}>
              <Input size="large" prefix={<UserOutlined />} placeholder="请输入账号"
                autoComplete="username" autoCapitalize="none" autoCorrect="off"
                onBlur={(event) => { void onAccountBlur(event.target.value); }} />
            </Form.Item>
            <Form.Item name="userName" label="昵称" rules={[
              { required: true, whitespace: true, message: '请输入昵称' },
              { max: 30, message: '昵称不能超过 30 个字符' },
            ]}>
              <Input size="large" prefix={<IdcardOutlined />} placeholder="请输入昵称" autoComplete="nickname" />
            </Form.Item>
            <Form.Item name="userEmail" label="邮箱" className="login-register-inline-row" rules={[
              { required: true, message: '请输入邮箱' },
              { type: 'email', message: '请输入有效邮箱' },
            ]}>
              <Input size="large" prefix={<MailOutlined />} placeholder="用于接收验证码"
                inputMode="email" autoComplete="email" />
            </Form.Item>
            <div className="login-captcha-row login-register-inline-row">
              <Form.Item
                name="captchaCode"
                label="图形验证码"
                className="login-no-margin login-captcha-field"
                rules={[{ required: true, whitespace: true, message: '请输入图形验证码' }]}
              >
                <Input
                  size="large"
                  className="login-affix-input"
                  prefix={<SafetyCertificateOutlined />}
                  placeholder="输入图片中的字符"
                  autoComplete="off"
                />
              </Form.Item>
              <Button
                type="default"
                className="login-captcha-button"
                loading={loadingState}
                onClick={refreshCaptcha}
                aria-label="刷新图形验证码"
                title="点击刷新验证码"
              >
                {captcha?.imageBase64 ? (
                  <img
                    key={`${captcha.challengeIdentifier || ''}:${captcha.stepIdentifier || ''}`}
                    src={normalizeCaptchaImage(captcha.imageBase64)}
                    alt="验证码"
                    className="login-captcha-image"
                  />
                ) : (
                  <span className="login-captcha-fallback">刷新</span>
                )}
                <span className="login-captcha-overlay">
                  <ReloadOutlined />
                </span>
              </Button>
            </div>
          </div>
        ) : (
          <div key="verify">
            <div className="login-email-verify-row">
              <Form.Item name="emailCode" label="邮箱验证码" className="login-email-verify-field"
                rules={[{ required: true, pattern: /^\d{6}$/, message: '请输入 6 位数字' }]}>
                <Input size="large" prefix={<MailOutlined />} autoFocus placeholder="6 位数字"
                  autoComplete="one-time-code" maxLength={6} inputMode="numeric" />
              </Form.Item>
              <Button className="login-email-code-button" disabled={busy || emailCountdown > 0}
                onClick={editAccount}>
                {emailCountdown > 0 ? `${emailCountdown} 秒后重发` : '重新获取'}
              </Button>
            </div>
            <Form.Item
              name="password"
              label="密码"
              extra="8–20 位，包含大小写字母和数字"
              className="login-no-margin"
              rules={[
                { required: true, message: '请输入密码' },
                { pattern: /^(?=.*[a-z])(?=.*[A-Z])(?=.*\d).{8,20}$/, message: '密码格式不符' },
              ]}
            >
              <Input.Password
                size="large"
                className="login-affix-input"
                prefix={<LockOutlined />}
                placeholder="设置登录密码"
                autoComplete="new-password"
              />
            </Form.Item>

            <Form.Item
              name="confirmPassword"
              label="确认密码"
              className="login-no-margin"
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
              <Input.Password
                size="large"
                className="login-affix-input"
                prefix={<LockOutlined />}
                placeholder="再次输入密码"
                autoComplete="new-password"
              />
            </Form.Item>
          </div>
        )}
        <Button htmlType="submit" type="primary" loading={busy} disabled={loadingState || (!emailCodeSent && coolingDown)}>
          {emailCodeSent ? '创建账号' : coolingDown ? `${emailCountdown} 秒后可重发` : '发送邮箱验证码'}
        </Button>
        {emailCodeSent && (
          <div className="login-edit-account">
            <Button type="link" onClick={editAccount}>修改账号或邮箱</Button>
          </div>
        )}
      </Form>
    </>
  );
}
