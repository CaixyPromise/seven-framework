"use client";

import {
  Alert,
  Button,
  Spin,
  Typography,
} from 'antd';
import AuthShell from '../AuthShell';
import { AnimatePresence, motion, useReducedMotion } from 'framer-motion';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';

import PasswordPanel from './components/PasswordPanel';
import RegisterPanel from './components/RegisterPanel';
import PasskeyPanel from './components/PasskeyPanel';
import TotpPanel from './components/TotpPanel';
import LockedPanel from './components/LockedPanel';
import { useLoginPageState } from './hooks/useLoginPageState';
import { getPlatformLoginOptions } from '@/api/platformController';
import { getLoginRegisterState, sendLoginRegisterEmailCode, submitLoginRegister } from '@/api/loginController';
import { authorizeSsoLogin } from '@/api/ssoController';
import { getSetupStatusApi } from '@/api/setupController';
import {
  buildAuthorizationParams,
  createPkceSession,
  persistPkceSession,
  resolveLoginRedirectTarget,
  resolveOidcCallbackRedirectUri,
} from '@/lib/auth/oidc';
import { buildSetupRedirectUrl } from '@/lib/auth/navigation';
import { getSsoRuntimeConfig } from '@/lib/auth/sso-runtime';
import { syncDeviceId } from '@/lib/auth/device';
import type {
  LoginCaptcha,
  PlatformLoginOptions,
} from '@/lib/http/types';
import { refreshLoginSession as resolveRefreshedLoginSession } from './lib/login-session';

const { Text } = Typography;

const EMPTY_LOGIN_OPTIONS: PlatformLoginOptions = {
  loginContextId: '',
  platformName: 'Seven',
  brand: {
    title: 'Seven',
    subtitle: '统一身份认证系统',
  },
  methods: [],
};

type BootstrapResult =
  | {
      clientId: string;
      loginTransactionId: string;
    }
  | {
      clientId: string;
      redirectUrl: string;
    };

let activeBootstrapPromise: Promise<BootstrapResult> | null = null;
let activeBootstrapKey: string | null = null;

function parseAuthorizeParamsFromContinueUrl(continueUrl: string) {
  const parsedUrl = new URL(continueUrl);
  const searchParams = parsedUrl.searchParams;
  const clientId = searchParams.get('client_id')?.trim() || '';
  const redirectUri = searchParams.get('redirect_uri')?.trim() || '';
  const scope = searchParams.get('scope')?.trim() || '';
  const state = searchParams.get('state')?.trim() || '';
  const nonce = searchParams.get('nonce')?.trim() || '';
  const codeChallenge = searchParams.get('code_challenge')?.trim() || '';
  const codeChallengeMethod = searchParams.get('code_challenge_method')?.trim() || 'S256';
  const prompt = searchParams.get('prompt')?.trim() || '';
  if (!clientId || !redirectUri || !scope || !state || !codeChallenge) {
    throw new Error('授权参数不完整，无法恢复登录事务');
  }
  return {
    clientId,
    redirectUri,
    scope,
    state,
    nonce,
    codeChallenge,
    codeChallengeMethod,
    prompt,
  };
}

function runLoginBootstrap(): Promise<BootstrapResult> {
  const bootstrapKey = `${window.location.pathname}?${window.location.search}`;
  if (activeBootstrapPromise && activeBootstrapKey === bootstrapKey) {
    return activeBootstrapPromise;
  }
  activeBootstrapKey = bootstrapKey;
  activeBootstrapPromise = (async () => {
    const runtimeConfig = await getSsoRuntimeConfig();
    if (!runtimeConfig.enabled || !runtimeConfig.frontendPrimaryEnabled) {
      throw new Error('登录服务尚未启用');
    }
    const clientId = runtimeConfig.defaultFirstPartyClientId || 'authorization-console';
    const pkceSession = await createPkceSession(resolveOidcCallbackRedirectUri());
    pkceSession.postLoginRedirect = resolveLoginRedirectTarget();
    persistPkceSession(clientId, pkceSession);
    const authorizeResponse = await authorizeSsoLogin(
      buildAuthorizationParams(clientId, pkceSession, 'openid profile email offline_access'),
    );
    const authorizeResult = authorizeResponse.data;
    if (!authorizeResult) {
      throw new Error('登录服务未返回有效的登录事务');
    }
    if (authorizeResult.redirectUrl) {
      return {
        clientId,
        redirectUrl: authorizeResult.redirectUrl,
      };
    }
    if (authorizeResult.loginTransactionId) {
      return {
        clientId,
        loginTransactionId: authorizeResult.loginTransactionId,
      };
    }
    throw new Error('登录服务未返回有效的登录事务');
  })().finally(() => {
    activeBootstrapPromise = null;
    activeBootstrapKey = null;
  });
  return activeBootstrapPromise;
}

