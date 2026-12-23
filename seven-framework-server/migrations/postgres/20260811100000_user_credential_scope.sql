-- +goose Up
-- PostgreSQL's imported boolean cannot represent all numeric gender codes.
ALTER TABLE public.sys_user
  ALTER COLUMN "userGender" DROP DEFAULT,
  ALTER COLUMN "userGender" TYPE smallint USING "userGender"::integer::smallint,
  ALTER COLUMN "userGender" SET DEFAULT 0;

-- The per-user unique index still covers every credential. Passkey lookups
-- and other keys outside the two PRIMARY slots remain globally unique.
CREATE UNIQUE INDEX uk_credential_global_key
  ON public.sys_user_credential ("credentialType", "credentialKey", "isDeleted")
  WHERE NOT ("credentialType" IN ('PASSWORD', 'TOTP') AND "credentialKey" = 'PRIMARY');
DROP INDEX IF EXISTS public.idx_3095680_uk_credential_type_key;
DROP INDEX IF EXISTS public.uk_credential_type_key;

-- +goose Down
-- Recreate the original constraint first. A collision aborts the transaction
-- without removing credentials. Keep numeric gender codes to avoid data loss.
CREATE UNIQUE INDEX idx_3095680_uk_credential_type_key
  ON public.sys_user_credential ("credentialType", "credentialKey", "isDeleted");
DROP INDEX public.uk_credential_global_key;
