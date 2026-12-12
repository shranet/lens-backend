# lens-backend (shranet)

Panel API va MCP (`cmd/lens`), serverlar va dev konteynerlar bilan işlaydigan agent (`cmd/lens-agent`). Arxitektura —
[`../lens-docs/README.md`](../lens-docs/README.md).

## Işga tuşiriş (owner, shranet terminali)

Image larni **shranet ózi yiǵadi** (`scripts/shranet-build.sh`): AI (claude) yiǵgan image ga işonilmaydi — agent
prod serverlarga root kiradi. Stek AI tega olmaydigan `~/.config/slens/deploy` dan (compose.yaml — kórib çiqilgan
commit dan, `.env`) işlaydi.

```bash
# bir marta: skriptni óqib çiqing va órnating (proyektlar papkasidan işga tuşmaydi — u yer AI niki)
install -D -m 755 ~/projects/shranet-lens/lens-backend/scripts/shranet-build.sh ~/.local/bin/slens-build
# birinçi marta .env (keyin skript uni ~/.config/slens/deploy ga kóçiradi):
cd ~/projects/shranet-lens/lens-backend && cp env.example .env && chmod 600 .env
sed -i "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(openssl rand -hex 24)/" .env
# serverda bajariladigan skriptlar (avval farqini kóring: «Skriptlar» sahifasi yoki diff):
diff -ru ~/.config/slens/scripts ~/projects/shranet-lens/lens-backend/internal/agent/remote
install -d -m 755 ~/.config/slens/scripts && install -m 644 ~/projects/shranet-lens/lens-backend/internal/agent/remote/*.sh ~/.config/slens/scripts/
# har yangilaş: ózgarişlarni kórsatadi, tasdiqdan keyin yiǵadi va işga tuşiradi
slens-build
# birinçi admin (parol sóraladi, ekranda kórinmaydi):
cd ~/.config/slens/deploy && read -rsp 'Parol: ' P; echo; printf '%s\n' "$P" | docker compose exec -T backend lens admin create --login shranet --name Shranet; unset P
```

Panel: `http://ubuntupc:8790/` (Tailscale). Keyin: Admin → Serverlar → server qóşiş va «Tekşiriş» (host kaliti
barmoq izini tasdiqlaş), Proyektlar → «Hammasini qóşiş» va har proyektga server, Userlar → yangi user, proyektga
biriktiriş.

Kerak bóladi:
- shranet ning `~/.ssh` ida prod serverlarga root kaliti (faqat şaxsiy kalit; host kalitlari slens bazasida, `known_hosts`
  işlatilmaydi);
- `~/.config/slens/scripts` — serverda bajariladigan skriptlar (pastda);
- proyektlar: `~/projects` (bindfs kózgusi `/srv/data/claude/projects`, `mirror=shranet`) — rootless docker içida guruh ruxsati işlamaydi;
- rootless docker socket `/run/user/1000/docker.sock` (boşqa joyda bólsa — `XDG_RUNTIME_DIR`).

## Claude connector (claude.ai, Desktop, mobil)

Bu ilovalar MCP ga Anthropic serverlaridan ulanadi, shuning uçun `/mcp` va OAuth yóllari internetda bólişi kerak.
Tailscale Funnel faqat şu yóllarni oçadi; panel, `/api` va login internetga çiqmaydi (rozilik — Tailscale dagi
panelda). `/mcp` faqat OAuth token bilan.

```bash
# 1. Tailscale admin konsoli: DNS → HTTPS Certificates yoqiş; Access controls da shu mashinaga funnel:
#    "nodeAttrs": [{"target": ["autogroup:member"], "attr": ["funnel"]}]   (buyruq yóq bólsa link bilan aytadi)
# 2. Funnel — faqat 4 yól (--bg: restartdan keyin ham qoladi):
for p in /mcp /oauth /.well-known/oauth-protected-resource /.well-known/oauth-authorization-server; do
  sudo tailscale funnel --bg --set-path "$p" "http://100.64.192.72:8790$p"
done
sudo tailscale funnel status
# 3. ~/.config/slens/deploy/.env:
#    PUBLIC_URL=https://ubuntupc.tail8e2b0e.ts.net
#    PANEL_URL=http://ubuntupc:8790
cd ~/.config/slens/deploy && docker compose up -d backend
# 4. Tekşiriş (internetdan): resource = PUBLIC_URL/mcp; panel — 404
curl -s https://ubuntupc.tail8e2b0e.ts.net/.well-known/oauth-protected-resource
curl -s -o /dev/null -w '%{http_code}\n' https://ubuntupc.tail8e2b0e.ts.net/api/me
```

