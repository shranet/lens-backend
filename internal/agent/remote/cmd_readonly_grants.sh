# Server: deploy_readonly ruxsatlari QOIDALAR bo'yicha (pg_hba bloki, ustun darajasidagi GRANT).
# Asli — ruvex-deploy commands/common/postgresql_readonly_grants.sh.
set -euo pipefail
root_kerak
pg_readonly_grants "$(b64_och QOIDALAR)"
