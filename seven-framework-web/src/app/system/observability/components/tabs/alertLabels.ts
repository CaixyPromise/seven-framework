import dayjs from 'dayjs';
import type { Silence } from '@/api/observabilityController';
import type { AlertRule } from '@/api/observabilityController';
const labels = {
  httpErrors: ['HTTP 错误率', '每 5 秒的 HTTP 5xx 响应数 ÷ 全部请求数，4xx 不计为服务端错误'],
  p99: [
    '接口 P99',
    '对每个路由模板分别计算 P99，取最慢的接口。排除长连接，每个实例保留最近 4096 条延迟样本',
  ],
  redis: ['Redis 连接异常', '每 5 秒探测一次已启用的 Redis，连续失败达到指定时长后提醒'],
  outbox: ['Outbox 积压', '统计当前部署已到期的待执行、失败重试和租约过期任务，排除尚未到期的任务'],
  slowSQL: [
    '数据库慢查询',
    '每 5 秒内单次 SQL 执行的最长耗时，不含等待连接和业务读取结果的时间。仅记录耗时',
  ],

  permits: ['并发额度占用', '每 5 秒内的并发峰值 ÷ 实例并发额度'],
  queue: ['平均排队耗时', '每 5 秒的平均等待，含即时通过的请求'],
  pool: ['连接池使用率', '每 5 秒内的连接峰值 ÷ 连接池上限'],
  success: ['权限刷新成功率', '每 5 秒内用户与菜单接口的请求成功比例'],
};
const unit = (rule: AlertRule) =>
  ['queue', 'slowSQL', 'p99'].includes(rule.metric)
    ? 'ms'
    : rule.metric === 'outbox'
      ? '条'
      : rule.metric === 'redis'
        ? ''
        : '%';
const op = (rule: AlertRule) => (rule.metric === 'success' ? '低于' : '达到');
const clock = (time: string) => new Date(time).toLocaleString('zh-CN', { hour12: false });
function condition(r: AlertRule, value = r.threshold) {
  return r.metric === 'redis' ? '探测连续失败' : op(r) + ' ' + value + ' ' + unit(r);
}

export { labels, unit, clock, condition, op };

export function quietLabel(q: Silence | undefined, now: number) {
  if (!q || now >= Date.parse(q.end)) return '';
  return now < Date.parse(q.start)
    ? '计划静默 ' + dayjs(q.start).format('MM/DD HH:mm')
    : '静默至 ' + dayjs(q.end).format('MM/DD HH:mm');
}
