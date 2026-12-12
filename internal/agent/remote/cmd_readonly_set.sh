# Server: deploy_readonly rolini yaratadi yoki holatini tiklaydi ($1 — BYPASSRLS 0|1). Doimiy parol yöq: rol
# parolsiz yaratiladi, lens har sörovdan oldin 10 daqiqalik parol oladi (cmd_readonly_session).
# Asli — ruvex-deploy commands/common/postgresql_readonly_set.sh.
set -euo pipefail
root_kerak
pg_readonly_set "$1"
