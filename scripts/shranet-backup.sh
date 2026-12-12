#!/bin/bash
# slens bazasining zaxira nusxasi (shranet): pg_dump -Fc işlab turgan stekdan (~/.config/slens/deploy), tekşiriladi,
# oxirgi KEEP tasi qoladi.
#
# Örnatiş (bir marta, skriptni öqib çiqqandan keyin; proyektlar papkasidan işga tuşmaydi — u yer AI niki):
#   install -D -m 755 ~/projects/shranet-lens/lens-backend/scripts/shranet-backup.sh ~/.local/bin/slens-backup
# Işlatiş:
#   slens-backup                 # ~/backups/slens/YYYY-MM-DD-HHMM-slens.dump
# Har kuni — systemd user timer (README «Zaxira nusxa»).
# Tiklaş: README «Zaxira nusxa».
set -euo pipefail

DEPLOY=${SLENS_DEPLOY:-$HOME/.config/slens/deploy}
DIR=${SLENS_BACKUP_DIR:-$HOME/backups/slens}
# Nusxalar soni (kunlik timer bilan — 2 hafta).
KEEP=${SLENS_BACKUP_KEEP:-14}

die() { echo "XATO: $*" >&2; exit 1; }

self=$(readlink -f "$0")
case "$self" in
/srv/data/claude/*) die "skript AI papkasidan işga tuşirilmaydi ($self). Öqib çiqing va örnating: install -D -m 755 $self ~/.local/bin/slens-backup" ;;
esac
case "$KEEP" in '' | *[!0-9]* | 0) die "SLENS_BACKUP_KEEP — musbat son" ;; esac
[ -f "$DEPLOY/compose.yaml" ] || die "$DEPLOY/compose.yaml yöq — avval slens-build"

pg() { docker compose -f "$DEPLOY/compose.yaml" --project-directory "$DEPLOY" exec -T postgres "$@"; }

umask 077
install -d -m 700 "$DIR"
out=$DIR/$(date +%F-%H%M)-slens.dump
part=$out.part
trap 'rm -f "$part"' EXIT

# -Fc: siqilgan, pg_restore bilan tanlab tiklaş mumkin; bitta tranzaksiya — izçil holat.
pg pg_dump -U slens -d slens -Fc >"$part"
# Fayl butunmi: pg_restore mundarijani öqiy olişi kerak.
pg pg_restore -l <"$part" >/dev/null || die "nusxa buzilgan: $part"
mv "$part" "$out"
echo "Tayyor: $out ($(du -h "$out" | cut -f1))"

# Eskilari: eng yangi KEEP tasi qoladi.
find "$DIR" -maxdepth 1 -name '*-slens.dump' -printf '%f\n' | sort -r | tail -n +$((KEEP + 1)) |
	while read -r f; do rm -f "$DIR/$f"; done
