# Server: loyiha loglari va holati ($1 loyiha, $2 manbalar, $3 soniya, $4 qatorlar, $5 PII 0|1, $6 app; QIDIRUV — b64).
# Asli — ruvex-deploy commands/common/logs_read.sh.
set -euo pipefail
loyiha=$1; manbalar=$2; SONIYA=$3; QATORLAR=$4; LOG_PII=$5; APP=${6:-}
QIDIRUV=$(b64_och QIDIRUV)
root_kerak
loyiha_bormi || { echo "XATO: $loyiha şu serverga deploy qilinmagan"; exit 6; }
manba_kerak() { "$1_bormi" || { echo "XATO: $1 yöq yoki işlamayapti"; exit 4; }; }

# bolim MANBA: bitta manba (alohida jarayonda; exit 4 — manba yöq, 7 — app topilmadi).
bolim() {
  local domenlar bazalar
  case "$1" in
    overview) umumiy_holat | log_tozala ;;
    app)
      # grep -q emas: erta çiqsa pipefail bilan "topilmadi" bölib qolardi.
      if [ -n "$APP" ] && [ -z "$(loyiha_konteynerlari "$APP")" ] \
          && [[ " $(host_ilovalari 2>/dev/null | cut -d' ' -f1 | tr '\n' ' ') " != *" $APP "* ]]; then
        echo "XATO: app topilmadi: $APP (bor: $(app_nomlari))"
        exit 7
      fi
      app_loglari | log_chiqar
      ;;
    nginx-access)
      manba_kerak nginx
      domenlar=$(loyiha_domenlari)
      echo "# domenlar: $domenlar"
      nginx_access_xom | domen_filtri "$domenlar" | log_chiqar
      ;;
    nginx-error)
      manba_kerak nginx
      domenlar=$(loyiha_domenlari)
      echo "# domenlar: $domenlar"
      nginx_error_xom | xato_domen_filtri "$domenlar" | log_chiqar
      ;;
    postgres)
      manba_kerak pg
      bazalar=$(loyiha_bazalari)
      echo "# bazalar: $bazalar"
      if [ -n "${bazalar// /}" ]; then pg_log_xom | pg_log_filtri "$bazalar" | log_chiqar; else echo "(loyiha bazalari topilmadi)"; fi
      ;;
    pg-stats) manba_kerak pg; pg_statistika | log_tozala ;;
    redis) manba_kerak redis; redis_holati ;;
  esac
}

echo "# $loyiha: $manbalar, oxirgi ${SONIYA}s$([ -n "$APP" ] && echo ", app $APP")$([ -n "$QIDIRUV" ] && echo ", qidiruv bor")"
# Manbalar bir vaqtda, har biri öz jarayonida; natija pipe orqali (diskka yozilmaydi), çiqiş söralgan tartibda.
# Har bölim oxirida "@@KOD N" — bölim holati; biri yiqilsa qolganlari baribir qaytadi.
# Har bölim BOLIM_MAX soniyada tugamasa — butun jarayon guruhi bilan töxtatiladi (osilgan docker/psql/DNS butun
# javobni kutdirmasin; boşqa bölimlar baribir qaytadi). set -m — bölim öz guruhida (bolalari bilan öldiriladi);
# stdin /dev/null: job control da fon jarayoni stdin ni (bash -s skripti) öqib qöymasin.
BOLIM_MAX=45
oqimlar=""
for m in ${manbalar//,/ }; do
  # "&" + wait: "||" içidagi subshell da set -e öçib qolardi (bölim xatosi "ok" bölib ketardi).
  exec {fd}< <( k=0
    set -m
    ( bolim "$m" ) </dev/null 2>&1 & p=$!
    ( sleep "$BOLIM_MAX"; kill -TERM -- "-$p" 2>/dev/null ) </dev/null >/dev/null 2>&1 & q=$!
    set +m
    wait "$p" || k=$?
    if kill -0 -- "-$q" 2>/dev/null; then kill -TERM -- "-$q" 2>/dev/null || true
    else echo "(bölim ${BOLIM_MAX} s içida tugamadi — töxtatildi)"; k=124; fi
    printf '\n@@KOD %s\n' "$k" )
  oqimlar="$oqimlar $m:$fd"
done
soni=0 oxirgi=0
for juft in $oqimlar; do
  m=${juft%%:*} fd=${juft#*:}
  matn=$(cat <&"$fd")
  exec {fd}<&-
  kod=${matn##*@@KOD }
  matn=${matn%@@KOD *}
  while [ "${matn%$'\n'}" != "$matn" ]; do matn=${matn%$'\n'}; done
  case "$kod" in
    0) holat=ok ;;
    4) holat=source_missing ;;
    7) holat=app_not_found ;;
    *) holat=error ;;
  esac
  printf '=== %s: %s\n' "$m" "$holat"
  [ -z "$matn" ] || printf '%s\n' "$matn"
  soni=$((soni + 1)) oxirgi=$kod
done
# Bitta manba söralgan bölsa — uning kodi (log_ro.sh 22/25 ga aylantiradi); bir neçta — har bölim öz holati bilan, 0.
if [ "$soni" = 1 ] && [ "$oxirgi" != 0 ]; then
  case "$oxirgi" in 4|7) exit "$oxirgi" ;; *) exit 1 ;; esac
fi
