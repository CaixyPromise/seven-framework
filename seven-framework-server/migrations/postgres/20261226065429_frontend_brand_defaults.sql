-- +goose Up
-- Preserve existing keys, including disabled or soft-deleted overrides.
INSERT INTO sys_config (
  "groupId", "configKey", "configValue", "valueType", "configDesc",
  "isSensitive", "isSystemConfig", "requiredLogin", "isReadonly", "isEnabled",
  "effectType", "uiWidget", exposure, sensitivity, "schemaVersion", version,
  "createdBy", "updatedBy", "isDeleted"
)
SELECT g.id, seed.k, seed.v, 'STRING', seed.label,
  0, false, false, 0, 1, 'realtime', 'INPUT', 'PUBLIC', 'NORMAL', 1, 1, 0, 0, false
FROM sys_config_group g
CROSS JOIN (
  SELECT 'title' AS k, 'Seven Framework' AS v, '站点标题' AS label
  UNION ALL SELECT 'shortTitle', 'Seven', '站点简称'
  UNION ALL SELECT 'themePrimaryColor', 'blue', '主题色'
) seed
WHERE g."groupCode" = 'SEVEN_FRONTEND_METADATA' AND g."isDeleted" = false
  AND NOT EXISTS (
    SELECT 1 FROM sys_config c WHERE c."groupId" = g.id AND c."configKey" = seed.k
  );

-- +goose Down
-- Retain user-editable values. A rollback cannot identify rows created by this migration.
SELECT 1;
