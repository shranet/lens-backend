# shellcheck shell=bash disable=SC2034,SC2154
# Server tomoni (VDS): PostgreSQL hostda (distributiv paketi) — lib/remote/pg.sh uchun ulanish.
pg_tayyorligi() { bor psql || { echo "XATO: postgresql o'rnatilmagan (avval setup.sh)"; exit 4; }; }
psql_root() { (cd /tmp && root_bilan runuser -u postgres -- psql -v ON_ERROR_STOP=1 -qtAX -d "${1:-postgres}"); }
pg_parol_ishlaydimi() {
  PGPASSWORD="$2" PGCONNECT_TIMEOUT=5 psql -h 127.0.0.1 -U "$1" -d "$db" -qtAXc 'SELECT 1' >/dev/null 2>&1
}
pg_dump_root() { (cd /tmp && root_bilan runuser -u postgres -- pg_dump -Fc -d "$1"); }
pg_hba_oqi() { root_bilan cat "$1"; }
pg_hba_yoz() { root_bilan tee "$1" >/dev/null; }
pg_ro_mijoz_manzili() { printf '127.0.0.1/32'; }
pg_ro_ulanadimi() { pg_parol_ishlaydimi "$@"; }
