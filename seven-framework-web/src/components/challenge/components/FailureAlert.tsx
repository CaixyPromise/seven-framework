import { Typography } from 'antd';

export function FailureAlert({ message, remaining }: { message: string; remaining?: number }) {
  return (
    <div role="alert" style={{ marginTop: 12, overflowWrap: 'anywhere' }}>
      <Typography.Text type="danger">
        {message}
        {remaining != null && remaining > 0 && <span style={{ whiteSpace: 'nowrap' }}>（还可尝试 {remaining} 次）</span>}
      </Typography.Text>
    </div>
  );
}
