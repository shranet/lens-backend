# Server: qisqa holat, faqat öqiş (admin «Serverlar» → «Tekşiriş»): OS, root, PostgreSQL (host yoki docker), docker,
# Redis, deploy_readonly. Heç narsa özgartirilmaydi; topilmagan narsa — xato emas.
set -uo pipefail
echo "host: $(hostname 2>/dev/null || echo '?')"
echo "os: $(os_malumot PRETTY_NAME) ($(uname -r))"
if root_mi; then
  echo "root: ha"
elif bor sudo && sudo -n true 2>/dev/null; then
  echo "root: parolsiz sudo"
else
  echo "root: yöq (lens işlamaydi)"
fi
if bor psql; then
  if v=$(printf 'SHOW server_version;\n' | psql_root 2>/dev/null) && [ -n "$v" ]; then
    echo "postgresql (host): $v"
    if pg_ro_bormi 2>/dev/null; then
      if pg_ro_begonami 2>/dev/null; then echo "deploy_readonly: bor, lekin deploy yaratmagan"; else echo "deploy_readonly: bor"; fi
    else
      echo "deploy_readonly: yöq («Qöllaş» yaratadi)"
    fi
  else
    echo "postgresql (host): örnatilgan, lekin işlamayapti"
  fi
else
  echo "postgresql (host): yöq"
fi
if bor docker; then
  if v=$(docker version --format '{{.Server.Version}}' 2>/dev/null); then
    echo "docker: $v"
    docker ps --format '{{.Names}} {{.Image}}' 2>/dev/null | awk '$2 ~ /postgres|pgvector|postgis/ { print "postgresql (docker): " $1 " (" $2 ")" } $2 ~ /redis|valkey/ { print "redis (docker): " $1 " (" $2 ")" }'
  else
    echo "docker: örnatilgan, lekin işlamayapti"
  fi
else
  echo "docker: yöq"
fi
if bor redis-server; then
  echo "redis (host): $(redis-server --version 2>/dev/null | awk '{ print $3 }')"
else
  echo "redis (host): yöq"
fi
exit 0
