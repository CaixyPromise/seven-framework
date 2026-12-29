export function getOperationLogStatus(value?: number) {
  if (value === 1) return { status: 'success', text: '成功' } as const;
  if (value === 0) return { status: 'error', text: '失败' } as const;
  return { status: 'default', text: '-' } as const;
}