function resolveExternalLoginUrl(loginUrl?: string | null) {
  if (!loginUrl?.trim()) {
    throw new Error('外部登录地址未配置');
  }
  const target = new URL(loginUrl, window.location.origin);
  if (target.origin !== window.location.origin) {
    throw new Error('外部登录地址不合法');
  }
  return `${target.pathname}${target.search}${target.hash}`;
}

function isSameOriginExternalLoginUrl(loginUrl?: string | null) {
  if (typeof window === 'undefined') {
    return false;
  }
  try {
    resolveExternalLoginUrl(loginUrl);
    return true;
  } catch {
    return false;
  }
}

type ApiErrorPayload = {
  code?: number;
  message?: string;
};

function readApiErrorPayload(error: unknown): ApiErrorPayload {
  const payload = (error as { payload?: ApiErrorPayload })?.payload;
  if (payload) {
    return payload;
  }
  const responsePayload = (error as { response?: { data?: ApiErrorPayload } })?.response?.data;
  if (responsePayload && typeof responsePayload === 'object') {
    return responsePayload;
  }
  return {};
}

function isLoginContextExpiredError(error: unknown) {
  const payload = readApiErrorPayload(error);
  const message = payload.message || (error as { message?: string })?.message || '';
  return payload.code === 40900
    || (payload.code === 40300 && message.includes('登录事务已失效'))
    || message.includes('登录上下文已失效')
    || message.includes('登录事务已失效')
    || message.includes('登录事务已完成或已失效');
}

