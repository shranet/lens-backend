# Server: Graylog search API dan öqiş ($1 loyiha; GRAYLOG_URLS — manzillar böşliq bilan, YOL — /api/search/... ? sörov;
# ikkalasi b64). Token — serverdagi /etc/slens/graylog/<loyiha>.token (root, 600): git da ham, slens da ham yöq.
# Faqat GET search; birinçi manzil javob bermasa (ulaniş, 5xx) — keyingisi. Çiqiş: javob tanasi, oxirgi qator
# "@@HTTP <kod>". Kodlar: 0 — 2xx, 4 — curl yöq, 8 — token fayli yöq, 9 — token rad etildi, 10 — Graylog javob
# bermadi, 11 — sörov rad etildi (4xx).
set -euo pipefail
loyiha=$1
URLLAR=$(b64_och GRAYLOG_URLS)
YOL=$(b64_och YOL)
root_kerak
bor curl || { echo "XATO: serverda curl yöq"; exit 4; }
[[ $loyiha =~ ^[a-z0-9][a-z0-9-]{0,62}$ ]] || { echo "XATO: loyiha nomi yaroqsiz"; exit 1; }
# Yöl agentda yiğiladi (URL kodlangan); bu yerda qayta tekşiriladi: faqat search, boşqa API ga çiqib bölmaydi.
[[ $YOL =~ ^/api/search/universal/(relative|absolute)(/terms)?\?[A-Za-z0-9%._~\&=+*-]{1,8000}$ ]] \
  || { echo "XATO: ruxsat etilmagan yöl"; exit 1; }
fayl=/etc/slens/graylog/$loyiha.token
token=$(root_bilan cat "$fayl" 2>/dev/null | tr -d '[:space:]') || token=""
[ -n "$token" ] || { echo "XATO: $fayl yöq yoki böş"; exit 8; }
[[ $token =~ ^[A-Za-z0-9]{16,200}$ ]] || { echo "XATO: $fayl da token formati notöğri"; exit 8; }

oxirgi=""
for u in $URLLAR; do
  [[ $u =~ ^https?://[0-9.]{7,15}:[0-9]{1,5}$ ]] || { echo "XATO: manzil yaroqsiz"; exit 1; }
  # Token curl ga stdin dagi config orqali (argv da emas — ps da körinmaydi); redirect ga ergaşilmaydi.
  kod=0
  javob=$(printf 'user = "%s:token"\n' "$token" | curl -sS -K - --connect-timeout 5 --max-time 15 --max-redirs 0 \
    --max-filesize 8000000 -H 'Accept: application/json' -H 'X-Requested-By: slens' \
    -w '\n@@HTTP %{http_code}' "$u$YOL" 2>&1) || kod=$?
  javob=${javob//"$token"/***}
  http=${javob##*@@HTTP }
  case "$kod:$http" in
    0:2??) printf '%s\n' "$javob"; exit 0 ;;
    0:401 | 0:403) printf '%s\n' "$javob"; exit 9 ;;
    0:4??) printf '%s\n' "$javob"; exit 11 ;;
  esac
  oxirgi="$u: curl $kod, $(printf '%s' "$javob" | tail -c 300)"
done
echo "XATO: Graylog javob bermadi — $oxirgi"
exit 10