Ulaniş: claude.ai → Settings → Connectors → «Add custom connector» → `https://ubuntupc.tail8e2b0e.ts.net/mcp` (Client
ID/Secret bóş). Brauzer `http://ubuntupc:8790/authorize` ni oçadi — óşa paytda Tailscale yoqilgan bólsin. Óçiriş:
`sudo tailscale funnel reset` va `PUBLIC_URL=` (bóş).

## Serverlar

Admin «Serverlar» sahifasida qóşadi: nom, IPv4, SSH port. Proyektga kópi bilan bitta server, serverda kóp proyekt;
db-read va log-read proyekt serveriga ulanadi (`deploy/targets/*.json` va conf lardagi `server` qatori işlatilmaydi).

- **Host kaliti:** «Tekşiriş» — agent `ssh-keyscan` qiladi, admin barmoq izini serverdagi `ssh-keygen -lf
  /etc/ssh/ssh_host_ed25519_key.pub` bilan soliştirib tasdiqlaydi. Tasdiqlanmagan serverga agent ulanmaydi
  (`server_unverified`). Har ulanişda agent vaqtinçalik `known_hosts` yozadi (`StrictHostKeyChecking=yes`,
  `GlobalKnownHostsFile=/dev/null`).
- IP yoki port ózgarsa — host kaliti óçadi, şu serverdagi proyektlarning qóllangan db-read/log-read lari ham óçadi;
  proyekt serveri ózgarsa — óşa proyektniki óçadi (qayta «Qóllaş»).

## Skriptlar

Serverga `ssh root@ip bash -s` orqali matn yuboriladi (maʼlumot base64 ózgaruvçilarda, serverda heç narsa
saqlanmaydi). Agent faqat `AGENT_SCRIPTS_DIR` (compose: `~/.config/slens/scripts` → `/scripts`, ro) dagi fayllarni
işlatadi va har çaqiruvda qayta óqiydi; `internal/agent/remote/*.sh` (binarga qóşilgan) — faqat soliştiriş uçun namuna.
AI kodni ózgartirsa ham owner kóçirmagunça serverda eski matn işlaydi. «Tizim holati» farqni (`diff -u`) kórsatadi.

```bash
diff -ru ~/.config/slens/scripts ~/projects/shranet-lens/lens-backend/internal/agent/remote   # kórib çiqiş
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
| `backend` | slens/backend | `/api`, `/mcp`; migratsiyalar işga tuşganda |
| `agent` | slens/agent | `~/.ssh` (ro), `~/.config/slens/scripts` (ro), proyektlar (ro), docker socket; volume `slens-state` (IDE tóplamlari, SSH kalitlari, dev holati) |
| `web` | slens/web | `../lens-web`; `${LENS_BIND}:${LENS_PORT}` → 8080 |

Dev konteynerlar: `slens-dev-<user>.<papka>` (`docker ps --filter label=uz.shranet.slens.dev`), `/workspace` — proyekt
papkasi (bind), volume i `…_home`; image lar `slens-dev/devbox:<hash>`. IDE porti 26000–26999 (faqat `DEV_HOST_IP` da),
SSH yóq.

## Işlab çiqiş

- `scripts/shranet-build.sh` — shranet uçun: toza klon, ózgarişlarni kórsatiş, tasdiq, yiǵiş (`local/slens/*`),
  `~/.config/slens/deploy` dan işga tuşiriş (yuqorida).
- `scripts/release.sh` — AI ning óz tekşiruvi (image lar yiǵiladimi, PC registry `127.0.0.1:5000`); shranet stegi
  bu image larni işlatmaydi.

- `scripts/test.sh` — gofmt, migratsiya, `go vet`, `go test -race` vaqtinçalik postgres:18.6 bilan (konteyner va
  tarmoq oxirida óçadi). Bitta test: `scripts/test.sh -run TestAuth ./internal/web`.
- sqlc: `docker run --rm --network none -v "$PWD":/src -w /src sqlc/sqlc:1.31.1 generate` (`queries/` → `internal/db`).
- `internal/agent/remote/*.sh` — ruvex-deploy `lib/remote` (VDS qismi) va buyruqlar tanalari nusxasi (namuna; serverda
  owner kóçirgan nusxa işlaydi, «Skriptlar»); `internal/devspec` —
  ruvex-lens devbox `helper/devspec` nusxasi (`ide-defaults.json` qóşilgan).
