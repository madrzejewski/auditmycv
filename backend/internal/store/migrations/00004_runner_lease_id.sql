-- +goose Up
ALTER TABLE analysis_runs ADD COLUMN lease_id uuid;
-- A runner already working during deployment was given the persistent run ID.
UPDATE analysis_runs SET lease_id = id WHERE status = 'running';
CREATE UNIQUE INDEX analysis_runs_lease_id ON analysis_runs (lease_id) WHERE lease_id IS NOT NULL;

-- +goose Down
ALTER TABLE analysis_runs DROP COLUMN lease_id;
