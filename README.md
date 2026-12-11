# lens-backend (shranet)

Panel API va MCP (`cmd/lens`), serverlar va dev konteynerlar bilan işlaydigan agent (`cmd/lens-agent`). Arxitektura —
[`../lens-docs/README.md`](../lens-docs/README.md).

## Işga tuşiriş (owner, shranet terminali)

```bash
cd ~/projects/shranet-lens/lens-backend
cp env.example .env && chmod 600 .env   # SLENS_TAG, SLENS_WEB_TAG — scripts/release.sh chiqargan qiymatlar
sed -i "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(openssl rand -hex 24)/" .env
# serverda bajariladigan skriptlar (owner kórib chiqib kóçiradi, «Skriptlar» bólimi):
install -d -m 755 ~/.config/slens/scripts && install -m 644 ~/projects/shranet-lens/lens-backend/internal/agent/remote/*.sh ~/.config/slens/scripts/
docker compose pull && docker compose up -d
# birinçi admin (parol so'raladi, ekranda kórinmaydi):
read -rsp 'Parol: ' P; echo; printf '%s\n' "$P" | docker compose exec -T backend lens admin create --login shranet --name Shranet; unset P
```

Panel: `http://ubuntupc:8790/` (Tailscale). Keyin: Admin → Serverlar → server qóşiş va «Tekşiriş» (host kaliti
barmoq izini tasdiqlaş), Proyektlar → «Hammasini qóşiş» va har proyektga server, Userlar → yangi user, proyektga
biriktiriş.

Kerak bo'ladi:
- shranet ning `~/.ssh` ida prod serverlarga root kaliti (faqat şaxsiy kalit; host kalitlari slens bazasida, `known_hosts`
  işlatilmaydi);
- `~/.config/slens/scripts` — serverda bajariladigan skriptlar (pastda);
- proyektlar: `~/projects` (bindfs ko'zgusi `/srv/data/claude/projects`, `mirror=shranet`) — rootless docker ičida guruh ruxsati işlamaydi;
- rootless docker socket `/run/user/1000/docker.sock` (boşqa joyda bólsa — `XDG_RUNTIME_DIR`).

## Serverlar

Admin «Serverlar» sahifasida qóşadi: nom, IPv4, SSH port. Proyektga kópi bilan bitta server, serverda kóp proyekt;
db-read va log-read proyekt serveriga ulanadi (`deploy/targets/*.json` va conf lardagi `server` qatori işlatilmaydi).

- **Host kaliti:** «Tekşiriş» — agent `ssh-keyscan` qiladi, admin barmoq izini serverdagi `ssh-keygen -lf
  /etc/ssh/ssh_host_ed25519_key.pub` bilan solişturib tasdiqlaydi. Tasdiqlanmagan serverga agent ulanmaydi
  (`server_unverified`). Har ulanişda agent vaqtinçalik `known_hosts` yozadi (`StrictHostKeyChecking=yes`,
  `GlobalKnownHostsFile=/dev/null`).
- IP yoki port ózgarsa — host kaliti óçadi, şu serverdagi proyektlarning qóllangan db-read/log-read lari ham óçadi;
  proyekt serveri ózgarsa — óşa proyektniki óçadi (qayta «Qóllaş»).

## Skriptlar

Serverga `ssh root@ip bash -s` orqali matn yuboriladi (maʼlumot base64 ózgaruvchilarda, serverda hech narsa
saqlanmaydi). Agent faqat `AGENT_SCRIPTS_DIR` (compose: `~/.config/slens/scripts` → `/scripts`, ro) dagi fayllarni
işlatadi va har chaqiruvda qayta óqiydi; `internal/agent/remote/*.sh` (binarga qóşilgan) — faqat solişturiş uçun namuna.
AI kodni ózgartirsa ham owner kóçirmaguncha serverda eski matn işlaydi. «Tizim holati» farqni (`diff -u`) kórsatadi.

```bash
diff -ru ~/.config/slens/scripts ~/projects/shranet-lens/lens-backend/internal/agent/remote   # kórib chiqiş
install -d -m 755 ~/.config/slens/scripts && install -m 644 ~/projects/shranet-lens/lens-backend/internal/agent/remote/*.sh ~/.config/slens/scripts/
```

Fayl yóq bólsa sórov `scripts_missing` bilan rad etiladi (qayta işga tuşiriş kerak emas).

## Prod baza paroli (10 daqiqa)

`deploy_readonly` rolida doimiy parol yóq: «Qóllaş» rolni `PASSWORD NULL` bilan yaratadi (mavjud rol paroliga
tegmaydi). Har sórovdan oldin agent `cmd_readonly_session` bilan yangi parol oladi (`openssl rand -hex 24`,
`VALID UNTIL` hozir + 10 daqiqa, SQL server logiga tuşmaydi), RAM da server başiga 9 daqiqa saqlaydi. «Qóllaş» dan
keyin keş óçadi (ruxsatlar sinovi vaqtinçalik 2 daqiqalik parol qóyadi).

## Servislar

| Servis | Image | Nima |
|---|---|---|
| `postgres` | postgres:18.6 | lens bazasi (volume `slens_pgdata`) |
| `backend` | slens/backend | `/api`, `/mcp`; migratsiyalar ishga tuşganda |
| `agent` | slens/agent | `~/.ssh` (ro), `~/.config/slens/scripts` (ro), proyektlar (ro), docker socket; volume `slens-state` (IDE tóplamlari, SSH kalitlari, dev holati) |
| `web` | slens/web | `../lens-web`; `${LENS_BIND}:${LENS_PORT}` → 8080 |

Dev konteynerlar: `slens-dev-<user>.<papka>` (`docker ps --filter label=uz.shranet.slens.dev`), volume lari
`…_ws`, `…_home`, `…_hostkeys`; image lar `slens-dev/devbox:<hash>`. Portlar: SSH 25000–25999, IDE 26000–26999 (faqat
`DEV_HOST_IP` da).

## Ishlab chiqiş

- `scripts/release.sh` — uchala image ni yiǵib `127.0.0.1:5000/slens/*` ga yozadi, teglarni chiqaradi (shranet `127.0.0.1:5001` dan tortadi).

- `scripts/test.sh` — gofmt, migratsiya, `go vet`, `go test -race` vaqtinçalik postgres:18.6 bilan (konteyner va
  tarmoq oxirida óçadi). Bitta test: `scripts/test.sh -run TestAuth ./internal/web`.
- sqlc: `docker run --rm --network none -v "$PWD":/src -w /src sqlc/sqlc:1.31.1 generate` (`queries/` → `internal/db`).
- `internal/agent/remote/*.sh` — ruvex-deploy `lib/remote` (VDS qismi) va buyruqlar tanalari nusxasi (namuna; serverda
  owner kóçirgan nusxa işlaydi, «Skriptlar»); `internal/devspec` —
  ruvex-lens devbox `helper/devspec` nusxasi (`ide-defaults.json` qóşilgan).
