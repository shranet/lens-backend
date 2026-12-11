-- name: CreateToken :one
INSERT INTO mcp_tokens (user_id, name, prefix, token_hash) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: ListTokens :many
-- OAuth ruxsati — tirik refresh tokeni bor ekan kórinadi (aks holda u allaqaçon ólik).
SELECT t.id, t.name, t.prefix, t.created_at, t.last_used_at, (t.client_id IS NOT NULL)::boolean AS oauth
FROM mcp_tokens t
WHERE t.user_id = $1 AND t.revoked_at IS NULL
  AND (t.client_id IS NULL OR EXISTS (SELECT 1 FROM oauth_refresh_tokens r
                                      WHERE r.token_id = t.id AND r.used_at IS NULL AND r.expires_at > now()))
ORDER BY t.id;

-- name: RevokeToken :execrows
UPDATE mcp_tokens SET revoked_at = now() WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: RevokeUserTokens :exec
UPDATE mcp_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL;

-- name: GetTokenUser :one
SELECT u.*, t.id AS token_id, t.expires_at AS token_expires_at FROM mcp_tokens t JOIN users u ON u.id = t.user_id
WHERE t.token_hash = $1 AND t.revoked_at IS NULL AND u.blocked_at IS NULL AND (t.expires_at IS NULL OR t.expires_at > now());

-- name: TouchToken :exec
UPDATE mcp_tokens SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');

-- name: CreateSSHKey :one
INSERT INTO ssh_keys (user_id, public_key, fingerprint, comment) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: ListSSHKeys :many
SELECT * FROM ssh_keys WHERE user_id = $1 ORDER BY id;

-- name: DeleteSSHKey :execrows
DELETE FROM ssh_keys WHERE id = $1 AND user_id = $2;
