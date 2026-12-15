# db-read.conf va log-read.conf (slens)

Ikkala fayl ham proyektning docs reposida turadi: `<docs>/deploy/db-read.conf` va `<docs>/deploy/log-read.conf`. `deploy/` da bölmasa, slens ularni docs reponing ildizidan qidiradi.

Docs repo şu tartibda tanlanadi:
1. `*-docs` repo;
2. nomi `docs` bilan tugaydigan repo (masalan `smsdocs`);
3. papkaning özi, agar u git repo bölsa.

Papkaning özi repo bölib, içida boşqa repolar bölsa (workspace), içki repolar ham hisobga olinadi.

slens faylni git dagi **commit qilingan** holatidan (HEAD) öqiydi. Saqlanmagan yoki commit qilinmagan özgariş körinmaydi.

Faylni commit qiliş hali uni yoqmaydi. Admin panelda proyektning **Ma'lumot** bölimida matnni köradi va **«Qöllaş»** ni bosadi. Şundan keyingina fayl kuçga kiradi. Keyin AI faylni özgartirsa, eski qöllangan holat işlayveradi, yangisi admin yana «Qöllaş» ni bosgunça kuçga kirmaydi.

## Iş tartibi (AI)

1. Kod va migratsiyalarni öqing: qaysi bazalar bor, qaysi jadval va ustunlar maxfiy.
2. Faylni yozing.
3. `read_conf_check` ni çaqiring. Unga proyekt nomini va yangi matnni (`db_read` va/yoki `log_read`) bering. `ok: true` bölgunça va har bir `warnings` ni körib çiqqunça tuzating.
4. Commit qiling va push qiling.
5. Hisobotda foydalanuvçiga quyidagilarni ayting:
   - faylning diff i;
   - fayl admin «Qöllaş» ni bosgandan keyin kuçga kirişi. `read_conf_check` matnsiz çaqirilsa, `git` va `applied` maydonlarida holat körinadi.
6. Fayl qöllangandan keyin tekşiring:
   - baza uçun: `db_list` → `db_schema`;
   - loglar uçun: `prod_logs` ni `sources: ["overview"]` bilan çaqiring.

## db-read.conf

Qoidalar:
- Bir qator — bitta qoida. Maydonlar böşliq bilan ajratiladi.
- `#` dan keyingi matn izoh.
- Nomlar PostgreSQL dagidek yoziladi: `[A-Za-z_][A-Za-z0-9_]*`. Qöştirnoq işlatilmaydi.
- Bitta xato qator yoki nomaʼlum kalit söz butun faylni rad etadi.
- Faylga sir yozilmaydi, faqat nomlar.

```
# shop (slens)
db       shop_main                      # öqiladigan baza: PG dagi aniq nomi, * emas
db       shop_stat
hide     *          public.users.password_hash   # * — röyxatdagi har bir baza
hide     shop_main  public.*.token               # * — har bir jadval (sxema ham * bölişi mumkin)
hide     shop_main  public.sessions.payload
view     shop_main  public.v_daily_sales         # view faqat röyxatda bölsa oçiq
matview  shop_main  public.mv_stats
foreign  shop_main  public.ext_orders
# bypass_rls                                     # kamdan-kam: pastga qarang
```

Kalit sözlar:

| Kalit | Körinişi | Maʼnosi |
|---|---|---|
| `db` | `db BAZA` | Bazani öqişga oçadi. Kamida bitta bölişi şart. Bazaning jadvallari va partitionlari oçiq, faqat `hide` dagi ustunlar yopiq. |
| `hide` | `hide BAZA\|* SXEMA\|*.JADVAL\|*.USTUN` | Ustun heç qaçon öqilmaydi. Ustun nomi `*` bölmaydi. Röyxatdagi view, matview va foreign jadvallarga ham ta'sir qiladi. |
| `view` / `matview` / `foreign` | `view BAZA SXEMA.NOM` | View, materialized view yoki foreign jadval. Standart holatda yopiq, faqat şu qator bilan oçiladi. Baza `db` röyxatida bölişi kerak. |
| `bypass_rls` | `bypass_rls` | deploy_readonly rolini RLS siyosatlarini çetlab ötadigan qiladi. Rol server başiga bitta, şuning uçun şu serverdagi barça proyektlarga ta'sir qiladi. Faqat egasi roziligi bilan. |
| `server` | — | Eski format. E'tiborsiz qoladi, olib taşlang: server panelda biriktiriladi. |

### Nimani yopiş kerak (hide)

Har doim yopiladi: autentifikatsiya va sirlar.
- parol, hash, salt;
- access va refresh tokenlar, sessiya maʼlumoti;
- OTP va tasdiqlaş kodlari;
- API kalitlar, maxfiy kalitlar, webhook sirlari;
- karta maʼlumoti;
- faqat server bilişi kerak bölgan har qanday maʼlumot.

