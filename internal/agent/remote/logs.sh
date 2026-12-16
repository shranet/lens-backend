# shellcheck shell=bash disable=SC2034,SC2154
# Server tomoni: loyiha loglari va holati (commands/common/logs_read, log_ro.sh) — umumiy qism. Manbani öqiş usuli
# (fayl yoki tizim docker idagi konteyner) — logs_vds.sh | logs_local.sh. Hamma matn log_chiqar dan ötadi: avval sirlar
# va şaxsiy ma'lumot maskalanadi, keyin qidiruv (aksinça bölsa qidiruv sirni harfma-harf topiş vositasi bölardi).
# Faqat öqiş: serverda heç narsa yozilmaydi va özgarmaydi.

LOG_QATOR_MAX=2000        # bitta qator (belgi)
LOG_HAJM_MAX=262144       # bitta bölim çiqişi (bayt)
LOG_XOM_MAX=200000        # maskalaşdan oldin köpi bilan şunça oxirgi qator (yuk çegarasi)

# log_vaqti SONIYA FORMAT [TZ]: hozirdan SONIYA oldingi vaqt (log qatorlari bilan matn sifatida soliştiriş uçun).
log_vaqti() { TZ=${3:-$(cat /etc/timezone 2>/dev/null || echo UTC)} date -d "@$(( $(date +%s) - $1 ))" "+$2"; }

# log_sirlari: maskalanadigan aniq qiymatlar, uzunidan qisqasiga (qisqasi uzunining bir qismini buzmasin). Serverdagi
# HAMMA loyihalarniki: app env laridagi sirga öxşaş kalitlar, .deploy/secrets.env (DB/Redis parollari, random sirlar),
# files/ (operator sirlari fayl sifatida), /etc/deploy/*.env. 8 belgidan qisqasi — oddiy söz bölişi mumkin, olinmaydi.
log_sirlari() {
  {
    root_bilan sh -c 'cat /opt/*/env/*.env 2>/dev/null' \
      | sed -n -E 's/^[A-Za-z0-9_]*(PASS|SECRET|TOKEN|KEY|DSN|AUTH|PRIVATE|CREDENTIAL|SALT|SIGN|HMAC|JWT|COOKIE|SESSION|WEBHOOK|OTP)[A-Za-z0-9_]*=//Ip'
    root_bilan sh -c 'cat /opt/*/.deploy/secrets.env /etc/deploy/*.env 2>/dev/null' | sed -n 's/^[A-Za-z_][A-Za-z0-9_]*=//p'
    root_bilan sh -c 'cat /opt/*/files/*/* 2>/dev/null'
  } | tr -d '\r' | awk 'length($0) >= 8' | sort -u | awk '{ print length($0) "\t" $0 }' | sort -rn | cut -f2-
}

