# shellcheck shell=bash disable=SC2034,SC2154
# Server tomonidagi umumiy qism: har bir masofaviy skript oldiga qo'shiladi (masofaviy_matn).
# Operator mashinasida "source" qilinmaydi — matn sifatida skriptga qo'shiladi.
export LC_ALL=C LANG=C TERM=dumb PAGER=cat SYSTEMD_PAGER=cat NO_COLOR=1

# Skript "set -e" bilan kutilmaganda to'xtasa, qaysi buyruqda to'xtaganini aytadi.
# (inventory_collect kabi "set -e" siz skriptlarda jim turadi.)
kutilmagan_xato() {
  local kod=$1
  case $- in *e*) echo "XATO: kutilmagan xato (kod $kod): $2" ;; esac
}
set -E
trap 'kutilmagan_xato "$?" "$BASH_COMMAND"' ERR

# bor DASTUR: dastur o'rnatilganmi?
bor() { command -v "$1" >/dev/null 2>&1; }

# root_mi: joriy user rootmi?
root_mi() { [ "$(id -u)" = 0 ]; }

# root_bilan BUYRUQ...: root bo'lsa to'g'ridan-to'g'ri, aks holda parolsiz sudo bilan.
root_bilan() { if root_mi; then "$@"; else sudo -n "$@"; fi; }

# root_kerak: root yoki parolsiz sudo bo'lmasa, to'xtatadi.
root_kerak() {
  root_mi && return 0
  bor sudo && sudo -n true 2>/dev/null && return 0
  echo "XATO: root yoki parolsiz sudo kerak"
  exit 3
}

# b64_och NOM: malumot_qosh bilan qo'shilgan NOM_B64 o'zgaruvchisini ochadi.
b64_och() { local nom="${1}_B64"; printf '%s' "${!nom}" | base64 -d; }

# sir_ol FAYL KALIT: KALIT=QIYMAT faylidan qiymat (root 600 fayllar uchun).
# Fayl yoki kalit bo'lmasa — bo'sh natija (xato emas).
sir_ol() { { root_bilan sed -n "s/^$2=//p" "$1" 2>/dev/null || true; } | head -n 1; }

# sir_yoz FAYL KALIT QIYMAT: qiymatni yozadi yoki almashtiradi (fayl 600).
# Faqat xavfsiz belgili qiymatlar uchun (hex parollar, teglar).
sir_yoz() {
  root_bilan install -d -m 700 "$(dirname "$1")"
  root_bilan touch "$1"
  root_bilan chmod 600 "$1"
  if root_bilan grep -q "^$2=" "$1"; then
    root_bilan sed -i "s|^$2=.*|$2=$3|" "$1"
  else
    printf '%s=%s\n' "$2" "$3" | root_bilan tee -a "$1" >/dev/null
  fi
}

# os_malumot KALIT: /etc/os-release dan bitta qiymat (faylni ishga tushirmasdan).
os_malumot() { grep -E "^$1=" /etc/os-release 2>/dev/null | head -n 1 | cut -d= -f2- | tr -d '"'; }

# redis_user_nomi LOYIHA: loyiha Redis useri. "loyiha_" oldi qo'shimchasi bilan: loyiha
# nomida "_" bo'lmaydi, shuning uchun bu nom hech qachon "default" (admin), boshqa loyiha
# nomi yoki boshqa loyiha useri bilan to'qnashmaydi.
redis_user_nomi() { printf 'loyiha_%s' "$1"; }

# --- apt yordamchilari ---

# apt_kerak: apt bo'lmasa (Debian/Ubuntu emas), to'xtatadi.
apt_kerak() { bor apt-get || { echo "XATO: apt-get yo'q (Debian/Ubuntu emas)"; exit 4; }; }

# paket_bormi PAKET: paket o'rnatilganmi?
paket_bormi() { dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q 'install ok installed'; }

# apt_royxat_yoshi: oxirgi muvaffaqiyatli "apt-get update" dan beri o'tgan soat.
# Ubuntu belgisi (update-success-stamp) bo'lsa shundan, aks holda ro'yxat
# fayllarining lokal o'zgarish vaqtidan (ctime). mtime ishlatilmaydi: apt unga
# repo serveridagi vaqtni yozadi. Hech qachon yangilanmagan bo'lsa 99999.
APT_BELGI=/var/lib/apt/periodic/update-success-stamp
apt_royxat_yoshi() {
  local oxirgi
  if test -e "$APT_BELGI"; then
    oxirgi=$(stat -c %Y "$APT_BELGI")
  else
    oxirgi=$(find /var/lib/apt/lists -maxdepth 1 -type f -name '*Release' -printf '%C@\n' 2>/dev/null | sort -n | tail -n 1 | cut -d. -f1)
  fi
  if [ -n "$oxirgi" ]; then echo $(( ($(date +%s) - oxirgi) / 3600 )); else echo 99999; fi
}

# apt_yangila: "apt-get update" va belgini yangilash.
apt_yangila() {
  root_bilan env DEBIAN_FRONTEND=noninteractive apt-get update -q -o DPkg::Lock::Timeout=120 2>&1 | tail -n 3
  root_bilan mkdir -p "$(dirname "$APT_BELGI")"
  root_bilan touch "$APT_BELGI"
}

# apt_tayyorla: ro'yxat 24 soatdan eski yoki umuman yo'q bo'lsa yangilaydi.
apt_tayyorla() { [ "$(apt_royxat_yoshi)" -lt 24 ] || apt_yangila; }

# apt_ornat PAKET...: paketlarni so'rovsiz o'rnatadi.
apt_ornat() {
  root_bilan env DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends \
    -o DPkg::Lock::Timeout=120 "$@" 2>&1 | tail -n 3
}

# --- systemd yordamchilari ---

# systemd_bormi: tizim systemd bilan ishlayaptimi?
# nginx_http2_tinglash: 443 server bloki uchun NGINX_SSL_LISTEN va NGINX_HTTP2 (qator yoki bo'sh).
# nginx 1.25.1+ da "listen ... http2" eskirgan (warn) — alohida "http2 on;"; eskisi "http2 on" ni bilmaydi.
nginx_http2_tinglash() {
  NGINX_SSL_LISTEN="443 ssl http2"; NGINX_HTTP2=""
  _v=$(nginx -v 2>&1 | sed -n 's|.*nginx/\([0-9][0-9.]*\).*|\1|p')
  if [ -n "$_v" ] && printf '1.25.1\n%s\n' "$_v" | sort -V -C; then
    NGINX_SSL_LISTEN="443 ssl"; NGINX_HTTP2="    http2 on;"
  fi
}

systemd_bormi() { [ -d /run/systemd/system ]; }

# servis_tayyormi NOM: servis yoqilgan va ishlayaptimi? (systemd bo'lmasa tekshirib bo'lmaydi.)
servis_tayyormi() {
  systemd_bormi || return 0
  systemctl is-enabled -q "$1" 2>/dev/null && systemctl is-active -q "$1" 2>/dev/null
}

# servisni_yoq NOM: servisni yoqib, ishga tushiradi.
servisni_yoq() {
  if systemd_bormi; then
    root_bilan systemctl enable --now -q "$1"
  else
    echo "DIQQAT: systemd yo'q, $1 avtomatik ishga tushirilmadi"
  fi
}
