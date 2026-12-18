-- python_run rejimlari (owner qarori 2026-12-18): standartdan boşqa rejim (uzun, tun) faqat admin va admin panelda
-- proyektga bergan muddatli ruxsat bilan. Işlar tarixi va natijasi bazada (backend restartdan keyin ham körinadi),
-- töliq stdout/stderr — agentda; ikkalasi 1 hafta saqlanadi.
CREATE TABLE python_grants (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id bigint NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    mode       text NOT NULL CHECK (mode IN ('uzun', 'tun')),
    granted_by bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    revoked_at timestamptz,
    revoked_by bigint REFERENCES users (id) ON DELETE SET NULL
);
COMMENT ON TABLE python_grants IS 'python_run uzun rejimiga ruxsat: proyekt, rejim, muddat; öçirilsa revoked_at';
-- Proyekt va rejim böyiça bitta amaldagi ruxsat (yangisi eskisini öçiradi); ActivePythonGrant va projects FK şu indeks.
CREATE UNIQUE INDEX python_grants_active_idx ON python_grants (project_id, mode) WHERE revoked_at IS NULL;
-- projects FK (ON DELETE CASCADE): öçirilgan ruxsatlar ham.
CREATE INDEX python_grants_project_idx ON python_grants (project_id);

CREATE TABLE python_jobs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agent_id    text CHECK (agent_id ~ '^[0-9a-f]{12}$'),
    user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    project_id  bigint NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    grant_id    bigint REFERENCES python_grants (id) ON DELETE SET NULL,
    mode        text NOT NULL CHECK (mode IN ('standart', 'uzun', 'tun')),
    code        text NOT NULL CHECK (octet_length(code) BETWEEN 1 AND 20480),
    status      text NOT NULL CHECK (status IN ('running', 'ok', 'error', 'timeout', 'oom', 'killed', 'lost')),
    exit_code   integer,
    stdout      text NOT NULL CHECK (octet_length(stdout) <= 40000),
    stderr      text NOT NULL CHECK (octet_length(stderr) <= 8192),
    truncated   boolean NOT NULL,
    queries     integer NOT NULL,
    rows        integer NOT NULL,
    duration_ms bigint,
    stopped_by  text NOT NULL CHECK (length(stopped_by) <= 100),
    created_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
COMMENT ON TABLE python_jobs IS 'python_run işlari: running → ok|error|timeout|oom|killed|lost; 1 hafta saqlanadi';
COMMENT ON COLUMN python_jobs.agent_id IS 'agentdagi iş id si (töliq log, töxtatiş); NULL — agent hali boşlamagan';
COMMENT ON COLUMN python_jobs.stdout IS 'AI ga qaytgan qism (32 KB); töliq log — agentda';
COMMENT ON COLUMN python_jobs.stopped_by IS 'kim töxtatdi: admin login, "ai" yoki "ruxsat tugadi"; böş — töxtatilmagan';
-- Bir vaqtda: user başiga bitta standart iş, proyekt başiga bitta uzun iş (poyga — unikal indeks hal qiladi).
CREATE UNIQUE INDEX python_jobs_user_running_idx ON python_jobs (user_id) WHERE status = 'running' AND mode = 'standart';
CREATE UNIQUE INDEX python_jobs_project_running_idx ON python_jobs (project_id) WHERE status = 'running' AND mode <> 'standart';
-- users va projects FK (ON DELETE CASCADE). grant_id ga indeks yöq: ruxsat faqat proyekt bilan birga öçadi (işlari
-- ham öşanda öçadi), jadval esa 1 haftalik.
CREATE INDEX python_jobs_user_idx ON python_jobs (user_id);
CREATE INDEX python_jobs_project_idx ON python_jobs (project_id);
