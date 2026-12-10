# Server: deploy_readonly user va paroli (3 — root yóq, 4 — PostgreSQL yóq, 5 — rol yóq).
# Asli — ruvex-deploy commands/common/postgresql_readonly_get.sh.
set -euo pipefail
root_kerak
pg_tayyorligi
parol=$(sir_ol "$PG_RO_SIRLAR" "$PG_RO_KALIT")
if [ -z "$parol" ] || ! pg_ro_bormi; then
  echo "XATO: $PG_RO_USER yo'q"
  exit 5
fi
printf 'PG_READONLY_USER=%s\nPG_READONLY_PASSWORD=%s\n' "$PG_RO_USER" "$parol"
