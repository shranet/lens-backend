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
# proyekt fayllari papkasi (bir marta; files servisi yozadi, claude-projects — faqat öqiş, «Fayllar» bölimi):
sudo install -d -o shranet -g claude-projects -m 2750 /srv/data/slens-files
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

## Zaxira nusxa (slens bazasi)

`scripts/shranet-backup.sh` — işlab turgan stekdan `pg_dump -Fc`, `pg_restore -l` bilan tekşiradi, oxirgi 14 tasi
qoladi (`SLENS_BACKUP_KEEP`). Joyi `~/backups/slens` (`SLENS_BACKUP_DIR`, `700`, fayllar `600`): shranet home i SSD da (`/`); docker
maʼlumotlari (baza volume i) HDD da bölsa, bitta disk buzilganda nusxa boşqasida qoladi. Bazada userlar, aʼzolik, audit, OAuth va sessiya xeşlari
bor (parol va token oçiq holda yöq).

```bash
# bir marta: öqib çiqing va örnating
install -D -m 755 ~/projects/shranet-lens/lens-backend/scripts/shranet-backup.sh ~/.local/bin/slens-backup
slens-backup                       # qölda sinab köring
# har kuni 03:30 (kompyuter öçiq bölsa — yoqilganda):
mkdir -p ~/.config/systemd/user
printf '[Unit]\nDescription=slens zaxira nusxa\n[Service]\nType=oneshot\nEnvironment=DOCKER_HOST=unix://%%t/docker.sock\nExecStart=%%h/.local/bin/slens-backup\n' >~/.config/systemd/user/slens-backup.service
printf '[Unit]\nDescription=slens zaxira nusxa (kunlik)\n[Timer]\nOnCalendar=*-*-* 03:30\nPersistent=true\n[Install]\nWantedBy=timers.target\n' >~/.config/systemd/user/slens-backup.timer
systemctl --user daemon-reload && systemctl --user enable --now slens-backup.timer
systemctl --user list-timers slens-backup.timer   # keyingi vaqt; natija: journalctl --user -u slens-backup
```

Tiklaş (joriy baza nusxadagi holat bilan almaşadi):

```bash
cd ~/.config/slens/deploy
docker compose stop backend agent
docker compose exec -T postgres pg_restore -U slens -d slens --clean --if-exists --single-transaction <~/backups/slens/<fayl>.dump
docker compose start backend agent
```

## Graylog (prod_logs graylog)

Loglari Graylog da turgan proyekt (`log-read.conf` da `graylog*` qatorlari, `read_conf_guide`): agent proyekt serveriga
SSH bilan kiradi, `cmd_graylog_read.sh` serverdagi token bilan ïçki tarmoqdagi Graylog search API ni çaqiradi (faqat
qidiruv: GET, `group_by` — Views API POST; 15 s, birinçi manzil javob bermasa ikkinçisi). Javob agentda conf
qoidalari bilan filtrlanadi (oq röyxat, hide, hide_if) va maskalanadi; query faqat oçiq maydonlar böyiça, stream lar
slens qöşadi.

Bir marta, proyekt serverida (root). Token fayli: bitta qator — hamma manzil uçun (bitta Graylog yoki bitta klaster);
`graylog URL1 URL2` ikki alohida Graylog (bir xil loglar, tokenlari har xil) bölsa — ikki qator, URL lar tartibida.
Manzil javob bermasa yoki token rad etilsa, keyingisi sinaladi.
```bash
# Graylog: System → Users → faqat öqiydigan user (Reader roli, kerakli stream lar) → Edit tokens → token yarating
( set -e; umask 077; f=/etc/slens/graylog/<project>.token   # <project> — log-read.conf dagi
  install -d -m 700 /etc/slens /etc/slens/graylog; : >"$f"
  for n in 1 2; do read -rsp "$n-token (URL$n uçun; 2-si bir xil yoki yöq bölsa böş Enter): " T; echo
    [ -z "$T" ] && [ $n = 2 ] && break
    [[ $T =~ ^[A-Za-z0-9]{16,200}$ ]] || { echo "XATO: token formati notöğri"; rm -f "$f"; exit 1; }
    printf '%s\n' "$T" >>"$f"; done
  unset T; chmod 600 "$f"; ls -l "$f" )
```
Keyin: skriptlarni köçiriş («Skriptlar», `cmd_graylog_read.sh` yangi), panelda log-read.conf «Qöllaş».

## Fayllar (proyekt hujjatlari)

Panel «Fayllar» tabi va MCP `files_list`, `file_read`, `file_upload_link`, `file_save`. Arxitektura va qoidalar —
`../lens-docs/README.md` «Fayllar». Saqlaş joyi — `SLENS_FILES` (standart `/srv/data/slens-files`, HDD), har proyekt
öz papkasida; `files` servisi tarmoqsiz va faqat şu papkani köradi. Çeklovlar `.env` da: `FILES_MAX_FILE_MB` (1024),
`FILES_MAX_PROJECT_GB` (5). Zaxira nusxaga kirmaydi (`slens-backup` faqat baza): kerak bölsa papkani alohida nusxalang.

