import { useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  App,
  Alert,
  Button,
  Drawer,
  Input,
  Pagination,
  Space,
  Tag,
  Timeline,
  Typography,
} from 'antd';
import { RightOutlined, ClockCircleOutlined } from '@ant-design/icons';
import { useMutation, useQuery } from '@tanstack/react-query';
import dayjs from 'dayjs';
import {
  getIncidentTasks,
  respondToAlert,
  type Incident,
  type AlertCenter,
  type AlertMetric,
  type Silence,
} from '@/api/observabilityController';
import { traceLink } from '@/lib/http/traceLink';
import { usePermissionAccess } from '@/hooks/auth';
import { ADMIN_PERMISSIONS } from '@/lib/auth/permissionCodes';
import { channels } from './alertChannels';
import { clock, condition, labels, unit, quietLabel } from './alertLabels';

type Saved = (data: Awaited<ReturnType<typeof respondToAlert>>) => void;
const taskStatus: Record<string, string> = {
  PENDING: '排队中',
  PROCESSING: '执行中',
  DONE: '已执行',
  FAILED: '失败',
  DEAD: '已终止',
};
const state = (x: Incident) =>
  x.closed
    ? x.reason === '指标已恢复'
      ? '已恢复'
      : '已结束'
    : x.ack
      ? '已确认'
      : x.escalated
        ? '已升级'
        : x.waitingForSilence
          ? '静默中'
          : !x.announced
            ? '等待邮件汇总'
            : '待确认';
const color = (x: Incident) =>
  x.closed
    ? x.reason === '指标已恢复'
      ? 'success'
      : 'default'
    : x.ack
      ? 'processing'
      : x.announced
        ? 'error'
        : 'warning';
function elapsed(x: Incident, now: number) {
  const seconds = Math.max(
    0,
    Math.round(((x.closed ? Date.parse(x.closed) : now) - Date.parse(x.opened)) / 1000),
  );
  return seconds < 60
    ? seconds + ' 秒'
    : seconds < 3600
      ? Math.floor(seconds / 60) + ' 分 ' + (seconds % 60) + ' 秒'
      : Math.floor(seconds / 3600) + ' 小时 ' + (Math.floor(seconds / 60) % 60) + ' 分';
}
export function QuietDrawer({
  center,
  metric,
  close,
  saved,
}: {
  center: AlertCenter;
  metric: AlertMetric;
  close: () => void;
  saved: Saved;
}) {
  const q = center.plans?.[metric]?.quiet;
  const active = q && Date.parse(q.end) > Date.now() ? q : undefined;
  const local = (d: dayjs.Dayjs) => d.format('YYYY-MM-DDTHH:mm');
  const [start, from] = useState(local(dayjs(active?.start)));
  const [end, to] = useState(local(active ? dayjs(active.end) : dayjs().add(1, 'hour')));
  const save = useMutation({
    mutationFn: (quiet?: Silence) =>
      respondToAlert(metric, center.version, { kind: 'silence', quiet }),
    onSuccess: saved,
  });
  const valid =
    start &&
    end &&
    dayjs(end).isAfter(dayjs(start)) &&
    dayjs(end).isAfter(dayjs()) &&
    dayjs(end).diff(dayjs(start), 'hour', true) <= 720;
  return (
    <Drawer
      open
      title={labels[metric][0] + ' · 静默时段'}
      size={440}
      onClose={close}
      footer={
        <div className="inc-row">
          {active ? (
            <Button danger disabled={save.isPending} onClick={() => save.mutate(undefined)}>
              取消静默
            </Button>
          ) : (
            <span />
          )}
          <Space>
            <Button onClick={close}>返回</Button>
            <Button
              type="primary"
              loading={save.isPending}
              disabled={!valid}
              onClick={() =>
                save.mutate({ start: dayjs(start).toISOString(), end: dayjs(end).toISOString() })
              }
            >
              保存静默
            </Button>
          </Space>
        </div>
      }
    >
      <div className="inc-content">
        <Alert
          showIcon
          type="info"
          title="只暂停这条规则的通知"
          description="所有实例继续采样并记录事件。静默期间不发触发、升级或恢复通知。结束后，已恢复的事件不补发。"
        />
        <h4>从现在开始</h4>
        <Space wrap>
          {[15, 60, 240].map((n) => (
            <Button
              key={n}
              onClick={() => {
                from(local(dayjs()));
                to(local(dayjs().add(n, 'minute')));
              }}
            >
              {n === 15 ? '15 分钟' : n / 60 + ' 小时'}
            </Button>
          ))}
        </Space>
        <label>
          开始时间
          <Input type="datetime-local" value={start} onChange={(e) => from(e.target.value)} />
        </label>
        <label>
          结束时间
          <Input type="datetime-local" value={end} onChange={(e) => to(e.target.value)} />
        </label>
        <small>{Intl.DateTimeFormat().resolvedOptions().timeZone} · 一次性时段，最长 30 天</small>
        {!valid && <Alert type="warning" title="请检查起止时间，结束时间需要晚于当前时间。" />}
        {save.isError && <Alert type="error" title="未保存，请重新打开并核对最新配置。" />}
      </div>
    </Drawer>
  );
}

