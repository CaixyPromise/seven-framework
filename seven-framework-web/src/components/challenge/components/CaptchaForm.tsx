import { Button, Form, Input } from 'antd';

export function CaptchaForm({ codeImage, busy, onRefresh }: {
  codeImage?: string;
  busy: boolean;
  onRefresh: () => void;
}) {
  return (
    <div style={{ display: 'flex', gap: 10, alignItems: 'start' }}>
      <Form.Item name="captchaCode" style={{ flex: 1, minWidth: 0, marginBottom: 0 }}
        rules={[{ required: true, whitespace: true, message: '请输入图形验证码' }]}>
        <Input size="large" aria-label="图形验证码" placeholder="输入图中字符" autoComplete="off" />
      </Form.Item>
      <Button aria-label="刷新验证码" title="点击换一张" disabled={busy} onClick={onRefresh}
        style={{ width: 108, height: 40, padding: 0, overflow: 'hidden' }}>
        {codeImage ? (
          <img src={codeImage.startsWith('data:') ? codeImage : 'data:image/jpeg;base64,' + codeImage}
            alt="图形验证码" style={{ width: 106, height: 38, objectFit: 'contain' }} />
        ) : '获取图片'}
      </Button>
    </div>
  );
}
