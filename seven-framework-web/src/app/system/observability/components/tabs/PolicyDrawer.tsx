import { useState } from 'react';
import { Segmented, Alert, Button, Divider, Drawer, Form, InputNumber, Select, Space } from 'antd';
import { useMutation, useQuery } from '@tanstack/react-query';
import { UserSelector, RoleSelector } from '@/components/Selectors';
import { listNotificationChannels, type NotificationChannel } from '@/api/notificationController';
import {
  respondToAlert,
  saveAlertPolicy,
  type AlertPolicy,
  type AlertMetric,
} from '@/api/observabilityController';

import { channels, external } from './alertChannels';

const hints = {
  email: '邮箱地址',
  feishu: '成员 Open ID（ou_）或群 ID（oc_）',
  wecom: '企业成员 UserID',
};
const types = {
  email: ['EMAIL'],
  feishu: ['FEISHU_APP', 'FEISHU_WEBHOOK'],
  wecom: ['WECOM_APP', 'WECOM_WEBHOOK'],
};
function Connection({
  name,
  items,
  loading,
  digest,
  initial,
}: {
  name: (typeof external)[number];
  items: NotificationChannel[];
  loading: boolean;
  digest: boolean;
  initial: AlertPolicy;
}) {
  const form = Form.useFormInstance();
  const code = Form.useWatch([name, 'code'], form);
  const options = items.filter((i) => types[name].includes(i.channelType));
  const kind =
    options.find((i) => i.channelCode === code)?.channelType ||
    (code && initial[name].code === code ? initial[name].kind : '');
  const fixed = kind.endsWith('_WEBHOOK');
  return (
    <>
      <Divider titlePlacement="start">{channels[name]}</Divider>
      <Form.Item
        label="通知渠道"
        name={[name, 'code']}
        rules={[
          {
            validator: (_, val) =>
              !val || options.some((i) => i.channelCode === val)
                ? Promise.resolve()
                : Promise.reject(new Error('该渠道不可用，请重新选择')),
          },
        ]}
      >
        <Select
          allowClear
          loading={loading}
          placeholder="暂不使用"
          notFoundContent="暂无可用渠道"
          options={options.map((i) => ({
            value: i.channelCode,
            label:
              i.channelName +
              ' · ' +
              (i.channelType === 'EMAIL'
                ? 'SMTP'
                : i.channelType.endsWith('_APP')
                  ? '应用'
                  : '群机器人'),
          }))}
          onChange={() => form.setFieldValue([name, 'targets'], [])}
        />
      </Form.Item>
      {fixed ? (
        <p className="rf-note">发送到通知中心为该机器人配置的群。</p>
      ) : (
        code && (
          <Form.Item
            name={[name, 'targets']}
            label={hints[name]}
            rules={[
              { required: true, type: 'array', min: 1, message: '请至少添加一个接收人' },
              ...(name === 'email'
                ? [
                    {
                      type: 'array' as const,
                      defaultField: { type: 'email' as const },
                      message: '请检查邮箱格式',
                    },
                  ]
                : []),
            ]}
          >
            <Select
              mode="tags"
              tokenSeparators={['，', ',', ' ']}
              maxCount={50}
              placeholder="输入后按回车添加"
              open={false}
            />
          </Form.Item>
        )
      )}
      {digest && name === 'email' && (
        <Form.Item
          name="minutes"
          label="邮件汇总间隔（分钟）"
          rules={[{ required: true, message: '请填写 1 至 60 分钟' }]}
        >
          <InputNumber min={1} max={60} precision={0} />
        </Form.Item>
      )}
    </>
  );
}
async function loadChannels() {
  const result: NotificationChannel[] = [];
  for (let current = 1; ; current++) {
    const page = await listNotificationChannels({ current, pageSize: 100, status: 0 });
    result.push(...page.records);
    if (!page.records.length || result.length >= Number(page.total))
      return result.filter((c) => c.status === 0);
  }
}
export function PolicyDrawer({
  policy,
  metric,
  defaults,
  label,
  custom,
  version,
  close,
  saved,
  escalation,
}: {
  policy: AlertPolicy;
  metric?: AlertMetric;
  label?: string;
  defaults: AlertPolicy;
  custom: boolean;
  version: number;
  close: () => void;
  escalation?: { metric: AlertMetric; delay: number };
  saved: (r: Awaited<ReturnType<typeof saveAlertPolicy>>) => void;
}) {
  const [form] = Form.useForm();
  const [mode, setMode] = useState<'default' | 'own'>(
    !escalation && metric && !custom ? 'default' : 'own',
  );
  const inherit = !!metric && mode === 'default';
  const list = useQuery({
    queryKey: ['notification', 'alert-channels', version],
    queryFn: loadChannels,
    retry: 1,
    gcTime: 0,
  });
  const save = useMutation({
    mutationFn: (p: AlertPolicy | undefined) =>
      escalation
        ? respondToAlert(escalation.metric, version, {
            kind: 'escalation',
            delay: p ? form.getFieldValue('delay') : 0,
            escalation: p,
          })
        : saveAlertPolicy(p, version, metric),
    onSuccess: saved,
  });
  const busy = save.isPending;
  return (
    <Drawer
      title={escalation ? label + ' · 升级通知' : label ? label + ' · 接收人' : '默认接收人'}
      size={520}
      open
      onClose={close}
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
            disabled={inherit ? !custom : !list.isSuccess}
            onClick={() => (inherit ? save.mutate(undefined) : form.submit())}
          >
            {escalation
              ? inherit
                ? '关闭升级通知'
                : '保存升级设置'
              : inherit && custom
                ? '恢复默认设置'
                : '保存通知设置'}
          </Button>
        </Space>
      }
    >
      {metric && (
        <Segmented
          block
          value={mode}
          options={[
            { value: 'default', label: escalation ? '关闭升级' : '跟随默认' },
            { value: 'own', label: escalation ? '超时升级' : '独立设置' },
          ]}
          onChange={setMode}
        />
      )}
      <p style={{ marginTop: metric ? 16 : 0, lineHeight: 1.7 }}>
        {escalation
          ? '首次提醒后仍未确认且异常持续，向下方选定的全部渠道追加一次提醒。静默期间暂停发送，已确认或恢复后取消待发升级。'
          : metric
            ? inherit
              ? '跟随默认接收人和邮件汇总间隔。'
              : '此处修改仅影响当前规则。'
            : '修改仅影响跟随默认的规则。'}
        请在
        <a href="/system/notification#channels" target="_blank" rel="noreferrer">
          通知中心
        </a>
        维护连接和凭据，在每条规则中选择发送渠道。
      </p>
      {inherit && custom && (
        <Alert
          type="warning"
          showIcon
          title={
            escalation
              ? '关闭后不再发送待处理的升级提醒。'
              : '恢复后将移除这条规则的独立设置，并取消尚未发布的独立批次。'
          }
        />
      )}
      {list.isError && (
        <Alert
          type="warning"
          title="无法读取通知渠道，请确认渠道查询权限"
          action={<Button onClick={() => list.refetch()}>重试</Button>}
        />
      )}
      {!(escalation && inherit) && (
        <Form
          layout="vertical"
          key={mode}
          disabled={inherit}
          form={form}
          preserve={false}
          requiredMark={false}
          initialValues={{
            delay: escalation?.delay || 300,
            users: (inherit ? defaults : policy).users ?? [],
            roles: (inherit ? defaults : policy).roles ?? [],
            minutes: (inherit ? defaults : policy).digestSeconds / 60,
            ...Object.fromEntries(
              external.map((k) => [
                k,
                {
                  code: (inherit ? defaults : policy)[k].code || undefined,
                  targets: (inherit ? defaults : policy)[k].targets ?? [],
                },
              ]),
            ),
          }}
          onFinish={(values) => {
            const next: AlertPolicy = {
              ...policy,
              users: (values.users ?? []).map(String),
              roles: (values.roles ?? []).map(String),
              digestSeconds: escalation ? 60 : values.minutes * 60,
            };
            for (const k of external) {
              const code = values[k]?.code ?? '';
              const kind = list.data?.find((i) => i.channelCode === code)?.channelType ?? '';
              next[k] = {
                code,
                kind,
                targets: kind.endsWith('_APP') || kind === 'EMAIL' ? values[k].targets : [],
              };
            }
            if (
              escalation &&
              !next.roles?.length &&
              !next.users?.length &&
              !external.some((k) => next[k].code)
            ) {
              form.setFields([{ name: 'users', errors: ['请至少设置一个升级接收人或外部渠道'] }]);
              form.scrollToField('users');
              return;
            }
            if (!inherit) save.mutate(next);
          }}
        >
          {escalation && (
            <Form.Item
              name="delay"
              label="等待确认（秒）"
              extra="按 5 秒递增，最长 24 小时。已在告警中的事件也会应用新设置。"
              rules={[
                {
                  required: true,
                  type: 'number',
                  min: 5,
                  max: 86400,
                  message: '请填写 5 至 86400 秒',
                },
                {
                  validator: (_, v) =>
                    v % 5 === 0 ? Promise.resolve() : Promise.reject(new Error('请填写 5 的倍数')),
                },
              ]}
            >
              <InputNumber min={5} max={86400} step={5} precision={0} />
            </Form.Item>
          )}
          <Divider titlePlacement="start">站内信</Divider>
          <Form.Item label="指定用户" name="users">
            <UserSelector mode="multiple" allowClear filterByStatus={0} />
          </Form.Item>
          <Form.Item
            label="指定角色"
            name="roles"
            extra="同时属于多个接收组的用户只收到一条站内信。"
          >
            <RoleSelector mode="multiple" allowClear filterByStatus={0} />
          </Form.Item>
          {external.map((k) => (
            <Connection
              digest={!escalation}
              key={k}
              name={k}
              items={list.data ?? []}
              loading={list.isFetching}
              initial={inherit ? defaults : policy}
            />
          ))}
          <Alert
            type={save.isError ? 'warning' : 'info'}
            showIcon
            title={
              save.isError
                ? '未保存，请检查渠道、接收人和最新规则。'
                : '更换接收人或连接后，尚未发布到通知中心的旧批次将取消。'
            }
          />
        </Form>
      )}
    </Drawer>
  );
}
