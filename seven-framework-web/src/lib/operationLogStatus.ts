export const OPERATION_LOG_PENDING = 2;

export function getOperationLogStatus(value?: number) {
  switch (value) {
    case 0:
      return { status: 'error', text: '失败' } as const;
    case 1:
      return { status: 'success', text: '成功' } as const;
    case OPERATION_LOG_PENDING:
      return { status: 'warning', text: '结果待确认' } as const;
    default:
      return { status: 'default', text: '未知' } as const;
  }
}
