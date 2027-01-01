import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Drawer,
  Form,
  InputNumber,
  Pagination,
  Skeleton,
  Space,
  Switch,
  Segmented,
} from 'antd';
import {
  ReloadOutlined,
  SettingOutlined,
  CheckCircleOutlined,
  WarningOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  getOperationalAlerts,
  saveAlertRule,
  type AlertRule,
  type AlertCenter,
  type AlertPolicy,
  type AlertMetric,
} from '@/api/observabilityController';
import { usePermissionAccess } from '@/hooks/auth';
import { PolicyDrawer } from './PolicyDrawer';
import { channels, available, channelNames } from './alertChannels';
import { CONFIG_PERMISSIONS, NOTIFICATION_PERMISSIONS } from '@/lib/auth/permissionCodes';
import './alerts.css';

import { labels, unit, clock, condition, quietLabel } from './alertLabels';
import { IncidentPanel, QuietDrawer } from './IncidentPanel';
import { Dropdown } from 'antd';
import { MoreOutlined } from '@ant-design/icons';
const emptyDestination = { code: '', kind: '', targets: [] };
const emptyPolicy: AlertPolicy = {
  users: [],
  roles: [],
  email: emptyDestination,
  feishu: emptyDestination,
  wecom: emptyDestination,
  digestSeconds: 60,
};
function recipientSummary(r: AlertRule, p: AlertPolicy) {
  const parts = [
    r.inbox && p.users?.length && p.users.length + ' 人',
    r.inbox && p.roles?.length && p.roles.length + ' 个角色',
    r.email && p.email.code && (p.email.targets?.length ?? 0) + ' 个邮箱',
    ...(['feishu', 'wecom'] as const).map(
      (k) =>
        r[k] &&
        p[k].code &&
        (p[k].kind.endsWith('_WEBHOOK') ? '群机器人' : (p[k].targets?.length ?? 0) + ' 个目标'),
    ),
  ];
  return parts.filter(Boolean).join(' · ') || '设置接收人';
}
const groups: Record<string, AlertMetric[]> = {
  全部: [],
  接口: ['httpErrors', 'p99'],
  基础设施: ['redis', 'outbox', 'slowSQL', 'pool'],
  权限刷新: ['permits', 'queue', 'success'],
};
type Edit = { rule: AlertRule; version: number };
type Props = { userId?: string | number; inspect: (instance: string) => void };

