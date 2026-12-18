-- name: RevokePythonGrantsFor :exec
-- Yangi ruxsatdan oldin: şu proyekt va rejimdagi amaldagi ruxsat (muddati ötgani ham) yopiladi.
UPDATE python_grants SET revoked_at = now(), revoked_by = sqlc.arg(revoked_by)
WHERE project_id = $1 AND mode = $2 AND revoked_at IS NULL;

-- name: CreatePythonGrant :one
INSERT INTO python_grants (project_id, mode, granted_by, expires_at)
VALUES ($1, $2, $3, now() + make_interval(hours => sqlc.arg(hours)::int))
RETURNING id, expires_at;

-- name: RevokePythonGrant :one
UPDATE python_grants g SET revoked_at = now(), revoked_by = $2
FROM projects p
WHERE g.id = $1 AND g.revoked_at IS NULL AND p.id = g.project_id
RETURNING p.folder, g.mode;

-- name: ListPythonGrants :many
-- Amaldagi ruxsatlar (öçirilmagan, muddati ötmagan).
SELECT g.id, p.folder, g.mode, g.created_at, g.expires_at, coalesce(u.login, '')::text AS granted_by
FROM python_grants g JOIN projects p ON p.id = g.project_id LEFT JOIN users u ON u.id = g.granted_by
WHERE g.revoked_at IS NULL AND g.expires_at > now()
ORDER BY p.folder, g.mode;

-- name: ActivePythonGrant :one
SELECT id, expires_at FROM python_grants
WHERE project_id = $1 AND mode = $2 AND revoked_at IS NULL AND expires_at > now();

-- name: CreatePythonJob :one
INSERT INTO python_jobs (user_id, project_id, grant_id, mode, code, status, stdout, stderr, truncated, queries, rows, stopped_by)
VALUES ($1, $2, $3, $4, $5, 'running', '', '', false, 0, 0, '')
RETURNING id;

-- name: SetPythonJobAgent :exec
UPDATE python_jobs SET agent_id = $2 WHERE id = $1;

-- name: FinishPythonJob :exec
UPDATE python_jobs SET status = $2, exit_code = $3, stdout = $4, stderr = $5, truncated = $6, queries = $7, rows = $8,
    duration_ms = $9, finished_at = now()
WHERE id = $1 AND status = 'running';

-- name: StopPythonJob :exec
-- Kim töxtatgani (birinçisi qoladi).
UPDATE python_jobs SET stopped_by = $2 WHERE id = $1 AND status = 'running' AND stopped_by = '';

-- name: ListRunningPythonJobs :many
-- Kuzatuvçi uçun; grant_over — ruxsat öçirilgan yoki muddati ötgan (iş töxtatiladi).
SELECT j.id, j.agent_id, j.created_at, j.stopped_by,
       (g.id IS NOT NULL AND (g.revoked_at IS NOT NULL OR g.expires_at <= now()))::bool AS grant_over
FROM python_jobs j LEFT JOIN python_grants g ON g.id = j.grant_id
WHERE j.status = 'running';

-- name: GetPythonJob :one
SELECT j.*, p.folder, u.login
FROM python_jobs j JOIN projects p ON p.id = j.project_id JOIN users u ON u.id = j.user_id
WHERE j.id = $1;

-- name: ListPythonJobs :many
-- Panel: oxirgilari (1 haftalik jadval, sahifasiz çegarali röyxat).
SELECT j.id, j.mode, j.status, j.exit_code, j.queries, j.rows, j.duration_ms, j.stopped_by, j.created_at, j.finished_at,
       p.folder, u.login
FROM python_jobs j JOIN projects p ON p.id = j.project_id JOIN users u ON u.id = j.user_id
ORDER BY j.id DESC
LIMIT $1;

-- name: DeletePythonJobsBefore :execrows
DELETE FROM python_jobs WHERE status <> 'running' AND finished_at < sqlc.arg(before)::timestamptz;
