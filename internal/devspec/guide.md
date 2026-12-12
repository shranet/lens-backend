# devbox.json (slens dev konteyner)

slens panelidagi «Dev konteyner» tabi proyekt uçun dev konteynerni faqat `devbox.json` asosida yiǵadi va işga tuşiradi. Fayl bólmasa, panelda «devbox.json yóq» deb çiqadi.

Har bir foydalanuvçining har bir proyekti uçun alohida konteyner yaratiladi. Unga faqat brauzer IDE (code-server, VS Code) orqali kiriladi, SSH yóq. `/workspace` — proyekt papkasining ózi: commit qilinmagan ózgarişlar, ichki repolar va git holati papkadagi bilan bir xil.

## Joyi

Fayl docs reposining ildizida turadi, `deploy/` ning içida emas: `<docs>/devbox.json`.

Docs repo şu tartibda tanlanadi:
1. `*-docs` repo;
2. nomi `docs` bilan tugaydigan repo (masalan `smsdocs`);
3. papkaning ózi.

Papkaning ózi repo bólib, içida boşqa repolar bólsa (workspace, masalan eskiz-smsv2), dev konteynerda avval workspace `/workspace` ga klon qilinadi, keyin har bir içki repo `/workspace/<repo>` ga.

slens faylni git dagi commit qilingan holatidan (HEAD) óqiydi. Commit qilinmagan ózgariş kórinmaydi. Commit qiling va push qiling.

## Iş tartibi (AI)

1. Proyektni óqing, keyin kerakli tilni va versiyani aniqlang:
   - Go — `go.mod` dagi `go`/`toolchain`;
   - Node — `.nvmrc` yoki `package.json` dagi `engines`;
   - qolganlari — Dockerfile lardagi `FROM`.
2. Faylni yozing.
3. `devbox_check` ni proyekt nomi va yangi matn (`devbox`) bilan çaqiring. `ok: true` bólgunça tuzating.
4. Commit qiling va push qiling. Foydalanuvçiga ayting: panel → proyekt → «Dev konteyner» → «Işga tuşiriş». Birinçi yiǵiş bir neça daqiqa oladi.

## Format

Qat'iy JSON. Nomaʼlum maydon xato beradi. Fayl hajmi 64 KiB dan oşmasligi kerak.

```json
{
  "base": "debian:13.2",
  "go": "1.26.10",
  "node": "22.20.0",
  "apt": ["make", "postgresql-client"],
  "env": {"APP_ENV": "dev"},
  "compose": "",
  "ide": true,
  "pip": []
}
```

