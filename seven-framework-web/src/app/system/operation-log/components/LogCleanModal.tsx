'use client';

import React from 'react';
import { Alert, Form, Input, InputNumber, Modal, message } from 'antd';
import { useMutation } from '@tanstack/react-query';
import { cleanExpiredLogs } from '@/api/operationLogController';

interface LogCleanModalProps {
  visible: boolean;
  onCancel: () => void;
  onSuccess: () => void;
}

export const LogCleanModal: React.FC<LogCleanModalProps> = ({
  visible,
  onCancel,
  onSuccess,
}) => {
  const [form] = Form.useForm<{ days: number; confirmText: string }>();
  const cleanup = useMutation({
    mutationFn: (days: number) => cleanExpiredLogs({ days }),
    onSuccess: ({ data }) => {
      message.success(`已清理 ${data ?? 0} 条普通日志`);
      onSuccess();
      onCancel();
    },
    onError: (error) => message.error(error.message || '普通日志清理失败'),
  });

  return (
    <Modal
      title="清理普通日志"
      open={visible}
      onCancel={onCancel}
      afterClose={() => form.resetFields()}
      onOk={() => form.submit()}
      okText="确认清理普通日志"
      okButtonProps={{ danger: true }}
      confirmLoading={cleanup.isPending}
      cancelButtonProps={{ disabled: cleanup.isPending }}
      closable={!cleanup.isPending}
      keyboard={!cleanup.isPending}
      mask={{ closable: false }}
    >
      <Alert
        title="仅删除超过保留天数的普通日志，关键审计日志会保留。删除后无法恢复。"
        type="warning"
        showIcon
        style={{ marginBottom: 16 }}
      />
      <Form
        form={form}
        layout="vertical"
        initialValues={{ days: 30 }}
        disabled={cleanup.isPending}
        onFinish={({ days }) => cleanup.mutate(days)}
      >
        <Form.Item
          name="days"
          label="保留最近"
          rules={[{ required: true, type: 'integer', min: 1, max: 36500, message: '请输入 1 至 36500 之间的整数' }]}
        >
          <InputNumber min={1} max={36500} precision={0} suffix="天" />
        </Form.Item>
        <Form.Item
          name="confirmText"
          label="输入“清理”以确认"
          rules={[{ required: true, pattern: /^清理$/, message: '请输入“清理”' }]}
        >
          <Input autoComplete="off" />
        </Form.Item>
      </Form>
    </Modal>
  );
};
