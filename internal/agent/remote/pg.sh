# shellcheck shell=bash disable=SC2034,SC2154
# Server tomoni: PostgreSQL baza/rol/extension mantiqi (postgresql_db_create, hamma nishonda bir xil).
# PostgreSQL ga qanday ulanishni nishon kutubxonasi beradi (pg_host.sh yoki pg_konteyner.sh):
#   pg_tayyorligi        — PostgreSQL bormi (yo'q bo'lsa XATO bilan chiqadi)
#   psql_root [BAZA]     — superuser psql, SQL stdin dan (parol argv da ko'rinmasin)
#   pg_parol_ishlaydimi USER PAROL — shu parol bilan TCP orqali $db ga ulanish (parol argv da emas)
#   pg_dump_root BAZA    — superuser pg_dump (custom format) stdout ga
#   pg_hba_oqi FAYL / pg_hba_yoz FAYL — pg_hba.conf ni o'qish / stdin dan yozish (FAYL — "SHOW hba_file" yo'li)
#   pg_ro_mijoz_manzili  — deploy_readonly ulanadigan manzil pg_hba uchun (VDS: 127.0.0.1/32 — ssh tunnel)
#   pg_ro_ulanadimi USER PAROL — o'sha yo'l bilan (agent ulanadigan) $db ga ulanish

parol_kaliti() { printf 'DB_%s_PASSWORD' "$(printf '%s' "$1" | tr '[:lower:]' '[:upper:]')"; }

# guruh_azomi GURUH USER: USER shu guruh rolining a'zosimi?
guruh_azomi() {
  [ "$(printf "SELECT 1 FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member WHERE g.rolname = '%s' AND u.rolname = '%s';\n" "$1" "$2" | psql_root)" = 1 ]
}

# --- Rol egasi (loyiha) ---
# Deploy yaratgan har rol (egasi, rollar, guruhlar) izohida loyiha belgisi: "deploy: project <loyiha>". Rol nomlari
# loyiha nomidan "-" -> "_" bilan yasaladi, shuning uchun ikki loyiha bir xil nom berishi mumkin (adbus + v2_main =
# adbus-v2 + main -> adbus_v2_main). Begona rolga tegilmaydi — aks holda parolini almashtirib yoki guruh qilib
# a'zo bo'lib boshqa loyiha bazasini egallash mumkin edi.
pg_loyiha_izohi() { printf 'deploy: project %s' "$1"; }

# pg_rol_holati ROL LOYIHA: yoq | bizniki | belgisiz (izohsiz: belgidan oldingi deploy yoki qo'lda) | begona
pg_rol_holati() {
  local r
  r=$(printf "SELECT 'x' || coalesce(shobj_description(oid, 'pg_authid'), '') FROM pg_roles WHERE rolname = '%s';\n" "$1" | psql_root)
  case "$r" in
    '') echo yoq ;;
    "x$(pg_loyiha_izohi "$2")") echo bizniki ;;
    x) echo belgisiz ;;
    *) echo begona ;;
  esac
}

# pg_eski_guruh_biznikimi GURUH USERLAR: izohsiz guruh shu loyihaniki — LOGIN emas va hamma a'zolari (kamida bitta)
# shu bazaning userlari (ular avval tekshirilgan).
pg_eski_guruh_biznikimi() {
  local azolar a
  [ "$(printf "SELECT rolcanlogin::int FROM pg_roles WHERE rolname = '%s';\n" "$1" | psql_root)" = 0 ] || return 1
  azolar=$(printf "SELECT u.rolname FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member WHERE g.rolname = '%s';\n" "$1" | psql_root)
  [ -n "$azolar" ] || return 1
  for a in $azolar; do
    case " $2 " in *" $a "*) ;; *) return 1 ;; esac
  done
}

# pg_rollar_egasi LOYIHA USERLAR GURUHLAR: hamma rol yo'q yoki shu loyihaniki; aks holda XATO (exit 6), hech narsa
# o'zgarmaydi. Izohsiz eski rollar: user — $SIRLAR dagi paroli $db ga ulansa, guruh — pg_eski_guruh_biznikimi.
# BELGILANADI — belgi qo'yilishi kerak bo'lgan eski rollar.
pg_rollar_egasi() {
  local loyiha=$1 userlar=$2 guruhlar=$3 u parol qism
  BELGILANADI=""
  for u in $userlar; do
    case "$(pg_rol_holati "$u" "$loyiha")" in
      yoq|bizniki) ;;
      belgisiz)
        parol=$(sir_ol "$SIRLAR" "$(parol_kaliti "$u")")
        if [ -n "$parol" ] && pg_parol_ishlaydimi "$u" "$parol"; then
          BELGILANADI="$BELGILANADI $u"
        else
          echo "XATO: $u roli bor, lekin $loyiha loyihasiniki emas (izohsiz, $SIRLAR dagi parol ishlamaydi) — tegilmadi"
          exit 6
        fi ;;
      *) echo "XATO: $u roli boshqa loyihaniki yoki deploy yaratmagan — tegilmadi"; exit 6 ;;
    esac
  done
  [ "$guruhlar" = - ] && return 0
  for qism in ${guruhlar//,/ }; do
    u=${qism%%:*}
    case "$(pg_rol_holati "$u" "$loyiha")" in
      yoq|bizniki) ;;
      belgisiz)
        if pg_eski_guruh_biznikimi "$u" "$userlar"; then
          BELGILANADI="$BELGILANADI $u"
        else
          echo "XATO: $u guruhi bor, lekin $loyiha loyihasiniki emas (izohsiz; LOGIN yoki a'zolari begona) — tegilmadi"
          exit 6
        fi ;;
      *) echo "XATO: $u guruhi boshqa loyihaniki yoki deploy yaratmagan — tegilmadi"; exit 6 ;;
    esac
  done
}

