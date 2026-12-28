'use client';

import { useRuntimeFeature } from '@/hooks/useRuntimeFeatures';
import React, { useEffect, useRef } from 'react';
import {
    Button,
    Skeleton,
    Form,
    Input,
    Modal,
    message,
    Badge,
} from 'antd';
import {
    UserOutlined,
    MailOutlined,
    PhoneOutlined,
    CameraOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
    getCurrentUserProfile,
    updateCurrentUserEmail,
    type UserSelfEmailUpdateRequest,
    type UserSelfProfileUpdateRequest,
    commitCurrentUserAvatar,
    updateCurrentUserProfile,
} from '@/api/userProfileController';
import { useAuthStore } from '@/store/auth';
import { isChallengeRetryError } from '@/lib/http/challenge-orchestrator';
import { checkFileExist, uploadFile } from '@/api/fileController';
import { computeSha256Hex } from '@/utils/crypto';
import PixelAvatar from '@/components/user/PixelAvatar';

import { LoadError } from './SettingsRow';
import { CURRENT_USER_QUERY_KEY } from '@/hooks/useAuth';

type AvatarCommitResult = {
    userAvatar?: string;
    avatar?: string;
};

function getErrorMessage(error: unknown, fallback: string): string {
    return error instanceof Error && error.message ? error.message : fallback;
}

interface EmailChangeModalProps {
    open: boolean;
    initialEmail?: string;
    loading: boolean;
    onCancel: () => void;
    onSubmit: (payload: UserSelfEmailUpdateRequest) => void;
}

function EmailChangeModal({
    open,
    initialEmail,
    loading,
    onCancel,
    onSubmit,
}: EmailChangeModalProps) {
    const [form] = Form.useForm<UserSelfEmailUpdateRequest>();

    return (
        <Modal
            title={initialEmail ? '修改邮箱' : '绑定邮箱'}
            open={open}
            onCancel={() => {
                if (loading) {
                    return;
                }
                onCancel();
            }}
            onOk={() => form.submit()}
            okText="确认修改"
            cancelText="取消"
            confirmLoading={loading}
            destroyOnHidden
        >
            <Form
                form={form}
                layout="vertical"
                disabled={loading}
                onFinish={onSubmit}
                requiredMark={false}
            >
                <Form.Item
                    label={initialEmail ? '新邮箱' : '邮箱'}
                    name="userEmail"
                    rules={[
                        { required: true, message: '请输入新邮箱' },
                        { type: 'email', message: '请输入有效的邮箱地址' },
                        { validator: (_, value) => value && value.toLowerCase() === initialEmail?.toLowerCase()
                            ? Promise.reject(new Error('请填写与当前邮箱不同的地址')) : Promise.resolve() },
                    ]}
                >
                    <Input
                        prefix={<MailOutlined className="text-slate-400" />}
                        placeholder="请输入邮箱地址"
                        autoComplete="email"
                        size="large"
                        className="rounded-lg"
                    />
                </Form.Item>
            </Form>
        </Modal>
    );
}

