-- log-read.conf: admin «Qöllaş» bosgan qiymat. Loglar git dagi oxirgi faylni emas, faqat şuni işlatadi (AI faylni
-- özgartirib öşa serverdagi boşqa proyekt loglarini öqiy olmasin).
CREATE TABLE log_applied (
    project_id  bigint PRIMARY KEY REFERENCES projects (id) ON DELETE CASCADE,
    log_project text NOT NULL,
    conf_sha    text NOT NULL,
    applied_by  bigint REFERENCES users (id) ON DELETE SET NULL,
    applied_at  timestamptz NOT NULL DEFAULT now()
);
