'use client';

import { Alert, Badge, Button, Empty, Skeleton, Tooltip } from 'antd';
import {
  ArrowRightOutlined,
  BarChartOutlined,
  BellOutlined,
  ClockCircleOutlined,
  CloudOutlined,
  DesktopOutlined,
  FileSearchOutlined,
  FolderOpenOutlined,
  HistoryOutlined,
  LoginOutlined,
  ReloadOutlined,
  SafetyOutlined,
  SettingOutlined,
  TeamOutlined,
} from '@ant-design/icons';
import { useQueries } from '@tanstack/react-query';
import { useEffect, useMemo, type CSSProperties } from 'react';
import { Link } from 'react-router-dom';
import { useBrandColor } from '@/hooks/useBrandColor';
import { getMfaStatus } from '@/api/mfaController';
import { getOnlineUserStats } from '@/api/adminController';
import { getOperationLogs } from '@/api/operationLogController';
import { getOperationLogStatus } from '@/lib/operationLogStatus';
import { getCurrentUserSsoDevices, getCurrentUserSsoSessions } from '@/api/ssoController';
import { listUsers } from '@/api/userController';
import { useSafeRuntimeFeatures } from '@/hooks/useRuntimeFeatures';
import { isPathAllowedByRuntimeFeatures } from '@/lib/navigation/runtimeFeaturePolicy';
import { useAuth } from '@/hooks/auth';
import './workspace.css';

function formatDate(value?: string | number) {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '—';
  return date.toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  });
}

function deviceName(info?: string) {
  if (!info) return '未知设备';
  const browser = /Edg/i.test(info)
    ? 'Edge'
    : /Firefox/i.test(info)
      ? 'Firefox'
      : /Chrome|CriOS/i.test(info)
        ? 'Chrome'
        : /Safari/i.test(info)
          ? 'Safari'
          : '';
  const system =
    /iPhone|iPad/.exec(info)?.[0] ||
    (/Macintosh/.test(info) ? 'macOS' : /Windows|Android|Linux/i.exec(info)?.[0]);
  return [browser, system].filter(Boolean).join(' · ') || info;
}

const inbox = { title: '我的消息', path: '/notifications', icon: <BellOutlined /> };
const personal = [
  inbox,
  { title: '账号安全', path: '/account/settings?tab=security', icon: <SafetyOutlined /> },
  { title: '操作日志', path: '/account/settings?tab=logs', icon: <HistoryOutlined /> },
];