# pg_baza_tayyorla LOYIHA DB EXTENSIONLAR ROLLAR BYPASSRLS GURUHLAR: baza, egasi va rollar (parollar
# SIRLAR faylida), guruh rollari (NOLOGIN) va a'zoliklar, PUBLIC huquqi olinadi, extension lar.
# GURUHLAR — "GURUH:USER+USER,..." yoki "-". Natija qatori bilan chiqadi (exit).
pg_baza_tayyorla() {
  loyiha=$1; db=$2; extensionlar=$3; rollar=$4; bypassrls=$5; guruhlar=${6:--}
  # PG_SIRLAR — stend (lib/stend.sh): sirlar /data/ci/stands/<slug>/.env da; VDS/PC da berilmaydi.
  SIRLAR=${PG_SIRLAR:-/opt/$loyiha/.deploy/secrets.env}
  pg_tayyorligi

  userlar="$db"
  [ "$rollar" != - ] && for rol in ${rollar//,/ }; do userlar+=" ${db}_$rol"; done
  pg_rollar_egasi "$loyiha" "$userlar" "$guruhlar"

  # --- Holatni tekshirish ---
  tayyor=1
  [ -z "$BELGILANADI" ] || tayyor=0
  [ "$(printf "SELECT 1 FROM pg_database WHERE datname = '%s';\n" "$db" | psql_root)" = 1 ] || tayyor=0
  for u in $userlar; do
    parol=$(sir_ol "$SIRLAR" "$(parol_kaliti "$u")")
    if [ -z "$parol" ] || [ "$tayyor" = 0 ] || ! pg_parol_ishlaydimi "$u" "$parol"; then tayyor=0; fi
  done
  # PUBLIC (hamma userlar) bazaga ulana olmasligi kerak.
  public_ulanadimi() {
    [ "$(printf "SELECT count(*) FROM pg_database d, aclexplode(coalesce(d.datacl, acldefault('d', d.datdba))) a WHERE d.datname = '%s' AND a.grantee = 0 AND a.privilege_type = 'CONNECT';\n" "$db" | psql_root)" != 0 ]
  }
  if [ "$tayyor" = 1 ] && public_ulanadimi; then tayyor=0; fi
  # Egasining BYPASSRLS atributi kerakli holatdami (rol bo'lmasa — bo'sh, tayyor=0 bo'ladi).
  egasi_bypassrls() { printf "SELECT CASE WHEN rolbypassrls THEN 1 ELSE 0 END FROM pg_roles WHERE rolname = '%s';\n" "$db" | psql_root; }
  if [ "$tayyor" = 1 ] && [ "$bypassrls" != - ] && [ "$(egasi_bypassrls)" != "$bypassrls" ]; then tayyor=0; fi
  if [ "$tayyor" = 1 ] && [ "$extensionlar" != - ]; then
    for ext in ${extensionlar//,/ }; do
      [ "$(printf "SELECT 1 FROM pg_extension WHERE extname = '%s';\n" "$ext" | psql_root "$db")" = 1 ] || tayyor=0
    done
  fi
  if [ "$tayyor" = 1 ] && [ "$guruhlar" != - ]; then
    for qism in ${guruhlar//,/ }; do
      for azo in $(printf '%s' "${qism#*:}" | tr '+' ' '); do guruh_azomi "${qism%%:*}" "$azo" || tayyor=0; done
    done
  fi
  if [ "$tayyor" = 1 ]; then
    echo "baza, userlar, guruhlar va extension lar allaqachon bor: $db ($userlar)"
    echo "NATIJA=ozgarmadi"
    exit 0
  fi

  # --- Userlar (egasi birinchi) ---
  # Nomlar tekshirilgan, parollar hex — SQL ga bevosita qo'yiladi.
  for u in $userlar; do
    kalit=$(parol_kaliti "$u")
    parol=$(sir_ol "$SIRLAR" "$kalit")
    if [ -z "$parol" ]; then
      parol=$(openssl rand -hex 24)
      sir_yoz "$SIRLAR" "$kalit" "$parol"
    fi
    if [ "$(printf "SELECT 1 FROM pg_roles WHERE rolname = '%s';\n" "$u" | psql_root)" = 1 ]; then
      printf "ALTER ROLE %s WITH LOGIN PASSWORD '%s';\n" "$u" "$parol" | psql_root
    else
      printf "CREATE ROLE %s WITH LOGIN PASSWORD '%s';\n" "$u" "$parol" | psql_root
      echo "user yaratildi: $u"
    fi
  done

  if [ "$(printf "SELECT 1 FROM pg_database WHERE datname = '%s';\n" "$db" | psql_root)" != 1 ]; then
    printf 'CREATE DATABASE %s OWNER %s;\n' "$db" "$db" | psql_root
    echo "baza yaratildi: $db"
  fi
  printf 'REVOKE ALL ON DATABASE %s FROM PUBLIC;\n' "$db" | psql_root
  for u in $userlar; do
    printf 'GRANT CONNECT ON DATABASE %s TO %s;\n' "$db" "$u" | psql_root
  done
  public_ulanadimi && { echo "XATO: PUBLIC huquqi olib tashlanmadi: $db"; exit 5; }
  if [ "$bypassrls" = 1 ]; then
    printf 'ALTER ROLE %s BYPASSRLS;\n' "$db" | psql_root
    echo "egasi BYPASSRLS: $db (FORCE RLS jadvallarga migratsiya/seed uchun)"
  elif [ "$bypassrls" = 0 ]; then
    printf 'ALTER ROLE %s NOBYPASSRLS;\n' "$db" | psql_root
  fi
  # Guruh rollari: migratsiya jadval huquqlarini guruhga beradi (egasida CREATEROLE yo'q — deploy yaratadi).
  if [ "$guruhlar" != - ]; then
    for qism in ${guruhlar//,/ }; do
      guruh=${qism%%:*}
      if [ "$(printf "SELECT 1 FROM pg_roles WHERE rolname = '%s';\n" "$guruh" | psql_root)" != 1 ]; then
        printf 'CREATE ROLE %s NOLOGIN;\n' "$guruh" | psql_root
        echo "guruh yaratildi: $guruh"
      fi
      for azo in $(printf '%s' "${qism#*:}" | tr '+' ' '); do
        guruh_azomi "$guruh" "$azo" || { printf 'GRANT %s TO %s;\n' "$guruh" "$azo" | psql_root; echo "a'zo: $azo -> $guruh"; }
      done
    done
  fi
  # Egasi belgisi (pg_rollar_egasi): hamma user va guruhlarga.
  for u in $userlar $([ "$guruhlar" = - ] || for qism in ${guruhlar//,/ }; do echo "${qism%%:*}"; done); do
    printf "COMMENT ON ROLE %s IS '%s';\n" "$u" "$(pg_loyiha_izohi "$loyiha")" | psql_root
  done
  [ -z "$BELGILANADI" ] || echo "egasi belgisi qo'yildi (eski rollar):$BELGILANADI"
  if [ "$extensionlar" != - ]; then
    for ext in ${extensionlar//,/ }; do
      printf 'CREATE EXTENSION IF NOT EXISTS "%s";\n' "$ext" | psql_root "$db"
    done
    echo "extension lar: $extensionlar"
  fi

  for u in $userlar; do
    pg_parol_ishlaydimi "$u" "$(sir_ol "$SIRLAR" "$(parol_kaliti "$u")")" || { echo "XATO: $u user bilan ulanib bo'lmadi"; exit 5; }
  done
  echo "tayyor: $db ($userlar)"
  echo "NATIJA=ozgartirildi"
}

# pg_db_reset LOYIHA DB EXTENSIONLAR: bazaning ICHINI tozalaydi — rollar, parollar, guruh a'zoliklari,
# baza va unga CONNECT huquqi o'zgarmaydi. Avval backup (/opt/<loyiha>/.deploy/backup/, root 600),
# keyin boshqa ulanishlar uziladi, hamma foydalanuvchi sxemalari (public ham) CASCADE bilan
# o'chiriladi, public standart huquqlari bilan qayta yaratiladi, extension lar qayta qo'yiladi.
pg_db_reset() {
  local loyiha=$1 db=$2 extensionlar=$3 papka fayl versiya ext
  pg_tayyorligi
  [ "$(printf "SELECT 1 FROM pg_database WHERE datname = '%s';\n" "$db" | psql_root)" = 1 ] \
    || { echo "XATO: baza yo'q: $db"; exit 4; }
  # Boshqa loyihaning bazasi (nom to'qnashuvi) tozalanmaydi: egasi $db va u shu loyihaniki.
  [ "$(printf "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = '%s';\n" "$db" | psql_root)" = "$db" ] \
    || { echo "XATO: $db bazasining egasi $db emas — tozalanmadi"; exit 6; }
  SIRLAR=/opt/$loyiha/.deploy/secrets.env
  pg_rollar_egasi "$loyiha" "$db" -
  papka=/opt/$loyiha/.deploy/backup
  fayl=$papka/$db-$(date -u +%Y%m%d-%H%M%S).dump
  root_bilan install -d -m 700 "$papka"
  if ! pg_dump_root "$db" | root_bilan tee "$fayl" >/dev/null || ! root_bilan test -s "$fayl"; then
    echo "XATO: backup olinmadi ($fayl) — baza tozalanmadi"
    exit 5
  fi
  root_bilan chmod 600 "$fayl"
  echo "backup: $fayl ($(root_bilan du -h "$fayl" | cut -f1))"

  versiya=$(printf 'SHOW server_version_num;\n' | psql_root "$db")
  {
    echo "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid();"
    echo "DO \$\$ DECLARE s text; BEGIN"
    echo "  FOR s IN SELECT nspname FROM pg_namespace WHERE nspname NOT LIKE 'pg\\_%' AND nspname <> 'information_schema' LOOP"
    echo "    EXECUTE format('DROP SCHEMA %I CASCADE', s);"
    echo "  END LOOP;"
    echo "END \$\$;"
    # public — PostgreSQL ning standart holati (15+: egasi pg_database_owner, hammaga faqat USAGE).
    if [ "$versiya" -ge 150000 ]; then
      echo "CREATE SCHEMA public AUTHORIZATION pg_database_owner;"
      echo "GRANT USAGE ON SCHEMA public TO PUBLIC;"
    else
      echo "CREATE SCHEMA public;"
      echo "GRANT ALL ON SCHEMA public TO PUBLIC;"
    fi
    echo "COMMENT ON SCHEMA public IS 'standard public schema';"
    if [ "$extensionlar" != - ]; then
      for ext in ${extensionlar//,/ }; do echo "CREATE EXTENSION IF NOT EXISTS \"$ext\";"; done
    fi
  } | psql_root "$db" >/dev/null
  echo "tozalandi: $db (rollar, parollar, guruhlar o'zgarmadi)"
}

# --- Faqat o'qish uchun rol (pg_ro.sh: tahlil, lens db-agent) ---
# Server darajasida bitta rol deploy_readonly: o'zi hech narsani o'qiy olmaydi (pg_read_all_data/pg_monitor yo'q,
# NOBYPASSRLS; config da bypass_rls bo'lsa BYPASSRLS). Nima o'qilishi — pg_readonly_grants (loyiha config i,
# pg_ro.sh --project): pg_hba da faqat ro'yxatdagi bazalar va 127.0.0.1, ularda ustun darajasidagi SELECT.
# Doimiy parol yóq (lens): rol parolsiz, har sessiyaga yangi parol 10 daqiqaga (cmd_readonly_session, VALID UNTIL).
PG_RO_USER=deploy_readonly
PG_RO_IZOH='deploy: readonly (pg_ro.sh)'
# Rol sozlamalari (ALTER ROLE SET): prodni og'ir so'rovlardan himoya.
PG_RO_SOZLAMALAR='default_transaction_read_only=on idle_in_transaction_session_timeout=60s lock_timeout=5s statement_timeout=60s temp_file_limit=1GB work_mem=32MB'
# pg_hba.conf boshidagi boshqariladigan blok chegaralari.
PG_RO_HBA_BOSHI="# BEGIN $PG_RO_USER (pg_ro.sh)"
PG_RO_HBA_OXIRI="# END $PG_RO_USER (pg_ro.sh)"

# pg_ro_bormi: rol bormi?
pg_ro_bormi() { [ "$(printf "SELECT 1 FROM pg_roles WHERE rolname = '%s';\n" "$PG_RO_USER" | psql_root)" = 1 ]; }

# pg_ro_begonami: shu nomli rol bor, lekin uni deploy yaratmagan (izoh belgisi yo'q)?
pg_ro_begonami() {
  pg_ro_bormi && [ "$(printf "SELECT coalesce(shobj_description(oid, 'pg_authid'), '') FROM pg_roles WHERE rolname = '%s';\n" "$PG_RO_USER" | psql_root)" != "$PG_RO_IZOH" ]
}

# pg_ro_hba_fayli: pg_hba.conf yo'li (host PG; konteynerda — konteyner ichidagi yo'l).
pg_ro_hba_fayli() { printf 'SHOW hba_file;\n' | psql_root; }

# pg_ro_muddat DAQIQA: PostgreSQL soati bo'yicha hozir + DAQIQA, UTC, RFC3339 (VALID UNTIL va agent uçun).
pg_ro_muddat() {
  printf "SELECT to_char((now() + interval '%s minutes') AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS\"Z\"');\n" "$1" | psql_root
}

# pg_ro_parol_qoy PAROL MUDDAT: deploy_readonly ga parol (SCRAM, VALID UNTIL MUDDAT); oldingisi bekor bóladi. Parol —
# hex (SQL ga bevosita). Bu sessiyada SQL server logiga va pg_stat_statements ga tuşmaydi (prod_logs ularni óqiydi).
pg_ro_parol_qoy() {
  printf "SET log_statement = 'none';\nSET log_min_duration_statement = -1;\nSET log_min_error_statement = 'panic';\nSET pg_stat_statements.track_utility = off;\nSET password_encryption = 'scram-sha-256';\nALTER ROLE %s WITH LOGIN PASSWORD '%s' VALID UNTIL '%s';\n" \
    "$PG_RO_USER" "$1" "$2" | psql_root >/dev/null
}

# pg_readonly_set [BYPASSRLS]: rolni yaratadi (LOGIN PASSWORD NULL) yoki holatini tiklaydi; mavjud rolning paroliga
# tegmaydi (faqat SCRAM bólmagan eski parol olib taşlanadi). BYPASSRLS=1 — rol RLS siyosatlarini chetlab o'tadi
# (db-read config da bypass_rls: tenant o'rnatmaydi, aks holda RLS li jadvallarda 0 qator), 0 — NOBYPASSRLS. Natija
# qatori bilan chiqadi. Ruxsatlarga (pg_hba, GRANT) tegmaydi — ular pg_readonly_grants da (ulaniş sinovi ham ósha yerda).
pg_readonly_set() {
  local bypass=${1:-0} holat kutilgan s rls
  pg_tayyorligi
  [ "$(printf 'SHOW server_version_num;\n' | psql_root)" -ge 120000 ] \
    || { echo "XATO: PostgreSQL 12+ kerak"; exit 4; }
  if pg_ro_begonami; then
    echo "XATO: $PG_RO_USER roli bor, lekin uni deploy yaratmagan — tegilmadi"
    exit 5
  fi
  # Holat: atributlar (LOGIN, qolganlari yo'q), limit, sozlamalar, parol (yóq yoki SCRAM), a'zoliklar (bo'lmasligi kerak).
  holat="SELECT concat_ws(':', concat(rolcanlogin::int, rolsuper::int, rolcreatedb::int, rolcreaterole::int, rolreplication::int, rolbypassrls::int), rolconnlimit, (SELECT string_agg(c, ' ' ORDER BY c) FROM unnest(rolconfig) c), (SELECT CASE WHEN rolpassword IS NULL OR rolpassword LIKE 'SCRAM-SHA-256\$%' THEN 'parol' ELSE 'eski_parol' END FROM pg_authid WHERE oid = r.oid), (SELECT string_agg(g.rolname, ' ' ORDER BY g.rolname) FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid WHERE m.member = r.oid)) FROM pg_roles r WHERE rolname = '$PG_RO_USER';"
  kutilgan="10000$bypass:3:$PG_RO_SOZLAMALAR:parol"
  rls=NOBYPASSRLS
  [ "$bypass" != 1 ] || rls=BYPASSRLS
  if pg_ro_bormi && [ "$(printf '%s\n' "$holat" | psql_root)" = "$kutilgan" ]; then
    echo "readonly rol tayyor: $PG_RO_USER"
    echo "NATIJA=ozgarmadi"
    exit 0
  fi

  if pg_ro_bormi; then
    if [ "$(printf "SELECT rolpassword IS NULL OR rolpassword LIKE 'SCRAM-SHA-256\$%%' FROM pg_authid WHERE rolname = '%s';\n" "$PG_RO_USER" | psql_root)" != t ]; then
      printf 'ALTER ROLE %s WITH PASSWORD NULL;\n' "$PG_RO_USER" | psql_root
      echo "readonly: eski (SCRAM bólmagan) parol olib taşlandi"
    fi
    printf 'ALTER ROLE %s WITH LOGIN;\n' "$PG_RO_USER" | psql_root
  else
    printf 'CREATE ROLE %s WITH LOGIN PASSWORD NULL;\n' "$PG_RO_USER" | psql_root
    echo "readonly rol yaratildi: $PG_RO_USER (parolsiz)"
  fi
  {
    printf "COMMENT ON ROLE %s IS '%s';\n" "$PG_RO_USER" "$PG_RO_IZOH"
    printf 'ALTER ROLE %s NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION %s CONNECTION LIMIT 3;\n' "$PG_RO_USER" "$rls"
    printf 'ALTER ROLE %s RESET ALL;\n' "$PG_RO_USER"
    for s in $PG_RO_SOZLAMALAR; do printf "ALTER ROLE %s SET %s = '%s';\n" "$PG_RO_USER" "${s%%=*}" "${s#*=}"; done
  } | psql_root >/dev/null
  # Hamma a'zoliklar olib tashlanadi (pg_read_all_data, pg_monitor — eski versiyadan — va boshqalar).
  for s in $(printf "SELECT g.rolname FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member WHERE u.rolname = '%s';\n" "$PG_RO_USER" | psql_root); do
    printf 'REVOKE %s FROM %s;\n' "$s" "$PG_RO_USER" | psql_root
    echo "readonly: a'zolik olib tashlandi: $s"
  done

  [ "$(printf '%s\n' "$holat" | psql_root)" = "$kutilgan" ] || { echo "XATO: $PG_RO_USER sozlamalari qo'llanmadi"; exit 5; }
  echo "readonly rol tayyor: $PG_RO_USER, $rls (ruxsatlar: pg_ro.sh --project)"
  echo "NATIJA=ozgartirildi"
}

# pg_ro_massiv QIYMAT...: SQL text[] literal (qiymatlar tekshirilgan: [A-Za-z0-9_*|]).
pg_ro_massiv() {
  if [ $# = 0 ]; then printf "'{}'::text[]"; return; fi
  printf "ARRAY['%s'" "$1"; shift
  for s in "$@"; do printf ", '%s'" "$s"; done
  printf ']::text[]'
}

# pg_ro_sync_sql QOLLASH ROYXATDA YASHIRIN OCHIQ: bitta bazada rol ruxsatlarini solishtiradi (QOLLASH=true — tuzatadi).
# YASHIRIN — 'sxema|jadval|ustun' (sxema/jadval * bo'lishi mumkin), OCHIQ — 'turi|sxema|nom' (v, m, f) massivlari.
# Chiqish qatorlari: "ozgardi X", "sxema X", "ochiq_qoldi X" (yashirin ustun boshqa yo'l bilan — PUBLIC — o'qiladi),
# "diqqat ...", "jami ...". QOLLASH da ochiq_qoldi bo'lsa — EXCEPTION (tranzaksiya qaytadi).
pg_ro_sync_sql() {
  cat <<'SQL'
CREATE FUNCTION pg_temp.ro_sync(qollash boolean, royxatda boolean, yashirin text[], ochiq text[]) RETURNS SETOF text
LANGUAGE plpgsql AS $f$
DECLARE
  ro oid := (SELECT oid FROM pg_roles WHERE rolname = 'deploy_readonly');
  r record;
  ustunlar text;
  ozgarish boolean := false;
  qolgan text[];
BEGIN
  IF ro IS NULL THEN RAISE EXCEPTION 'deploy_readonly yo''q'; END IF;
  -- Kerakli holat: (jadval, ustun) — ota jadval va oddiy jadvallar (partition siz), ro'yxatdagi view/matview/foreign;
  -- yashirin ustunlarsiz. Ro'yxatda bo'lmagan bazada — bo'sh (hamma ruxsat olinadi).
  CREATE TEMP TABLE ro_k ON COMMIT DROP AS
    SELECT c.oid AS rel, a.attname::text AS ustun, a.attnum AS tartib
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_attribute a ON a.attrelid = c.oid
    WHERE royxatda AND a.attnum > 0 AND NOT a.attisdropped
      AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
      AND ((c.relkind IN ('r', 'p') AND NOT c.relispartition)
           OR (c.relkind::text || '|' || n.nspname || '|' || c.relname) = ANY (ochiq))
      AND NOT EXISTS (SELECT 1 FROM unnest(yashirin) h
                      WHERE split_part(h, '|', 1) IN (n.nspname, '*') AND split_part(h, '|', 2) IN (c.relname, '*')
                        AND split_part(h, '|', 3) = a.attname);

  -- Jadvallar: kerakli va hozirgi (ustun va jadval darajasidagi har qanday ruxsat) farqi.
  FOR r IN
    WITH k AS (SELECT rel, ustun || ':SELECT' AS u FROM ro_k),
         h AS (SELECT a.attrelid AS rel, a.attname::text || ':' || x.privilege_type AS u
               FROM pg_attribute a, aclexplode(a.attacl) x WHERE a.attacl IS NOT NULL AND x.grantee = ro
               UNION ALL
               SELECT c.oid, '*:' || x.privilege_type FROM pg_class c, aclexplode(c.relacl) x
               WHERE c.relacl IS NOT NULL AND x.grantee = ro),
         f AS ((SELECT * FROM k EXCEPT SELECT * FROM h) UNION (SELECT * FROM h EXCEPT SELECT * FROM k))
    SELECT DISTINCT c.oid, c.relkind, n.nspname, c.relname
    FROM f JOIN pg_class c ON c.oid = f.rel JOIN pg_namespace n ON n.oid = c.relnamespace
    ORDER BY n.nspname, c.relname
  LOOP
    ozgarish := true;
    RETURN NEXT format('ozgardi %I.%I', r.nspname, r.relname);
    IF qollash THEN
      EXECUTE format('REVOKE ALL ON %s %I.%I FROM deploy_readonly',
                     CASE WHEN r.relkind = 'S' THEN 'SEQUENCE' ELSE 'TABLE' END, r.nspname, r.relname);
      SELECT string_agg(quote_ident(ustun), ', ' ORDER BY tartib) INTO ustunlar FROM ro_k WHERE rel = r.oid;
      IF ustunlar IS NOT NULL THEN
        EXECUTE format('GRANT SELECT (%s) ON TABLE %I.%I TO deploy_readonly', ustunlar, r.nspname, r.relname);
      END IF;
    END IF;
  END LOOP;

  -- Sxemalar: ochiq jadvali bor sxemaga faqat USAGE.
  FOR r IN
    WITH k AS (SELECT DISTINCT c.relnamespace AS nsp, 'USAGE'::text AS p FROM ro_k JOIN pg_class c ON c.oid = ro_k.rel),
         h AS (SELECT n.oid AS nsp, x.privilege_type AS p FROM pg_namespace n, aclexplode(n.nspacl) x
               WHERE n.nspacl IS NOT NULL AND x.grantee = ro),
         f AS ((SELECT * FROM k EXCEPT SELECT * FROM h) UNION (SELECT * FROM h EXCEPT SELECT * FROM k))
    SELECT DISTINCT n.nspname, EXISTS (SELECT 1 FROM k WHERE k.nsp = n.oid) AS kerak
    FROM f JOIN pg_namespace n ON n.oid = f.nsp ORDER BY n.nspname
  LOOP
    ozgarish := true;
    RETURN NEXT format('sxema %I', r.nspname);
    IF qollash THEN
      EXECUTE format('REVOKE ALL ON SCHEMA %I FROM deploy_readonly', r.nspname);
      IF r.kerak THEN EXECUTE format('GRANT USAGE ON SCHEMA %I TO deploy_readonly', r.nspname); END IF;
    END IF;
  END LOOP;

  IF NOT royxatda THEN RETURN; END IF;

  -- Tekshiruv: rol kerakli ustunlardan boshqasini o'qiy oladimi (PUBLIC, boshqa grantor, a'zolik orqali)?
  IF qollash OR NOT ozgarish THEN
    SELECT array_agg(format('%I.%I.%I', n.nspname, c.relname, a.attname) ORDER BY 1) INTO qolgan
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_attribute a ON a.attrelid = c.oid
    WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND a.attnum > 0 AND NOT a.attisdropped
      AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
      AND has_schema_privilege(ro, n.oid, 'USAGE') AND has_column_privilege(ro, c.oid, a.attnum, 'SELECT')
      AND NOT EXISTS (SELECT 1 FROM ro_k WHERE ro_k.rel = c.oid AND ro_k.ustun = a.attname)
      -- extension obyektlari (PostGIS geometry_columns, pg_stat_statements...) — PUBLIC ga extension o'zi beradi; ilova
      -- ma'lumoti emas (metadata). Ilovaning o'z jadval/view lari tekshiriladi.
      AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e');
    IF qolgan IS NOT NULL THEN
      IF qollash THEN
        RAISE EXCEPTION 'ochiq_qoldi: % (PUBLIC yoki boshqa rol bergan ruxsat)', array_to_string(qolgan, ' ');
      END IF;
      RETURN QUERY SELECT 'ochiq_qoldi ' || q FROM unnest(qolgan) q;
    END IF;
  END IF;

  -- Ogohlantirishlar: hech narsaga mos kelmagan qoida (xato yozilgan nom = yashirilmagan ustun), maxfiyga o'xshash ochiq ustun.
  RETURN QUERY
    SELECT 'diqqat hide topilmadi: ' || replace(h, '|', '.') FROM unnest(yashirin) h
    WHERE h NOT LIKE '%*%' AND NOT EXISTS (
      SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_attribute a ON a.attrelid = c.oid
      WHERE n.nspname = split_part(h, '|', 1) AND c.relname = split_part(h, '|', 2) AND a.attname = split_part(h, '|', 3)
        AND NOT a.attisdropped);
  RETURN QUERY
    SELECT 'diqqat topilmadi: ' || replace(o, '|', ' ') FROM unnest(ochiq) o
    WHERE NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                      WHERE (c.relkind::text || '|' || n.nspname || '|' || c.relname) = o);
  RETURN QUERY
    SELECT format('diqqat maxfiyga o''xshaydi (kerak bo''lsa hide): %I.%I.%I', n.nspname, c.relname, k.ustun)
    FROM ro_k k JOIN pg_class c ON c.oid = k.rel JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE k.ustun ~* '(pass|pwd|token|secret|hash|salt|api_?key|private|otp|cvv|card|session|cookie|jwt|credential)'
    ORDER BY 1;
  -- SECURITY DEFINER funksiya egasi huquqi bilan o'qiydi (yashirin ustunni ham) — EXECUTE PUBLIC da, roldan yopib
  -- bo'lmaydi; lens ilova funksiyalarini chaqirtirmaydi, bu yerda faqat ogohlantirish.
  RETURN QUERY
    SELECT format('diqqat security definer (egasi huquqi bilan o''qiydi): %I.%I(%s)', n.nspname, p.proname,
                  pg_get_function_identity_arguments(p.oid))
    FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
    WHERE p.prosecdef AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
      AND has_schema_privilege(ro, n.oid, 'USAGE') AND has_function_privilege(ro, p.oid, 'EXECUTE')
    ORDER BY 1;
  RETURN QUERY SELECT format('jami %s jadval, %s ustun', count(DISTINCT rel), count(*)) FROM ro_k;
END
$f$;
SQL
  printf "SELECT * FROM pg_temp.ro_sync(%s, %s, %s, %s);\n" "$1" "$2" "$3" "$4"
}

# pg_ro_hba_blok BAZALAR MANZIL: pg_hba.conf dagi (birinchi qoidadan oldin) blok — rol faqat shu bazalarga, faqat
# MANZIL dan (pg_ro_mijoz_manzili: VDS — 127.0.0.1/32, ssh tunnel), parol SCRAM bilan; qolgan har qanday ulanish
# (boshqa baza, boshqa manzil, unix socket) — reject.
pg_ro_hba_blok() {
  local d ruxsat=""
  for d in $1; do ruxsat="${ruxsat:+$ruxsat,}\"$d\""; done
  echo "$PG_RO_HBA_BOSHI"
  echo "# faqat $PG_RO_USER (lens AI, faqat o'qish): ruxsat ~/.config/lens-deploy-agent/db/*.conf dagi bazalarga. Qo'lda o'zgartirmang."
  [ -n "$ruxsat" ] && printf 'host\t%s\t%s\t%s\tscram-sha-256\n' "$ruxsat" "$PG_RO_USER" "$2"
  printf 'host\tall\t%s\tall\treject\n' "$PG_RO_USER"
  printf 'local\tall\t%s\treject\n' "$PG_RO_USER"
  echo "$PG_RO_HBA_OXIRI"
}

# pg_ro_hba_set BAZALAR: blokni pg_hba.conf ga — bosh izohlardan keyin, birinchi qoidadan oldin — yozadi (eski blok o'rniga). O'zgarmasa 1 qaytaradi.
# Yangi faylda pg_hba_file_rules xatosi ko'paysa — eski fayl qaytariladi (XATO).
pg_ro_hba_set() {
  local fayl eski yangi oldin keyin manzil
  fayl=$(pg_ro_hba_fayli)
  manzil=$(pg_ro_mijoz_manzili) || { echo "XATO: $PG_RO_USER ulanadigan manzil aniqlanmadi"; exit 5; }
  eski=$(pg_hba_oqi "$fayl")
  # Eski blok (va undan keyingi bo'sh qator) olib tashlanadi; yangisi bosh izohlardan keyin — birinchi qoida qatori
  # (va uning ustidagi izoh paragrafi) oldiga, bo'sh qatorlar bilan ajratib. Qoidasi yo'q fayl — oxiriga.
  yangi=$(printf '%s\n' "$eski" | HBA_BOSHI="$PG_RO_HBA_BOSHI" HBA_OXIRI="$PG_RO_HBA_OXIRI" HBA_BLOK="$(pg_ro_hba_blok "$1" "$manzil")" awk '
    BEGIN { b = ENVIRON["HBA_BOSHI"]; o = ENVIRON["HBA_OXIRI"]; blok = ENVIRON["HBA_BLOK"] }
    $0 == b { s = 1; next }
    $0 == o { s = 0; tashla = 1; next }
    s { next }
    tashla && /^[ \t]*$/ { tashla = 0; next }
    { tashla = 0; q[++n] = $0 }
    END {
      i = 0
      for (k = 1; k <= n; k++) if (q[k] !~ /^[ \t]*(#|$)/) { i = k; break }
      if (i == 0) j = n + 1
      else { j = i; while (j > 1 && q[j - 1] ~ /^[ \t]*#/) j--; if (j == 1) j = i }
      for (k = 1; k < j; k++) print q[k]
      if (j > 1 && q[j - 1] !~ /^[ \t]*$/) print ""
      print blok
      if (j <= n) print ""
      for (k = j; k <= n; k++) print q[k]
    }')
  [ "$yangi" = "$eski" ] && return 1
  oldin=$(printf 'SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL;\n' | psql_root)
  printf '%s\n' "$yangi" | pg_hba_yoz "$fayl"
  keyin=$(printf 'SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL;\n' | psql_root)
  if [ "$keyin" -gt "$oldin" ]; then
    printf '%s\n' "$eski" | pg_hba_yoz "$fayl"
    printf "SELECT line_number || ': ' || error FROM pg_hba_file_rules WHERE error IS NOT NULL;\n" | psql_root || true
    echo "XATO: pg_hba.conf xato bo'lib qoldi — eski fayl qaytarildi"
    exit 5
  fi
  printf 'SELECT pg_reload_conf();\n' | psql_root >/dev/null
  echo "pg_hba: $PG_RO_USER faqat [$1] ga, ${manzil%/32} dan ($fayl)"
}

# pg_readonly_grants QOIDALAR: rol ruxsatlarini loyiha config i bo'yicha o'rnatadi (pg_ro.sh --project).
# QOIDALAR qatorlari (tekshirilgan): "db BAZA", "hide BAZA SXEMA JADVAL USTUN", "open BAZA TURI SXEMA NOM" (v|m|f).
# Natija qatori bilan chiqadi.
pg_readonly_grants() {
  local qoidalar=$1 bazalar d royxatda yashirin ochiq natija ozgardi=0 parol sinov
  pg_tayyorligi
  pg_ro_bormi || { echo "XATO: $PG_RO_USER yo'q (avval postgresql_readonly_set)"; exit 4; }
  if pg_ro_begonami; then echo "XATO: $PG_RO_USER roli deploy niki emas — tegilmadi"; exit 5; fi
  bazalar=$(printf '%s\n' "$qoidalar" | awk '$1 == "db" { print $2 }' | sort -u | tr '\n' ' ')
  for d in $bazalar; do
    [ "$(printf "SELECT 1 FROM pg_database WHERE datname = '%s' AND NOT datistemplate AND datallowconn;\n" "$d" | psql_root)" = 1 ] \
      || { echo "XATO: baza yo'q: $d"; exit 4; }
  done

  # 1. pg_hba: boshqa bazalar va tashqi manzillar yopiq.
  if pg_ro_hba_set "$bazalar"; then ozgardi=1; fi

  # 2. CONNECT: ro'yxatdagilarga beriladi, qolganlaridagi (eski versiya bergan) olinadi.
  for d in $(printf "SELECT datname FROM pg_database WHERE NOT datistemplate ORDER BY 1;\n" | psql_root); do
    case " $bazalar " in
      *" $d "*)
        if [ "$(printf "SELECT has_database_privilege('%s', '%s', 'CONNECT');\n" "$PG_RO_USER" "$d" | psql_root)" != t ]; then
          printf 'GRANT CONNECT ON DATABASE "%s" TO %s;\n' "$d" "$PG_RO_USER" | psql_root
          echo "CONNECT: $d"; ozgardi=1
        fi ;;
      *)
        if [ "$(printf "SELECT count(*) FROM pg_database d, aclexplode(d.datacl) a WHERE d.datname = '%s' AND a.grantee = (SELECT oid FROM pg_roles WHERE rolname = '%s');\n" "$d" "$PG_RO_USER" | psql_root)" != 0 ]; then
          printf 'REVOKE ALL ON DATABASE "%s" FROM %s;\n' "$d" "$PG_RO_USER" | psql_root
          echo "CONNECT olindi: $d"; ozgardi=1
        fi ;;
    esac
  done

  # 3. Har bazada jadval/ustun ruxsatlari (ro'yxatda yo'q bazada — hammasi olinadi).
  for d in $(printf "SELECT datname FROM pg_database WHERE NOT datistemplate AND datallowconn ORDER BY 1;\n" | psql_root); do
    royxatda=false
    case " $bazalar " in *" $d "*) royxatda=true ;; esac
    set -f  # "*|users|token" glob bo'lib ochilmasin
    # shellcheck disable=SC2046  # qiymatlarda bo'sh joy yo'q (tekshirilgan)
    yashirin=$(pg_ro_massiv $(printf '%s\n' "$qoidalar" | awk -v d="$d" '$1 == "hide" && $2 == d { print $3 "|" $4 "|" $5 }' | sort -u))
    # shellcheck disable=SC2046
    ochiq=$(pg_ro_massiv $(printf '%s\n' "$qoidalar" | awk -v d="$d" '$1 == "open" && $2 == d { print $3 "|" $4 "|" $5 }' | sort -u))
    set +f
    natija=$(pg_ro_sync_sql false "$royxatda" "$yashirin" "$ochiq" | psql_root "$d" 2>&1) \
      || { printf '%s\n' "$natija" | tail -n 5; echo "XATO: $d: ruxsatlarni tekshirib bo'lmadi"; exit 5; }
    if printf '%s\n' "$natija" | grep -qE '^(ozgardi|sxema) '; then
      natija=$(pg_ro_sync_sql true "$royxatda" "$yashirin" "$ochiq" | psql_root "$d" 2>&1) \
        || { printf '%s\n' "$natija" | grep -E 'ERROR|ochiq_qoldi' | sed "s/^/$d: /"; echo "XATO: $d: ruxsatlar qo'llanmadi (hech narsa o'zgarmadi)"; exit 5; }
      printf '%s\n' "$natija" | grep -cE '^(ozgardi|sxema) ' | sed "s/^/$d: o'zgargan obyektlar: /"
      ozgardi=1
    fi
    if printf '%s\n' "$natija" | grep -q '^ochiq_qoldi '; then
      printf '%s\n' "$natija" | grep '^ochiq_qoldi ' | sed "s/^/$d: /"
      echo "XATO: $d: yashirin ustunlar baribir o'qiladi (PUBLIC yoki boshqa rol bergan ruxsat — ilova egasi REVOKE qilsin)"
      exit 5
    fi
    [ "$royxatda" = true ] && printf '%s\n' "$natija" | grep -E '^(diqqat|jami) ' | sed "s/^/$d: /"
  done

  # 4. Ulanish tekshiruvi: ro'yxatdagi bazaga kiradi, boshqasiga (template1) — yo'q. Reload asinxron. Parol —
  # vaqtinçalik (2 daqiqa); agent keşidagi sessiya paroli bekor bóladi (agent «Qóllaş» dan keyin yangisini oladi).
  parol=$(openssl rand -hex 24)
  pg_ro_parol_qoy "$parol" "$(pg_ro_muddat 2)"
  db=template1
  for sinov in 1 2 3 4 5; do pg_ro_ulanadimi "$PG_RO_USER" "$parol" || break; sleep 1; done
  if pg_ro_ulanadimi "$PG_RO_USER" "$parol"; then echo "XATO: $PG_RO_USER ro'yxatda yo'q bazaga ulanmoqda (pg_hba?)"; exit 5; fi
  if [ -n "$bazalar" ]; then
    db=${bazalar%% *}
    pg_ro_ulanadimi "$PG_RO_USER" "$parol" || { echo "XATO: $PG_RO_USER bilan $db ga ulanib bo'lmadi"; exit 5; }
  fi

  echo "readonly ruxsatlar: [${bazalar% }]"
  if [ "$ozgardi" = 1 ]; then echo "NATIJA=ozgartirildi"; else echo "NATIJA=ozgarmadi"; fi
}
