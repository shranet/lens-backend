# Server: qisqa holat, faqat óqiş (admin «Serverlar» → «Tekşiriş»): OS, root, PostgreSQL (host yoki docker), docker,
# Redis, deploy_readonly. Hech narsa ózgartirilmaydi; topilmagan narsa — xato emas.
set -uo pipefail
echo "host: $(hostname 2>/dev/null || echo '?')"
echo "os: $(os_malumot PRETTY_NAME) ($(uname -r))"
if root_mi; then
  echo "root: ha"
elif bor sudo && sudo -n true 2>/dev/null; then
  echo "root: parolsiz sudo"
else
  echo "root: yóq (lens işlamaydi)"
fi
if bor psql; then
  if v=$(printf 'SHOW server_version;\n' | psql_root 2>/dev/null) && [ -n "$v" ]; then
    echo "postgresql (host): $v"
    if pg_ro_bormi 2>/dev/null; then
      if pg_ro_begonami 2>/dev/null; then echo "deploy_readonly: bor, lekin deploy yaratmagan"; else echo "deploy_readonly: bor"; fi
    else
      echo "deploy_readonly: yóq («Qóllaş» yaratadi)"
    fi
  else
    echo "postgresql (host): órnatilgan, lekin işlamayapti"
  fi
else
  echo "postgresql (host): yóq"
fi
if bor docker; then
  if v=$(docker version --format '{{.Server.Version}}' 2>/dev/null); then
    echo "docker: $v"
    docker ps --format '{{.Names}} {{.Image}}' 2>/dev/null | awk '$2 ~ /postgres|pgvector|postgis/ { print "postgresql (docker): " $1 " (" $2 ")" } $2 ~ /redis|valkey/ { print "redis (docker): " $1 " (" $2 ")" }'
  else
    echo "docker: órnatilgan, lekin işlamayapti"
  fi
else
  echo "docker: yóq"
fi
if bor redis-server; then
  echo "redis (host): $(redis-server --version 2>/dev/null | awk '{ print $3 }')"
else
  echo "redis (host): yóq"
fi
exit 0
