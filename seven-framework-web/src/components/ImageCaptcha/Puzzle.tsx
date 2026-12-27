import { useId, type CSSProperties } from 'react';
import { theme } from 'antd';
import type { CaptchaPuzzle } from '@/lib/http/types';

interface Props {
  puzzle: CaptchaPuzzle;
  disabled: boolean;
  onError: () => void;
  value?: string;
  onChange?: (answer: string) => void;
  id?: string;
}

export default function Puzzle({ puzzle, disabled, onError, value, onChange, id }: Props) {
  const instruction = useId();
  const { token } = theme.useToken();
  const prefix = 'slide:' + puzzle.id + ':';
  const position = value?.startsWith(prefix) ? Number(value.slice(prefix.length)) : 0;

  return (
    <div className="captcha-puzzle" style={{
      '--puzzle-accent': token.colorPrimary,
      '--puzzle-track': token.colorFillSecondary,
      '--puzzle-progress': token.colorPrimaryBg,
      '--puzzle-position': positionPercent(position, puzzle.width - puzzle.size),
      color: token.colorTextSecondary,
    } as CSSProperties}>
      <div className="captcha-scene" style={{ aspectRatio: puzzle.width / puzzle.height }}>
        <img src={puzzle.background} alt="带缺口的拼图" draggable={false} onError={onError} />
        <img src={puzzle.piece} alt="" draggable={false} onError={onError}
          style={{ width: positionPercent(puzzle.size, puzzle.width),
            left: positionPercent(position, puzzle.width), top: positionPercent(puzzle.top, puzzle.height) }} />
      </div>
      <input type="range" id={id} aria-label="拼图位置" aria-describedby={instruction}
        min={0} max={puzzle.width - puzzle.size} step={1} value={position} disabled={disabled}
        onChange={(event) => onChange?.(prefix + event.currentTarget.value)} />
      <span id={instruction}>拖动滑块或使用方向键，将拼图对准缺口</span>
    </div>
  );
}

function positionPercent(value: number, total: number) {
  return (100 * value / total) + '%';
}
