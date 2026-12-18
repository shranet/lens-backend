-- name: CreateFileShare :one
INSERT INTO file_shares (project_id, path, token_hash, created_by, expires_at, downloads)
VALUES ($1, $2, $3, $4, now() + make_interval(hours => sqlc.arg(hours)::int), 0)
RETURNING id, expires_at;

-- name: ListFileShares :many
-- Proyektning amaldagi havolalari.
SELECT s.id, s.path, s.created_at, s.expires_at, s.downloads, s.last_download_at, coalesce(u.login, '')::text AS created_by
FROM file_shares s LEFT JOIN users u ON u.id = s.created_by
WHERE s.project_id = $1 AND s.revoked_at IS NULL AND s.expires_at > now()
ORDER BY s.id DESC;

-- name: RevokeFileShare :one
UPDATE file_shares SET revoked_at = now(), revoked_by = $3
WHERE id = $1 AND project_id = $2 AND revoked_at IS NULL
RETURNING path;

-- name: GetFileShare :one
-- Ommaviy havola: faqat amaldagisi.
SELECT s.id, s.path, s.expires_at, p.folder
FROM file_shares s JOIN projects p ON p.id = s.project_id
WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now();

-- name: CountFileShareDownload :exec
UPDATE file_shares SET downloads = downloads + 1, last_download_at = now() WHERE id = $1;
