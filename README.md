# lens-backend (shranet)

Panel API va MCP (`cmd/lens`), serverlar va dev konteynerlar bilan işlaydigan agent (`cmd/lens-agent`). Arxitektura —
[`../lens-docs/README.md`](../lens-docs/README.md).

## Işga tuşiriş (owner, shranet terminali)

Image larni **shranet özi yiğadi** (`scripts/shranet-build.sh`): AI (claude) yiğgan image ga işonilmaydi — agent
prod serverlarga root kiradi. Stek AI tega olmaydigan `~/.config/slens/deploy` dan (compose.yaml — körib çiqilgan
commit dan, `.env`) işlaydi.

```bash
# bir marta: skriptni öqib çiqing va örnating (proyektlar papkasidan işga tuşmaydi — u yer AI niki)
install -D -m 755 ~/projects/shranet-lens/lens-backend/scripts/shranet-build.sh ~/.local/bin/slens-build
# birinçi marta .env (keyin skript uni ~/.config/slens/deploy ga köçiradi):
cd ~/projects/shranet-lens/lens-backend && cp env.example .env && chmod 600 .env
sed -i "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(openssl rand -hex 24)/" .env
# serverda bajariladigan skriptlar (avval farqini köring: «Skriptlar» sahifasi yoki diff):
diff -ru ~/.config/slens/scripts ~/projects/shranet-lens/lens-backend/internal/agent/remote
install -d -m 755 ~/.config/slens/scripts && install -m 644 ~/projects/shranet-lens/lens-backend/internal/agent/remote/*.sh ~/.config/slens/scripts/
# har yangilaş: özgarişlarni körsatadi, tasdiqdan keyin yiğadi va işga tuşiradi
slens-build
# birinçi admin (parol söraladi, ekranda körinmaydi):
cd ~/.config/slens/deploy && read -rsp 'Parol: ' P; echo; printf '%s\n' "$P" | docker compose exec -T backend lens admin create --login shranet --name Shranet; unset P
```

Panel: `https://long.uz` (PVDS, «Internetdan: panel va MCP»). Keyin: Admin → Serverlar → server qöşiş va «Tekşiriş» (host kaliti
barmoq izini tasdiqlaş), Proyektlar → «Hammasini qöşiş» va har proyektga server, Userlar → yangi user, proyektga
biriktiriş.

Kerak böladi:
- shranet ning `~/.ssh` ida prod serverlarga root kaliti (faqat şaxsiy kalit; host kalitlari slens bazasida, `known_hosts`
  işlatilmaydi);
- `~/.config/slens/scripts` — serverda bajariladigan skriptlar (pastda);
- proyektlar: `~/projects` (bindfs közgusi `/srv/data/claude/projects`, `mirror=shranet`) — rootless docker içida guruh ruxsati işlamaydi;
- rootless docker socket `/run/user/1000/docker.sock` (boşqa joyda bölsa — `XDG_RUNTIME_DIR`);
- dev konteynerlar uçun claude userning docker socketi `/run/user/1001/docker.sock` va unga shranet ACL ruxsati
  (claude ning `~/.config/systemd/user/docker.service.d/slens-acl.conf` har docker start da qöyadi).

## Internetdan: panel va MCP (long.uz)

Panel va MCP — `https://long.uz` (PVDS → tunnel → long-router → web, Tailscale IP dagi port; himoya — slens ning öz
logini va OAuth tokeni). Tailscale faqat dev konteynerlar uçun (IDE portlari 26000–26999).

Ulaniş (Client ID/Secret böş — dinamik röyxatdan ötiş): user long.uz ga kiradi, keyin
- claude.ai, Claude Desktop, mobil: Settings → Connectors → «Add custom connector» → `https://long.uz/mcp`;
- Claude Code: `claude mcp add --transport http slens https://long.uz/mcp` → `/mcp` → Authenticate;
brauzerda «Ruxsat beriş». MCP sörovlarini keyin Claude serveri token bilan yuboradi.

## Serverlar

Admin «Serverlar» sahifasida qöşadi: nom, IPv4, SSH port. Proyektga köpi bilan bitta server, serverda köp proyekt;
db-read va log-read proyekt serveriga ulanadi (`deploy/targets/*.json` va conf lardagi `server` qatori işlatilmaydi).

- **Host kaliti:** «Tekşiriş» — agent `ssh-keyscan` qiladi, admin barmoq izini serverdagi `ssh-keygen -lf
  /etc/ssh/ssh_host_ed25519_key.pub` bilan soliştirib tasdiqlaydi. Tasdiqlanmagan serverga agent ulanmaydi
  (`server_unverified`). Har ulanişda agent vaqtinçalik `known_hosts` yozadi (`StrictHostKeyChecking=yes`,
  `GlobalKnownHostsFile=/dev/null`).