export default function ProfileSection() {
    const fileEnabled = useRuntimeFeature('FILE');
    const queryClient = useQueryClient();
    const [form] = Form.useForm<UserSelfProfileUpdateRequest>();
    const authUser = useAuthStore((state) => state.user);
    const setAuthUser = useAuthStore((state) => state.setUser);
    const [emailModalOpen, setEmailModalOpen] = React.useState(false);
    const [avatarUploading, setAvatarUploading] = React.useState(false);
    const avatarInputRef = useRef<HTMLInputElement | null>(null);

    const [dirty, setDirty] = React.useState(false);
    const { data: profileDataResponse, refetch, isLoading } = useQuery({
        queryKey: ['account-settings', 'profile', authUser?.id],
        queryFn: () => getCurrentUserProfile(),
    });

    const profileData = profileDataResponse?.data;
    const profileEmail = profileData?.userEmail || profileData?.email || '';
    const profileAccount = profileData?.userAccount || profileData?.accountName || authUser?.username || '';
    const profilePhone = profileData?.userPhone || profileData?.phone || '';
    const profileIntro = profileData?.userProfile ?? profileData?.profile ?? '';

    const saved = React.useMemo(() => ({
        nickName: profileData?.nickName ?? '',
        userPhone: profilePhone,
        userProfile: profileIntro,
    }), [profileData?.nickName, profilePhone, profileIntro]);

    useEffect(() => {
        if (profileData && !dirty) form.setFieldsValue(saved);
    }, [profileData, dirty, saved, form]);

    const updateProfileMutation = useMutation({
        mutationFn: (payload: UserSelfProfileUpdateRequest) => updateCurrentUserProfile(payload),
        onSuccess: async (_, values) => {
            message.success('个人资料已更新');
            await refetch();
            await queryClient.invalidateQueries({ queryKey: CURRENT_USER_QUERY_KEY });
            setDirty(false);
            setAuthUser({
                ...useAuthStore.getState().user,
                nickname: values.nickName ?? authUser?.nickname,
            });
        },
        onError: (error: Error) => {
            if (isChallengeRetryError(error, 'CHALLENGE_CANCELLED')) {
                return;
            }
            message.error(error.message || '保存失败，请稍后重试');
        },
    });

    const updateEmailMutation = useMutation({
        mutationFn: (payload: UserSelfEmailUpdateRequest) => updateCurrentUserEmail(payload),
        onSuccess: async () => {
            message.success('邮箱已更新');
            setEmailModalOpen(false);
            await refetch();
            await queryClient.invalidateQueries({ queryKey: CURRENT_USER_QUERY_KEY });
        },
        onError: (error: Error) => {
            if (isChallengeRetryError(error, 'CHALLENGE_CANCELLED')) {
                return;
            }
            message.error(error.message || '邮箱修改失败，请稍后重试');
        },
    });

    const resolveFileId = (value: unknown): API.Int64 | undefined => {
        if (!value) {
            return undefined;
        }
        if (typeof value === 'string' && /^[1-9]\d*$/.test(value)) {
            return value;
        }
        if (typeof value === 'object') {
            const candidate = (value as Record<string, unknown>).fileId;
            return resolveFileId(candidate);
        }
        return undefined;
    };

    const handleAvatarFileChange = async (event: React.ChangeEvent<HTMLInputElement>) => {
        const file = event.target.files?.[0];
        event.target.value = '';
        if (!file) {
            return;
        }
        if (!file.type.startsWith('image/')) {
            message.error('请选择图片文件');
            return;
        }
        setAvatarUploading(true);
        try {
            const sha256 = await computeSha256Hex(file);
            const checkResult = await checkFileExist({ sha256, size: file.size });
            if (checkResult.code !== 0) {
                throw new Error(checkResult.message || '头像上传前检查失败');
            }

            let fileId = resolveFileId(checkResult.data);
            if (!fileId) {
                const uploadResult = await uploadFile(file);
                if (uploadResult.code !== 0) {
                    throw new Error(uploadResult.message || '头像上传失败');
                }
                fileId = resolveFileId(uploadResult.data);
            }
            if (!fileId) {
                const latestCheck = await checkFileExist({ sha256, size: file.size });
                fileId = resolveFileId(latestCheck.data);
            }
            if (!fileId) {
                throw new Error('头像文件ID获取失败');
            }

            const commitResult = await commitCurrentUserAvatar({ fileId });
            if (commitResult.code !== 0) {
                throw new Error(commitResult.message || '头像提交失败');
            }
            const avatarData =
                commitResult.data && typeof commitResult.data === 'object'
                    ? (commitResult.data as AvatarCommitResult)
                    : undefined;
            const avatarUrl = avatarData?.userAvatar || avatarData?.avatar || profileData?.userAvatar;
            message.success('头像已更新');
            await refetch();
            await queryClient.invalidateQueries({ queryKey: CURRENT_USER_QUERY_KEY });
            setAuthUser({
                ...useAuthStore.getState().user,
                userAvatar: avatarUrl ?? authUser?.userAvatar,
                avatar: avatarUrl ?? authUser?.avatar,
            });
        } catch (error) {
            message.error(getErrorMessage(error, '头像上传失败'));
        } finally {
            setAvatarUploading(false);
        }
    };

    if (isLoading) return <Skeleton active avatar />;
    if (!profileData) return <LoadError name="个人资料" retry={refetch} />;

    const enabled = profileData.enabled ?? (profileData.status == null ? undefined : profileData.status === 0);
    const busy = avatarUploading || updateProfileMutation.isPending || updateEmailMutation.isPending;
    return (
        <>
            <div className="settings-identity">
                <PixelAvatar size={64} seed={profileAccount} icon={<UserOutlined />}
                    src={profileData.userAvatar || profileData.avatar || authUser?.userAvatar} />
                <div className="settings-label">
                    <strong>{profileAccount}</strong>
                    {enabled !== undefined && (
                        <Badge status={enabled ? 'success' : 'error'} text={enabled ? '账号正常' : '账号已停用'} />
                    )}
                </div>
                {fileEnabled && <>
                    <Button icon={<CameraOutlined />} loading={avatarUploading} disabled={busy}
                    onClick={() => avatarInputRef.current?.click()}>更换头像</Button>
                    <input type="file" hidden accept="image/*" ref={avatarInputRef} onChange={handleAvatarFileChange} />
                </>}
            </div>
            <Form<UserSelfProfileUpdateRequest>
                form={form}
                layout="vertical"
                requiredMark={false}
                disabled={busy}
                onValuesChange={(_, values) => setDirty(
                    values.nickName !== saved.nickName || values.userPhone !== saved.userPhone ||
                    values.userProfile !== saved.userProfile
                )}
                onFinish={(values) => {
                    if (!dirty || busy) return;
                    updateProfileMutation.mutate({
                        nickName: values.nickName?.trim(),
                        userProfile: values.userProfile,
                        ...(values.userPhone !== profilePhone && { userPhone: values.userPhone }),
                    });
                }}
            >
                <div className="settings-fields">
                    <Form.Item name="nickName" label="昵称" rules={[{ required: true, whitespace: true, message: '请输入昵称' }]}>
                        <Input prefix={<UserOutlined />} autoComplete="nickname" placeholder="请输入昵称" />
                    </Form.Item>
                    <Form.Item name="userPhone" label="手机号码" validateTrigger="onBlur"
                        rules={[{ validator: (_, value) => value === profilePhone || (!profilePhone && !value) || /^1[3-9]\d{9}$/.test(value)
                            ? Promise.resolve() : Promise.reject(new Error('请输入 11 位手机号码')) }]}>
                        <Input prefix={<PhoneOutlined />} inputMode="tel" autoComplete="tel" placeholder="请输入手机号码" />
                    </Form.Item>
                </div>
                <Form.Item label="邮箱">
                    <div className="settings-email">
                        <MailOutlined />
                        <span>{profileEmail || '未绑定'}</span>
                        <Button type="link" onClick={() => setEmailModalOpen(true)}>
                            {profileEmail ? '修改邮箱' : '绑定邮箱'}
                        </Button>
                    </div>
                </Form.Item>
                <Form.Item name="userProfile" label="个人简介">
                    <Input.TextArea rows={3} maxLength={300} showCount placeholder="介绍一下自己" />
                </Form.Item>
                <div className="settings-save">
                    {dirty && <Button onClick={() => { form.resetFields(); form.setFieldsValue(saved); setDirty(false); }}>撤销更改</Button>}
                    <Button type="primary" htmlType="submit" disabled={!dirty || busy} loading={updateProfileMutation.isPending}>
                        保存更改
                    </Button>
                </div>
            </Form>
            {emailModalOpen && (
                <EmailChangeModal open initialEmail={profileEmail} loading={updateEmailMutation.isPending}
                    onCancel={() => setEmailModalOpen(false)}
                    onSubmit={(values) => updateEmailMutation.mutate(values)} />
            )}
        </>
    );
}