function Tasks({ x, userId }: { x: Incident; userId?: string | number }) {
  const logs = usePermissionAccess(ADMIN_PERMISSIONS.RUNTIME_LOG_VIEW);
  const tasks = useQuery({
    queryKey: ['observability', 'alert-tasks', userId, x.id, x.tasks?.length],
    queryFn: () => getIncidentTasks(x.id),
    enabled: !!x.tasks?.length,
    refetchInterval: (query) =>
      Object.values(query.state.data?.data ?? {}).some((t) =>
        ['PENDING', 'FAILED', 'PROCESSING'].includes(t.status),
      )
        ? 5000
        : false,
    retry: 1,
  });
  return (
    <>
      <div className="inc-row">
        <h4>通知任务</h4>
        <a target="_blank" rel="noreferrer" href="/system/notification#deliveries">
          查看投递记录 ↗
        </a>
      </div>
      {tasks.isError && (
        <Alert
          type="warning"
          title="暂时无法查询任务"
          action={<Button onClick={() => tasks.refetch()}>重试</Button>}
        />
      )}
      {!x.tasks?.length ? (
        <small>暂无通知任务</small>
      ) : (
        <>
          <small>任务执行与渠道送达分开记录，实际送达请查看通知中心。</small>
          {x.tasks.map((t) => {
            const row = tasks.data?.data?.[t.id];
            return (
              <div className="inc-item" key={t.kind + t.id}>
                <div className="inc-row">
                  <strong>
                    {t.kind} · {channels[t.channel]}
                  </strong>
                  <span>
                    {row
                      ? (taskStatus[row.status] ?? row.status) + ' · 重试 ' + row.retries + ' 次'
                      : tasks.isLoading
                        ? '查询中'
                        : tasks.isError
                          ? '状态未知'
                          : '无保留记录'}
                  </span>
                </div>
                <Typography.Text type="secondary" copyable>
                  {t.id}
                </Typography.Text>
                <div className="inc-row">
                  <small>{t.at && clock(t.at)}</small>
                  <Space>
                    {logs && t.traceId && t.at && (
                      <a
                        href={
                          '/system/runtime-log?traceId=' +
                          encodeURIComponent(t.traceId) +
                          '&at=' +
                          Date.parse(t.at)
                        }
                        target="_blank"
                        rel="noreferrer"
                      >
                        任务日志 ↗
                      </a>
                    )}
                    {traceLink(t.traceId) && (
                      <a href={traceLink(t.traceId)} target="_blank" rel="noreferrer">
                        链路 ↗
                      </a>
                    )}
                  </Space>
                </div>
                {row?.status === 'FAILED' && row.next && <small>下次重试 {clock(row.next)}</small>}
              </div>
            );
          })}
        </>
      )}
    </>
  );
}