Ularni modellar, migratsiyalar, `$hidden` maydonlari va `password`, `token`, `secret`, `otp`, `key` kabi nomlar orqali qidiring.

Şaxsiy maʼlumotlar (telefon, pasport, PINFL, manzil, tuğilgan sana) uçun hisobotda yopişni taklif qiling, qarorni egasi qiladi.

### View, matview va foreign

View va matview manba jadvallarini **egasining huquqi** bilan öqiydi. Ular yopiq ustunni boşqa nom bilan çiqarib qöyişi mumkin.

Foreign jadval boşqa serverni saqlangan login va parol bilan öqiydi.

Şuning uçun ularni röyxatga qöşişdan oldin:
- taʼrifini tekşiring (migratsiyadagi `CREATE VIEW`);
- manba ustunlaridan yopiqlarini `hide` bilan view ning öz ustun nomi orqali yoping.

### Muhim

- Ruxsatlar «Qöllaş» paytida beriladi. Qöllaşdan keyin yaratilgan yangi jadval yoki ustun yopiq qoladi, toki admin yana «Qöllaş» ni bosmagunça. Migratsiya qöşsangiz, foydalanuvçiga ayting.
- Bitta serverda bir neçta proyekt bölsa, rol ham bitta: slens ularning qöllangan qoidalarini birlaştiradi.
- Baza nomi PG dagi nom bilan aniq bir xil bölişi kerak, odatda `<deploy.json project.name>_<databases[].id>`. Aniq bilmasangiz, foydalanuvçidan sörang. Notöğri nom «Qöllaş» paytida xato beradi.
- `db_query` faqat bitta SELECT bajaradi. Yopiq ustunga murojaat (`SELECT *` ham) `permission denied` beradi.

## log-read.conf

```
project  shop        # serverdagi loyiha nomi: /opt/<nom> va docker compose loyihasi
```

- `project` — majburiy, aniq bitta qator. Nom `[a-z0-9-]` belgilaridan iborat va `deploy.json` dagi `project.name` bilan bir xil bölişi kerak. Proyektda `deploy.json` bölmasa (masalan, servislar systemd da), proyektning qisqa nomini yozing.
- `server` — eski format. E'tiborsiz qoladi, olib taşlang.
- `graylog*` — ixtiyoriy, pastga qarang.

Loglarda sirlar va şaxsiy maʼlumotlar serverda maskalanadi. Ilova buni qiyinlaştirmasligi kerak:
- loglar stdout/stderr ga yoziladi;
- logfmt yoki JSON formatida, `request_id` bilan;
- sirlar, tokenlar va parollar logga yozilmaydi.

### Graylog

Proyekt loglari Graylog ga yozilsa (GELF), `prod_logs` ularni Graylog API orqali öqiydi. Ulaniş proyekt serveri orqali böladi (SSH), Graylog ïçki tarmoqda qoladi.

Öqiş — `prod_logs` `sources: ["graylog"]` (boşqa manbalar bilan birga emas):
- `query` — Lucene, faqat `graylog_open` maydonlari: `facility:smssender AND level:<=4`, `request_id:"0e50..."`, AND/OR/NOT, qavslar. Regex, fuzzy, oraliq `[a TO b]`, `_exists_` yöq. Maydonsiz söz va ibora faqat `message` böyiça qidiradi (slens ularni `message:` bilan yuboradi). `*` yoki `?` li qiymatda köpi bilan 4 ta raqam va `@` siz, oraliqda (`>`, `<=`) köpi bilan 6 xonali son: maskalangan telefon, IP, email ni taxmin qilib bölmaydi; aniq qiymat (`to:998901234567`) bilan qidirsa böladi.
- `since` (1m..24h) yoki `from`/`to` (RFC 3339, oraliq ≤ 24 soat, köpi bilan 7 kun orqaga); `lines` 1..1000.
- `fields` — qaytadigan maydonlar (standart — `open` va `hide` dagi hammasi).
- `group_by` — bitta maydon böyiça son (masalan `smsc_id` böyiça xatolar). Maydon `graylog_open` da va `hide_if` siz bölişi kerak.

Qöllangan log-read.conf işlatiladi (git dagisi emas). Graylog qatorlari qöşilgandan yoki özgargandan keyin admin «Qöllaş» ni qayta bosişi kerak.

```
project          eskiz-smsv2
graylog          http://192.168.10.116:9000  http://192.168.10.119:9000   # birinçisi işlamasa ikkinçisi
graylog_stream   5f1c0a2b3c4d5e6f7a8b9c0d                                 # faqat şu stream lar öqiladi
graylog_open     message timestamp source level facility request_id dispatch_id smsc_id user_id
graylog_hide     sms_text full_message
graylog_hide_if  message  facility=smssender  event=submit_sm             # eski loglar: matn message da edi
```

