#!/bin/sh
# Image larni (backend, agent, files — şu repo HEAD; web — ../lens-web HEAD) yiğib PC registry ga yozadi:
#   127.0.0.1:5000/slens/{backend,agent,files,web}:<git sha 12>. Repolar toza va push qilingan bölişi şart.
# AI ning öz tekşiruvi (image lar yiğiladimi); shranet stegi bularni işlatmaydi — u scripts/shranet-build.sh bilan özi yiğadi.
set -eu
cd "$(dirname "$0")/.."
reg=127.0.0.1:5000/slens
for d in . ../lens-web; do
	[ -z "$(git -C "$d" status --porcelain)" ] || { echo "$d: commit qilinmagan özgariş bor" >&2; exit 1; }
done
tag=$(git rev-parse --short=12 HEAD)
wtag=$(git -C ../lens-web rev-parse --short=12 HEAD)
docker build -q --target backend -t "$reg/backend:$tag" .
docker build -q --target agent -t "$reg/agent:$tag" .
docker build -q --target files -t "$reg/files:$tag" .
docker build -q -t "$reg/web:$wtag" ../lens-web
for i in "backend:$tag" "agent:$tag" "files:$tag" "web:$wtag"; do docker push -q "$reg/$i"; done
echo "SLENS_TAG=$tag"
echo "SLENS_WEB_TAG=$wtag"
