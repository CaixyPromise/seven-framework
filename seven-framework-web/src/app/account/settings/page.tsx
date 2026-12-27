import { App, Button, ConfigProvider, Modal, Tabs, Typography } from 'antd';
import { FileTextOutlined, SafetyCertificateOutlined, UserOutlined } from '@ant-design/icons';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { useState, type CSSProperties } from 'react';
import { regenerateRecoveryCodes } from '@/api/mfaController';
import { isChallengeRetryError } from '@/lib/http/challenge-orchestrator';
import { useBrandColor } from '@/hooks/useBrandColor';
import { useAuthStore } from '@/store/auth';
import ProfileSection from './components/ProfileSection';
import SecuritySection from './components/SecuritySection';
import LogSection from './components/LogSection';
import './settings.css';

export default function AccountSettingsPage() {
  const userId = useAuthStore((s) => s.user?.id);
  return <AccountSettings key={userId} />;
}

function AccountSettings() {
  const [params, setParams] = useSearchParams();
  const requested = params.get('tab');
  const active = requested === 'security' || requested === 'logs' ? requested : 'profile';
  const { message } = App.useApp();
  const color = useBrandColor();
  const client = useQueryClient();
  const [codes, setCodes] = useState<string[]>([]);
  const regenerate = useMutation({
    mutationFn: async () => {
      const res = await regenerateRecoveryCodes();
      if (res.data?.recoveryCodes?.length) setCodes(res.data.recoveryCodes);
      else message.error('未收到恢复码，请重新生成');
    },
    onSuccess: () => client.invalidateQueries({ queryKey: ['account-settings', 'mfa-status'] }),
    onError: (error) => {
      if (!isChallengeRetryError(error, 'CHALLENGE_CANCELLED')) message.error('生成恢复码失败，请重试');
    },
  });

  return (
    <ConfigProvider theme={{
      token: { colorPrimary: color, colorBorder: '#d6deea', colorBgContainer: '#fff', borderRadius: 8 },
      components: {
        Button: { borderRadius: 9, controlHeight: 38 },
        Input: { activeBorderColor: color, borderRadius: 9, controlHeight: 42 },
      },
    }}>
      <section className="account-settings" style={{ '--account-brand': color } as CSSProperties} aria-label="个人中心">
        <Tabs
          activeKey={active}
          onChange={(key) => setParams((previous) => {
            const next = new URLSearchParams(previous);
            if (key === 'profile') next.delete('tab');
            else next.set('tab', key);
            return next;
          })}
          items={[
            { key: 'profile', icon: <UserOutlined />, label: '个人资料', children: <ProfileSection /> },
            { key: 'security', icon: <SafetyCertificateOutlined />, label: '账号安全', children: (
              <SecuritySection onRecoveryCodes={setCodes} onRegenerate={() => regenerate.mutate()} regenerating={regenerate.isPending} />
            ) },
            { key: 'logs', icon: <FileTextOutlined />, label: '操作日志', children: <LogSection /> },
          ]}
        />
      </section>
      <Modal title="保存恢复码" open={codes.length > 0} closable={false} keyboard={false}
        mask={{ closable: false }} destroyOnHidden
        footer={<Button type="primary" onClick={() => { setCodes([]); regenerate.reset(); }}>我已保存</Button>}>
        <p>请保存这组新恢复码。旧码已失效，关闭后无法再次查看。</p>
        <div className="account-codes">
          {codes.map((code) => <Typography.Text key={code} copyable>{code}</Typography.Text>)}
        </div>
        <Typography.Text copyable={{ text: codes.join('\n') }}>复制全部恢复码</Typography.Text>
      </Modal>
    </ConfigProvider>
  );
}