| Kalit | Körinişi | Maʼnosi |
|---|---|---|
| `graylog` | `graylog URL [URL]` | Bitta qator, 1–2 manzil. Faqat `http(s)://<ïçki tarmoq IPv4>:PORT` (10/8, 172.16/12, 192.168/16), yölsiz. |
| `graylog_stream` | `graylog_stream ID [ID...]` | Öqiladigan stream lar (24 hex). Kamida bitta, köpi bilan 10. Boşqa stream lar öqilmaydi. |
| `graylog_open` | `graylog_open MAYDON...` | AI ga qaytadigan maydonlar. Qiymat standart maskalaşdan ötadi (telefon, email, IP, token, karta raqami). |
| `graylog_hide` | `graylog_hide MAYDON...` | Maydon nomi qaytadi, qiymati `***(uzunlik)`. |
| `graylog_hide_if` | `graylog_hide_if MAYDON A=1 [B=2...]` | Hamma şart bajarilgan xabarda MAYDON yaşiriladi, qolgan xabarlarda oçiq. 1–5 şart, köpi bilan 50 qator. |

Qoidalar:
- **Röyxatda yöq maydon AI ga qaytmaydi** (oq röyxat). Graylog ning ïçki maydonlari (`gl2_*`, `streams`) doim taşlanadi va röyxatga yozilmaydi.
- `message` uçun qaror majburiy: `graylog_open` yoki `graylog_hide`.
- Bitta maydon ham `open`, ham `hide` da bölmaydi.
- `graylog_hide_if`:
  - yaşiriladigan maydon `graylog_open` da bölişi kerak (`hide` dagisi doim yaşirin);
  - şart maydonlari ham `graylog_open` da bölişi va özi yaşirilmasligi kerak. Aks holda şart yaşirin qiymatni tekşiriş vositasiga aylanadi;
  - qiymat aniq tenglik bilan soliştiriladi (regex yöq), böşliqsiz ASCII.
- Query da yaşirin maydon böyiça qidirib bölmaydi. `message` böyiça qidiruv `hide_if` bilan yaşirilgan xabarlarni topmaydi.

#### Nimani yaşiriş kerak

Kodni öqing: qaysi log çaqiruvi qaysi maydonga nima yozadi.
- **Doim `graylog_hide` yoki röyxatdan taşqari:** SMS matni, xabar tanasi, sörov va javob tanasi (body, payload), parol, token, API kalit, OTP va tasdiqlaş kodi, cookie, sessiya, karta maʼlumoti.
- **`graylog_open`:** identifikatorlar (`request_id`, `dispatch_id`, `smsc_id`, `user_id`, `connection_id`), holat va xato kodlari, daraja, servis va host nomi, vaqt, hisoblagiçlar.
- **Telefon raqami** oçiq qolsa ham maskalanadi (`998XX***YY`). Uni oçiq qoldirişdan oldin foydalanuvçiga ayting.
- **`message`** — odatda oçiq. Lekin SMS matni yoki şaxsiy maʼlumot `message` ga tuşadigan log turlari bölsa:
  1. kodni tuzating: matn alohida maydonga yozilsin (masalan `sms_text`) va u maydon `graylog_hide` ga tuşsin;
  2. tuzatişdan oldingi loglar Graylog da hali turgani uçun, şu log turlarini `graylog_hide_if message ...` bilan yaşiring (şart — log turini aniq ajratadigan oçiq maydon: `facility`, `event`, `logger`). Eski loglar Graylog dan öçib ketgaç, bu qatorlarni olib taşlang.
- `full_message` odatda `message` ning töliq nusxasi (stack trace bilan). Unga ham xuddi şu qarorni yozing.

`read_conf_check` xavfli nomli oçiq maydonlar va qolib ketgan `full_message` haqida ogohlantiradi.

#### Graylog token

Token conf ga ham, git ga ham yozilmaydi. U proyekt serverida `/etc/slens/graylog/<project>.token` faylida turadi (root, `600`). Faylni proyekt egasi bir marta qöyadi. Faylda bitta qator bölsa, token hamma manzil uçun işlatiladi (bitta Graylog yoki bitta klaster). `graylog URL1 URL2` ikki alohida Graylog bölsa (bir xil loglar, tokenlari har xil), faylda ikki qator böladi, URL lar tartibida. Manzil javob bermasa yoki token rad etilsa, keyingi manzil sinaladi. Token Graylog dagi faqat öqiydigan foydalanuvçiniki bölişi kerak (`Reader` roli, faqat kerakli stream lar).