export function OperationalAlerts({ userId, inspect }: Props) {
  const [editing, edit] = useState<Edit>();
  const [page, setPage] = useState(1);
  const [silence, setSilence] = useState<{ snapshot: AlertCenter; metric: AlertMetric }>();
  const [group, filter] = useState('全部');
  const [routing, setRouting] = useState<{
    snapshot: AlertCenter;
    metric?: AlertMetric;
    escalation?: boolean;
  }>();
  const config = usePermissionAccess(CONFIG_PERMISSIONS.EDIT);
  const channelEdit = usePermissionAccess(NOTIFICATION_PERMISSIONS.CHANNEL_EDIT);
  const canEdit = config && channelEdit;
  const client = useQueryClient();
  const { message } = App.useApp();
  const queryKey = ['observability', 'operational-alerts', userId, canEdit];
  const query = useQuery({
    queryKey,
    queryFn: getOperationalAlerts,
    refetchInterval: 10000,
    retry: 1,
  });
  const center = query.data?.data?.book;
  const save = useMutation({
    mutationFn: ({ rule, version }: Edit) => saveAlertRule(rule, version),
    onSuccess: (result) => {
      client.setQueryData(queryKey, result);
      edit(undefined);
      message.success('告警规则已保存');
    },
    onError: () => void query.refetch(),
  });
  if (query.isLoading) return <Skeleton active paragraph={{ rows: 6 }} />;
  const policy = canEdit ? center?.policy : undefined;
  const custom = center?.overrides ?? {};
  const pending = [center, ...Object.values(custom)].reduce(
    (n, item) => n + (item?.pending?.length ?? 0),
    0,
  );
  const filtered = center?.monitors.filter(
    (m) => group === '全部' || groups[group].includes(m.rule.metric),
  );
  return (
    <div className="rf-stack ra">
      {query.isSuccess && !center && (
        <Alert
          type="info"
          showIcon
          title="当前环境未启用告警任务"
          description="仍可在安全事件中查看已有审计告警。"
        />
      )}
      {query.isError && (
        <Alert
          type="warning"
          showIcon
          title="告警数据更新失败，请检查调度器和通知服务"
          action={<Button onClick={() => query.refetch()}>重试</Button>}
        />
      )}
      {center && !query.data?.data.sampling && (
        <Alert
          type="warning"
          showIcon
          title="暂时没有可用的共享采样"
          description="请检查 Redis 与调度器。共享采样中断时按本机数据判断，缺失数据不会触发恢复。"
        />
      )}
      {center && (
        <>
          <IncidentPanel
            center={center}
            userId={userId}
            now={query.dataUpdatedAt}
            canEdit={!!policy}
            saved={(result) => client.setQueryData(queryKey, result)}
            quiet={(metric) => setSilence({ metric, snapshot: center })}
          />
          {policy && silence && (
            <QuietDrawer
              center={silence.snapshot}
              metric={silence.metric}
              close={() => setSilence(undefined)}
              saved={(result) => {
                client.setQueryData(queryKey, result);
                setSilence(undefined);
                message.success('静默设置已更新');
              }}
            />
          )}
          <section className="work-panel">
            <header>
              <div className="rf-title">
                <h2>告警规则</h2>
                <span className="rf-note">
                  {center.monitors.filter((m) => m.rule.enabled).length} / {center.monitors.length}{' '}
                  已启用
                </span>
              </div>
              <Space>
                {policy && (
                  <Button
                    type={available(policy).length ? 'default' : 'primary'}
                    onClick={() => setRouting({ snapshot: center })}
                  >
                    默认接收人
                  </Button>
                )}
                <Button
                  size="small"
                  aria-label="刷新告警"
                  title="刷新告警"
                  loading={query.isFetching}
                  icon={<ReloadOutlined />}
                  onClick={() => query.refetch()}
                />
              </Space>
            </header>
            <div className="ra-toolbar">
              <Segmented
                aria-label="按业务筛选"
                value={group}
                options={Object.keys(groups)}
                onChange={filter}
              />
              <span className="rf-note">
                {policy ? Object.keys(custom).length + ' 条独立设置' : '只读'} · 每 5 秒判断
              </span>
            </div>
            {policy && !available(policy).length && (
              <Alert showIcon type="info" title="请先设置默认接收人，也可以为单条规则单独设置。" />
            )}
            {filtered?.map((m) => (
              <RuleRow
                key={m.rule.metric}
                monitor={m}
                plan={center.plans?.[m.rule.metric]}
                silence={() => setSilence({ snapshot: center, metric: m.rule.metric })}
                escalate={() =>
                  setRouting({ snapshot: center, metric: m.rule.metric, escalation: true })
                }
                policy={policy && (custom[m.rule.metric]?.policy ?? policy)}
                custom={!!custom[m.rule.metric]}
                route={() => setRouting({ snapshot: center, metric: m.rule.metric })}
                now={query.dataUpdatedAt}
                inspect={inspect}
                edit={
                  policy
                    ? () => {
                        save.reset();
                        edit({ rule: m.rule, version: center.version });
                      }
                    : undefined
                }
              />
            ))}
            <div className="rf-note ra-foot">
              同一规则跨实例合并，每次事件最多升级一次。
              {pending > 0 ? '待汇总邮件包含 ' + pending + ' 条记录。' : '暂无待汇总邮件。'}
              <a href="/system/notification#deliveries">查看投递记录</a>
            </div>
          </section>
          {center.events.some((e) => !e.incidentId) && (
            <section className="work-panel">
              <header>
                <h2>历史告警与恢复记录</h2>
                <span className="rf-note">最近 100 条 · 每 10 秒更新</span>
              </header>
              {!center.events.length && (
                <div className="ra-empty">暂无通知记录，达到持续时间后会在这里显示。</div>
              )}
              {center.events
                .filter((e) => !e.incidentId)
                .slice((page - 1) * 8, page * 8)
                .map((e) => (
                  <div className="ra-event" key={e.metric + e.at}>
                    <span className={e.recovery ? 'work-ok' : 'work-bad'}>
                      {e.recovery ? <CheckCircleOutlined /> : <WarningOutlined />}{' '}
                      {e.recovery ? '恢复' : '告警'}
                    </span>
                    <div>
                      {e.text}
                      <div className="rf-note">
                        {clock(e.at)} · {channelNames(e)}
                      </div>
                    </div>
                  </div>
                ))}
              {center.events.filter((e) => !e.incidentId).length > 8 && (
                <Pagination
                  size="small"
                  current={page}
                  total={center.events.filter((e) => !e.incidentId).length}
                  pageSize={8}
                  onChange={setPage}
                  showSizeChanger={false}
                />
              )}
            </section>
          )}
          {policy && routing?.snapshot.policy && (
            <PolicyDrawer
              metric={routing.metric}
              label={routing.metric ? labels[routing.metric][0] : undefined}
              escalation={
                routing.escalation && routing.metric
                  ? {
                      metric: routing.metric,
                      delay: routing.snapshot.plans?.[routing.metric]?.delay ?? 0,
                    }
                  : undefined
              }
              custom={
                routing.escalation
                  ? !!(routing.metric && routing.snapshot.plans?.[routing.metric]?.delay)
                  : !!(routing.metric && routing.snapshot.overrides?.[routing.metric])
              }
              defaults={routing.snapshot.policy}
              policy={
                routing.escalation && routing.metric
                  ? (routing.snapshot.plans?.[routing.metric]?.escalation ?? emptyPolicy)
                  : (routing.metric && routing.snapshot.overrides?.[routing.metric]?.policy) ||
                    routing.snapshot.policy
              }
              version={routing.snapshot.version}
              close={() => setRouting(undefined)}
              saved={(data) => {
                client.setQueryData(queryKey, data);
                setRouting(undefined);
                message.success('通知设置已保存');
              }}
            />
          )}
          {policy && editing && (
            <Editor
              key={editing.rule.metric}
              rule={editing.rule}
              choices={available(custom[editing.rule.metric]?.policy ?? policy)}
              close={() => edit(undefined)}
              busy={save.isPending}
              error={save.isError}
              save={(rule) => save.mutate({ rule, version: editing.version })}
            />
          )}
        </>
      )}
    </div>
  );
}

