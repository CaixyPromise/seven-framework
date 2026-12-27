import { ConfigProvider } from 'antd';
import type { CSSProperties, ReactNode } from 'react';
import { BrandMark } from '@/components/BrandMark';
import { useBrandColor } from '@/hooks/useBrandColor';
import { useConfigValue } from '@/hooks/config';
import { configAssetStablePathOrEmpty } from '@/lib/configAssets';
import './auth.css';

function BrandArt({ logo }: { logo: string }) {
  return (
    <svg className="auth-art" viewBox="0 0 640 640" aria-hidden="true">
      <defs>
        <linearGradient id="plate" x2="0.8" y2="1">
          <stop stopColor="white" />
          <stop offset="1" stopColor="currentColor" stopOpacity=".26" />
        </linearGradient>
        <linearGradient id="surface" x1="18%" y1="90%" x2="78%" y2="0%">
          <stop stopColor="currentColor" />
          <stop offset=".58" stopColor="currentColor" stopOpacity=".86" />
          <stop offset="1" stopColor="#61e4ff" />
        </linearGradient>
        <linearGradient id="edge">
          <stop stopColor="white" />
          <stop offset=".44" stopColor="currentColor" stopOpacity=".45" />
          <stop offset=".51" stopColor="white" />
          <stop offset="1" stopColor="currentColor" stopOpacity=".55" />
        </linearGradient>
        <pattern id="grid" width="100" height="56" patternUnits="userSpaceOnUse">
          <path d="M0 28 50 0 100 28 50 56Z" fill="none" stroke="currentColor" strokeOpacity=".15" />
        </pattern>
        <path id="tile" d="M-165 -16 -31 -92 Q0 -109 31 -92 L165 -16 Q193 0 165 16 L31 92 Q0 109 -31 92 L-165 16 Q-193 0 -165 -16Z" />
        <g id="layer" stroke="white" strokeWidth="1.5">
          <path fill="url(#edge)" d="M-179 0V17 Q-179 25 -165 33 L-31 109 Q0 126 31 109 L165 33 Q179 25 179 17V0Z" />
          <use href="#tile" fill="url(#plate)" />
        </g>
      </defs>
      <rect x="-200" y="-200" width="1040" height="1040" fill="url(#grid)" />
      <g fill="none" stroke="currentColor" strokeWidth="1.5" opacity=".55">
        <path d="M-50 168 100 252H200L320 320 500 420H600L750 504M50 504 200 420H300L600 252H700M450 0V168L300 252M150 0V112L250 168V280" />
        {[ [100,252], [500,420], [450,168], [250,168], [150,448], [550,280] ].map(([x,y]) =>
          <circle key={x} cx={x} cy={y} r="5" fill="white" strokeWidth="3" />)}
      </g>
      <g transform="translate(320 320)">
        <use href="#tile" y="110" fill="currentColor" opacity=".32" style={{ filter: 'blur(22px)' }} />
        <use href="#layer" y="73" />
        <use href="#layer" />
        <use href="#layer" y="-73" />
        <use href="#tile" y="-73" fill="url(#surface)" stroke="white" strokeWidth="2" />
        {logo ? (
          <image href={logo} x="-60" y="-133" width="120" height="120" />
        ) : (
          <path transform="translate(0 -73) matrix(1.03 .24 -.41 .73 0 0)" fill="white" d="M-54 -68H52V-43L-8 70H-48L13 -37H-54Z" />
        )}
      </g>
    </svg>
  );
}

export default function AuthShell({ brand, children }: { brand?: string; children: ReactNode }) {
  const color = useBrandColor();
  const title = useConfigValue<string>('SEVEN_FRONTEND_METADATA.title');
  const logo = configAssetStablePathOrEmpty(useConfigValue<string>('SEVEN_FRONTEND_METADATA.loginLogo')?.value);
  return (
    <ConfigProvider theme={{
      token: { colorPrimary: color, colorText: '#17243b', colorBorder: '#d6deea', colorBgContainer: '#fff', borderRadius: 8 },
      components: {
        Input: { activeBorderColor: color, controlHeightLG: 46, borderRadiusLG: 9, inputFontSizeLG: 15 },
        Button: { borderRadius: 9, borderRadiusLG: 9, controlHeightLG: 46 },
      },
    }}>
      <main className="auth-shell" style={{ '--brand': color } as CSSProperties}>
        <aside className="auth-visual">
          <div className="auth-brand">
            {logo ? <img src={logo} alt="" referrerPolicy="no-referrer" /> : <BrandMark primaryColor={color} />}
            {brand || title?.value || 'Seven Framework'}
          </div>
          <BrandArt logo={logo} />
        </aside>
        <section className="auth-content">
          <div className="auth-form">{children}</div>
        </section>
      </main>
    </ConfigProvider>
  );
}
