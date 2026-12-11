# lens-backend (shranet) — ish vaqtlari

- `scripts/test.sh` (gofmt + migrate + vet + test -race, postgres:18.6): 20 s (load ~1, 2026-12-11).
- Uchala image build + push (`scripts/release.sh`, kesh bilan): 22 s (load ~1, 2026-12-11); birinçi build 147 s.
- Dev image (debian:13.2, ide: false) build + klon + ishga tuşiş: ~70 s (2026-12-10). IDE tóplami (code-server) hali
  ólçanmagan.
