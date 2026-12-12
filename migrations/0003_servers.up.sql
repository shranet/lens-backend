-- Serverlar (admin qöşadi): proyektga köpi bilan bitta server, serverda köp proyekt. db-read/log-read — proyekt
-- serveriga. host_key — admin tasdiqlagan host kalitlari ("tur base64" har qatorda); böş — agent ulanmaydi.
CREATE TABLE servers (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9-]{0,39}$'),
    host       text NOT NULL,
    port       integer NOT NULL DEFAULT 22 CHECK (port BETWEEN 1 AND 65535),
    host_key   text NOT NULL DEFAULT '',
    note       text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (host, port)
);

ALTER TABLE projects ADD COLUMN server_id bigint REFERENCES servers (id) ON DELETE RESTRICT;
-- ON DELETE RESTRICT tekşiruvi (server öçirilganda) va «şu serverdagi proyektlar» sörovi.
CREATE INDEX projects_server_id_idx ON projects (server_id);

-- Qöllaş endi target emas, proyekt serveriga; matn ham saqlanadi (agent DB sörovida git ni emas, şuni öqiydi).
DELETE FROM db_applied;
ALTER TABLE db_applied DROP CONSTRAINT db_applied_pkey, DROP COLUMN target, ADD COLUMN conf_text text NOT NULL,
    ADD PRIMARY KEY (project_id);
