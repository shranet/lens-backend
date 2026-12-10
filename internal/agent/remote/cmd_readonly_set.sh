# Server: deploy_readonly rolini yaratadi yoki holatini tiklaydi ($1 — ROTATE 0|1, $2 — BYPASSRLS 0|1).
# Asli — ruvex-deploy commands/common/postgresql_readonly_set.sh.
set -euo pipefail
root_kerak
pg_readonly_set "$1" "$2"
