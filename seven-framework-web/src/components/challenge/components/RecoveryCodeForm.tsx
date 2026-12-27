import { Form, Input } from 'antd';

export function RecoveryCodeForm() {
  return (
    <Form.Item name="recoveryCode" extra={<>每个恢复码只能使用一次。找不到旧码时，可在
        <a href="/account/settings?tab=security" target="_blank" rel="noopener noreferrer">账号安全</a>
        中绑定或更换验证设备。</>}
      rules={[{ required: true, whitespace: true, message: '请输入恢复码' }]} style={{ marginBottom: 0 }}>
      <Input size="large" aria-label="恢复码" placeholder="请输入已保存的恢复码" autoComplete="off" />
    </Form.Item>
  );
}
