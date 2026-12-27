import { KeyOutlined, LoadingOutlined } from '@ant-design/icons';
import StepHeader from './StepHeader';

interface PasskeyPanelProps {
  currentAccount: string;
  waitingForDevice: boolean;
  onBack: () => void;
}

export default function PasskeyPanel({ currentAccount, waitingForDevice, onBack }: PasskeyPanelProps) {
  return (
    <>
      <StepHeader title="通行密钥验证" icon={<KeyOutlined />} onBack={onBack} disabled={!waitingForDevice}>
        请按设备提示使用指纹、面容或锁屏密码验证身份。
      </StepHeader>
      <div className="login-status" role="status">
        <div>
          <strong>{currentAccount}</strong>
          <span>{waitingForDevice ? '等待设备确认' : '正在验证'}</span>
        </div>
        <LoadingOutlined spin aria-hidden="true" />
      </div>
    </>
  );
}
