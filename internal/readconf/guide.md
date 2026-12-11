# db-read.conf va log-read.conf (slens)

Ikkala fayl ham proyektning docs reposida turadi: `<docs>/deploy/db-read.conf` va `<docs>/deploy/log-read.conf`. `deploy/` da bólmasa, slens ularni docs reponing ildizidan qidiradi.

Docs repo şu tartibda tanlanadi:
1. `*-docs` repo;
2. nomi `docs` bilan tugaydigan repo (masalan `smsdocs`);
3. papkaning ózi, agar u git repo bólsa.

Papkaning ózi repo bólib, içida boşqa repolar bólsa (workspace), ichki repolar ham hisobga olinadi.

slens faylni git dagi **commit qilingan** holatidan (HEAD) óqiydi. Saqlanmagan yoki commit qilinmagan ózgariş kórinmaydi.

Faylni commit qiliş hali uni yoqmaydi. Admin panelda proyektning **Ma'lumot** bólimida matnni kóradi va **«Qóllaş»** ni bosadi. Şundan keyingina fayl kuçga kiradi. Keyin AI faylni ózgartirsa, eski qóllangan holat işlayveradi, yangisi admin yana «Qóllaş» ni bosgunça kuçga kirmaydi.

## Iş tartibi (AI)

1. Kod va migratsiyalarni óqing: qaysi bazalar bor, qaysi jadval va ustunlar maxfiy.
2. Faylni yozing.
3. `read_conf_check` ni çaqiring. Unga proyekt nomini va yangi matnni (`db_read` va/yoki `log_read`) bering. `ok: true` bólguncha va har bir `warnings` ni kórib çiqquncha tuzating.
4. Commit qiling va push qiling.
5. Hisobotda foydalanuvçiga quyidagilarni ayting:
   - faylning diff i;
   - fayl admin «Qóllaş» ni bosgandan keyin kuçga kiriği. `read_conf_check` matnsiz çaqirilsa, `git` va `applied` maydonlarida holat kórinadi.
6. Fayl qóllangandan keyin tekşiring:
   - baza uçun: `db_list` → `db_schema`;
   - loglar uçun: `prod_logs` ni `sources: ["overview"]` bilan çaqiring.

## db-read.conf

Qoidalar:
- Bir qator — bitta qoida. Maydonlar bóşliq bilan ajratiladi.
- `#` dan keyingi matn izoh.
- Nomlar PostgreSQL dagidek yoziladi: `[A-Za-z_][A-Za-z0-9_]*`. Qoştırnoq işlatilmaydi.
- Bitta xato qator yoki nomaʼlum kalit sóz butun faylni rad etadi.
- Faylga sir yozilmaydi, faqat nomlar.

```
# shop (slens)
db       shop_main                      # óqiladigan baza: PG dagi aniq nomi, * emas
db       shop_stat
hide     *          public.users.password_hash   # * — ro'yxatdagi har bir baza
hide     shop_main  public.*.token               # * — har bir jadval (sxema ham * bólişi mumkin)
hide     shop_main  public.sessions.payload
view     shop_main  public.v_daily_sales         # view faqat ro'yxatda bólsa oçiq
matview  shop_main  public.mv_stats
foreign  shop_main  public.ext_orders
# bypass_rls                                     # kamdan-kam: pastga qarang
```

Kalit sózlar:

| Kalit | Ko'rinişi | Maʼnosi |
|---|---|---|
| `db` | `db BAZA` | Bazani óqişga oçadi. Kamida bitta bólişi şart. Bazaning jadvallari va partitionlari oçiq, faqat `hide` dagi ustunlar yopiq. |
| `hide` | `hide BAZA\|* SXEMA\|*.JADVAL\|*.USTUN` | Ustun hech qaçon óqilmaydi. Ustun nomi `*` bólmaydi. Ro'yxatdagi view, matview va foreign jadvallarga ham ta'sir qiladi. |
| `view` / `matview` / `foreign` | `view BAZA SXEMA.NOM` | View, materialized view yoki foreign jadval. Standart holatda yopiq, faqat şu qator bilan oçiladi. Baza `db` ro'yxatida bólişi kerak. |
| `bypass_rls` | `bypass_rls` | deploy_readonly rolini RLS siyosatlarini çetlab óǵtadigan qiladi. Rol server başiga bitta, şuning uçun şu serverdagi barcha proyektlarga ta'sir qiladi. Faqat egasi roziligi bilan. |
| `server` | — | Eski format. E'tiborsiz qoladi, olib taşlang: server panelda biriktiriladi. |

### Nimani yopiş kerak (hide)

Har doim yopiladi: autentifikatsiya va sirlar.
- parol, hash, salt;
- access va refresh tokenlar, sessiya maʼlumoti;
- OTP va tasdiqlaş kodlari;
- API kalitlar, maxfiy kalitlar, webhook sirlari;
- karta maʼlumoti;
- faqat server biliği kerak bólgan har qanday maʼlumot.

Ularni modellar, migratsiyalar, `$hidden` maydonlari va `password`, `token`, `secret`, `otp`, `key` kabi nomlar orqali qidiring.

Şaxsiy maʼlumotlar (telefon, pasport, PINFL, manzil, tuǵilgan sana) uçun hisobotda yopişni taklif qiling, qarorni egasi qiladi.

### View, matview va foreign

View va matview manba jadvallarini **egasining huquqi** bilan óqiydi. Ular yopiq ustunni boşqa nom bilan çiqarib qóyişi mumkin.

Foreign jadval boşqa serverni saqlangan login va parol bilan óqiydi.

Şuning uçun ularni ro'yxatga qóşişdan oldin:
- taʼrifini tekşiring (migratsiyadagi `CREATE VIEW`);
- manba ustunlaridan yopiqlarini `hide` bilan view ning óz ustun nomi orqali yoping.

### Muhim

- Ruxsatlar «Qóllaş» paytida beriladi. Qóllaşdan keyin yaratilgan yangi jadval yoki ustun yopiq qoladi, toki admin yana «Qóllaş» ni bosmaguncha. Migratsiya qóşsangiz, foydalanuvçiga ayting.
- Bitta serverda bir neçta proyekt bólsa, rol ham bitta: slens ularning qóllangan qoidalarini birlaştiradi.
- Baza nomi PG dagi nom bilan aniq bir xil bólişi kerak, odatda `<deploy.json project.name>_<databases[].id>`. Aniq bilmasangiz, foydalanuvçidan sórang. Notóǵri nom «Qóllaş» paytida xato beradi.
- `db_query` faqat bitta SELECT bajaradi. Yopiq ustunga murojaat (`SELECT *` ham) `permission denied` beradi.

## log-read.conf

```
project  shop        # serverdagi loyiha nomi: /opt/<nom> va docker compose loyihasi
```

- `project` — majburiy, aniq bitta qator. Nom `[a-z0-9-]` belgilaridan iborat va `deploy.json` dagi `project.name` bilan bir xil bólişi kerak.
- `server` — eski format. E'tiborsiz qoladi, olib taşlang.
- Boşqa kalit sózlar yóq.

Loglarda sirlar va şaxsiy maʼlumotlar serverda maskalanadi. Ilova buni qiyinlaştirmasligi kerak:
- loglar stdout/stderr ga yoziladi;
- logfmt yoki JSON formatida, `request_id` bilan;
- sirlar, tokenlar va parollar logga yozilmaydi.
