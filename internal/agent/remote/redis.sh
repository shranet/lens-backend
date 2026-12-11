# shellcheck shell=bash disable=SC2034,SC2154
# Server tomoni: Redis holatini óqiş uçun (logs.sh redis_holati). Admin paroli REDIS_ADMIN_FAYLI da (root 600).
# Ulaniş usulini (redis_cli) redis_host.sh beradi.
REDIS_ADMIN_FAYLI=/etc/redis/deploy-admin.pass

# redis_admin ARG...: redis-cli admin paroli bilan (parol argv da emas, env da).
redis_admin() { REDISCLI_AUTH="$(root_bilan cat "$REDIS_ADMIN_FAYLI" 2>/dev/null)" redis_cli --no-auth-warning "$@"; }

