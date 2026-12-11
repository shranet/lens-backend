-- MCP OAuth 2.1 (Claude Code: `claude mcp add --transport http slens <origin>/mcp` → /mcp → Authenticate).
-- Mijozlar — dinamik róyxatdan ótgan (RFC 7591) public mijozlar, redirect faqat loopback.
-- Ruxsat (grant) — mcp_tokens qatori (client_id bilan): access token şu qatorda (har refresh da hash almaşadi),
-- Profil «Tokenlar» ró'yxatida kórinadi va óşa yerdan bekor qilinadi. Kod va refresh tokenlar — faqat hash.

CREATE TABLE oauth_clients (
    id            text PRIMARY KEY,
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    redirect_uris text[] NOT NULL CHECK (cardinality(redirect_uris) BETWEEN 1 AND 10),
    created_at    timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE mcp_tokens
    ADD COLUMN client_id  text REFERENCES oauth_clients (id) ON DELETE CASCADE,
    ADD COLUMN resource   text,
    ADD COLUMN expires_at timestamptz,
    ADD CONSTRAINT mcp_tokens_oauth_check CHECK ((client_id IS NULL) = (expires_at IS NULL));
-- ON DELETE CASCADE (oauth_clients) va işlatilmagan mijozlarni tozalaş (NOT EXISTS) client_id bo'yicha qidiradi.
CREATE INDEX mcp_tokens_client_idx ON mcp_tokens (client_id) WHERE client_id IS NOT NULL;

-- Bir martalik kod (60 s). Işlatilgan kod qayta kelsa — undan berilgan ruxsat (token_id) bekor qilinadi, şu sababli
-- işlatilgandan keyin ham biroz saqlanadi. Jadval kiçik (tez tozalanadi) — FK larga indeks kerak emas.
CREATE TABLE oauth_codes (
    code_hash      bytea PRIMARY KEY,
    client_id      text NOT NULL REFERENCES oauth_clients (id) ON DELETE CASCADE,
    user_id        bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    redirect_uri   text NOT NULL,
    code_challenge text NOT NULL,
    resource       text NOT NULL,
    scope          text NOT NULL,
    expires_at     timestamptz NOT NULL,
    used_at        timestamptz,
    token_id       bigint
);

-- Refresh tokenlar (rotatsiya): işlatilgani used_at bilan qoladi — qayta kelsa butun ruxsat bekor qilinadi.
CREATE TABLE oauth_refresh_tokens (
    token_hash bytea PRIMARY KEY,
    token_id   bigint NOT NULL REFERENCES mcp_tokens (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
-- ON DELETE CASCADE (mcp_tokens) va Profil ró'yxatidagi "ruxsat hali tirikmi" tekşiruvi.
CREATE INDEX oauth_refresh_tokens_token_idx ON oauth_refresh_tokens (token_id);
