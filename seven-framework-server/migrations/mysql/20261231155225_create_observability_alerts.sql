-- +goose Up
CREATE TABLE IF NOT EXISTS observability_alerts (
  scope VARCHAR(128) COLLATE utf8mb4_bin NOT NULL PRIMARY KEY COMMENT 'Framework deployment scope',
  revision BIGINT NOT NULL COMMENT 'Compare and swap version',
  payload MEDIUMTEXT NOT NULL COMMENT 'Encrypted alert policy, incident state and event window'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='Framework observability alert state';
-- +goose Down
-- Forward fixes only. Preserve recipient policies and notification history.
