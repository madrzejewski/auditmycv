-- +goose Up
-- Restore missing deadlines with the operator's configured lifetime. Preserve
-- valid deadlines, including ones set under an older retention policy.
UPDATE scans s SET expires_at = created_at + current_setting('atscan.retention')::interval
WHERE expires_at IS NULL AND NOT keep AND share_slug IS NULL
  AND NOT EXISTS (SELECT 1 FROM scans o WHERE o.project_id = s.project_id AND o.share_slug IS NOT NULL);

UPDATE scans s SET expires_at = NULL
WHERE expires_at IS NOT NULL AND (keep OR share_slug IS NOT NULL
  OR EXISTS (SELECT 1 FROM scans o WHERE o.project_id = s.project_id AND o.share_slug IS NOT NULL));

-- Keep event correlation without retaining the report's read credential.
UPDATE audit_log SET target = 'scan:' || encode(sha256(convert_to(target, 'UTF8')), 'hex')
WHERE action IN ('upload', 'scan_delete', 'ai_request', 'share', 'unshare') AND target NOT LIKE 'scan:%';
UPDATE audit_log SET details = details - 'scan'
WHERE action IN ('admin_run_requeue', 'admin_run_cancel') AND details ? 'scan';
UPDATE audit_log SET details = details - 'slug' WHERE action = 'share' AND details ? 'slug';

-- +goose Down
-- Repaired deadlines and removed credentials cannot be meaningfully restored.