# log_tozala: stdin -> stdout. Boşqaruv belgilari (terminal escape) olib taşlanadi, qator qisqartiriladi, aniq sir
# qiymatlari va naqşlar (token, parol, JWT, URL dagi login:parol, OTP kodi, karta, sörov parametrlari qiymati)
# maskalanadi. LOG_PII=1 bölmasa telefon (998, xalqaro +..., telefon nomli maydon), email va IPv4 ham qisman yaşiriladi.
log_tozala() {
  local naqshlar=(
    -e 's/(bearer|basic)[[:space:]]+[A-Za-z0-9._~+\/=-]{8,}/\1 ***/gI'
    -e 's/eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*/***jwt***/g'
    -e "s#([A-Za-z][A-Za-z0-9+.-]*://)[^/:@[:space:]\"']+:[^/@[:space:]\"']+@#\\1***:***@#g"
    -e "s/((set-)?cookie[\"']?[[:space:]]*[:=][[:space:]]*)[^\"]*/\\1***/gI"
    -e "s/([A-Za-z0-9_.-]*(pass(word|wd)?|pwd|secret|token|api[_-]?key|apikey|access[_-]?key|private[_-]?key|authorization|session(id)?|otp|pin|sms[_-]?code|verif(y|ication)[_-]?code|confirm(ation)?[_-]?code|signature|salt|hash)[\"']?[[:space:]]*[:=][[:space:]]*[\"']?)[^\"'&,;[:space:]}]+/\\1***/gI"
    -e "s/(code[\"']?[[:space:]]*[:=][[:space:]]*[\"']?)[0-9]{4,8}\\b/\\1***/gI"
    -e "s/([?&][A-Za-z0-9_.%-]{1,64}=)[^&[:space:]\"'#]+/\\1***/g"
    -e 's/\b[0-9]{4}([ -]?)[0-9]{4}\1[0-9]{4}\1[0-9]{4}\b/****card****/g'
  )
  if [ "${LOG_PII:-0}" != 1 ]; then
    naqshlar+=(
      -e 's/(\+?998)[ -]?\(?([0-9]{2})\)?[ -]?[0-9]{3}[ -]?[0-9]{2}[ -]?([0-9]{2})\b/\1\2***\3/g'
      -e 's/\+([1-9][0-9]{3})[0-9]{2,9}([0-9]{2})\b/+\1***\2/g'
      -e "s/(\\b(to|msisdn|recipient|mobile|tel|telephone|[A-Za-z0-9_]*phone[A-Za-z0-9_]*)[\"']?[[:space:]]*[:=][[:space:]]*[\"']?)\\+?([0-9]{4})[0-9]{1,9}([0-9]{2})\\b/\\1\\3***\\4/gI"
      -e "s/(\\b(to|msisdn|recipient|mobile|tel|telephone|[A-Za-z0-9_]*phone[A-Za-z0-9_]*)[\"']?[[:space:]]*[:=][[:space:]]*[\"']?)\\+?\\(?([0-9]{1,4})\\)?([ -]\\(?[0-9]{1,4}\\)?){2,6}\\b/\\1\\3***/gI"
      -e 's/\b([A-Za-z0-9])[A-Za-z0-9._%+-]*@([A-Za-z0-9-]+\.[A-Za-z0-9.-]*[A-Za-z])/\1***@\2/g'
      -e 's/\b([0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3})\.[0-9]{1,3}\b/\1.x/g'
    )
  fi
  # Sirlar röyxati awk ga 3-deskriptor orqali (argv/env da emas, diskka yozilmaydi).
  tr -d '\000-\010\013-\037\177' \
    | awk -v max="$LOG_QATOR_MAX" '
        BEGIN { while ((getline q < "/dev/fd/3") > 0) if (q != "") s[++n] = q }
        {
          for (i = 1; i <= n; i++) while ((p = index($0, s[i])) > 0) $0 = substr($0, 1, p - 1) "***" substr($0, p + length(s[i]))
          print substr($0, 1, max)
        }' 3< <(log_sirlari) \
    | sed -E "${naqshlar[@]}"
}

# log_chiqar: xom log (stdin) -> tozalaş -> qidiruv (QIDIRUV, katta-kiçik harf farqsiz, oddiy matn) -> oxirgi
# QATORLAR -> hajm çegarasi. Böş bölsa — "(böş)".
log_chiqar() {
  local natija
  natija=$(tail -n "$LOG_XOM_MAX" | log_tozala \
    | { if [ -n "$QIDIRUV" ]; then grep -iF -- "$QIDIRUV" || true; else cat; fi; } \
    | tail -n "$QATORLAR" | head -c "$LOG_HAJM_MAX")
  if [ -n "$natija" ]; then printf '%s\n' "$natija"; else echo "(böş)"; fi
}

# loyiha_bormi: loyiha şu serverga deploy qilinganmi (plan_save hujjati)?
loyiha_bormi() { root_bilan test -f "/opt/$loyiha/.deploy/plan.json"; }

# loyiha_domenlari: deploy qilingan rejadagi domenlar (routes[].domain, redirects[].from).
loyiha_domenlari() {
  root_bilan cat "/opt/$loyiha/.deploy/plan.json" 2>/dev/null \
    | sed -n -E 's/^[[:space:]]*"(domain|from)":[[:space:]]*"([a-z0-9.-]+)",?$/\2/p' | sort -u | tr '\n' ' '
}

# loyiha_bazalari: loyiha rollariga tegişli bazalar (rol izohi "deploy: project <loyiha>" — pg.sh). Belgisiz (eski)
# rollar bazalari keyingi deploy da belgilangunça körinmaydi.
loyiha_bazalari() {
  printf "SELECT d.datname FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba WHERE shobj_description(r.oid, 'pg_authid') = '%s' ORDER BY 1;\n" \
    "$(pg_loyiha_izohi "$loyiha")" | psql_root 2>/dev/null | tr '\n' ' '
}

