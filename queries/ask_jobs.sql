-- name: CreateAskJob :one
INSERT INTO ask_jobs (user_id, project_id, question, status) VALUES ($1, $2, $3, 'queued') RETURNING id;

-- name: CountUserAsksSince :one
SELECT count(*) FROM ask_jobs WHERE user_id = $1 AND created_at > sqlc.arg(since)::timestamptz;

-- name: GetUserActiveAsk :one
SELECT id FROM ask_jobs WHERE user_id = $1 AND status IN ('queued', 'running') ORDER BY id LIMIT 1;

-- name: ClaimAskJob :one
-- Eng eski navbatdagi savol (bir neça worker — SKIP LOCKED).
WITH j AS (SELECT id FROM ask_jobs WHERE status = 'queued' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
UPDATE ask_jobs a SET status = 'running', started_at = now()
FROM j, projects p
WHERE a.id = j.id AND p.id = a.project_id
RETURNING a.id, a.question, p.folder;

-- name: FinishAskJob :exec
UPDATE ask_jobs SET status = $2, answer = $3, error = $4, cost_usd = $5, turns = $6, duration_ms = $7, finished_at = now()
WHERE id = $1;

-- name: FailRunningAsks :exec
-- Backend qayta işga tuşdi — tugallanmay qolganlar.
UPDATE ask_jobs SET status = 'error', error = 'server qayta işga tuşdi — savolni qayta bering', finished_at = now()
WHERE status = 'running';

-- name: GetAskJob :one
-- Faqat egasiga; ahead — oldindagi navbat.
SELECT a.id, a.status, a.answer, a.error, a.cost_usd, a.turns, a.duration_ms, a.created_at, p.folder,
       (SELECT count(*) FROM ask_jobs q WHERE q.status = 'queued' AND q.id < a.id)::bigint AS ahead
FROM ask_jobs a JOIN projects p ON p.id = a.project_id
WHERE a.id = $1 AND a.user_id = $2;
