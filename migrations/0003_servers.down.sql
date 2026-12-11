DELETE FROM db_applied;
ALTER TABLE db_applied DROP CONSTRAINT db_applied_pkey, DROP COLUMN conf_text, ADD COLUMN target text NOT NULL,
    ADD PRIMARY KEY (project_id, target);
DROP INDEX projects_server_id_idx;
ALTER TABLE projects DROP COLUMN server_id;
DROP TABLE servers;
