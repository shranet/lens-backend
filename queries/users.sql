-- name: CreateUser :one
INSERT INTO users (login, name, password_hash, is_admin) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByLogin :one
SELECT * FROM users WHERE login = $1;

-- name: ListUsers :many
SELECT u.*, coalesce(array_agg(p.folder ORDER BY p.folder) FILTER (WHERE p.folder IS NOT NULL), '{}')::text[] AS folders
FROM users u
LEFT JOIN project_members m ON m.user_id = u.id
LEFT JOIN projects p ON p.id = m.project_id
GROUP BY u.id
ORDER BY u.login;

-- name: UpdateUserName :exec
UPDATE users SET name = $2 WHERE id = $1;

-- name: UpdateUserAdmin :exec
UPDATE users SET is_admin = $2 WHERE id = $1;

-- name: UpdateUserBlocked :exec
UPDATE users SET blocked_at = CASE WHEN sqlc.arg(blocked)::boolean THEN coalesce(blocked_at, now()) END WHERE id = $1;

-- name: UpdateUserPassword :exec
UPDATE users SET password_hash = $2 WHERE id = $1;

-- name: CountActiveAdmins :one
SELECT count(*) FROM users WHERE is_admin AND blocked_at IS NULL;

-- name: CreateSession :exec
INSERT INTO web_sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3);

-- name: GetSessionUser :one
SELECT u.* FROM web_sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now() AND u.blocked_at IS NULL;

-- name: DeleteSession :exec
DELETE FROM web_sessions WHERE token_hash = $1;

-- name: DeleteUserSessions :exec
DELETE FROM web_sessions WHERE user_id = $1;

-- name: DeleteOtherSessions :exec
DELETE FROM web_sessions WHERE user_id = $1 AND token_hash <> $2;

-- name: DeleteExpiredSessions :exec
DELETE FROM web_sessions WHERE expires_at < now();
