export function BrandMark({ primaryColor }: { primaryColor: string }) {
  return (
    <span
      aria-hidden="true"
      style={{
        display: 'inline-grid',
        width: 32,
        height: 32,
        minWidth: 32,
        placeItems: 'center',
        borderRadius: 10,
        background: `linear-gradient(135deg, ${primaryColor} 0%, #22d3ee 100%)`,
        boxShadow: '0 8px 18px -12px rgba(14, 116, 144, 0.72)',
        color: '#ffffff',
        fontSize: 16,
        fontWeight: 800,
        lineHeight: 1,
      }}
    >
      7
    </span>
  );
}
