# Server: deploy_readonly ga yangi sessiya paroli — 10 daqiqa amal qiladi (VALID UNTIL), serverda saqlanmaydi.
# Kodlar cmd_readonly_set bilan bir xil: 3 — root yöq, 4 — PostgreSQL yöq, 5 — rol yöq (yoki deploy niki emas).
set -euo pipefail
root_kerak
pg_tayyorligi
if ! pg_ro_bormi || pg_ro_begonami; then
  echo "XATO: $PG_RO_USER yöq yoki uni deploy yaratmagan"
  exit 5
fi
muddat=$(pg_ro_muddat 10)
parol=$(openssl rand -hex 24)
pg_ro_parol_qoy "$parol" "$muddat"
printf 'PG_READONLY_USER=%s\nPG_READONLY_PASSWORD=%s\nPG_READONLY_UNTIL=%s\n' "$PG_RO_USER" "$parol" "$muddat"
