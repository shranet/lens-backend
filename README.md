# lens-backend (shranet)

Panel API va MCP (`cmd/lens`), serverlar va dev konteynerlar bilan işlaydigan agent (`cmd/lens-agent`). Arxitektura —
[`../lens-docs/README.md`](../lens-docs/README.md).

## Işga tuşiriş (owner, shranet terminali)

```bash
cd ~/projects/shranet-lens/lens-backend
cp env.example .env && chmod 600 .env   # SLENS_TAG, SLENS_WEB_TAG — scripts/release.sh chiqargan qiymatlar
sed -i "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(openssl rand -hex 24)/" .env
docker compose pull && docker compose up -d
# birinçi admin (parol so'raladi, ekranda kórinmaydi):
read -rsp 'Parol: ' P; echo; printf '%s\n' "$P" | docker compose exec -T backend lens admin create --login shranet --name Shranet; unset P
```

Panel: `http://ubuntupc:8790/` (Tailscale). Keyin: Admin → Proyektlar → «Hammasini qóşiş», Userlar → yangi user,
proyektga biriktiriş.

Kerak bo'ladi:
- shranet ning `~/.ssh` ida prod serverlarga root kaliti va `known_hosts` da serverlar (agent `StrictHostKeyChecking=yes`);
- proyektlar: `~/projects` (bindfs ko'zgusi `/srv/data/claude/projects`, `mirror=shranet`) — rootless docker ičida guruh ruxsati işlamaydi;
- rootless docker socket `/run/user/1000/docker.sock` (boşqa joyda bólsa — `XDG_RUNTIME_DIR`).

## Servislar

| Servis | Image | Nima |
|---|---|---|
| `postgres` | postgres:18.6 | lens bazasi (volume `slens_pgdata`) |
| `backend` | slens/backend | `/api`, `/mcp`; migratsiyalar ishga tuşganda |
| `agent` | slens/agent | `~/.ssh` (ro), proyektlar (ro), docker socket; volume `slens-state` (IDE tóplamlari, SSH kalitlari, dev holati) |
| `web` | slens/web | `../lens-web`; `${LENS_BIND}:${LENS_PORT}` → 8080 |

Dev konteynerlar: `slens-dev-<user>.<papka>` (`docker ps --filter label=uz.shranet.slens.dev`), volume lari
`…_ws`, `…_home`, `…_hostkeys`; image lar `slens-dev/devbox:<hash>`. Portlar: SSH 25000–25999, IDE 26000–26999 (faqat
`DEV_HOST_IP` da).

## Ishlab chiqiş

- `scripts/release.sh` — uchala image ni yiǵib `127.0.0.1:5000/slens/*` ga yozadi, teglarni chiqaradi (shranet `127.0.0.1:5001` dan tortadi).

- `scripts/test.sh` — gofmt, migratsiya, `go vet`, `go test -race` vaqtinçalik postgres:18.6 bilan (konteyner va
  tarmoq oxirida óçadi). Bitta test: `scripts/test.sh -run TestAuth ./internal/web`.
- sqlc: `docker run --rm --network none -v "$PWD":/src -w /src sqlc/sqlc:1.31.1 generate` (`queries/` → `internal/db`).
- `internal/agent/remote/*.sh` — ruvex-deploy `lib/remote` (VDS qismi) va buyruqlar tanalari nusxasi; `internal/devspec` —
  ruvex-lens devbox `helper/devspec` nusxasi (`ide-defaults.json` qóşilgan).
