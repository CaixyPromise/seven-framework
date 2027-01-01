-- +goose Up
CREATE TABLE IF NOT EXISTS public.observability_alerts (
  scope VARCHAR(128) NOT NULL PRIMARY KEY,
  revision BIGINT NOT NULL,
  payload TEXT NOT NULL
);
COMMENT ON TABLE public.observability_alerts IS 'Framework observability alert state';
COMMENT ON COLUMN public.observability_alerts.scope IS 'Framework deployment scope';
COMMENT ON COLUMN public.observability_alerts.revision IS 'Compare and swap version';
COMMENT ON COLUMN public.observability_alerts.payload IS 'Encrypted alert policy, incident state and event window';
-- +goose Down
-- Forward fixes only. Preserve recipient policies and notification history.
