-- name: CreateProject :exec
INSERT INTO projects (folder) VALUES ($1) ON CONFLICT (folder) DO NOTHING;

-- name: GetProject :one
SELECT * FROM projects WHERE folder = $1;

-- name: DeleteProject :execrows
DELETE FROM projects WHERE folder = $1;

-- name: ListProjects :many
SELECT * FROM projects ORDER BY folder;

-- name: ListUserProjects :many
SELECT p.* FROM projects p JOIN project_members m ON m.project_id = p.id WHERE m.user_id = $1 ORDER BY p.folder;

-- name: IsMember :one
SELECT EXISTS (SELECT 1 FROM project_members WHERE project_id = $1 AND user_id = $2);

-- name: ListMembers :many
SELECT u.id, u.login, u.name FROM project_members m JOIN users u ON u.id = m.user_id
WHERE m.project_id = $1 ORDER BY u.login;

-- name: DeleteMembers :exec
DELETE FROM project_members WHERE project_id = $1;

-- name: AddMembers :exec
INSERT INTO project_members (project_id, user_id)
SELECT $1, unnest(sqlc.arg(user_ids)::bigint[]) ON CONFLICT DO NOTHING;

-- name: SetDBApplied :exec
INSERT INTO db_applied (project_id, conf_sha, conf_text, applied_by) VALUES ($1, $2, $3, $4)
ON CONFLICT (project_id) DO UPDATE SET conf_sha = EXCLUDED.conf_sha, conf_text = EXCLUDED.conf_text,
    applied_by = EXCLUDED.applied_by, applied_at = now();

-- name: GetDBApplied :one
SELECT conf_sha, conf_text, applied_at FROM db_applied WHERE project_id = $1;

-- name: ListServerDBApplied :many
-- Şu serverdagi boşqa proyektlarning qöllangan db-read.conf matnlari («Qöllaş» da birlaştiriladi).
SELECT p.folder, a.conf_text FROM db_applied a JOIN projects p ON p.id = a.project_id
WHERE p.server_id = sqlc.arg(server_id) AND p.id <> sqlc.arg(except_id) ORDER BY p.folder;

-- name: UpdateProjectServer :exec
UPDATE projects SET server_id = $2 WHERE id = $1;

-- name: DeleteProjectDBApplied :exec
DELETE FROM db_applied WHERE project_id = $1;

-- name: DeleteProjectLogApplied :exec
DELETE FROM log_applied WHERE project_id = $1;

-- name: ListProjectServers :many
SELECT p.folder, s.id, s.name FROM projects p JOIN servers s ON s.id = p.server_id;

-- name: InsertAudit :exec
INSERT INTO audit_log (user_id, user_login, folder, action, ok, detail) VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListAudit :many
SELECT * FROM audit_log WHERE sqlc.arg(before)::bigint = 0 OR id < sqlc.arg(before)::bigint
ORDER BY id DESC LIMIT sqlc.arg(lim)::int;

-- name: SetLogApplied :exec
INSERT INTO log_applied (project_id, log_project, conf_sha, conf_text, applied_by) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (project_id) DO UPDATE SET log_project = EXCLUDED.log_project, conf_sha = EXCLUDED.conf_sha,
    conf_text = EXCLUDED.conf_text, applied_by = EXCLUDED.applied_by, applied_at = now();

-- name: GetLogApplied :one
SELECT log_project, conf_sha, conf_text, applied_at FROM log_applied WHERE project_id = $1;

-- name: DeleteUserMemberships :exec
DELETE FROM project_members WHERE user_id = $1;

-- name: AddUserMemberships :execrows
-- Admin qöşgan proyektlardan (folder böyiça); qatorlar soni — topilganlari (yöq folder — rad etiladi).
INSERT INTO project_members (project_id, user_id)
SELECT p.id, sqlc.arg(user_id) FROM projects p WHERE p.folder = ANY (sqlc.arg(folders)::text[])
ON CONFLICT DO NOTHING;
