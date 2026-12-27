'use client';

import { isChallengeRetryError } from '@/lib/http/challenge-orchestrator';
import { Form, Input, message, Modal } from 'antd';
import { useMutation } from '@tanstack/react-query';
import {
    changeCurrentUserPassword,
    type UserSelfPasswordChangeRequest,
} from '@/api/userProfileController';

interface PasswordChangeModalProps {
    open: boolean;
    onCancel: () => void;
    onSuccess: () => Promise<void>;
}

export default function PasswordChangeModal({
    open,
    onCancel,
    onSuccess,
}: PasswordChangeModalProps) {
    const [form] = Form.useForm<UserSelfPasswordChangeRequest>();

    const changePasswordMutation = useMutation({
        gcTime: 0,
        mutationFn: (payload: UserSelfPasswordChangeRequest) => changeCurrentUserPassword(payload),
        onSuccess: async () => {
            message.success('密码已更新，请重新登录');
            form.resetFields();
            await onSuccess();
        },
        onError: (error: Error) => {
            if (isChallengeRetryError(error, 'CHALLENGE_CANCELLED')) return;
            if (error.message === '当前密码错误') {
                form.setFields([{ name: 'oldPassword', errors: ['当前密码不正确'] }]);
                return;
            }
            message.error('密码修改失败，请重试');
        },
    });

    return (
        <Modal
            title="修改登录密码"
            open={open}
            onOk={() => form.submit()}
            onCancel={() => {
                if (!changePasswordMutation.isPending) onCancel();
            }}
            confirmLoading={changePasswordMutation.isPending}
            okText="修改并重新登录"
            cancelText="取消"
            destroyOnHidden
        >
            <p style={{ marginBlock: 16 }}>修改后，所有设备都需要重新登录。</p>
            <Form
                form={form}
                layout="vertical"
                requiredMark={false}
                disabled={changePasswordMutation.isPending}
                onFinish={(values) => changePasswordMutation.mutate(values)}
                preserve={false}
            >
                <Form.Item
                    label="当前密码"
                    name="oldPassword"
                    rules={[{ required: true, message: '请输入当前密码' }]}
                >
                    <Input.Password placeholder="请输入当前密码" autoComplete="current-password" />
                </Form.Item>
                <Form.Item
                    label="新密码"
                    name="newPassword"
                    extra="8–20 位，包含大小写字母和数字"
                    validateTrigger="onBlur"
                    rules={[
                        { required: true, message: '请输入新密码' },
                        { validator: (_, value: string) => {
                            const text = value?.trim() ?? '';
                            const length = new TextEncoder().encode(text).length;
                            return !value || (length >= 8 && length <= 20 && /[A-Z]/.test(text) && /[a-z]/.test(text) && /[0-9]/.test(text))
                                ? Promise.resolve() : Promise.reject(new Error('密码格式不符'));
                        } },
                    ]}
                >
                    <Input.Password placeholder="请输入新密码" autoComplete="new-password" />
                </Form.Item>
                <Form.Item
                    label="确认新密码"
                    name="confirmPassword"
                    dependencies={['newPassword']}
                    rules={[
                        { required: true, message: '请确认新密码' },
                        ({ getFieldValue }) => ({
                            validator(_, value) {
                                if (!value || getFieldValue('newPassword') === value) {
                                    return Promise.resolve();
                                }
                                return Promise.reject(new Error('两次输入的新密码不一致'));
                            },
                        }),
                    ]}
                >
                    <Input.Password placeholder="请再次输入新密码" autoComplete="new-password" />
                </Form.Item>
            </Form>
        </Modal>
    );
}
