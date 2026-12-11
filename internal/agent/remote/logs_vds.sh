# shellcheck shell=bash disable=SC2034,SC2154
# Server tomoni (VDS): log manbalari hostdagi fayllarda (nginx, PostgreSQL, Redis — distributiv paketlari) — logs.sh uchun.
# Fayllar logrotate bilan aylanadi: joriy va oldingi (.1) fayl o'qiladi, eskisi (.gz) — yo'q.

# Manba bormi (cmd_logs_read manba_kerak dinamik çaqiradi: "${manba}_bormi").
pg_bormi() { bor psql; }
redis_bormi() { bor redis-server; }
nginx_bormi() { bor nginx; }

# ikki_fayl FAYL: FAYL.1 va FAYL (eskisidan yangisiga), oxirgi LOG_XOM_MAX qator.
# shellcheck disable=SC2016  # $1 ichki sh da
ikki_fayl() { root_bilan sh -c 'cat "$1.1" "$1" 2>/dev/null; true' sh "$1" | tail -n "$LOG_XOM_MAX"; }

# nginx_access_xom: oxirgi SONIYA dagi access qatorlari (log_format deploy: 3-maydon "[ISO vaqt]"). Eski formatdagi
# qatorlar (nginx_tune dan oldin) tushib qoladi — ularda host yo'q.
nginx_access_xom() {
  ikki_fayl /var/log/nginx/access.log | awk -v c="$(log_vaqti "$SONIYA" '%Y-%m-%dT%H:%M:%S')" 'substr($3, 2, 19) >= c'
}

# nginx_error_xom: oxirgi SONIYA dagi error qatorlari ("YYYY/MM/DD HH:MM:SS [daraja] ...").
nginx_error_xom() {
  ikki_fayl /var/log/nginx/error.log | awk -v c="$(log_vaqti "$SONIYA" '%Y/%m/%d %H:%M:%S')" 'substr($0, 1, 19) >= c'
}

# pg_log_xom: oxirgi SONIYA dagi PostgreSQL logi (eng yangi versiya klasteri; vaqt log_timezone da).
pg_log_xom() {
  local fayl tz
  fayl=$(root_bilan sh -c 'ls -1 /var/log/postgresql/postgresql-*-main.log 2>/dev/null' | sort -V | tail -n 1)
  [ -n "$fayl" ] || return 0
  tz=$(printf 'SHOW log_timezone;\n' | psql_root 2>/dev/null || echo UTC)
  ikki_fayl "$fayl" | awk -v c="$(log_vaqti "$SONIYA" '%Y-%m-%d %H:%M:%S' "$tz")" '
    /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9] / { k = substr($0, 1, 19) >= c }
    k'
}

# redis_log_xom: Redis logi (o'z vaqt formati — oxirgi qatorlar, SONIYA siz).
redis_log_xom() { ikki_fayl /var/log/redis/redis-server.log; }

# ssl_muddati DOMEN: sertifikat tugash sanasi (Let's Encrypt).
ssl_muddati() {
  local f=/etc/letsencrypt/live/$1/fullchain.pem
  if root_bilan test -f "$f"; then
    printf 'SSL %s' "$(root_bilan openssl x509 -enddate -noout -in "$f" 2>/dev/null | cut -d= -f2)"
  else
    printf 'SSL yo%sq (http)' "'"
  fi
}
