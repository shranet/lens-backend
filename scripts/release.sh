#!/bin/sh
# Uchala image ni (backend, agent — şu repo HEAD; web — ../lens-web HEAD) yiǵib PC registry ga yozadi:
#   127.0.0.1:5000/slens/{backend,agent,web}:<git sha 12>. Repolar toza va push qilingan bólişi şart.
# Oxirida .env uçun SLENS_TAG va SLENS_WEB_TAG ni chiqaradi (shranet: docker compose pull && up -d).
set -eu
cd "$(dirname "$0")/.."
reg=127.0.0.1:5000/slens
for d in . ../lens-web; do
	[ -z "$(git -C "$d" status --porcelain)" ] || { echo "$d: commit qilinmagan ózgariş bor" >&2; exit 1; }
done
tag=$(git rev-parse --short=12 HEAD)
wtag=$(git -C ../lens-web rev-parse --short=12 HEAD)
docker build -q --target backend -t "$reg/backend:$tag" .
docker build -q --target agent -t "$reg/agent:$tag" .
docker build -q -t "$reg/web:$wtag" ../lens-web
for i in "backend:$tag" "agent:$tag" "web:$wtag"; do docker push -q "$reg/$i"; done
echo "SLENS_TAG=$tag"
echo "SLENS_WEB_TAG=$wtag"
