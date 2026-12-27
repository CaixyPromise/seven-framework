import useConfigValue from '@/hooks/useConfigValue';

const THEME_PRESET_COLORS: Record<string, string> = {
  blue: '#007AFF',
  green: '#16A34A',
  purple: '#7C3AED',
  orange: '#EA580C',
};

export function useBrandColor() {
  const preset = useConfigValue<string>('SEVEN_FRONTEND_METADATA.themePrimaryColor');
  return THEME_PRESET_COLORS[String(preset?.value ?? '').trim().toLowerCase()] ?? THEME_PRESET_COLORS.blue;
}
