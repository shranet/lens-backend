-- log-read.conf matni ham saqlanadi: Graylog manzili, stream lar va maydon qoidalari faqat admin «Qöllaş» qilgan
-- matndan olinadi (git dagi oxirgi fayldan emas). Eski qatorlarda böş — graylog uçun qayta «Qöllaş» kerak.
ALTER TABLE log_applied ADD COLUMN conf_text text NOT NULL DEFAULT '';
ALTER TABLE log_applied ALTER COLUMN conf_text DROP DEFAULT;