export function IncidentPanel({
  center,
  userId,
  canEdit,
  saved,
  quiet,
  now,
}: {
  center: AlertCenter;
  userId?: string | number;
  canEdit: boolean;
  saved: Saved;
  quiet: (metric: AlertMetric) => void;
  now: number;
}) {
  const logs = usePermissionAccess(ADMIN_PERMISSIONS.RUNTIME_LOG_VIEW);
  const [params, setParams] = useSearchParams();
  const id = params.get('incident');
  const x = id ? center.incidents?.[id] : undefined;
  const [page, setPage] = useState(1);
  const [openOnly, filter] = useState(false);
  const { message } = App.useApp();
  const open = (key?: string) => {
    const next = new URLSearchParams(params);
    if (key) next.set('incident', key);
    else next.delete('incident');
    setParams(next, { replace: true, preventScrollReset: true });
  };
  const ack = useMutation({
    mutationFn: (item: Incident) =>
      respondToAlert(item.rule.metric, center.version, { kind: 'ack', incidentId: item.id }),
    onSuccess: (data, item) => {
      saved(data);
      const current = data.data?.book?.incidents?.[item.id];
      message.success('已由 ' + current?.by + ' 确认');
    },
  });
  const list = Object.values(center.incidents ?? {}).sort(
    (a, b) =>
      Number(!!a.closed) - Number(!!b.closed) || Date.parse(b.opened) - Date.parse(a.opened),
  );
  const count = list.filter((item) => !item.closed).length;
  const visible = openOnly ? list.filter((item) => !item.closed) : list;
  const current = Math.min(page, Math.max(1, Math.ceil(visible.length / 6)));
  const plan = x && center.plans?.[x.rule.metric];
  const traffic = x && ['p99', 'httpErrors'].includes(x.rule.metric);
  return (
    <>
      {!!list.length && (
        <section className="work-panel inc-list">
          <header>
            <div className="rf-title">
              <h2>告警事件</h2>
              <span className="rf-note">
                {count} 条处理中 · 最近 {list.length} 条
              </span>
            </div>
            <Button
              size="small"
              type={openOnly ? 'primary' : 'default'}
              onClick={() => {
                filter(!openOnly);
                setPage(1);
              }}
            >
              {openOnly ? '显示全部' : '只看未恢复'}
            </Button>
          </header>
          {!visible.length && <div className="ra-empty">当前没有待处理的事件</div>}
          {visible.slice((current - 1) * 6, current * 6).map((item) => (
            <button
              type="button"
              key={item.id}
              className="inc-entry ra-event"
              onClick={() => open(item.id)}
              aria-label={'查看' + labels[item.rule.metric][0] + '事件'}
            >
              <Tag color={color(item)}>{state(item)}</Tag>
              <span>
                <strong>{labels[item.rule.metric][0]}</strong>
                <span className="rf-note">
                  {item.rule.metric === 'outbox'
                    ? '共享队列'
                    : Object.keys(item.nodes).length + ' 个实例'}
                  {item.by ? ' · ' + item.by + ' 已确认' : item.escalated ? ' · 已升级' : ''}
                </span>
              </span>
              <span>
                {clock(item.opened)}
                <span className="rf-note">持续 {elapsed(item, now)}</span>
              </span>
              <RightOutlined />
            </button>
          ))}
          {visible.length > 6 && (
            <Pagination
              current={current}
              pageSize={6}
              total={visible.length}
              size="small"
              showSizeChanger={false}
              onChange={setPage}
            />
          )}
        </section>
      )}
      {id && (
        <Drawer
          open
          rootClassName="inc-detail-drawer"
          size={600}
          title={x ? labels[x.rule.metric][0] + ' · 事件详情' : '事件详情'}
          onClose={() => open()}
          footer={
            x && !x.closed && canEdit ? (
              <div className="inc-row">
                <Button icon={<ClockCircleOutlined />} onClick={() => quiet(x.rule.metric)}>
                  静默时段
                </Button>
                {x.ack ? (
                  <span>{x.by} 已确认</span>
                ) : (
                  <Button type="primary" loading={ack.isPending} onClick={() => ack.mutate(x)}>
                    确认接手
                  </Button>
                )}
              </div>
            ) : null
          }
        >
          {!x ? (
            <Alert type="info" title="事件不存在或已归档" />
          ) : (
            <div className="inc-content">
              <div className="inc-row">
                <Tag color={color(x)}>{state(x)}</Tag>
                <small>持续 {elapsed(x, now)}</small>
              </div>
              <p>
                {condition(x.rule)} · 持续 {x.rule.duration} 秒触发
              </p>
              <small>
                {clock(x.opened)} — {x.closed ? clock(x.closed) : '至今'}
              </small>
              {!x.closed && (
                <Alert
                  type="info"
                  showIcon
                  title={
                    quietLabel(plan?.quiet, now) ||
                    (x.ack
                      ? '已接手，继续监测'
                      : x.escalated
                        ? '已安排升级通知'
                        : plan?.delay
                          ? '首次提醒后 ' + plan.delay + ' 秒未确认将升级'
                          : '正在监测')
                  }
                  description={
                    canEdit && !x.ack
                      ? '确认只影响本次事件，停止后续升级，不会关闭规则或阻止恢复通知。'
                      : undefined
                  }
                />
              )}
              {ack.isError && ack.variables?.id === x.id && (
                <Alert type="warning" title="未能确认，请刷新并检查事件状态。" />
              )}
              <h4>触发时的采样</h4>
              {Object.entries(x.nodes).map(([node, n]) => (
                <div key={node} className="inc-item">
                  <div className="inc-row">
                    <strong>{node}</strong>
                    <b>
                      {x.rule.metric === 'redis'
                        ? '连接失败'
                        : Number(n.value.toFixed(2)) + ' ' + unit(x.rule)}
                    </b>
                  </div>
                  {n.endpoint && (
                    <Typography.Text code copyable>
                      {n.endpoint}
                    </Typography.Text>
                  )}
                  <div className="inc-row">
                    <small>{clock(n.last)}</small>
                    {x.rule.metric !== 'outbox' && (
                      <a
                        target="_blank"
                        rel="noreferrer"
                        href={
                          '/system/observability?view=authorization&range=1h&instance=' +
                          encodeURIComponent(node)
                        }
                      >
                        实例趋势 ↗
                      </a>
                    )}
                  </div>
                </div>
              ))}
              <Space wrap>
                <a
                  href={'/system/observability?view=' + (traffic ? 'traffic' : 'middleware')}
                  target="_blank"
                  rel="noreferrer"
                >
                  {traffic ? '请求分析' : '依赖服务'} ↗
                </a>
                {logs && (
                  <a
                    href={'/system/runtime-log?at=' + Date.parse(x.opened)}
                    target="_blank"
                    rel="noreferrer"
                  >
                    触发前后日志 ↗
                  </a>
                )}
              </Space>
              <h4>处理时间线</h4>
              <Timeline
                items={x.history.map((h) => ({
                  content: (
                    <>
                      <small>{clock(h.at)}</small>
                      {h.text}
                    </>
                  ),
                }))}
              />
              <Tasks x={x} userId={userId} />
            </div>
          )}
        </Drawer>
      )}
    </>
  );
}
