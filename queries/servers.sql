-- name: ListServers :many
SELECT s.id, s.name, s.host, s.port, s.host_key, s.note, s.created_at,
    coalesce(array_agg(p.folder ORDER BY p.folder) FILTER (WHERE p.id IS NOT NULL), '{}')::text[] AS folders
FROM servers s LEFT JOIN projects p ON p.server_id = s.id
GROUP BY s.id ORDER BY s.name;

-- name: GetServer :one
SELECT s.id, s.name, s.host, s.port, s.host_key, s.note, s.created_at,
    coalesce(array_agg(p.folder ORDER BY p.folder) FILTER (WHERE p.id IS NOT NULL), '{}')::text[] AS folders
FROM servers s LEFT JOIN projects p ON p.server_id = s.id
WHERE s.id = $1 GROUP BY s.id;

-- name: GetServerByID :one
SELECT * FROM servers WHERE id = $1;

-- name: CreateServer :one
INSERT INTO servers (name, host, port, note) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: UpdateServer :one
-- host yoki port ózgarsa — tasdiqlangan host kaliti óçadi; moved — şu serverdagi proyektlarning qóllanganlarini
-- óçiriş uçun.
WITH old AS (SELECT id, host, port FROM servers WHERE servers.id = sqlc.arg(id) FOR UPDATE)
UPDATE servers s SET name = sqlc.arg(name), host = sqlc.arg(host), port = sqlc.arg(port), note = sqlc.arg(note),
    host_key = CASE WHEN old.host = sqlc.arg(host) AND old.port = sqlc.arg(port) THEN s.host_key ELSE '' END
FROM old WHERE s.id = old.id
RETURNING (old.host <> sqlc.arg(host) OR old.port <> sqlc.arg(port))::boolean AS moved;

-- name: DeleteServerDBApplied :exec
DELETE FROM db_applied WHERE project_id IN (SELECT p.id FROM projects p WHERE p.server_id = $1);

-- name: DeleteServerLogApplied :exec
DELETE FROM log_applied WHERE project_id IN (SELECT p.id FROM projects p WHERE p.server_id = $1);

-- name: DeleteServer :execrows
DELETE FROM servers WHERE id = $1;

-- name: SetServerHostKey :exec
UPDATE servers SET host_key = $2 WHERE id = $1;
