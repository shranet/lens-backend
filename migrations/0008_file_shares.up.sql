-- Fayl ulaşiş: admin proyekt faylini login siz yuklab olinadigan havola bilan ulaşadi (token, muddat). Bazada faqat
-- token xeşi; havola faqat yaratilganda körsatiladi. Öçirilsa — revoked_at.
CREATE TABLE file_shares (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id       bigint NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    path             text NOT NULL CHECK (length(path) BETWEEN 1 AND 2100),
    token_hash       bytea NOT NULL UNIQUE,
    created_by       bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz NOT NULL CHECK (expires_at > created_at),
    revoked_at       timestamptz,
    revoked_by       bigint REFERENCES users (id) ON DELETE SET NULL,
    downloads        integer NOT NULL,
    last_download_at timestamptz
);
COMMENT ON TABLE file_shares IS 'proyekt faylini login siz yuklab oliş havolasi: token xeşi, muddat, yuklab olişlar soni';
COMMENT ON COLUMN file_shares.path IS 'proyekt papkasi içidagi yöl (fayl köçirilsa yoki öçsa havola işlamaydi)';
-- projects FK (ON DELETE CASCADE) va proyekt havolalari röyxati.
CREATE INDEX file_shares_project_idx ON file_shares (project_id);