**claude user öqiy oladi (guruh, faqat öqiş).** Papka `shranet:claude-projects`, `2750` (setgid): files servisi
yaratgan papka va fayllar guruhni özi oladi (rootless docker içidan ham), papkalar `750`, fayllar `640` — bu PC dagi
Claude sessiyalari (claude user, `claude-projects` aʼzosi) `/srv/data/slens-files/<papka>/` ni öqiydi, yoza olmaydi;
fayllar faqat panel orqali özgaradi. Papka avval `700` bilan yaratilgan bölsa, bir marta (shranet, sudo siz — egasi
va guruh aʼzosi):

```bash
chgrp -R claude-projects /srv/data/slens-files
find /srv/data/slens-files -type d -exec chmod 2750 {} +
find /srv/data/slens-files -type f -exec chmod 640 {} +
```

**Dev konteynerga `/files` (ixtiyoriy).** Dev konteynerlar claude ning rootless docker ida, u yerda qöşimça guruhlar
(claude-projects) işlamaydi — guruh ruxsati yetmaydi. Kerak bölsa owner faqat öqiladigan bindfs közgu qiladi va
`DEV_FILES_DIR` ni yozadi (dev konteynerdagi AI baribir MCP `files_list` / `file_read` bilan öqiy oladi):

```bash
sudo install -d -o claude -g claude-projects -m 750 /srv/data/claude/slens-files
echo '/srv/data/slens-files  /srv/data/claude/slens-files  fuse.bindfs  ro,force-user=claude,force-group=claude-projects,perms=o-rwx,allow_other,nofail,x-systemd.requires-mounts-for=/srv/data  0 0' | sudo tee -a /etc/fstab
sudo systemctl daemon-reload && sudo mount /srv/data/claude/slens-files
echo 'DEV_FILES_DIR=/srv/data/claude/slens-files' >> ~/.config/slens/deploy/.env && slens-build
```

Dev konteynerga faqat öz proyektining papkasi ulanadi (`/files`, faqat öqiş), u konteyner işga tuşganda bor bölsa
(birinçi yuklaşdan keyin «Qayta işga tuşiriş»).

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
| `agent` | slens/agent | `~/.ssh` (ro), `~/.config/slens/scripts` (ro), proyektlar (ro), fayllar papkasi (ro, dev `/files` uçun), docker socket, claude docker socketi (dev konteynerlar); volume `slens-state` (dev holati, tahlilçi nusxalari) |
| `web` | slens/web | `../lens-web`; `${LENS_BIND}:${LENS_PORT}` → 8080 |
| `files` | slens/files | proyekt fayllari: `${SLENS_FILES}` → `/data`, socket volume `slens_files-sock` (faqat backend bilan); tarmoqsiz, read-only, `cap_drop ALL` |

Dev konteynerlar **claude userning docker ida** (owner qarori 2026-12-12): `slens-dev-<user>.<papka>` (claude da
`docker ps --filter label=uz.shranet.slens.dev`), `/workspace` — `/srv/data/claude/projects/<papka>` ning özi (bindfs siz:
inotify işlaydi, VS Code git holatini özi yangilaydi; yangi fayllar egasi claude), volume i `…_home`; image lar
`slens-dev/devbox:<hash>` va IDE töplami `slens-dev/ide:<versiya>` (type=image mount). git — claude ning `~/.ssh` va
`~/.gitconfig` i (faqat öqiş). IDE porti 26000–26999 (faqat `DEV_HOST_IP` da), SSH yöq. Claude sessiyalari bu
konteynerlarni köradi — ularni öçirmang (global CLAUDE.md: boşqa proyekt konteynerlari).

## Işlab çiqiş

- `scripts/shranet-build.sh` — shranet uçun: toza klon, özgarişlarni körsatiş, tasdiq, yiğiş (`local/slens/*`),
  `~/.config/slens/deploy` dan işga tuşiriş (yuqorida).
- `scripts/shranet-backup.sh` — shranet uçun: baza nusxasi (yuqorida, «Zaxira nusxa»).
- `scripts/release.sh` — AI ning öz tekşiruvi (image lar yiğiladimi, PC registry `127.0.0.1:5000`); shranet stegi
  bu image larni işlatmaydi.

- `scripts/test.sh` — gofmt, migratsiya, `go vet`, `go test -race` vaqtinçalik postgres:18.6 bilan (konteyner va
  tarmoq oxirida öçadi). Bitta test: `scripts/test.sh -run TestAuth ./internal/web`.
- sqlc: `docker run --rm --network none -v "$PWD":/src -w /src sqlc/sqlc:1.31.1 generate` (`queries/` → `internal/db`).
- `internal/agent/remote/*.sh` — ruvex-deploy `lib/remote` (VDS qismi) va buyruqlar tanalari nusxasi (namuna; serverda
  owner köçirgan nusxa işlaydi, «Skriptlar»); `internal/devspec` —
  ruvex-lens devbox `helper/devspec` nusxasi (`ide-defaults.json` qöşilgan).