function RuleRow({
  monitor: m,
  plan,
  silence,
  escalate,
  policy,
  custom,
  route,
  now,
  inspect,
  edit,
}: {
  plan?: import('@/api/observabilityController').ResponsePlan;
  silence: () => void;
  escalate: () => void;
  monitor: AlertCenter['monitors'][number];
  policy?: AlertPolicy;
  custom: boolean;
  route: () => void;
  now: number;
  inspect: Props['inspect'];
  edit?: () => void;
}) {
  const r = m.rule;
  const nodes = Object.entries(m.nodes);
  const cooling = Date.parse(m.until) > now;
  const active = nodes.some(([, n]) => n.firing);
  const status = !r.enabled
    ? '已停用'
    : m.notified
      ? '告警中'
      : cooling
        ? '冷却中'
        : nodes.length
          ? '观察中'
          : '监测中';
  return (
    <div className="ra-rule" data-metric={r.metric}>
      <div>
        <strong>{labels[r.metric][0]}</strong>
        <div className="rf-note">
          {condition(r)} · 持续 {r.duration} 秒
        </div>
      </div>
      <div>
        <span
          className={m.notified ? 'work-bad' : r.enabled && !cooling ? 'work-ok' : 'work-neutral'}
        >
          {status}
        </span>
        <div className="rf-note">
          {quietLabel(plan?.quiet, now) ||
            (cooling && !m.notified ? '至 ' + clock(m.until) : '冷却 ' + r.cooldown / 60 + ' 分钟')}
        </div>
      </div>
      <div>
        {channelNames(r, policy) || '未选择渠道'}
        <div className="rf-note">
          {r.recovery ? '恢复时通知' : '仅异常时通知'}
          {plan?.delay ? ' · ' + plan.delay + ' 秒升级' : ''}
          {r.email && policy?.email.code ? ' · ' + policy.digestSeconds / 60 + ' 分钟汇总' : ''}
        </div>
      </div>
      {policy && (
        <button
          type="button"
          className="ra-audience"
          aria-label={labels[r.metric][0] + '接收人'}
          onClick={route}
        >
          <span>{custom ? '独立接收人' : '默认接收人'}</span>
          <span className="rf-note">{recipientSummary(r, policy)}</span>
        </button>
      )}
      {edit && (
        <Space.Compact className="ra-actions">
          <Button
            icon={<SettingOutlined />}
            onClick={edit}
            aria-label={'配置' + labels[r.metric][0]}
          >
            配置
          </Button>
          <Dropdown
            trigger={['click']}
            menu={{
              items: [
                { key: 'quiet', label: '静默时段', onClick: silence },
                { key: 'escalate', label: '升级通知', onClick: escalate },
              ],
            }}
          >
            <Button icon={<MoreOutlined />} aria-label={labels[r.metric][0] + '响应设置'} />
          </Dropdown>
        </Space.Compact>
      )}
      {nodes.length > 0 && (
        <div className="ra-nodes">
          {nodes.map(([id, n]) =>
            ['p99', 'redis', 'slowSQL', 'httpErrors', 'outbox'].includes(r.metric) ? (
              <span key={id} className="ra-detail">
                {id}
                {n.endpoint ? ' · ' + n.endpoint : ''} ·{' '}
                {r.metric === 'redis' ? '探测失败' : +n.value.toFixed(2) + ' ' + unit(r)}
                {now - Date.parse(n.last) > 20000 ? ' · 等待有效采样' : ''}
              </span>
            ) : (
              <Button type="link" size="small" key={id} onClick={() => inspect(id)}>
                {id} · {+n.value.toFixed(2)} {unit(r)} ·{' '}
                {now - Date.parse(n.last) > 20000
                  ? '等待有效采样'
                  : n.firing
                    ? '已达持续时间'
                    : '观察中'}
              </Button>
            ),
          )}
          {active && cooling && !m.notified && '冷却结束后若仍异常将通知'}
        </div>
      )}
    </div>
  );
}

