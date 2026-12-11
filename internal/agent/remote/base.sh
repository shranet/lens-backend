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

# os_malumot KALIT: /etc/os-release dan bitta qiymat (faylni ishga tushirmasdan).
os_malumot() { grep -E "^$1=" /etc/os-release 2>/dev/null | head -n 1 | cut -d= -f2- | tr -d '"'; }

# --- systemd yordamchilari ---

systemd_bormi() { [ -d /run/systemd/system ]; }
