DROP TABLE oauth_refresh_tokens;
DROP TABLE oauth_codes;
DELETE FROM mcp_tokens WHERE client_id IS NOT NULL;
ALTER TABLE mcp_tokens DROP CONSTRAINT mcp_tokens_oauth_check, DROP COLUMN expires_at, DROP COLUMN resource,
    DROP COLUMN client_id;
DROP TABLE oauth_clients;