function Editor({
  rule: r,
  choices,
  close,
  busy,
  error,
  save,
}: {
  rule: AlertRule;
  choices: ReturnType<typeof available>;
  close: () => void;
  busy: boolean;
  error: boolean;
  save: (r: AlertRule) => void;
}) {
  const [form] = Form.useForm();
  const enabled = Form.useWatch('enabled', form) ?? r.enabled;
  const threshold = Form.useWatch('threshold', form) ?? r.threshold;
  const max = r.metric === 'outbox' ? 1000000 : unit(r) === 'ms' ? 60000 : 100;
  const min = r.metric === 'outbox' ? 1 : 0.01;
  const duration = Form.useWatch('duration', form) ?? r.duration;
  return (
    <Drawer
      title={labels[r.metric][0]}
      open
      onClose={close}
      size={468}
      mask={{ closable: !busy }}
      closable={!busy}
      keyboard={!busy}
      footer={
        <Space style={{ display: 'flex', justifyContent: 'end' }}>
          <Button onClick={close} disabled={busy}>
            取消
          </Button>
          <Button
            type="primary"
            loading={busy}
            disabled={enabled && choices.length === 0}
            onClick={() => form.submit()}
          >
            保存规则
          </Button>
        </Space>
      }
    >
      <Form
        form={form}
        layout="vertical"
        requiredMark={false}
        initialValues={{
          ...r,
          cooldown: r.cooldown / 60,
          channels: choices.filter((k) => r[k]),
        }}
        onFinish={(v) =>
          save({
            metric: r.metric,
            enabled: v.enabled,
            threshold: v.threshold,
            duration: v.duration,
            cooldown: v.cooldown * 60,
            inbox: v.channels.includes('inbox'),
            email: v.channels.includes('email'),
            feishu: v.channels.includes('feishu'),
            wecom: v.channels.includes('wecom'),
            recovery: v.recovery,
          })
        }
      >
        <Form.Item name="enabled" label="启用规则" valuePropName="checked">
          <Switch />
        </Form.Item>
        <Alert
          type="info"
          showIcon
          title={condition(r, threshold) + '，持续 ' + duration + ' 秒时触发'}
          description={labels[r.metric][1] + '。无有效采样时不会判定恢复。'}
        />
        <div className="ra-fields">
          <Form.Item
            hidden={r.metric === 'redis'}
            label={'触发阈值（' + unit(r) + '）'}
            name="threshold"
            rules={[
              { required: true, message: '请填写阈值' },
              {
                type: 'number',
                min,
                max,
                message: '请检查阈值范围',
              },
            ]}
          >
            <InputNumber precision={r.metric === 'outbox' ? 0 : 2} min={min} max={max} />
          </Form.Item>
          <Form.Item
            label="持续时间（秒）"
            name="duration"
            rules={[
              { required: true, message: '请填写持续时间' },
              {
                validator: (_, n) =>
                  n % 5 === 0 ? Promise.resolve() : Promise.reject(new Error('请填 5 的倍数')),
              },
            ]}
          >
            <InputNumber min={5} max={3600} precision={0} step={5} />
          </Form.Item>
        </div>
        <Form.Item
          label="冷却时间（分钟）"
          name="cooldown"
          extra="从首次触发起计时。冷却期内再次异常，若到期仍未恢复才提醒。"
          rules={[{ required: true, message: '请填写冷却时间' }]}
        >
          <InputNumber min={1} max={1440} precision={0} />
        </Form.Item>
        <Form.Item
          label="通知渠道"
          extra="仅显示已配置的渠道。可在规则列表中点击接收人进行设置。"
          name="channels"
          dependencies={['enabled']}
          rules={[
            { required: enabled, type: 'array', min: enabled ? 1 : 0, message: '至少选择一种渠道' },
          ]}
        >
          <Checkbox.Group options={choices.map((value) => ({ value, label: channels[value] }))} />
        </Form.Item>
        <Form.Item
          label="恢复时通知"
          name="recovery"
          valuePropName="checked"
          extra="所有触发实例恢复后，按上方渠道发送一次。"
        >
          <Switch />
        </Form.Item>
        {error && <Alert type="warning" title="保存失败，请关闭后重新打开规则，核对最新配置。" />}
      </Form>
    </Drawer>
  );
}
