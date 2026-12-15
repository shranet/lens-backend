# Server: Graylog search API dan öqiş ($1 loyiha; GRAYLOG_URLS — manzillar böşliq bilan; YOL — /api/search/... ? sörov
# yoki /api/views/search/sync; TANA — views uçun JSON (POST), aks holda böş; hammasi b64). Token — serverdagi
# /etc/slens/graylog/<loyiha>.token (root, 600): git da ham, slens da ham yöq. Faylda bitta qator — hamma manzil uçun;
# manzillar har xil Graylog (tokenlari alohida) bölsa — har manzilga bitta qator, GRAYLOG_URLS tartibida. Faqat search:
# GET universal yoki POST views/search/sync (group_by); manzil javob bermasa (ulaniş, 5xx) yoki token rad etilsa —
# keyingisi. Çiqiş: javob tanasi, oxirgi qator "@@HTTP <kod>". Kodlar: 0 — 2xx, 4 — curl yöq, 8 — token fayli yöq yoki
# notöğri, 9 — token rad etildi (hech bir manzil javob bermadi, kamida bittasi 401/403), 10 — Graylog javob bermadi,
# 11 — sörov rad etildi (4xx yoki 5xx da query tahlil xatosi).
set -euo pipefail
loyiha=$1
URLLAR=$(b64_och GRAYLOG_URLS)
YOL=$(b64_och YOL)
TANA=$(b64_och TANA)
root_kerak
bor curl || { echo "XATO: serverda curl yöq"; exit 4; }
[[ $loyiha =~ ^[a-z0-9][a-z0-9-]{0,62}$ ]] || { echo "XATO: loyiha nomi yaroqsiz"; exit 1; }
# Yöl agentda yiğiladi (URL kodlangan); bu yerda qayta tekşiriladi: faqat search, boşqa API ga çiqib bölmaydi.
if [ "$YOL" = /api/views/search/sync ]; then
  # Faqat bitta sinxron qidiruv (saqlangan view/dashboard yaratilmaydi); tana — agent yiğgan bir qatorli JSON.
  [[ ${#TANA} -ge 20 && ${#TANA} -le 16000 && $TANA == '{"queries":[{'* && $TANA != *$'\n'* ]] \
    || { echo "XATO: views sörovi yaroqsiz"; exit 1; }
else
  [[ -z $TANA && $YOL =~ ^/api/search/universal/(relative|absolute)\?[A-Za-z0-9%._~\&=+*-]{1,8000}$ ]] \
    || { echo "XATO: ruxsat etilmagan yöl"; exit 1; }
fi
fayl=/etc/slens/graylog/$loyiha.token
tokenlar=()
mapfile -t qatorlar < <(root_bilan cat "$fayl" 2>/dev/null || true)
for q in "${qatorlar[@]}"; do
  q=$(printf '%s' "$q" | tr -d '[:space:]')
  [ -z "$q" ] && continue
  [[ $q =~ ^[A-Za-z0-9]{16,200}$ ]] || { echo "XATO: $fayl da token formati notöğri"; exit 8; }
  tokenlar+=("$q")
done
read -ra manzillar <<<"$URLLAR"
[ ${#tokenlar[@]} -gt 0 ] || { echo "XATO: $fayl yöq yoki böş"; exit 8; }
[ ${#tokenlar[@]} -eq 1 ] || [ ${#tokenlar[@]} -eq ${#manzillar[@]} ] \
  || { echo "XATO: $fayl da ${#tokenlar[@]} ta token, manzillar ${#manzillar[@]} ta — bitta yoki har manzilga bittadan"; exit 8; }

oxirgi=""
rad=""
for i in "${!manzillar[@]}"; do
  u=${manzillar[$i]}
  [[ $u =~ ^https?://[0-9.]{7,15}:[0-9]{1,5}$ ]] || { echo "XATO: manzil yaroqsiz"; exit 1; }
  token=${tokenlar[$i]:-${tokenlar[0]}}
  # Token (va views tanasi) curl ga stdin dagi config orqali (argv da emas — ps da körinmaydi); redirect ga ergaşilmaydi.
  cfg=$(printf 'user = "%s:token"' "$token")
  if [ -n "$TANA" ]; then
    tana=${TANA//\\/\\\\}
    cfg+=$(printf '\nheader = "Content-Type: application/json"\ndata-binary = "%s"' "${tana//\"/\\\"}")
  fi
  kod=0
  javob=$(printf '%s\n' "$cfg" | curl -sS -K - --connect-timeout 5 --max-time 15 --max-redirs 0 \
    --max-filesize 8000000 -H 'Accept: application/json' -H 'X-Requested-By: slens' \
    -w '\n@@HTTP %{http_code}' "$u$YOL" 2>&1) || kod=$?
  for t in "${tokenlar[@]}"; do javob=${javob//"$t"/***}; done
  http=${javob##*@@HTTP }
  case "$kod:$http" in
    0:2??) printf '%s\n' "$javob"; exit 0 ;;
    0:401 | 0:403) rad="$rad $u ($((i + 1))-token, $http)"; continue ;;
    0:4??) printf '%s\n' "$javob"; exit 11 ;;
    0:5??) [[ $javob == *query_shard_exception* || $javob == *"Failed to parse query"* ]] && { printf '%s\n' "$javob"; exit 11; } ;;
  esac
  oxirgi="$u: curl $kod, $(printf '%s' "$javob" | tail -c 300)"
done
[ -z "$rad" ] || { echo "XATO: token rad etildi:$rad${oxirgi:+; $oxirgi}"; exit 9; }
echo "XATO: Graylog javob bermadi — $oxirgi"
exit 10