| Maydon | Qoida |
|---|---|
| `base` (majburiy) | Yozilişi `<repo>:<teg>[@sha256:…]`. Repo quyidagilardan biri: `debian`, `ubuntu`, `buildpack-deps`, `golang`, `node`, `python`, `php`, `ruby`, `rust`, `eclipse-temurin`. Tegda versiya raqami bólişi şart. `latest`, `alpine` va `musl` mumkin emas. Standart tanlov `debian:13.2`, Python uçun `python:3.13.9-trixie`. |
| `go`, `node` | Aniq versiya (`1.X.Y`, `X.Y.Z`) yoki `""`. Rasmiy image dan qóşiladi. Tekşirilgan versiyalar: Go `1.26.10`, `1.27.4`; Node `22.20.0`, `24.22.1`. |
| `apt` | Kópi bilan 64 ta Debian paketi. Ular base image relizida mavjud bólişi kerak (pastdagi róyxat). Faqat build, test va işga tuşiriş uçun keraklilarini yozing. |
| `env` | Kópi bilan 50 ta **sir bólmagan** ózgaruvçi. Nomi `^[A-Z][A-Z0-9_]*$` ga mos bólişi kerak. Tizim va toolchain nomlari ta'qiqlangan: `PATH`, `HOME`, `GO*`, `LD_*`, `GIT_*`, `NODE_*`, `PYTHON*`, `JAVA_*`, `*_OPTS`, `*_FLAGS`, proksi va boşqalar. Fayl git da turadi, şuning uçun parol yoki token **heç qaçon** yozilmaydi. |
| `compose` | slens da **işlatilmaydi**: dev konteyner proyektning compose stekiga ulanmaydi. `""` qoldiring. PG yoki Redis kerak bólsa, ularni dev konteyner içida işga tuşiring (`apt` + `/root` dagi maʼlumot). |
| `pip` | Python bog'liqliklari: requirements fayllari, proyekt papkasiga nisbatan (`["adbus-control/requirements.txt"]`), kópi bilan 8 ta. Image build paytida konteyner içidagi `/opt/venv` ga órnatiladi: proyekt papkasida venv yóq. `/opt/venv/bin` PATH da birinçi turadi, şuning uçun terminal ham, IDE til serveri ham (`import django`) uni işlatadi. Faylda faqat PyPI paketlari bólişi kerak (`nom==versiya`, izoh). `-r`, `-e`, `-i`/`--index-url`, URL, lokal yól va `paket @ …` rad etiladi. Python kerak: `base` `python:…` yoki `apt` da `python3-venv`. Native paketlarning `-dev` kutubxonalarini (`libpq-dev`, `build-essential`) `apt` ga yozing. Fayl ózgarsa, keyingi işga tuşirişda image qayta yiǵiladi. Ixtiyoriy maydon. |
| `ide` | slens da e'tiborsiz: brauzer IDE (til serverlari va jamoa sozlamalari bilan) doim yoqiladi. `true` yozing. |

Til serverlari konfigdan avtomatik tanlanadi: Go, Python, Java/Kotlin.

Flutter uçun alohida maydon yóq. Build vositalarini `apt` orqali órnating, SDK ni esa `/root` ga klon qiling. U doimiy saqlanadi.

## Bir neça repo (workspace)

`devbox.json` ning yoniga `<x>-docs/<x>.code-workspace` faylini qóying:

```json
{"folders": [{"path": "."}, {"path": "../<x>-backend"}, {"path": "../<x>-web"}]}
```

Panel ikkinçi IDE linkini («IDE — workspace») ham beradi. Har bir reponing óz `.vscode/settings.json` va `.vscode/extensions.json` fayllari faqat şu usulda óqiladi.

Jamoa sozlamalari IDE tóplamida turadi, ularni repolarga nusxalamang. Sir va şaxsiy yóllarni yozmang.

## Konteynerda nima saqlanadi

| Joy | Nima | Qaçon óçadi |
|---|---|---|
| `/workspace` | proyekt papkasining ózi (bind): fayllar haqiqiy papkada | óçmaydi |
| `/root` | IDE foydalanuvçi sozlamalari va holati, shell tarixi, keşlar, SDK lar, git push kaliti (`~/.ssh/id_ed25519`) | faqat «Qayta yaratiş» da |

Konteynerning ózi tóxtaganda óçadi. Konteynerda qóşimça órnatilgan narsalar (`pip install`, `apt install`) ham óçadi:
doimiy bog'liqliklarni `devbox.json` ga yozing (`pip`, `apt`). Tóxtaş va qayta işga tuşiriş volume larni saqlaydi.

Konteyner 2 soat IDE ulanişisiz tursa, avtomatik tóxtaydi. Ulaniş bólsa ham 24 soatdan keyin tóxtaydi.

`devbox.json` ózgarsa, keyingi işga tuşirişda yangi image yiǵiladi. Volume lar qoladi.

**git push:** konteyner birinçi işga tuşganda `/root/.ssh/id_ed25519` kalitini yaratadi. Public kalit panelning «Dev konteyner» tabida kórinadi: uni GitHub → Settings → SSH keys ga qóşing. github.com host kalitlari image da oldindan yozilgan. Muallif nomi uçun bir marta `git config --global user.name` va `user.email` ni sozlang.
