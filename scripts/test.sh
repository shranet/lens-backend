#!/bin/sh
# go vet + go test -race haqiqiy postgres:18.6 bilan (vaqtinçalik konteyner va tarmoq, oxirida óçadi).
# Argument berilsa — go test ga (masalan: scripts/test.sh -run TestAuth ./internal/web).
# USB modemda: modul keşi tóliq bólsa ishlaydi (GOPROXY=off emas — keşda bólmasa yuklaydi).
set -eu
cd "$(dirname "$0")/.."
name=slens-test-$$
cleanup() {
	docker rm -f "$name-pg" >/dev/null 2>&1 || true
	docker network rm "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM
docker network create "$name" >/dev/null
docker run -d --rm --pull never --name "$name-pg" --network "$name" --memory 512m \
	-e POSTGRES_PASSWORD=test -e POSTGRES_DB=slens postgres:18.6 \
	-c shared_buffers=64MB -c fsync=off -c synchronous_commit=off >/dev/null
timeout 60 sh -c "until docker exec $name-pg pg_isready -U postgres -d slens -q; do sleep 1; done"
url="postgres://postgres:test@$name-pg:5432/slens?sslmode=disable"
args=${*:-./...}
docker run --rm --pull never --network "$name" \
	-v devcache-gomod:/go/pkg/mod -v devcache-gobuild:/root/.cache/go-build -v "$PWD":/src -w /src \
	-e GOTOOLCHAIN=local -e GOFLAGS=-mod=mod -e DATABASE_URL="$url" -e TEST_DATABASE_URL="$url" \
	golang:1.26.10 sh -c "test -z \"\$(gofmt -l .)\" || { gofmt -l .; echo 'gofmt kerak'; exit 1; }
		go run ./cmd/lens migrate && go vet ./... && go test -race -count=1 $args"
