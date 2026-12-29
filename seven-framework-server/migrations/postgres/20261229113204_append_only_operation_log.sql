-- +goose Up
-- Keep existing rows out of ordinary log cleanup.
ALTER TABLE public.sys_operation_log
  ADD COLUMN IF NOT EXISTS "isAudit" boolean NOT NULL DEFAULT true,
  ADD COLUMN IF NOT EXISTS "auditKey" varchar(32);
COMMENT ON COLUMN public.sys_operation_log."isAudit" IS '是否为清理时保留的审计记录';
COMMENT ON COLUMN public.sys_operation_log."auditKey" IS '审计写入唯一标识，普通日志和历史记录为空';
CREATE UNIQUE INDEX IF NOT EXISTS uk_operation_log_audit_key ON public.sys_operation_log ("auditKey");

-- +goose Down
-- Preserve audit records and their unique keys.
SELECT 1;
