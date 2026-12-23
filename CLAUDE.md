# lens-backend (shranet) — iş vaqtlari

- `scripts/test.sh` (gofmt + migrate + vet + test -race, postgres:18.6): 38 s (load ~1, 2026-12-18).
- Uçala image build + push (`scripts/release.sh`, keş bilan): 22 s (load ~1, 2026-12-11); birinçi build 147 s.
- Dev image (debian:13.2, ide: false) build + klon + işga tuşiş: ~70 s (2026-12-10).
- IDE töplami (Go steki, layerli): birinçi build 85 s, faqat yamoq yoki lens kengaytmasi özgarsa 37 s, ombga yoziş
  2 s (load ~3, 2026-12-23). Eski bitta layerli töplam JVM stekida 7 daqiqa olardi (ombga yoziş 252 s).