export default function LoginPage() {
  const navigate = useNavigate();
  const [loginTransactionId, setLoginTransactionId] = useState('');
  const [loginClientId, setLoginClientId] = useState('');
  const [loginOptionsRedirectUrl, setLoginOptionsRedirectUrl] = useState('');
  const [bootstrapping, setBootstrapping] = useState(true);
  const [bootstrapError, setBootstrapError] = useState('');
  const [switchingAccount, setSwitchingAccount] = useState(false);
  const [passkeyAutoStarted, setPasskeyAutoStarted] = useState(false);
  const [loginOptions, setLoginOptions] = useState<PlatformLoginOptions>(EMPTY_LOGIN_OPTIONS);
  const [loadingLoginOptions, setLoadingLoginOptions] = useState(false);
  const [loginOptionsError, setLoginOptionsError] = useState('');
  const [loginOptionsReloadKey, setLoginOptionsReloadKey] = useState(0);
  const registerLoginTransactionIdRef = useRef('');
  const registerLoginContextIdRef = useRef('');
  const [authPanel, setAuthPanel] = useState<'password' | 'register'>('password');
  const [registerInitialAccount, setRegisterInitialAccount] = useState('');
  const [registerCaptcha, setRegisterCaptcha] = useState<LoginCaptcha | null>(null);
  const [registerError, setRegisterError] = useState('');
  const [registerInfo, setRegisterInfo] = useState('');
  const [registerSuccessMessage, setRegisterSuccessMessage] = useState('');
  const [registerSessionResetKey, setRegisterSessionResetKey] = useState(0);
  const [loadingRegisterState, setLoadingRegisterState] = useState(false);
  const [submittingRegister, setSubmittingRegister] = useState(false);
  const hostedLoginTransactionId = useMemo(() => {
    if (typeof window === 'undefined') {
      return '';
    }
    return new URLSearchParams(window.location.search).get('loginTransactionId')?.trim() || '';
  }, []);
  const hostedContinueUrl = useMemo(() => {
    if (typeof window === 'undefined') {
      return '';
    }
    return new URLSearchParams(window.location.search).get('continue')?.trim() || '';
  }, []);
  const hostedRedirectUrl = useMemo(() => {
    if (typeof window === 'undefined') {
      return '';
    }
    return new URLSearchParams(window.location.search).get('redirect')?.trim() || '';
  }, []);
  const hostedClientId = useMemo(() => {
    if (typeof window === 'undefined') {
      return '';
    }
    const searchParams = new URLSearchParams(window.location.search);
    return searchParams.get('clientId')?.trim() || searchParams.get('client_id')?.trim() || '';
  }, []);
  const hostedUserAccount = useMemo(() => {
    if (typeof window === 'undefined') {
      return '';
    }
    return new URLSearchParams(window.location.search).get('userAccount')?.trim() || '';
  }, []);
  const hostedDeviceId = useMemo(() => {
    if (typeof window === 'undefined') {
      return '';
    }
    return new URLSearchParams(window.location.search).get('deviceId')?.trim() || '';
  }, []);
  const hostedPasskeyAuto = useMemo(() => {
    if (typeof window === 'undefined') {
      return false;
    }
    const rawValue = new URLSearchParams(window.location.search).get('passkeyAuto')?.trim().toLowerCase();
    return rawValue === '1' || rawValue === 'true';
  }, []);

  const replaceHostedLoginTransactionInUrl = useCallback((nextLoginTransactionId: string) => {
    if (!nextLoginTransactionId || typeof window === 'undefined') {
      return;
    }
    const currentUrl = new URL(window.location.href);
    currentUrl.searchParams.set('loginTransactionId', nextLoginTransactionId);
    window.history.replaceState(window.history.state, '', currentUrl.toString());
  }, []);

  const followBrowserRedirect = useCallback((redirectUrl?: string | null) => {
    if (!redirectUrl) {
      const target = resolveLoginRedirectTarget();
      if (target.startsWith('http://') || target.startsWith('https://')) {
        window.location.assign(target);
        return;
      }
      navigate(target, { replace: true });
      return;
    }
    window.location.assign(redirectUrl);
  }, [navigate]);

  const refreshLoginTransaction = useCallback(async () => {
    if (hostedContinueUrl) {
      const authorizeParams = parseAuthorizeParamsFromContinueUrl(hostedContinueUrl);
      const response = await authorizeSsoLogin({
        clientId: authorizeParams.clientId,
        redirectUri: authorizeParams.redirectUri,
        scope: authorizeParams.scope,
        state: authorizeParams.state,
        nonce: authorizeParams.nonce,
        codeChallenge: authorizeParams.codeChallenge,
        codeChallengeMethod: authorizeParams.codeChallengeMethod,
        prompt: authorizeParams.prompt,
      });
      const authorizeResult = response.data;
      if (!authorizeResult) {
        throw new Error('登录服务未返回有效的登录事务');
      }
      if (authorizeResult.redirectUrl) {
        followBrowserRedirect(authorizeResult.redirectUrl);
        return '';
      }
      if (!authorizeResult.loginTransactionId) {
        throw new Error('登录服务未返回有效的登录事务');
      }
      setLoginClientId(authorizeParams.clientId);
      setLoginTransactionId(authorizeResult.loginTransactionId);
      setLoginOptionsRedirectUrl(authorizeParams.redirectUri);
      replaceHostedLoginTransactionInUrl(authorizeResult.loginTransactionId);
      return authorizeResult.loginTransactionId;
    }
    const bootstrapResult = await runLoginBootstrap();
    if ('redirectUrl' in bootstrapResult) {
      followBrowserRedirect(bootstrapResult.redirectUrl);
      return '';
    }
    setLoginClientId(bootstrapResult.clientId);
    setLoginTransactionId(bootstrapResult.loginTransactionId);
    setLoginOptionsRedirectUrl(resolveOidcCallbackRedirectUri());
    return bootstrapResult.loginTransactionId;
  }, [followBrowserRedirect, hostedContinueUrl, replaceHostedLoginTransactionInUrl]);

  const refreshLoginSession = useCallback(async () => resolveRefreshedLoginSession({
    refreshTransaction: refreshLoginTransaction,
    resolveLoginOptions: async (refreshedLoginTransactionId) => {
      const refreshedLoginOptions = await getPlatformLoginOptions({
        redirect: loginOptionsRedirectUrl || undefined,
        clientId: loginClientId || hostedClientId,
        loginTransactionId: refreshedLoginTransactionId,
      });
      setLoginOptions(refreshedLoginOptions);
      setLoginOptionsError('');
      return refreshedLoginOptions;
    },
  }), [
    hostedClientId,
    loginClientId,
    loginOptionsRedirectUrl,
    refreshLoginTransaction,
  ]);

  const bootstrapLogin = useCallback(async () => {
    setBootstrapping(true);
    setBootstrapError('');
    if (hostedLoginTransactionId) {
      // Use the hosted transaction's client and callback, never the Hub console's.
      try {
        const hosted = hostedContinueUrl ? parseAuthorizeParamsFromContinueUrl(hostedContinueUrl) : null;
        setLoginClientId(hosted?.clientId || hostedClientId);
        setLoginTransactionId(hostedLoginTransactionId);
        setLoginOptionsRedirectUrl(hosted?.redirectUri || hostedRedirectUrl);
      } catch {
        setBootstrapError('登录链接不完整，请从原页面重新登录');
      }
      setBootstrapping(false);
      return;
    }
    const setupStatusResponse = await getSetupStatusApi().catch(() => null);
    if (setupStatusResponse && !setupStatusResponse.data?.initialized) {
      navigate(buildSetupRedirectUrl(window.location.href), { replace: true });
      return;
    }
    try {
      const bootstrapResult = await runLoginBootstrap();
      if ('redirectUrl' in bootstrapResult) {
        followBrowserRedirect(bootstrapResult.redirectUrl);
        return;
      }
      setLoginClientId(bootstrapResult.clientId);
      setLoginTransactionId(bootstrapResult.loginTransactionId);
      setLoginOptionsRedirectUrl(resolveOidcCallbackRedirectUri());
    } catch (error) {
      const nextMessage = (error as { message?: string })?.message || '登录初始化失败';
      setBootstrapError(nextMessage);
    } finally {
      setBootstrapping(false);
    }
  }, [followBrowserRedirect, hostedClientId, hostedLoginTransactionId, hostedContinueUrl, hostedRedirectUrl, navigate]);

  const reloadLoginOptions = useCallback(() => {
    setLoginOptionsError('');
    setLoginOptionsReloadKey((current) => current + 1);
  }, []);

  useEffect(() => {
    document.title = '登录 - Seven Framework';
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) {
        void bootstrapLogin();
      }
    });
    return () => {
      cancelled = true;
    };
  }, [bootstrapLogin]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(async () => {
      if (!loginTransactionId) {
        if (cancelled) {
          return;
        }
        setLoginOptions(EMPTY_LOGIN_OPTIONS);
        setLoadingLoginOptions(false);
        setLoginOptionsError('');
        return;
      }
      setLoginOptions(EMPTY_LOGIN_OPTIONS);
      setLoadingLoginOptions(true);
      try {
        const options = await getPlatformLoginOptions({
          redirect: loginOptionsRedirectUrl || undefined,
          clientId: loginClientId || hostedClientId,
          loginTransactionId,
        });
        if (!cancelled) {
          setLoginOptions(options);
          setLoginOptionsError('');
        }
      } catch (error) {
        if (!cancelled) {
          setLoginOptions(EMPTY_LOGIN_OPTIONS);
          setLoginOptionsError(
            (error as { message?: string })?.message || '平台登录配置不可用，请重试',
          );
        }
      } finally {
        if (!cancelled) {
          setLoadingLoginOptions(false);
        }
      }
    });
    return () => {
      cancelled = true;
    };
  }, [
    hostedClientId,
    loginClientId,
    loginOptionsRedirectUrl,
    loginOptionsReloadKey,
    loginTransactionId,
  ]);

  useEffect(() => {
    if (!hostedDeviceId) {
      return;
    }
    syncDeviceId(hostedDeviceId);
  }, [hostedDeviceId]);

  const loginState = useLoginPageState({
    loginTransactionId,
    loginContextId: loginOptions.loginContextId,
    initialUserAccount: hostedUserAccount,
    onAuthenticated: async (redirectUrl) => {
      followBrowserRedirect(redirectUrl);
    },
    onRefreshLoginSession: refreshLoginSession,
  });
  const {
    checkPasswordState,
    currentAccount: loginCurrentAccount,
    stage: loginStage,
    startingPasskey,
    startPasskey,
  } = loginState;

  const passwordLoginEnabled = useMemo(
    () => loginOptions.methods.some((method) => method.methodType === 'PASSWORD'),
    [loginOptions.methods],
  );
  const passkeyLoginEnabled = useMemo(
    () => loginOptions.methods.some((method) => method.methodType === 'PASSKEY'),
    [loginOptions.methods],
  );
  const externalLoginMethods = useMemo(
    () => loginOptions.methods.filter(
      (method) => method.methodType === 'EXTERNAL_OAUTH'
        && isSameOriginExternalLoginUrl(method.loginUrl),
    ),
    [loginOptions.methods],
  );
  const formRegisterEnabled = loginOptions.registration?.formRegisterEnabled === true;
  const noLoginMethod = loginOptions !== EMPTY_LOGIN_OPTIONS && !loadingLoginOptions
    && !passwordLoginEnabled && !passkeyLoginEnabled && !externalLoginMethods.length
    && !formRegisterEnabled;
  const loginOptionsUnavailable = Boolean(loginOptionsError) || noLoginMethod;
  const loginAlertMessage = (authPanel === 'register' ? registerError : '')
    || loginState.errorMessage
    || (loginOptionsError && '暂时无法加载登录方式，请重试')
    || (noLoginMethod && '当前没有可用的登录方式，请联系管理员。');
  const registerInfoMessage = authPanel === 'register' && !loginAlertMessage ? registerInfo : '';
  const brandTitle = loginOptions === EMPTY_LOGIN_OPTIONS ? undefined : loginOptions.brand.title || loginOptions.platformName;
  const brandSubtitle = loginOptions.brand.subtitle?.trim();

  useEffect(() => {
    registerLoginTransactionIdRef.current = loginTransactionId;
    registerLoginContextIdRef.current = loginOptions.loginContextId || '';
  }, [loginOptions.loginContextId, loginTransactionId]);

  const registerRequest = useRef(0);
  const refreshRegisterContext = useCallback(async (userAccount: string, request = ++registerRequest.current) => {
    const normalizedAccount = userAccount.trim();
    if (!normalizedAccount) {
      setLoadingRegisterState(false);
      setRegisterCaptcha(null);
      return null;
    }
    setRegisterError('');
    setRegisterInfo('正在更新验证码…');
    const refreshedLoginTransactionId = await refreshLoginTransaction();
    if (!refreshedLoginTransactionId) {
      throw new Error('登录已过期，请重新打开登录页');
    }
    const refreshedLoginOptions = await getPlatformLoginOptions({
      redirect: loginOptionsRedirectUrl || undefined,
      clientId: loginClientId || hostedClientId,
      loginTransactionId: refreshedLoginTransactionId,
    });
    if (request !== registerRequest.current) return null;
    setLoginOptions(refreshedLoginOptions);
    registerLoginTransactionIdRef.current = refreshedLoginTransactionId;
    registerLoginContextIdRef.current = refreshedLoginOptions.loginContextId || '';
    setLoginOptionsError('');
    if (refreshedLoginOptions.registration?.formRegisterEnabled !== true) {
      throw new Error('当前平台未开放注册');
    }
    if (!refreshedLoginOptions.loginContextId) {
      throw new Error('无法继续登录，请重试');
    }
    const stateResponse = await getLoginRegisterState({
      loginTransactionId: refreshedLoginTransactionId,
      loginContextId: refreshedLoginOptions.loginContextId,
      userAccount: normalizedAccount,
    });
    if (request !== registerRequest.current) return null;
    setRegisterCaptcha(stateResponse.data?.captcha ?? null);
    setRegisterSessionResetKey((current) => current + 1);
    setRegisterInfo('请重新完成验证');
    return {
      loginTransactionId: refreshedLoginTransactionId,
      loginContextId: refreshedLoginOptions.loginContextId,
    };
  }, [
    hostedClientId,
    loginClientId,
    loginOptionsRedirectUrl,
    refreshLoginTransaction,
  ]);

  const loadRegisterState = useCallback(async (userAccount: string, captchaAudio = false) => {
    const request = ++registerRequest.current;
    const normalizedAccount = userAccount.trim();
    const activeLoginTransactionId = registerLoginTransactionIdRef.current || loginTransactionId;
    const activeLoginContextId = registerLoginContextIdRef.current || loginOptions.loginContextId;
    if (!normalizedAccount || !activeLoginTransactionId || !activeLoginContextId) {
      setLoadingRegisterState(false);
      setRegisterCaptcha(null);
      return null;
    }
    setLoadingRegisterState(true);
    try {
      const response = await getLoginRegisterState({
        loginTransactionId: activeLoginTransactionId,
        loginContextId: activeLoginContextId,
        userAccount: normalizedAccount,
        captchaAudio,
      });
      if (request !== registerRequest.current) return null;
      setRegisterCaptcha(response.data?.captcha ?? null);
      setRegisterError('');
      setRegisterInfo('');
      return response.data ?? null;
    } catch (error) {
      if (request !== registerRequest.current) return null;
      if (isLoginContextExpiredError(error)) {
        try {
          await refreshRegisterContext(normalizedAccount, request);
        } catch (refreshError) {
          if (request !== registerRequest.current) return null;
          setRegisterCaptcha(null);
          setRegisterError(
            (refreshError as { message?: string })?.message || '请返回登录页后重新注册',
          );
        }
        return null;
      }
      setRegisterCaptcha(null);
      setRegisterError((error as { message?: string })?.message || '注册配置不可用，请重新登录');
      return null;
    } finally {
      if (request === registerRequest.current) setLoadingRegisterState(false);
    }
  }, [loginOptions.loginContextId, loginTransactionId, refreshRegisterContext]);

  const openRegisterPanel = useCallback((userAccount?: string) => {
    const normalizedAccount = userAccount?.trim() ?? loginCurrentAccount;
    setRegisterInitialAccount(normalizedAccount);
    setRegisterCaptcha(null);
    setRegisterError('');
    setRegisterInfo('');
    setRegisterSuccessMessage('');
    setAuthPanel('register');
    if (normalizedAccount) {
      void loadRegisterState(normalizedAccount);
    }
  }, [loadRegisterState, loginCurrentAccount]);

  const closeRegisterPanel = useCallback(() => {
    registerRequest.current++;
    setLoadingRegisterState(false);
    setAuthPanel('password');
    setRegisterCaptcha(null);
    setRegisterError('');
    setRegisterInfo('');
  }, []);

  const submitRegister = useCallback(async (values: {
    userAccount: string;
    userName: string;
    userEmail: string;
    password: string;
    confirmPassword: string;
    emailCode: string;
  }) => {
    const activeLoginTransactionId = registerLoginTransactionIdRef.current || loginTransactionId;
    const activeLoginContextId = registerLoginContextIdRef.current || loginOptions.loginContextId;
    if (!activeLoginTransactionId || !activeLoginContextId) {
      setRegisterError('正在准备登录，请稍后重试');
      return;
    }
    setSubmittingRegister(true);
    try {
      setRegisterError('');
      setRegisterInfo('');
      const response = await submitLoginRegister({
        loginTransactionId: activeLoginTransactionId,
        loginContextId: activeLoginContextId,
        ...values,
      });
      const result = response.data;
      if (result?.registered) {
        setRegisterInitialAccount(values.userAccount);
        setSwitchingAccount(false);
        setRegisterSuccessMessage('注册成功，请使用新账号登录');
        setAuthPanel('password');
        setRegisterCaptcha(null);
        void checkPasswordState(values.userAccount);
        return;
      }
      setRegisterCaptcha(result?.captcha ?? null);
      setRegisterError(result?.message || '注册失败，请检查后重试');
    } catch (error) {
      if (isLoginContextExpiredError(error)) {
        try {
          await refreshRegisterContext(values.userAccount);
        } catch (refreshError) {
          setRegisterCaptcha(null);
          setRegisterError(
            (refreshError as { message?: string })?.message || '请返回登录页后重新注册',
          );
        }
        return;
      }
      setRegisterError((error as { message?: string })?.message || '注册失败，请稍后重试');
      void loadRegisterState(values.userAccount);
    } finally {
      setSubmittingRegister(false);
    }
  }, [
    checkPasswordState,
    loadRegisterState,
    loginOptions.loginContextId,
    loginTransactionId,
    refreshRegisterContext,
  ]);

  const sendRegisterEmailCode = useCallback(async (values: {
    userAccount: string;
    userEmail: string;
    captchaCode: string;
  }) => {
    const activeLoginTransactionId = registerLoginTransactionIdRef.current || loginTransactionId;
    const activeLoginContextId = registerLoginContextIdRef.current || loginOptions.loginContextId;
    if (!activeLoginTransactionId || !activeLoginContextId) {
      setRegisterError('正在准备登录，请稍后重试');
      return null;
    }
    try {
      setRegisterError('');
      setRegisterInfo('');
      const response = await sendLoginRegisterEmailCode({
        loginTransactionId: activeLoginTransactionId,
        loginContextId: activeLoginContextId,
        ...values,
      });
      const result = response.data ?? null;
      setRegisterCaptcha(result?.captcha ?? null);
      if (!result?.sent) {
        setRegisterError(
          result?.captcha?.puzzle
            ? '验证未通过，请完成下方拼图。'
            : result?.message || '验证码发送失败，请检查后重试',
        );
      }
      return result;
    } catch (error) {
      if (isLoginContextExpiredError(error)) {
        try {
          await refreshRegisterContext(values.userAccount);
        } catch (refreshError) {
          setRegisterCaptcha(null);
          setRegisterError(
            (refreshError as { message?: string })?.message || '请返回登录页后重新注册',
          );
        }
        return null;
      }
      setRegisterError((error as { message?: string })?.message || '验证码发送失败，请稍后重试');
      void loadRegisterState(values.userAccount);
      return null;
    }
  }, [
    loadRegisterState,
    loginOptions.loginContextId,
    loginTransactionId,
    refreshRegisterContext,
  ]);

  useEffect(() => {
    if (!loadingLoginOptions && !formRegisterEnabled) {
      let cancelled = false;
      void Promise.resolve().then(() => {
        if (cancelled) {
          return;
        }
        setAuthPanel('password');
        setRegisterCaptcha(null);
        setRegisterError('');
      });
      return () => {
        cancelled = true;
      };
    }
    return undefined;
  }, [formRegisterEnabled, loadingLoginOptions]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (cancelled || !hostedPasskeyAuto || passkeyAutoStarted) {
        return;
      }
      if (
        !loginTransactionId
        || !hostedUserAccount
        || bootstrapping
        || bootstrapError
        || loadingLoginOptions
        || loginOptionsUnavailable
        || !passkeyLoginEnabled
      ) {
        return;
      }
      if (loginStage !== 'password' || startingPasskey) {
        return;
      }
      setPasskeyAutoStarted(true);
      const currentUrl = new URL(window.location.href);
      currentUrl.searchParams.delete('passkeyAuto');
      window.history.replaceState(window.history.state, '', currentUrl.toString());
      void startPasskey(hostedUserAccount);
    });
    return () => {
      cancelled = true;
    };
  }, [
    bootstrapError,
    bootstrapping,
    hostedPasskeyAuto,
    hostedUserAccount,
    loadingLoginOptions,
    loginOptionsUnavailable,
    loginStage,
    loginTransactionId,
    passkeyAutoStarted,
    passkeyLoginEnabled,
    startPasskey,
    startingPasskey,
  ]);
  const reduceMotion = useReducedMotion();
  const panelMotion = {
    initial: { opacity: 0 },
    animate: { opacity: 1 },
    exit: { opacity: 0 },
    transition: { duration: reduceMotion ? 0 : 0.14 },
  };

  return (
    <AuthShell brand={brandTitle}>
      {loginStage === 'password' && authPanel === 'password' && (
        <header>
          <h1>欢迎回来</h1>
          {brandSubtitle && brandSubtitle !== '统一身份认证系统' && brandSubtitle !== brandTitle && (
            <p>{brandSubtitle}</p>
          )}
        </header>
      )}
      {bootstrapError ? (
        <>
          <Alert
            type="error"
            showIcon
            className="login-alert"
            title="暂时无法登录，请重试"
          />
          <div className="login-bootstrap-actions">
            <Button
              type="primary"
              className="login-primary-button"
              onClick={() => {
                void bootstrapLogin();
              }}
            >
              重试
            </Button>
          </div>
        </>
      ) : null}

      {!bootstrapError && loginStage !== 'totp' && loginAlertMessage ? (
        <Alert
          type="error"
          showIcon
          className="login-alert"
          title={loginAlertMessage}
        />
      ) : null}

      {!bootstrapError && registerInfoMessage ? (
        <Alert
          type="info"
          showIcon
          className="login-info-alert"
          title={registerInfoMessage}
        />
      ) : null}

      {!bootstrapError && !loginAlertMessage && registerSuccessMessage ? (
        <Alert
          type="success"
          showIcon
          className="login-success-alert"
          title={registerSuccessMessage}
        />
      ) : null}

      {bootstrapping ? (
        <div className="login-bootstrap">
          <Spin size="large" />
          <Text className="login-bootstrap-text">正在加载登录方式…</Text>
        </div>
      ) : null}

      {!bootstrapping && !bootstrapError && loginOptionsUnavailable ? (
        <div className="login-bootstrap">
          <Button
            type="primary"
            className="login-primary-button"
            loading={loadingLoginOptions}
            onClick={reloadLoginOptions}
          >
            重试
          </Button>
        </div>
      ) : null}

      {!bootstrapping && !bootstrapError && !loginOptionsUnavailable ? (
        <AnimatePresence key={authPanel} mode="wait">
          {loginState.stage === 'password' && authPanel === 'password' ? (
            <motion.div key="password" {...panelMotion}>
              <PasswordPanel
                initialAccount={switchingAccount ? '' : loginState.currentAccount || registerInitialAccount}
                checkingPasswordState={loginState.checkingPasswordState}
                refreshingCaptcha={loginState.refreshingCaptcha}
                submittingPassword={loginState.submittingPassword}
                startingPasskey={loginState.startingPasskey}
                rememberSession={loginState.rememberSession}
                captchaRequired={loginState.passwordState.captchaRequired}
                captcha={loginState.passwordState.captcha}
                passwordLoginEnabled={passwordLoginEnabled}
                passkeyLoginEnabled={passkeyLoginEnabled}
                externalLoginMethods={externalLoginMethods}
                loadingLoginOptions={loadingLoginOptions}
                registerEnabled={formRegisterEnabled}
                onRememberSessionChange={loginState.setRememberSession}
                onAccountBlur={(account) => {
                  if (switchingAccount && !account.trim()) return;
                  void loginState.checkPasswordState(account).then(() => setSwitchingAccount(false));
                }}
                onSubmit={(values) => {
                  void loginState.submitPassword(values);
                }}
                onPasskeyLogin={(userAccount) => {
                  void loginState.startPasskey(userAccount);
                }}
                onExternalLogin={(method) => {
                  try {
                    const loginUrl = resolveExternalLoginUrl(method.loginUrl);
                    window.location.href = loginUrl;
                  } catch (error) {
                    setLoginOptionsError(
                      (error as { message?: string })?.message || '外部登录地址不合法',
                    );
                  }
                }}
                onRefreshCaptcha={loginState.refreshCaptcha}
                onRegisterClick={openRegisterPanel}
              />
            </motion.div>
          ) : null}

          {authPanel === 'register' ? (
            <motion.div key="register" {...panelMotion}>
              <RegisterPanel
                initialAccount={registerInitialAccount}
                loadingState={loadingRegisterState}
                submitting={submittingRegister}
                captcha={registerCaptcha}
                sessionResetKey={registerSessionResetKey}
                onBack={closeRegisterPanel}
                onAccountBlur={(account) => {
                  void loadRegisterState(account);
                }}
                onRefreshCaptcha={async (account, audio) => {
                  await loadRegisterState(account, audio);
                }}
                onSubmit={(values) => {
                  void submitRegister(values);
                }}
                onSendEmailCode={sendRegisterEmailCode}
              />
            </motion.div>
          ) : null}

          {loginState.stage === 'passkeyPrompt' ? (
            <motion.div key="passkeyPrompt" {...panelMotion}>
              <PasskeyPanel
                currentAccount={loginState.currentAccount}
                waitingForDevice={Boolean(loginState.devicePrompt)}
                onBack={() => loginState.devicePrompt?.abort()}
              />
            </motion.div>
          ) : null}

          {loginState.stage === 'totp' ? (
            <motion.div key="totp" {...panelMotion}>
              <TotpPanel
                verifyingTotp={loginState.verifyingTotp}
                error={loginState.errorMessage}
                onEdit={loginState.clearError}
                onBack={loginState.returnToLogin}
                onSubmit={(otpCode) => {
                  void loginState.submitTotp(otpCode);
                }}
              />
            </motion.div>
          ) : null}

          {loginState.stage === 'locked' ? (
            <motion.div key="locked" {...panelMotion}>
              <LockedPanel
                expiresAt={Number(loginState.lockExpiresAt) || 0}
                checking={loginState.checkingPasswordState}
                onCheck={() => void checkPasswordState(loginCurrentAccount)}
                onBack={() => {
                  setSwitchingAccount(true);
                  setRegisterInitialAccount('');
                  loginState.returnToLogin();
                }}
              />
            </motion.div>
          ) : null}
        </AnimatePresence>
      ) : null}
    </AuthShell>
  );
}
