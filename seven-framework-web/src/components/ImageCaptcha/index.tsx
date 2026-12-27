import { ReloadOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import { Form, Input, Spin, theme } from 'antd';
import { useEffect, useRef, useState } from 'react';
import type { CaptchaPuzzle } from '@/lib/http/types';
import Puzzle from './Puzzle';
import './style.css';

function isPuzzle(value: unknown): value is CaptchaPuzzle {
  const p = value as Partial<CaptchaPuzzle> | undefined;
  return !!p && typeof p.id === 'string' && !!p.id &&
    typeof p.background === 'string' && p.background.startsWith('data:image/jpeg;base64,') &&
    typeof p.piece === 'string' && p.piece.startsWith('data:image/png;base64,') &&
    typeof p.width === 'number' && typeof p.height === 'number' &&
    typeof p.size === 'number' && typeof p.top === 'number' &&
    p.size > 0 && p.size < p.width && p.top >= 0 && p.top + p.size <= p.height;
}

interface Props {
  name?: string;
  label?: string;
  codeImage?: string;
  expiresAt?: string;
  numeric?: boolean;
  busy: boolean;
  puzzle?: unknown;
  audio?: string;
  onRefresh: (audio?: boolean) => unknown;
}

export default function ImageCaptcha({
  name = 'captchaCode', label, codeImage, expiresAt, numeric, busy, onRefresh, puzzle, audio,
}: Props) {
  const { token } = theme.useToken();
  const form = Form.useFormInstance();
  const previous = useRef(codeImage);
  const pending = useRef(false);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState<string>();
  const [expired, setExpired] = useState<string>();
  const [textMode, setTextMode] = useState(false);
  const [brokenPuzzle, setBrokenPuzzle] = useState<string>();
  const [audioError, setAudioError] = useState<string>();
  const container = useRef<HTMLDivElement>(null);
  const stale = !!expiresAt && expired === expiresAt;
  const unavailable = !codeImage || failed === codeImage || stale;
  const waiting = busy || loading;
  const activePuzzle = isPuzzle(puzzle) && puzzle.id !== brokenPuzzle ? puzzle : undefined;
  const sliding = activePuzzle && !textMode && !unavailable;
  const voice = audio?.startsWith('data:audio/wav;base64,') && !stale ? audio : undefined;

  function switchMode(text: boolean) {
    form.setFieldValue(name, undefined);
    setTextMode(text);
    requestAnimationFrame(() => container.current?.querySelector('input')?.focus());
  }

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
    if (focus && codeImage) container.current?.querySelector('input')?.focus();
  }, [codeImage, form, name, waiting]);

  async function refresh(withAudio = false) {
    if (waiting || pending.current) return;
    pending.current = true;
    setLoading(true);
    form.setFieldValue(name, undefined);
    try {
      const result = await onRefresh(withAudio);
      setFailed(result === false ? codeImage : undefined);
    } catch {
      setFailed(codeImage);
    } finally {
      pending.current = false;
      setLoading(false);
    }
  }

  return (
    <div className="captcha-control" ref={container} style={{ color: token.colorTextSecondary }}>
      {sliding ? (
        <Form.Item name={name} style={{ marginBottom: 0 }}
          rules={[{ required: true, message: '请先移动拼图' }]}>
          <Puzzle puzzle={activePuzzle} disabled={waiting} onError={() => {
            setBrokenPuzzle(activePuzzle.id);
            switchMode(true);
          }} />
        </Form.Item>
      ) : (
        <div className="image-captcha">
          <Form.Item name={name} label={label} style={{ minWidth: 0, marginBottom: 0 }}
            normalize={(value: string) => value.normalize('NFKC').toUpperCase()
              .replace(numeric ? /\D/g : /[^A-Z0-9]/g, '').slice(0, numeric == null ? 12 : numeric ? 5 : 4)}
            rules={[{ required: true, message: unavailable ? '请先刷新验证码' : '请输入图形验证码' }]}>
            <Input size="large" style={{ height: 48 }} prefix={<SafetyCertificateOutlined />}
              disabled={waiting || unavailable} aria-label={voice ? '输入听到的数字' : '图形验证码'} placeholder={voice ? '听到的数字' : numeric ? '图中数字' : '图中字符'}
              inputMode={numeric ? 'numeric' : 'text'} autoCapitalize="characters" autoComplete="off" />
          </Form.Item>
          <button className="image-captcha-refresh" type="button" onClick={() => refresh(!!voice)}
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
      )}
      {voice && (audioError === voice
        ? <span role="alert">语音加载失败，请重新获取</span>
        : <audio controls preload="metadata" aria-label="播放中文数字验证码"
            src={voice} onError={() => setAudioError(voice)} />)}
      {expiresAt && (
        <div className="captcha-actions" style={{ color: token.colorPrimary }}>
          {sliding && <button type="button" disabled={waiting} onClick={() => refresh()}>换一张</button>}
          {activePuzzle && !unavailable && (
            <button type="button" disabled={waiting} onClick={() => switchMode(!textMode)}>
              {textMode ? '使用拼图' : '输入字符'}
            </button>
          )}
          <button type="button" disabled={waiting} onClick={() => refresh(!voice)}>
            {voice ? '返回图片验证' : '使用语音验证码'}
          </button>
        </div>
      )}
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
