-- +goose Up
-- Protect existing logs without changing their original status.
ALTER TABLE public.sys_operation_log
  ADD COLUMN IF NOT EXISTS "isAudit" boolean NOT NULL DEFAULT true,
  ADD COLUMN IF NOT EXISTS "auditKey" varchar(32);
COMMENT ON COLUMN public.sys_operation_log."isAudit" IS '是否为受保护的审计记录';
COMMENT ON COLUMN public.sys_operation_log."auditKey" IS '审计写入唯一标识，普通日志和历史记录为空';
CREATE UNIQUE INDEX IF NOT EXISTS uk_operation_log_audit_key ON public.sys_operation_log ("auditKey");

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.guard_operation_log() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
  IF TG_OP = 'UPDATE' THEN
    RAISE EXCEPTION 'Operation logs cannot be updated';
  ELSIF TG_OP = 'DELETE' THEN
    IF OLD."isAudit" THEN
      RAISE EXCEPTION 'Audit records cannot be deleted';
    END IF;
    RETURN OLD;
  END IF;
  IF NEW.status NOT IN (0, 1) OR NEW."isDeleted" OR (NOT NEW."isAudit" AND NEW."auditKey" IS NOT NULL) THEN
    RAISE EXCEPTION 'Invalid operation log';
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE OR REPLACE TRIGGER operation_log_guard
BEFORE INSERT OR UPDATE OR DELETE ON public.sys_operation_log
FOR EACH ROW EXECUTE FUNCTION public.guard_operation_log();

-- +goose Down
-- Preserve audit identity and protection. Repair forward with the new writer.
SELECT 1;