- IP yoki port özgarsa — host kaliti öçadi, şu serverdagi proyektlarning qöllangan db-read/log-read lari ham öçadi;
  proyekt serveri özgarsa — öşa proyektniki öçadi (qayta «Qöllaş»).

## Skriptlar

Serverga `ssh root@ip bash -s` orqali matn yuboriladi (maʼlumot base64 özgaruvçilarda, serverda heç narsa
saqlanmaydi). Agent faqat `AGENT_SCRIPTS_DIR` (compose: `~/.config/slens/scripts` → `/scripts`, ro) dagi fayllarni
işlatadi va har çaqiruvda qayta öqiydi; `internal/agent/remote/*.sh` (binarga qöşilgan) — faqat soliştiriş uçun namuna.
AI kodni özgartirsa ham owner köçirmagunça serverda eski matn işlaydi. «Tizim holati» farqni (`diff -u`) körsatadi.

```bash
diff -ru ~/.config/slens/scripts ~/projects/shranet-lens/lens-backend/internal/agent/remote   # körib çiqiş
install -d -m 755 ~/.config/slens/scripts && install -m 644 ~/projects/shranet-lens/lens-backend/internal/agent/remote/*.sh ~/.config/slens/scripts/
```

Fayl yöq bölsa sörov `scripts_missing` bilan rad etiladi (qayta işga tuşiriş kerak emas).

## Prod baza paroli (10 daqiqa)

`deploy_readonly` rolida doimiy parol yöq: «Qöllaş» rolni `PASSWORD NULL` bilan yaratadi (mavjud rol paroliga
tegmaydi). Har sörovdan oldin agent `cmd_readonly_session` bilan yangi parol oladi (`openssl rand -hex 24`,
`VALID UNTIL` hozir + 10 daqiqa, SQL server logiga tuşmaydi), RAM da server başiga 9 daqiqa saqlaydi. «Qöllaş» dan
keyin keş öçadi (ruxsatlar sinovi vaqtinçalik 2 daqiqalik parol qöyadi).

## Servislar

| Servis | Image | Nima |
|---|---|---|
| `postgres` | postgres:18.6 | lens bazasi (volume `slens_pgdata`) |
| `backend` | slens/backend | `/api`, `/mcp`; migratsiyalar işga tuşganda |
| `agent` | slens/agent | `~/.ssh` (ro), `~/.config/slens/scripts` (ro), proyektlar (ro), docker socket, claude docker socketi (dev konteynerlar); volume `slens-state` (dev holati, tahlilçi nusxalari) |
| `web` | slens/web | `../lens-web`; `${LENS_BIND}:${LENS_PORT}` → 8080 |

Dev konteynerlar **claude userning docker ida** (owner qarori 2026-12-12): `slens-dev-<user>.<papka>` (claude da
`docker ps --filter label=uz.shranet.slens.dev`), `/workspace` — `/srv/data/claude/projects/<papka>` ning özi (bindfs siz:
inotify işlaydi, VS Code git holatini özi yangilaydi; yangi fayllar egasi claude), volume i `…_home`; image lar
`slens-dev/devbox:<hash>` va IDE töplami `slens-dev/ide:<versiya>` (type=image mount). git — claude ning `~/.ssh` va
`~/.gitconfig` i (faqat öqiş). IDE porti 26000–26999 (faqat `DEV_HOST_IP` da), SSH yöq. Claude sessiyalari bu
konteynerlarni köradi — ularni öçirmang (global CLAUDE.md: boşqa proyekt konteynerlari).

## Işlab çiqiş

- `scripts/shranet-build.sh` — shranet uçun: toza klon, özgarişlarni körsatiş, tasdiq, yiğiş (`local/slens/*`),
  `~/.config/slens/deploy` dan işga tuşiriş (yuqorida).
- `scripts/release.sh` — AI ning öz tekşiruvi (image lar yiğiladimi, PC registry `127.0.0.1:5000`); shranet stegi
  bu image larni işlatmaydi.

- `scripts/test.sh` — gofmt, migratsiya, `go vet`, `go test -race` vaqtinçalik postgres:18.6 bilan (konteyner va
  tarmoq oxirida öçadi). Bitta test: `scripts/test.sh -run TestAuth ./internal/web`.
- sqlc: `docker run --rm --network none -v "$PWD":/src -w /src sqlc/sqlc:1.31.1 generate` (`queries/` → `internal/db`).
- `internal/agent/remote/*.sh` — ruvex-deploy `lib/remote` (VDS qismi) va buyruqlar tanalari nusxasi (namuna; serverda
  owner köçirgan nusxa işlaydi, «Skriptlar»); `internal/devspec` —
  ruvex-lens devbox `helper/devspec` nusxasi (`ide-defaults.json` qöşilgan).
