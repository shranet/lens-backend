-- Tahlilçi savollari (MCP project_ask): navbat va natija. Javob — tozalangan (kod va token yóq). Savolni va javobni
-- faqat uni bergan user kóradi (user_id).
CREATE TABLE ask_jobs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    project_id  bigint NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    question    text NOT NULL CHECK (length(question) BETWEEN 1 AND 2000),
    status      text NOT NULL CHECK (status IN ('queued', 'running', 'done', 'error')),
    answer      text CHECK (length(answer) <= 25000),
    error       text CHECK (length(error) <= 2000),
    cost_usd    double precision,
    turns       integer,
    duration_ms bigint,
    created_at  timestamptz NOT NULL DEFAULT now(),
    started_at  timestamptz,
    finished_at timestamptz
);
COMMENT ON TABLE ask_jobs IS 'MCP project_ask: navbat (queued → running → done|error), javob va sarf';
COMMENT ON COLUMN ask_jobs.answer IS 'tahlilçi javobi, kod bloklari va token olib taşlangan';
-- Kunlik limit (user, oxirgi 24 soat), faol savol va users FK (ON DELETE CASCADE).
CREATE INDEX ask_jobs_user_idx ON ask_jobs (user_id, created_at);
-- projects FK (ON DELETE CASCADE).
CREATE INDEX ask_jobs_project_idx ON ask_jobs (project_id);
-- Navbat: eng eski queued (ClaimAskJob) va navbatdagi órin.
CREATE INDEX ask_jobs_queued_idx ON ask_jobs (id) WHERE status = 'queued';
