import { Form, Input, Spin, Typography } from 'antd';

interface PasskeyFormProps {
  mode: 'registration' | 'assertion';
  busy: boolean;
}

export function PasskeyForm({ mode, busy }: PasskeyFormProps) {
  if (mode === 'assertion') {
    return (
      <div role="status">
        {busy && <Spin size="small" />}
        <Typography.Text> 请按设备提示使用指纹、面容或安全密钥验证身份。</Typography.Text>
      </div>
    );
  }
  return (
    <Form.Item name="displayName" label="设备名称" style={{ marginBottom: 0 }}
      rules={[{ required: true, whitespace: true, message: '请输入设备名称' }]}>
      <Input size="large" placeholder="例如我的笔记本电脑" disabled={busy} />
    </Form.Item>
  );
}