export default function HomePage() {
  const { user, isAdmin: canViewAdminWorkspace } = useAuth();
  const hasResolvedUser = Boolean(user?.id);
  const brand = useBrandColor();
  useEffect(() => {
    document.title = '工作台 - Seven Framework';
  }, []);

  const [onlineStatsQuery, sessionsQuery, devicesQuery, usersQuery, operationLogsQuery, securityQuery] =
    useQueries({
      queries: [
        {
          queryKey: ['dashboard', user?.id, 'online-stats'],
          queryFn: () => getOnlineUserStats(),
          staleTime: 60 * 1000,
          enabled: canViewAdminWorkspace,
        },
        {
          queryKey: ['dashboard', user?.id, 'current-sessions'],
          queryFn: () => getCurrentUserSsoSessions(),
          staleTime: 60 * 1000,
          enabled: hasResolvedUser,
        },
        {
          queryKey: ['dashboard', user?.id, 'current-devices'],
          queryFn: () => getCurrentUserSsoDevices(),
          staleTime: 60 * 1000,
          enabled: hasResolvedUser,
        },
        {
          queryKey: ['dashboard', user?.id, 'users-total'],
          queryFn: () => listUsers({ current: 1, size: 1 }),
          staleTime: 60 * 1000,
          enabled: canViewAdminWorkspace,
        },
        {
          queryKey: ['dashboard', user?.id, 'recent-operation-logs'],
          queryFn: () => getOperationLogs({ current: 1, size: 5 }),
          staleTime: 30 * 1000,
          enabled: canViewAdminWorkspace,
        },
        {
          queryKey: ['account-settings', 'mfa-status', user?.id],
          queryFn: () => getMfaStatus(),
          enabled: hasResolvedUser && !canViewAdminWorkspace,
          staleTime: 60000,
        },
      ],
    });

  const onlineStats = onlineStatsQuery.data?.data;
  const sessions = useMemo(() => sessionsQuery.data?.data ?? [], [sessionsQuery.data?.data]);
  const devices = useMemo(() => devicesQuery.data?.data ?? [], [devicesQuery.data?.data]);
  const usersPage = usersQuery.data?.data;
  const operationLogs = operationLogsQuery.data?.data?.records ?? [];

  const { safeData } = useSafeRuntimeFeatures();
  const quickLinks = canViewAdminWorkspace
    ? [
        { title: '用户管理', path: '/system/user', icon: <TeamOutlined /> },
        { title: '在线用户', path: '/system/online-user', icon: <DesktopOutlined /> },
        { title: '系统配置', path: '/system/config', icon: <SettingOutlined /> },
        { title: '文件列表', path: '/system/files', icon: <FolderOpenOutlined /> },
        { title: '可观测中心', path: '/system/observability', icon: <BarChartOutlined /> },
        inbox,
      ].filter(({ path }) => isPathAllowedByRuntimeFeatures(path, safeData))
    : personal;
  const queries = [
    sessionsQuery,
    devicesQuery,
    ...(canViewAdminWorkspace ? [onlineStatsQuery, usersQuery, operationLogsQuery] : [securityQuery]),
  ];
  const now = new Date();
  const greeting = now.getHours() < 12 ? '上午好' : now.getHours() < 18 ? '下午好' : '晚上好';
  const stats = canViewAdminWorkspace
    ? [
        {
          label: '在线用户',
          value: onlineStats?.totalOnlineUsers ?? onlineStats?.totalOnline,
          icon: <CloudOutlined />,
        },
        {
          label: '近 24 小时登录',
          value: onlineStats?.todayLoginUsers ?? onlineStats?.todayLogin,
          icon: <LoginOutlined />,
        },
        { label: '用户总数', value: usersPage?.total, icon: <TeamOutlined /> },
        { label: '近 1 小时活跃', value: onlineStats?.activeUsers, icon: <BarChartOutlined /> },
      ]
    : [
        { label: '我的设备', value: devicesQuery.data?.data?.length, icon: <DesktopOutlined /> },
        { label: '登录会话', value: sessionsQuery.data?.data?.length, icon: <LoginOutlined /> },
        {
          label: '身份验证器',
          value: securityQuery.data?.data
            ? securityQuery.data.data.otpBound
              ? '已绑定'
              : '未绑定'
            : null,
          icon: <TeamOutlined />,
        },
        {
          label: '通行密钥',
          value: securityQuery.data?.data
            ? securityQuery.data.data.passkeyBound
              ? '已绑定'
              : '未绑定'
            : null,
          icon: <SafetyOutlined />,
        },
      ];
  const current = devices.find((d) => d.currentDevice);
  const loading = queries.some((q) => q.isFetching);
  const failed = queries.some((q) => q.isError);
  const sessionData = sessionsQuery.data?.data;
  const activity = canViewAdminWorkspace ? operationLogsQuery : sessionsQuery;
  const sessionList = (
    <div className="desk-list">
      {sessions.slice(0, 5).map((session) => (
        <div className="desk-row" key={session.sessionId}>
          <DesktopOutlined />
          <Tooltip title={session.deviceInfo || session.userAgent}>
            <strong>
              {deviceName(session.deviceInfo || session.userAgent)}
              {session.currentSession && <small>当前会话</small>}
            </strong>
          </Tooltip>
          <time>{formatDate(session.lastActiveTime)}</time>
        </div>
      ))}
      {!sessions.length && (
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description={sessionData ? '暂无登录会话' : '登录会话暂不可用'}
        />
      )}
    </div>
  );
  return (
    <div className="workspace" style={{ '--brand': brand } as CSSProperties}>
      <header className="desk-welcome">
        <svg viewBox="0 0 600 150" preserveAspectRatio="none" aria-hidden="true">
          <circle cx="411" cy="72" r="45" fill="white" opacity=".85" />
          <path
            fill="currentColor"
            opacity=".09"
            d="M0 148L95 112 132 118 236 74 283 89 367 48 455 99 600 38V150H0Z"
          />
          <path fill="currentColor" opacity=".17" d="M86 150L250 89 306 113 436 65 490 87 600 23V150Z" />
          <path fill="currentColor" opacity=".26" d="M220 150L370 100 435 120 540 71 600 88V150Z" />
          <path fill="currentColor" opacity=".43" d="M370 150L600 83V150Z" />
        </svg>
        <div>
          <h1>
            {greeting}，{user?.nickname || user?.username || '欢迎回来'}
          </h1>
          <span>
            {now.toLocaleDateString('zh-CN', {
              year: 'numeric',
              month: 'long',
              day: 'numeric',
              weekday: 'long',
            })}
          </span>
        </div>
        <Button
          icon={<ReloadOutlined />}
          loading={loading}
          onClick={() => queries.forEach((q) => void q.refetch())}
        >
          刷新
        </Button>
      </header>
      {failed && <Alert type="warning" showIcon title="部分数据未能更新，请刷新重试" />}
      <section className="work-panel work-stats" aria-label="数据概览">
        {stats.map((stat) => (
          <div className="work-stat" key={stat.label}>
            <span>
              {stat.icon}
              {stat.label}
            </span>
            <strong>
              {stat.value == null ? (loading ? '…' : '—') : stat.value.toLocaleString('zh-CN')}
            </strong>
          </div>
        ))}
      </section>
      <div className="work-columns">
        <div className="work-stack">
          <section className="work-panel">
            <header>
              <h2>常用入口</h2>
            </header>
            <div className="desk-links">
              {quickLinks.map((link) => (
                <Link key={link.path} to={link.path}>
                  <span>{link.icon}</span>
                  {link.title}
                </Link>
              ))}
            </div>
          </section>
          <section className="work-panel">
            <header>
              <h2>{canViewAdminWorkspace ? '最近操作' : '登录会话'}</h2>
              {canViewAdminWorkspace && (
                <Link to="/system/operation-log">
                  全部操作 <ArrowRightOutlined />
                </Link>
              )}
            </header>
            {activity.isLoading ? (
              <Skeleton active />
            ) : activity.isError && !activity.data ? (
              <Button onClick={() => activity.refetch()}>重新加载</Button>
            ) : !canViewAdminWorkspace ? (
              sessionList
            ) : !operationLogs.length ? (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无操作记录" />
            ) : (
              operationLogs.map((log) => (
                <div className="desk-row" key={log.id}>
                  <FileSearchOutlined />
                  <div>
                    <strong>
                      {log.operationDesc ||
                        log.operationTypeLabel ||
                        log.operationTypeDesc ||
                        log.requestUrl ||
                        '系统操作'}
                    </strong>
                    <small>
                      {log.nickName ||
                        log.userName ||
                        (log.userId && String(log.userId) !== '0' ? '用户 ' + log.userId : '—')} ·{' '}
                      {formatDate(log.operationTime || log.createTime)}
                    </small>
                  </div>
                  <Badge {...getOperationLogStatus(log.status)} />
                </div>
              ))
            )}
          </section>
        </div>
        <aside className="work-stack">
          <section className="work-panel">
            <header>
              <h2>我的账号</h2>
              <Link to="/account/settings">
                个人中心 <ArrowRightOutlined />
              </Link>
            </header>
            <div className="desk-row">
              <span className="desk-avatar">
                {(user?.nickname || user?.username || '我').slice(0, 1)}
              </span>
              <div>
                <strong>{user?.nickname || user?.username}</strong>
                <small>{user?.username}</small>
              </div>
            </div>
            <div className="work-pair">
              <span>
                <DesktopOutlined /> 当前设备
              </span>
              <Tooltip title={current?.deviceInfo}>
                <strong>{current ? deviceName(current.deviceInfo) : '—'}</strong>
              </Tooltip>
            </div>
            <div className="work-pair">
              <span>
                <ClockCircleOutlined /> 最近活跃
              </span>
              {formatDate(current?.lastActiveTime)}
            </div>
            {canViewAdminWorkspace && (
              <div className="work-pair">
                <span>设备 / 会话</span>
                {devicesQuery.data?.data?.length ?? '—'} / {sessionData?.length ?? '—'}
              </div>
            )}
            {canViewAdminWorkspace && (
              <Link className="desk-security" to={personal[1].path}>
                <SafetyOutlined /> 管理账号安全
              </Link>
            )}
          </section>
          {canViewAdminWorkspace && (
            <section className="work-panel">
              <header>
                <h2>登录会话</h2>
                <Link to={personal[2].path}>
                  操作日志 <ArrowRightOutlined />
                </Link>
              </header>
              {sessionsQuery.isLoading ? <Skeleton active /> : sessionList}
            </section>
          )}
        </aside>
      </div>
    </div>
  );
}
