import { Form, Input } from 'antd';

export function PasswordForm() {
  return (
    <Form.Item name="password" rules={[{ required: true, message: '请输入登录密码' }]} style={{ marginBottom: 0 }}>
      <Input.Password size="large" aria-label="登录密码" placeholder="请输入当前登录密码" autoComplete="current-password" />
    </Form.Item>
  );
}
