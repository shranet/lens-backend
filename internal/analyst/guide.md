# .slensignore (slens tahlilçisi uçun)

slens tahlilçisi (`project_ask`) menejerlarning savollariga proyekt kodini öqib javob beradi. U kodni heç qaçon taşqariga bermaydi, javobni biznes tilida yozadi.

Tahlilçi proyekt papkasining özini emas, **filtrlangan nusxasini** öqiydi. `.slensignore` — şu nusxaga **kirmaydigan** fayllar röyxati. Uni proyektning AI si yozadi: siz.

## Joyi va formati

- Fayl docs repo ildizida turadi: `<docs>/.slensignore`. Bu `*-docs` repo, nomi `docs` bilan tugaydigan repo yoki papkaning özi. U commit qilinishi şart, chunki slens git HEAD dan öqiydi.
- Yöllar **proyekt papkasining ildiziga** nisbatan yoziladi (docs repoga emas). Masalan: `shop-backend/storage/`.
- Format gitignore kabi:
  - `#` dan keyingisi izoh;
  - `*.pem` — istalgan çuqurlikdagi nom;
  - `shop-backend/config/prod.php` — `/` bör bölsa, ildizdan boşlanadigan yöl;
  - `storage/` — oxiri `/` bilan bölsa, faqat papka;
  - `**` — istalgan sondagi papka.
- `!` (qayta qöşiş) yöq: röyxat faqat yaşiradi.

## Standart röyxat (doim yaşirin, oçib bölmaydi)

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

## Nimani qöşiş kerak

Kodni öqing va standart röyxatga tuşmagan hamma sir va maxfiy maʼlumotni qöşing:

- **Sirli konfiguratsiya fayllari** (qiymat bilan): `config/prod.*`, `settings_local.py`, `appsettings.Production.json`, `google-services.json`, `GoogleService-Info.plist`, `firebase-adminsdk*.json`, `*.mobileprovision`, kalit va sertifikat papkalari.
- **Haqiqiy maʼlumot**: dumplar, eksportlar (`*.csv` va `*.xlsx` bilan foydalanuvçi maʼlumoti), `storage/`, `uploads/`, `media/`, loglar (`*.log`, `logs/`), test uçun olingan prod nusxalari.
- **Deploy sirlari**: `secrets/<proyekt>.env` kabi operator fayllari, `*.tfvars`.
- **Kerak bölmagan katta narsalar** (javobga foyda bermaydi): `vendor/`, `dist/`, `build/`, `coverage/`, generatsiya qilingan fayllar.

Kodning özi (biznes mantiq, migratsiyalar, modellar, routelar) **qolişi kerak**, aks holda tahlilçi javob bera olmaydi.

## Iş tartibi

1. Röyxatni yozing.
2. `ask_ignore_check` ni proyekt nomi va yangi matn bilan çaqiring. Natijada nechta fayl kirişi, «sirga öxşaydigan» kirib qolgan fayllar (`suspicious`) va katta fayllar körinadi.
3. `suspicious` dagi har bir faylni köring. Sir bölsa — röyxatga qöşing. Sir bölmasa (masalan `TokenService.php` — kod) — qoldiring.
4. Commit va push qiling. Keyingi savoldan boşlab nusxa yangi röyxat bilan yangilanadi.
