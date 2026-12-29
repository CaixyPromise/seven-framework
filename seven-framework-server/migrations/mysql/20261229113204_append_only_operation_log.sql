-- +goose Up
-- InnoDB applies this single ALTER atomically. Resume safely if trigger creation
-- was interrupted. Existing logs keep their original status and are protected.
SET @operationLogDDL = IF(
  EXISTS (SELECT 1 FROM information_schema.columns
          WHERE table_schema = DATABASE() AND table_name = 'sys_operation_log' AND column_name = 'isAudit'),
  'SELECT 1',
  'ALTER TABLE sys_operation_log
     ADD COLUMN isAudit BOOLEAN NOT NULL DEFAULT TRUE COMMENT ''是否为受保护的审计记录'',
     ADD COLUMN auditKey VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NULL COMMENT ''审计写入唯一标识，普通日志和历史记录为空'',
     ADD UNIQUE INDEX uk_operation_log_audit_key (auditKey)'
);
PREPARE stmt FROM @operationLogDDL;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

DROP TRIGGER IF EXISTS operation_log_no_update;
CREATE TRIGGER operation_log_no_update BEFORE UPDATE ON sys_operation_log
FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Operation logs cannot be updated';

DROP TRIGGER IF EXISTS operation_log_guard_delete;
-- +goose StatementBegin
CREATE TRIGGER operation_log_guard_delete BEFORE DELETE ON sys_operation_log
FOR EACH ROW
BEGIN
  IF OLD.isAudit THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Audit records cannot be deleted';
  END IF;
END;
-- +goose StatementEnd

-- Validate new rows only. Do not reinterpret an incomplete historical record.
DROP TRIGGER IF EXISTS operation_log_guard_insert;
-- +goose StatementBegin
CREATE TRIGGER operation_log_guard_insert BEFORE INSERT ON sys_operation_log
FOR EACH ROW
BEGIN
  IF NEW.status NOT IN (0, 1) OR NEW.isDeleted <> 0 OR NEW.isAudit NOT IN (0, 1)
     OR (NEW.isAudit = 0 AND NEW.auditKey IS NOT NULL) THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Invalid operation log';
  END IF;
END;
-- +goose StatementEnd

-- +goose Down
-- Preserve audit identity and protection. Repair forward with the new writer.
SELECT 1;
