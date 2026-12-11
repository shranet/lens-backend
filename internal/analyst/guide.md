# .slensignore (slens tahlilçisi uçun)

slens tahlilçisi (`project_ask`) menejerlarning savollariga proyekt kodini óqib javob beradi. U kodni hech qaçon taşqariga bermaydi, javobni biznes tilida yozadi.

Tahlilçi proyekt papkasining ózini emas, **filtrlangan nusxasini** óqiydi. `.slensignore` — şu nusxaga **kirmaydigan** fayllar róyxati. Uni proyektning AI si yozadi: siz.

## Joyi va formati

- Fayl docs repo ildizida turadi: `<docs>/.slensignore`. Bu `*-docs` repo, nomi `docs` bilan tugaydigan repo yoki papkaning ózi. U commit qilinishi şart, chunki slens git HEAD dan óqiydi.
- Yóllar **proyekt papkasining ildiziga** nisbatan yoziladi (docs repoga emas). Masalan: `shop-backend/storage/`.
- Format gitignore kabi:
  - `#` dan keyingisi izoh;
  - `*.pem` — istalgan çuqurlikdagi nom;
  - `shop-backend/config/prod.php` — `/` bór bólsa, ildizdan boşlanadigan yól;
  - `storage/` — oxiri `/` bilan bólsa, faqat papka;
  - `**` — istalgan sondagi papka.
- `!` (qayta qóşiş) yóq: róyxat faqat yaşiradi.

## Standart róyxat (doim yaşirin, oçib bólmaydi)

- `.git/`
- `.env`, `.env.*`, `*.env`, `.envrc` (faqat `.env.example`, `.env.sample`, `.env.dist`, `.env.template` kiradi)
- `secrets/`, `credentials*`
- kalitlar: `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.jks`, `*.keystore`, `id_*`
- `.ssh/`, `.aws/`, `.kube/`, `.docker/`, `.npmrc`, `.pypirc`, `.netrc`, `.git-credentials`
- `*.tfstate`
- baza dumplari: `*.sql.gz`, `*.dump`, `*.backup`, `*.bak`, `*.sqlite`, `*.db`
- `.claude/`, `.mcp.json`
- `node_modules/`, `.venv/` va boşqa keşlar

Symlink lar va 2 MiB dan katta fayllar ham nusxaga kirmaydi.

## Nimani qóşiş kerak

Kodni óqing va standart róyxatga tuşmagan hamma sir va maxfiy maʼlumotni qóşing:

- **Sirli konfiguratsiya fayllari** (qiymat bilan): `config/prod.*`, `settings_local.py`, `appsettings.Production.json`, `google-services.json`, `GoogleService-Info.plist`, `firebase-adminsdk*.json`, `*.mobileprovision`, kalit va sertifikat papkalari.
- **Haqiqiy maʼlumot**: dumplar, eksportlar (`*.csv` va `*.xlsx` bilan foydalanuvçi maʼlumoti), `storage/`, `uploads/`, `media/`, loglar (`*.log`, `logs/`), test uçun olingan prod nusxalari.
- **Deploy sirlari**: `secrets/<proyekt>.env` kabi operator fayllari, `*.tfvars`.
- **Kerak bólmagan katta narsalar** (javobga foyda bermaydi): `vendor/`, `dist/`, `build/`, `coverage/`, generatsiya qilingan fayllar.

Kodning ózi (biznes mantiq, migratsiyalar, modellar, routelar) **qolişi kerak**, aks holda tahlilçi javob bera olmaydi.

## Iş tartibi

1. Róyxatni yozing.
2. `ask_ignore_check` ni proyekt nomi va yangi matn bilan çaqiring. Natijada nechta fayl kirişi, «sirga óxşaydigan» kirib qolgan fayllar (`suspicious`) va katta fayllar kórinadi.
3. `suspicious` dagi har bir faylni kóring. Sir bólsa — róyxatga qóşing. Sir bólmasa (masalan `TokenService.php` — kod) — qoldiring.
4. Commit va push qiling. Keyingi savoldan boşlab nusxa yangi róyxat bilan yangilanadi.
