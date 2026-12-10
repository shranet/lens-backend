# shellcheck shell=bash disable=SC2034,SC2154
# Server tomoni: Redis ACL yordamchilari (redis commandlari MASOFAVIY_KUTUBXONALAR=redis bilan oladi).
# --- Redis ACL yordamchilari ---
# Redis konteynerlarga ochilgani uchun parolsiz bo'lmasligi kerak: default (admin) user
# paroli REDIS_ADMIN_FAYLI da (root 600), ACL faylida faqat SHA256 xeshi. Har bir
# loyiha o'z useri bilan (redis_user_create), faqat o'z kalit prefiksiga.
REDIS_ACL_FAYLI=/etc/redis/deploy-users.acl
REDIS_ADMIN_FAYLI=/etc/redis/deploy-admin.pass

# Redis ga qanday ulanishni nishon kutubxonasi beradi (redis_host.sh yoki redis_konteyner.sh):
#   redis_tayyorligi — Redis bormi (yo'q bo'lsa XATO bilan chiqadi)
#   redis_cli ARG... — redis-cli (hostda yoki konteynerda)
#   REDIS_EGASI      — konfiguratsiya fayllari egasi (user:group yoki uid:gid)

# redis_admin ARG...: redis-cli admin paroli bilan (parol argv da emas, env da).
redis_admin() { REDISCLI_AUTH="$(root_bilan cat "$REDIS_ADMIN_FAYLI" 2>/dev/null)" redis_cli --no-auth-warning "$@"; }

sha256_hex() { printf '%s' "$1" | sha256sum | cut -d' ' -f1; }


# redis_acl_qoidasi USER PAROL PREFIKS: loyiha userining ACL qatori (faqat o'z prefiksi; admin/xavfli buyruqlarsiz).
# Stend (lib/stend.sh) ham shu qoida bilan — prod va stend da ruxsatlar bir xil.
redis_acl_qoidasi() {
  printf 'user %s on #%s resetchannels ~%s* &%s* +@all -@admin -@dangerous +info -keys -scan -randomkey -dbsize -pubsub' \
    "$1" "$(sha256_hex "$2")" "$3" "$3"
}

# acl_qatori USER: ACL faylidagi shu user qatori (bo'lmasa bo'sh).
acl_qatori() { root_bilan grep -E "^user $1 " "$REDIS_ACL_FAYLI" 2>/dev/null | head -n 1 || true; }

# acl_qator_yoz USER QATOR: user qatorini almashtiradi yoki qo'shadi (fayl redis:redis 640).
acl_qator_yoz() {
  local qolgan
  qolgan=$(root_bilan grep -vE "^user $1 " "$REDIS_ACL_FAYLI" 2>/dev/null || true)
  { [ -n "$qolgan" ] && printf '%s\n' "$qolgan"; printf '%s\n' "$2"; } | root_bilan tee "$REDIS_ACL_FAYLI" >/dev/null
  root_bilan chown "$REDIS_EGASI" "$REDIS_ACL_FAYLI" 2>/dev/null || true
  root_bilan chmod 640 "$REDIS_ACL_FAYLI"
}

# acl_qator_ochir USER: user qatorini ACL faylidan o'chiradi.
acl_qator_ochir() {
  local qolgan
  qolgan=$(root_bilan grep -vE "^user $1 " "$REDIS_ACL_FAYLI" 2>/dev/null || true)
  { [ -n "$qolgan" ] && printf '%s\n' "$qolgan"; true; } | root_bilan tee "$REDIS_ACL_FAYLI" >/dev/null
}

# redis_user_tayyorla LOYIHA PREFIKS: loyiha ACL useri (parol SIRLAR da), faqat o'z prefiksiga;
# boshqa loyiha prefiksi bilan kesishsa — rad. Natija qatori bilan chiqadi (exit).
redis_user_tayyorla() {
  loyiha=$1; prefiks=$2
  SIRLAR=/opt/$loyiha/.deploy/secrets.env
  ruser=$(redis_user_nomi "$loyiha")
  redis_tayyorligi
  case "$(acl_qatori default)" in
    "user default on #"*) ;;
    *) echo "XATO: Redis ACL yoqilmagan (avval setup.sh -> redis_tune)"; exit 4 ;;
  esac

  parol=$(sir_ol "$SIRLAR" REDIS_PASSWORD)
  yangi_parol=0
  if [ -z "$parol" ]; then
    parol=$(openssl rand -base64 48 | tr -dc 'A-Za-z0-9')
    parol=${parol:0:32}
    yangi_parol=1
  fi
  kerakli=$(redis_acl_qoidasi "$ruser" "$parol" "$prefiks")

  # Eski nomli user: shu command yozgan ko'rinishda va aynan shu prefiks bilan bo'lsagina.
  eski_user=0
  case "$(acl_qatori "$loyiha")" in "user $loyiha on #"*" resetchannels ~$prefiks* &$prefiks* "*) [ "$loyiha" != default ] && eski_user=1 ;; esac
  istisno="$ruser|default"
  [ "$eski_user" = 1 ] && istisno="$istisno|$loyiha"

  # Boshqa loyihalar prefikslari bilan kesishmasin.
  while read -r boshqa boshqa_prefiks; do
    case "$prefiks" in "$boshqa_prefiks"*) kesish=1 ;; *) kesish=0 ;; esac
    case "$boshqa_prefiks" in "$prefiks"*) kesish=1 ;; esac
    if [ "$kesish" = 1 ]; then
      echo "XATO: prefiks \"$prefiks\" $boshqa useri prefiksi \"$boshqa_prefiks\" bilan kesishadi (server.redis.key_prefix ni o'zgartiring)"
      exit 4
    fi
  done < <(root_bilan grep -E '^user ' "$REDIS_ACL_FAYLI" 2>/dev/null \
    | grep -vE "^user ($istisno) " \
    | sed -nE 's/^user ([^ ]+) .* ~([^ *]*)\* .*/\1 \2/p')

  # parol_ishlaydimi: shu user va parol bilan PING (parol argv da emas, stdin da).
  parol_ishlaydimi() { [ "$(printf 'AUTH %s %s\nPING\n' "$ruser" "$parol" | redis_cli --no-auth-warning 2>/dev/null | tail -n 1)" = PONG ]; }

  if [ "$yangi_parol" = 0 ] && [ "$eski_user" = 0 ] && [ "$(acl_qatori "$ruser")" = "$kerakli" ] && parol_ishlaydimi; then
    echo "redis user allaqachon bor: $ruser (~$prefiks*)"
    echo "NATIJA=ozgarmadi"
    exit 0
  fi

  [ "$yangi_parol" = 1 ] && sir_yoz "$SIRLAR" REDIS_PASSWORD "$parol"
  eski=$(root_bilan cat "$REDIS_ACL_FAYLI" 2>/dev/null || true)
  [ "$eski_user" = 1 ] && acl_qator_ochir "$loyiha"
  acl_qator_yoz "$ruser" "$kerakli"
  if [ "$(redis_admin ACL LOAD 2>&1)" != OK ] || ! parol_ishlaydimi; then
    printf '%s\n' "$eski" | root_bilan tee "$REDIS_ACL_FAYLI" >/dev/null
    redis_admin ACL LOAD >/dev/null 2>&1 || true
    echo "XATO: redis ACL yuklanmadi yoki user ishlamadi, oldingi holat qaytarildi"
    exit 5
  fi
  [ "$eski_user" = 1 ] && echo "eski redis user o'chirildi: $loyiha"
  echo "redis user: $ruser (kalitlar va kanallar: $prefiks*)"
  echo "NATIJA=ozgartirildi"
}
