'use client';

import { useState } from 'react';
import { Badge, Button, Empty, Pagination, Skeleton } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useAuthStore } from '@/store/auth';
import { LoadError } from './SettingsRow';
import { useQuery } from '@tanstack/react-query';
import { getMyOperationLogPage } from '@/api/operationLogController';

interface OperationLogRow {
    id?: string | number;
    operationType?: string;
    operationTypeDesc?: string;
    operationTypeLabel?: string;
    operationDesc?: string;
    browser?: string;
    os?: string;
    requestIp?: string;
    status?: number;
    operationTime?: string;
    createTime?: string;
}

interface OperationLogPageData {
    records: OperationLogRow[];
    total: number;
}

function formatDateTime(raw?: string): string {
    if (!raw) return '-';
    const date = new Date(raw);
    if (Number.isNaN(date.getTime())) return raw;
    const pad = (v: number) => (v < 10 ? `0${v}` : v);
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export default function LogSection() {
    const [pagination, setPagination] = useState({ current: 1, pageSize: 10 });

    const userId = useAuthStore((s) => s.user?.id);
    const { data, isLoading, isFetching, isError, refetch } = useQuery({
        queryKey: ['account-settings', 'my-logs', userId, pagination.current, pagination.pageSize],
        queryFn: async (): Promise<OperationLogPageData> => {
            const response = await getMyOperationLogPage({
                current: pagination.current,
                size: pagination.pageSize,
            });
            const resData = response.data;
            return {
                records: Array.isArray(resData?.records) ? resData.records : [],
                total: Number(resData?.total ?? 0),
            };
        },
    });

    if (isLoading) return <Skeleton active />;
    if (isError || !data) return <LoadError name="操作日志" retry={refetch} />;

    return (
        <>
            <div className="settings-log-tools">
                <span>共 {data.total} 条记录</span>
                <Button icon={<ReloadOutlined />} onClick={() => refetch()} loading={isFetching}>刷新</Button>
            </div>
            {!data.records.length && <Empty description="暂无操作记录" image={Empty.PRESENTED_IMAGE_SIMPLE} />}
            <ul className="settings-logs">
                {data.records.map((record) => (
                    <li key={record.id}>
                        <div className="settings-label">
                            <strong>{record.operationDesc || record.operationTypeLabel || record.operationTypeDesc || '其他操作'}</strong>
                            <div>{formatDateTime(record.operationTime || record.createTime)}</div>
                        </div>
                        <div className="settings-origin">
                            {[record.browser, record.os, record.requestIp].filter(Boolean).join(' · ')}
                        </div>
                        <Badge status={record.status === 1 ? 'success' : 'error'}
                            text={record.status === 1 ? '成功' : '失败'} />
                    </li>
                ))}
            </ul>
            {data.total > 0 && (
                <Pagination
                    size="small"
                    align="end"
                    current={pagination.current}
                    pageSize={pagination.pageSize}
                    total={data.total}
                    showSizeChanger={data.total > 10}
                    onChange={(current, pageSize) => setPagination({
                        current: pageSize === pagination.pageSize ? current : 1, pageSize,
                    })}
                />
            )}
        </>
    );
}
