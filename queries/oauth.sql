-- name: CreateOAuthClient :exec
INSERT INTO oauth_clients (id, name, redirect_uris) VALUES ($1, $2, $3);

-- name: GetOAuthClient :one
SELECT * FROM oauth_clients WHERE id = $1;

-- name: DeleteUnusedOAuthClients :exec
-- Bir kundan eski, heç qaçon token olmagan mijozlar (DCR qayta-qayta çaqirilsa yiğilib qolmasin).
DELETE FROM oauth_clients c WHERE c.created_at < now() - interval '1 day'
  AND NOT EXISTS (SELECT 1 FROM mcp_tokens t WHERE t.client_id = c.id);

-- name: CreateOAuthCode :exec
INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, resource, scope, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetOAuthCodeForUpdate :one
SELECT * FROM oauth_codes WHERE code_hash = $1 FOR UPDATE;

-- name: UseOAuthCode :exec
UPDATE oauth_codes SET used_at = now(), token_id = $2 WHERE code_hash = $1;

-- name: DeleteOldOAuthCodes :exec
DELETE FROM oauth_codes WHERE expires_at < now() - interval '1 hour';

-- name: CreateOAuthToken :one
INSERT INTO mcp_tokens (user_id, name, prefix, token_hash, client_id, resource, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: RotateOAuthToken :exec
UPDATE mcp_tokens SET prefix = $2, token_hash = $3, expires_at = $4 WHERE id = $1;

-- name: RevokeTokenByID :exec
UPDATE mcp_tokens SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL;

-- name: GetOAuthAccessToken :one
SELECT id, client_id FROM mcp_tokens WHERE token_hash = $1 AND client_id IS NOT NULL;

-- name: CreateOAuthRefresh :exec
INSERT INTO oauth_refresh_tokens (token_hash, token_id, expires_at) VALUES ($1, $2, $3);

-- name: GetOAuthRefreshForUpdate :one
SELECT r.token_hash, r.token_id, r.expires_at, r.used_at, t.client_id, t.resource, t.revoked_at, t.user_id,
       u.blocked_at
FROM oauth_refresh_tokens r
JOIN mcp_tokens t ON t.id = r.token_id
JOIN users u ON u.id = t.user_id
WHERE r.token_hash = $1
FOR UPDATE OF r;

-- name: UseOAuthRefresh :exec
UPDATE oauth_refresh_tokens SET used_at = now() WHERE token_hash = $1;

-- name: DeleteOldOAuthRefresh :exec
DELETE FROM oauth_refresh_tokens WHERE expires_at < now();