# loyiha_konteynerlari [APP]: loyiha (compose loyihasi) konteynerlari ID lari.
loyiha_konteynerlari() {
  local filtr=(--filter "label=com.docker.compose.project=$loyiha")
  [ -n "${1:-}" ] && filtr+=(--filter "label=com.docker.compose.service=$1")
  root_bilan docker ps -a -q "${filtr[@]}" 2>/dev/null || true
}

# --- Host ilovalari (docker siz) ------------------------------------------------------------------------------
# Qölda örnatilgan (deploy tizimidan oldingi) loyihalarda ilova hostda işlaydi: systemd servis (journald) yoki cron
# (fayl logi). Röyxat — owner fayli /opt/<loyiha>/.deploy/host-apps (root egasi, guruh/boşqalar yoza olmaydi; deploy
# uni yozmaydi, AI özgartira olmaydi). Qator (bitta yaroqsiz qator — faqat özi rad, ogohlantiriş bilan):
#   NOM  unit  UNIT.service       journald (journalctl -u)
#   NOM  file  /var/log/YO'L      fayl va uning .1 i; faqat /var/log ostida (symlink ham haqiqiy yöli böyiça)

# host_ilovalari: yaroqli qatorlar "NOM unit|file QIYMAT" (file — haqiqiy yöl); rad etilganlari — stderr ga.
host_ilovalari() {
  local f="/opt/$loyiha/.deploy/host-apps" holat qator nom tur qiymat ortiq haqiqiy n=0 korilgan=" "
  rad() { echo "ogohlantiriş: host-apps $n-qator rad etildi: $1" >&2; }
  root_bilan test -f "$f" || return 0
  holat=$(root_bilan stat -c '%u %a' "$f")
  if [ "${holat%% *}" != 0 ] || [ $(( 8#${holat#* } & 8#022 )) != 0 ]; then
    echo "ogohlantiriş: $f egasi root emas yoki guruh/boşqalar yoza oladi — host ilovalari öqilmadi" >&2
    return 0
  fi
  while IFS= read -r qator || [ -n "$qator" ]; do
    n=$((n + 1))
    qator=${qator%%#*}
    nom="" tur="" qiymat="" ortiq=""
    read -r nom tur qiymat ortiq <<<"$qator" || true
    [ -z "$nom" ] && continue
    if ! [[ "$nom" =~ ^[a-z0-9][a-z0-9-]{0,40}$ ]] || [ -z "$qiymat" ] || [ -n "$ortiq" ]; then rad "format: NOM unit|file QIYMAT"; continue; fi
    case "$korilgan" in *" $nom "*) rad "takrorlangan nom $nom"; continue ;; esac
    case "$tur" in
      unit)
        [[ "$qiymat" =~ ^[A-Za-z0-9@._-]{1,200}\.service$ ]] || { rad "unit nomi"; continue; }
        haqiqiy=$qiymat ;;
      file)
        if ! [[ "$qiymat" =~ ^/var/log/[A-Za-z0-9._/-]{1,200}$ ]] || [[ "/$qiymat/" == */../* || "/$qiymat/" == */./* ]]; then
          rad "fayl faqat /var/log ostida"; continue
        fi
        haqiqiy=$(root_bilan readlink -f -- "$qiymat" 2>/dev/null || true)
        case "$haqiqiy" in /var/log/?*) ;; *) rad "fayl /var/log dan taşqariga olib çiqadi"; continue ;; esac
        if root_bilan test -e "$haqiqiy" && ! root_bilan test -f "$haqiqiy"; then rad "oddiy fayl emas"; continue; fi ;;
      *) rad "tur unit yoki file bölişi kerak"; continue ;;
    esac
    korilgan="$korilgan$nom "
    printf '%s %s %s\n' "$nom" "$tur" "$haqiqiy"
  done < <(root_bilan cat "$f")
}

# host_app_loglari: host ilovalari loglari (APP bölsa — faqat u) app_loglari formatida: "<ISO vaqt> <nom> |<matn>".
# Fayl qatorlarida vaqt bölmasligi mumkin — vaqt örnida "-" (vaqtlilardan oldin turadi); oxirgi SONIYA da özgarmagan
# fayl öqilmaydi.
host_app_loglari() {
  local nom tur qiymat chegara
  chegara=$(( $(date +%s) - SONIYA ))
  host_ilovalari | while read -r nom tur qiymat; do
    [ -z "$APP" ] || [ "$APP" = "$nom" ] || continue
    case "$tur" in
      unit)
        systemd_bormi || continue
        root_bilan journalctl -u "$qiymat" --since "@$chegara" -o short-iso-precise --utc -q --no-pager 2>/dev/null \
          | tail -n "$LOG_XOM_MAX" | awk -v n="$nom" '{ t = $1; sub(/^[^ ]+ [^ ]+ /, ""); print t " " n " | " $0 }' ;;
      file)
        [ "$(root_bilan stat -c %Y "$qiymat" 2>/dev/null || echo 0)" -ge "$chegara" ] || continue
        # shellcheck disable=SC2016  # $1 içki sh da
        root_bilan sh -c 'cat "$1.1" "$1" 2>/dev/null; true' sh "$qiymat" | tail -n "$LOG_XOM_MAX" \
          | awk -v n="$nom" '{ print "- " n " | " $0 }' ;;
    esac
  done
}

# domen_filtri DOMENLAR: nginx access qatorlari ($4 — host, log_format deploy) faqat şu domenlar.
domen_filtri() { awk -v d=" $1 " 'index(d, " " $4 " ") > 0'; }

# xato_domen_filtri DOMENLAR: nginx error qatorlari — 'host: "D"' yoki 'server: D,' böyiça.
xato_domen_filtri() {
  awk -v d="$1" 'BEGIN { n = split(d, a, " ") } { for (i = 1; i <= n; i++) if (index($0, "host: \"" a[i] "\"") || index($0, "server: " a[i] ",")) { print; next } }'
}

# pg_log_filtri BAZALAR: PostgreSQL log qatorlari (log_line_prefix '%m [%p] %q%u@%d ') faqat şu bazalarniki; prefikssiz
# davom qatorlari (köp qatorli sörov) oldingi qatorga ergaşadi. Qiymatlar (literal, DETAIL dagi "=(...)") yaşiriladi.
pg_log_filtri() {
  awk -v d=" $1 " '
    /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9] / { k = 0; if ($5 ~ /@/) k = index(d, " " substr($5, index($5, "@") + 1) " ") > 0 }
    k' | sed -E "s/'([^']|'')*'/'?'/g; s/=\\([^)]*\\)/=(?)/g"
}

# --- Bölimlar --------------------------------------------------------------------------------------------------

# umumiy_holat: konteynerlar (holat, restart, OOM, health, versiya, resurs), deploy, server, domen/SSL, bazalar.
umumiy_holat() {
  local idlar domenlar d host nom tur qiymat
  idlar=$(loyiha_konteynerlari)
  echo "## konteynerlar"
  if [ -n "$idlar" ]; then
    # shellcheck disable=SC2086
    root_bilan docker inspect -f '{{index .Config.Labels "com.docker.compose.service"}} | {{.State.Status}} | health {{if .State.Health}}{{.State.Health.Status}}{{else}}-{{end}} | restarts {{.RestartCount}} | oom {{.State.OOMKilled}} | exit {{.State.ExitCode}} | started {{.State.StartedAt}} | image {{.Config.Image}} | version {{index .Config.Labels "org.opencontainers.image.version"}} | revision {{index .Config.Labels "org.opencontainers.image.revision"}}' $idlar | sort
    echo "## resurslar (hozir)"
    # shellcheck disable=SC2086
    root_bilan docker stats --no-stream --format '{{.Name}} | cpu {{.CPUPerc}} | mem {{.MemUsage}} ({{.MemPerc}}) | pids {{.PIDs}}' $idlar | sort
  else
    echo "(konteyner yöq)"
  fi
  host=$(host_ilovalari)
  if [ -n "$host" ]; then
    echo "## host ilovalari (docker siz)"
    printf '%s\n' "$host" | while read -r nom tur qiymat; do
      case "$tur" in
        unit) echo "$nom | $qiymat | $(root_bilan systemctl show -p ActiveState,SubState,NRestarts,ExecMainStartTimestamp,MemoryCurrent "$qiymat" 2>/dev/null | tr '\n' ' ')" ;;
        file) echo "$nom | $qiymat | $(root_bilan stat -c 'hajm %s bayt | oxirgi yozuv %y' "$qiymat" 2>/dev/null || echo "fayl yöq")" ;;
      esac
    done
  fi
  echo "## deploy"
  echo "oxirgi deploy (reja): $(root_bilan date -r "/opt/$loyiha/.deploy/plan.json" '+%Y-%m-%d %H:%M:%S %z')"
  root_bilan sh -c "grep -E '^(PREV_|RELEASED_)?TAG_' '/opt/$loyiha/.env' 2>/dev/null" | sort || true
  echo "## server"
  echo "uptime: $(uptime)"
  echo "cpu: $(nproc)"
  free -m | sed 's/^/  /'
  df -h / "$(root_bilan docker info -f '{{.DockerRootDir}}' 2>/dev/null || echo /)" 2>/dev/null | awk 'NR == 1 || !s[$0]++' | sed 's/^/  /'
  if systemd_bormi; then
    echo "işlamay qolgan servislar: $(systemctl --failed --no-legend --plain 2>/dev/null | awk '{print $1}' | tr '\n' ' ')"
    echo "OOM (yadro, oxirgi $SONIYA s):"
    root_bilan journalctl -k -q --no-pager --since "@$(( $(date +%s) - SONIYA ))" 2>/dev/null \
      | grep -iE 'out of memory|oom-kill|killed process' | tail -n 20 | sed 's/^/  /' || true
  fi
  domenlar=$(loyiha_domenlari)
  echo "## domenlar"
  for d in $domenlar; do echo "$d | $(ssl_muddati "$d")"; done
  echo "## bazalar"
  if pg_bormi; then loyiha_bazalari; echo; else echo "(PostgreSQL yöq)"; fi
}

# app_loglari [APP]: konteyner va host ilovalari loglari (stdout+stderr) vaqt tartibida; APP bölmasa — hammasi, qator
# boşida nomi.
app_loglari() {
  local id nom
  {
    for id in $(loyiha_konteynerlari "$APP"); do
      nom=$(root_bilan docker inspect -f '{{index .Config.Labels "com.docker.compose.service"}}' "$id")
      root_bilan docker logs --timestamps --since "${SONIYA}s" "$id" 2>&1 | tail -n "$LOG_XOM_MAX" \
        | awk -v n="$nom" '{ t = $1; $1 = ""; print t " " n " |" $0 }'
    done
    host_app_loglari
  } | sort -s -k1,1
}

# app_nomlari: loyiha app lari (konteyner servislari va host ilovalari) — "app topilmadi" xabari uçun.
app_nomlari() {
  {
    root_bilan docker ps -a --filter "label=com.docker.compose.project=$loyiha" --format '{{index .Labels "com.docker.compose.service"}}' 2>/dev/null || true
    host_ilovalari 2>/dev/null | cut -d' ' -f1
  } | sort -u | tr '\n' ' '
}

# pg_statistika: bazalar holati, eng oğir sörovlar (pg_stat_statements), faol sessiyalar va lock lar, jadvallar.
pg_statistika() {
  local bazalar royxat db
  bazalar=$(loyiha_bazalari)
  [ -n "${bazalar// /}" ] || { echo "(loyiha bazalari topilmadi)"; return 0; }
  # shellcheck disable=SC2086
  royxat=$(printf "'%s'," $bazalar); royxat=${royxat%,}
  echo "## bazalar (hajm | ulanişlar | commit | rollback | deadlock | temp fayllar)"
  printf "SELECT datname || ' | ' || pg_size_pretty(pg_database_size(datname)) || ' | conn ' || numbackends || ' | commit ' || xact_commit || ' | rollback ' || xact_rollback || ' | deadlocks ' || deadlocks || ' | temp ' || pg_size_pretty(temp_bytes) FROM pg_stat_database WHERE datname IN (%s) ORDER BY 1;\n" "$royxat" | psql_root || true
  echo "## eng oğir sörovlar (pg_stat_statements, jami vaqt böyiça 20 ta; qiymatlar \$1 bilan)"
  if [ "$(printf "SELECT count(*) FROM pg_extension WHERE extname = 'pg_stat_statements';\n" | psql_root 2>/dev/null)" = 1 ]; then
    printf "SELECT d.datname || ' | calls ' || s.calls || ' | total ' || round(s.total_exec_time) || ' ms | mean ' || round(s.mean_exec_time::numeric, 1) || ' ms | rows ' || s.rows || ' | ' || left(regexp_replace(s.query, '\\s+', ' ', 'g'), 500) FROM pg_stat_statements s JOIN pg_database d ON d.oid = s.dbid WHERE d.datname IN (%s) ORDER BY s.total_exec_time DESC LIMIT 20;\n" "$royxat" | psql_root || true
  else
    echo "(pg_stat_statements yoqilmagan — owner: setup.sh, postgresql_tune)"
  fi
  echo "## sessiyalar (holat böyiça soni)"
  printf "SELECT datname || ' | ' || coalesce(state, '-') || ' | ' || count(*) FROM pg_stat_activity WHERE datname IN (%s) GROUP BY datname, state ORDER BY 1;\n" "$royxat" | psql_root || true
  echo "## faol sessiyalar (baza | user | holat | kutiş | tranzaksiya | sörov vaqti | kim bloklagan | sörov)"
  printf "SELECT datname || ' | ' || usename || ' | ' || coalesce(state, '-') || ' | ' || coalesce(wait_event_type || ':' || wait_event, '-') || ' | xact ' || coalesce(date_trunc('second', now() - xact_start)::text, '-') || ' | query ' || coalesce(date_trunc('second', now() - query_start)::text, '-') || ' | blocked by ' || coalesce(nullif(array_to_string(pg_blocking_pids(pid), ','), ''), '-') || ' | ' || left(regexp_replace(regexp_replace(query, '''([^'']|'''')*''', '''?''', 'g'), '\\s+', ' ', 'g'), 300) FROM pg_stat_activity WHERE datname IN (%s) AND pid <> pg_backend_pid() AND coalesce(state, '') NOT IN ('idle', '') ORDER BY xact_start NULLS LAST LIMIT 50;\n" "$royxat" | psql_root || true
  for db in $bazalar; do
    echo "## $db: jadvallar (hajm böyiça 15 ta | taxminiy qatorlar | ölik | seq_scan | idx_scan | oxirgi autovacuum)"
    printf "SELECT schemaname || '.' || relname || ' | ' || pg_size_pretty(pg_total_relation_size(relid)) || ' | rows~' || n_live_tup || ' | dead ' || n_dead_tup || ' | seq_scan ' || seq_scan || ' | idx_scan ' || coalesce(idx_scan, 0) || ' | autovacuum ' || coalesce(greatest(last_autovacuum, last_vacuum)::date::text, '-') FROM pg_stat_user_tables ORDER BY pg_total_relation_size(relid) DESC LIMIT 15;\n" | psql_root "$db" || true
    echo "## $db: işlatilmagan indekslar (idx_scan = 0, statistika oxirgi tozalangandan beri)"
    printf "SELECT schemaname || '.' || indexrelname || ' (' || relname || ') | ' || pg_size_pretty(pg_relation_size(indexrelid)) FROM pg_stat_user_indexes WHERE idx_scan = 0 ORDER BY pg_relation_size(indexrelid) DESC LIMIT 10;\n" | psql_root "$db" || true
  done
}

# redis_holati: INFO dan kerakli maydonlar (kalitlar/qiymatlar emas) va Redis logi.
redis_holati() {
  echo "## redis INFO"
  redis_admin INFO 2>/dev/null | tr -d '\r' \
    | grep -E '^(redis_version|uptime_in_days|connected_clients|blocked_clients|used_memory_human|used_memory_peak_human|maxmemory_human|maxmemory_policy|mem_fragmentation_ratio|evicted_keys|expired_keys|rejected_connections|keyspace_hits|keyspace_misses|instantaneous_ops_per_sec|rdb_last_bgsave_status|aof_last_write_status|db[0-9]+):' \
    || echo "(redis javob bermadi)"
  echo "## redis logi"
  redis_log_xom | log_chiqar
}
