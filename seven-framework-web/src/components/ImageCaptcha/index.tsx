import { ReloadOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import { Form, Input, Spin, theme, type InputRef } from 'antd';
import { useEffect, useRef, useState } from 'react';
import './style.css';

interface Props {
  name?: string;
  label?: string;
  codeImage?: string;
  expiresAt?: string;
  numeric?: boolean;
  busy: boolean;
  onRefresh: () => unknown;
}

export default function ImageCaptcha({
  name = 'captchaCode', label, codeImage, expiresAt, numeric, busy, onRefresh,
}: Props) {
  const { token } = theme.useToken();
  const form = Form.useFormInstance();
  const input = useRef<InputRef>(null);
  const previous = useRef(codeImage);
  const pending = useRef(false);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState<string>();
  const [expired, setExpired] = useState<string>();
  const stale = !!expiresAt && expired === expiresAt;
  const unavailable = !codeImage || failed === codeImage || stale;
  const waiting = busy || loading;

  useEffect(() => {
    if (!expiresAt) return;
    const delay = Date.parse(expiresAt) - Date.now();
    if (!Number.isFinite(delay)) return;
    const timer = window.setTimeout(() => {
      setExpired(expiresAt);
      form.setFieldValue(name, undefined);
    }, Math.max(0, delay));
    return () => window.clearTimeout(timer);
  }, [expiresAt, form, name]);

  useEffect(() => {
    if (waiting || previous.current === codeImage) return;
    const focus = !!previous.current;
    previous.current = codeImage;
    form.setFieldValue(name, undefined);
    if (focus && codeImage) input.current?.focus();
  }, [codeImage, form, name, waiting]);

  async function refresh() {
    if (waiting || pending.current) return;
    pending.current = true;
    setLoading(true);
    form.setFieldValue(name, undefined);
    try {
      const result = await onRefresh();
      setFailed(result === false ? codeImage : undefined);
    } catch {
      setFailed(codeImage);
    } finally {
      pending.current = false;
      setLoading(false);
    }
  }

  return (
    <div className="image-captcha">
      <Form.Item name={name} label={label} style={{ minWidth: 0, marginBottom: 0 }}
        normalize={(value: string) => value.normalize('NFKC').toUpperCase()
          .replace(numeric ? /\D/g : /[^A-Z0-9]/g, '').slice(0, numeric == null ? 12 : numeric ? 5 : 4)}
        rules={[{ required: true, message: unavailable ? '请先刷新验证码' : '请输入图形验证码' }]}>
        <Input ref={input} size="large" style={{ height: 48 }} prefix={<SafetyCertificateOutlined />}
          disabled={waiting || unavailable} aria-label="图形验证码" placeholder={numeric ? '图中数字' : '图中字符'}
          inputMode={numeric ? 'numeric' : 'text'} autoCapitalize="characters" autoComplete="off" />
      </Form.Item>
      <button className="image-captcha-refresh" type="button" onClick={refresh}
        disabled={waiting} aria-busy={waiting} aria-label="刷新图形验证码" title="换一张"
        style={{ marginTop: label ? 30 : 0, background: token.colorFillQuaternary,
          borderColor: token.colorBorder, color: token.colorPrimary, borderRadius: token.borderRadiusLG }}>
        {loading ? <Spin size="small" /> : unavailable ? (
          <span role="status">{stale ? '已过期，换一张' : busy ? '加载中…' : codeImage ? '加载失败，重试' : '获取验证码'}</span>
        ) : (
          <>
            <img src={normalizeCaptchaImage(codeImage)} alt="图形验证码" onError={() => setFailed(codeImage)} />
            <ReloadOutlined className="image-captcha-icon" />
          </>
        )}
      </button>
    </div>
  );
}

function normalizeCaptchaImage(source?: string | null) {
  if (!source) {
    return '';
  }
  const normalizedSource = source.trim();
  if (
    normalizedSource.startsWith('data:')
    || normalizedSource.startsWith('http://')
    || normalizedSource.startsWith('https://')
    || normalizedSource.startsWith('/')
  ) {
    return normalizedSource;
  }
  if (normalizedSource.startsWith('<svg')) {
    return `data:image/svg+xml;utf8,${encodeURIComponent(normalizedSource)}`;
  }
  if (normalizedSource.startsWith('PHN2Zy') || normalizedSource.startsWith('PD94bWwg')) {
    return `data:image/svg+xml;base64,${normalizedSource}`;
  }
  return `data:image/png;base64,${normalizedSource}`;
}
