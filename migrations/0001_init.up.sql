-- lens (shranet): userlar, proyektlar, aʼzolik, sessiyalar, MCP tokenlar, SSH kalitlar, qóllangan ruxsatlar, audit.

CREATE TABLE users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    login         text NOT NULL UNIQUE CHECK (login ~ '^[a-z0-9][a-z0-9-]{0,30}$'),
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    password_hash text NOT NULL,
    is_admin      boolean NOT NULL DEFAULT false,
    blocked_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE projects (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    folder     text NOT NULL UNIQUE CHECK (folder ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE project_members (
    project_id bigint NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, user_id)
);
-- ON DELETE CASCADE (users) va "mening proyektlarim" sórovi user_id bo'yicha qidiradi.
CREATE INDEX project_members_user_idx ON project_members (user_id);

CREATE TABLE web_sessions (
    token_hash bytea PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX web_sessions_user_idx ON web_sessions (user_id);

CREATE TABLE mcp_tokens (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    prefix       text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);
CREATE INDEX mcp_tokens_user_idx ON mcp_tokens (user_id);

CREATE TABLE ssh_keys (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    public_key  text NOT NULL CHECK (length(public_key) <= 16384),
    fingerprint text NOT NULL,
    comment     text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, fingerprint)
);

-- Serverda oxirgi muvaffaqiyatli «Qóllaş»: qaysi db-read.conf (sha256) qóllangan.
CREATE TABLE db_applied (
    project_id bigint NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    target     text NOT NULL,
    conf_sha   text NOT NULL,
    applied_by bigint REFERENCES users (id) ON DELETE SET NULL,
    applied_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, target)
);

-- Audit: kim, qachon, qaysi proyektda nima qildi (DB sórov — SQL bilan, loglar — parametrlar, log matnisiz).
CREATE TABLE audit_log (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at         timestamptz NOT NULL DEFAULT now(),
    user_id    bigint REFERENCES users (id) ON DELETE SET NULL,
    user_login text NOT NULL DEFAULT '',
    folder     text NOT NULL DEFAULT '',
    action     text NOT NULL,
    ok         boolean NOT NULL DEFAULT true,
    detail     jsonb NOT NULL DEFAULT '{}'
);
