-- +goose Up
-- Down keeps the audit columns, so a repeated Up must leave them intact.
SET @operationLogDDL = IF(
  EXISTS (SELECT 1 FROM information_schema.columns
          WHERE table_schema = DATABASE() AND table_name = 'sys_operation_log' AND column_name = 'isAudit'),
  'SELECT 1',
  'ALTER TABLE sys_operation_log
     ADD COLUMN isAudit BOOLEAN NOT NULL DEFAULT TRUE COMMENT ''是否为清理时保留的审计记录'',
     ADD COLUMN auditKey VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NULL COMMENT ''审计写入唯一标识，普通日志和历史记录为空'',
     ADD UNIQUE INDEX uk_operation_log_audit_key (auditKey)'
);
PREPARE stmt FROM @operationLogDDL;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- +goose Down
-- Preserve audit records and their unique keys.
SELECT 1;
