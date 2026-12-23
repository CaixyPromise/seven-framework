-- +goose Up
-- A NULL index part excludes the two per-user PRIMARY slots from global
-- uniqueness. uk_user_credential_scope still enforces uniqueness per user.
ALTER TABLE sys_user_credential
  DROP INDEX uk_credential_type_key,
  ADD UNIQUE INDEX uk_credential_global_key (
    credentialType, credentialKey, isDeleted,
    (CASE WHEN credentialType IN ('PASSWORD', 'TOTP') AND credentialKey = 'PRIMARY' THEN NULL ELSE 1 END)
  );

-- +goose Down
-- InnoDB rejects this atomic change if multiple users share a PRIMARY slot.
ALTER TABLE sys_user_credential
  DROP INDEX uk_credential_global_key,
  ADD UNIQUE INDEX uk_credential_type_key (credentialType, credentialKey, isDeleted);
