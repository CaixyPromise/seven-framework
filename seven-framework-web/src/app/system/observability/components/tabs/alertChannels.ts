import type { AlertPolicy } from '@/api/observabilityController';

export const channels = { inbox: '站内信', email: '邮件', feishu: '飞书', wecom: '企业微信' };
type Key = keyof typeof channels;
const keys = Object.keys(channels) as Key[];
export const external = ['email', 'feishu', 'wecom'] as const;
export function available(p: AlertPolicy) {
  return keys.filter((k) => (k === 'inbox' ? p.users?.length || p.roles?.length : p[k].code));
}
export function channelNames(rule: Record<Key, boolean>, policy?: AlertPolicy) {
  return (policy ? available(policy) : keys)
    .filter((k) => rule[k])
    .map((k) => channels[k])
    .join('、');
}
