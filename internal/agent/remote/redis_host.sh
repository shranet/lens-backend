# shellcheck shell=bash disable=SC2034,SC2154
# Server tomoni (VDS): Redis hostda (distributiv paketi) — lib/remote/redis.sh uchun ulanish.
redis_tayyorligi() { bor redis-server || { echo "XATO: redis o'rnatilmagan"; exit 4; }; }
redis_cli() { redis-cli "$@"; }
REDIS_EGASI=redis:redis
