# HOSTING.md — Hosting / Deploy / Ops ของ EasyLoan

คู่มือโครงสร้างเซิร์ฟเวอร์และขั้นตอน deploy ทั้งระบบ (backend + 2 frontend) สำหรับ AI/คนที่มาทำงานต่อ
อัปเดตล่าสุด: 2026-11-21 · ทุก repo อยู่ branch `v7`

> ภาพรวม + กฎโปรเจกต์: `../CLAUDE.md` · โค้ด backend: `CLAUDE.md` (ไฟล์ข้างๆ) ·
> `../frontend_admin/CLAUDE.md` · `../frontend-user/CLAUDE.md`

## 1. ภาพรวม

```
สมาชิก (แอป LINE / LIFF) ─► user.loanspsc.com  ─┐  Hostinger Web Hosting + Hostinger CDN
เจ้าหน้าที่ (เบราว์เซอร์)  ─► admin.loanspsc.com ─┤  (static: index.html + assets/)
                                                 │   เรียก API ด้วย cookie (withCredentials)
                                                 ▼
                         api.loanspsc.com ─► Hostinger VPS: nginx (TLS) ─► 127.0.0.1:3000
                                              Docker container `loaneasy-api` (Go/Fiber, network_mode: host)
                                              ─► MySQL (PROD_DB_* ใน .env)
                                              ─► LINE Messaging API (แจ้งเตือน/OTP/alert)
MSSQL on-prem (สหกรณ์) ─ agent Windows ทุกวัน 09:00 ─► POST /api/v1/admin/flommast/sync (SYNC_API_KEY)
```

| ส่วน | ที่อยู่ | วิธี deploy |
|---|---|---|
| Admin | admin.loanspsc.com (Hostinger Web Hosting, origin IP `145.223.109.15`) | อัปโหลด `dist/` ผ่าน hPanel File Manager |
| User | user.loanspsc.com (Hostinger Web Hosting, origin เดียวกัน) | อัปโหลด `dist/` ผ่าน hPanel File Manager |
| API | api.loanspsc.com → VPS `/var/www/loaneasy` | `git pull` + `docker compose up -d --build` |
| DNS / Email | Hostinger (ns1/ns2.dns-parking.com, MX mx1/mx2.hostinger.com) | hPanel |

**ไม่ใช้ Cloudflare** — ผู้ใช้ตัดสินใจ 2026-09-22 ให้อยู่ Hostinger อย่างเดียว (อย่าเสนอซ้ำถ้าไม่มีหลักฐานการโจมตี)
`scripts/ops/cloudflare-realip.sh` มีไว้เผื่ออนาคต — **ห้ามรัน** ถ้ายังไม่ย้ายไป Cloudflare

## 2. Hostinger CDN (เปิดอยู่ทั้ง admin และ user ตั้งแต่ 2026-09-24)

- อัปโหลด `dist/` แล้ว**ต้องกด Purge cache ทุกครั้ง** แยกทีละโดเมน:
  hPanel → Websites → `<โดเมน>` → Performance → CDN → Purge cache
- ไม่ purge = ผู้ใช้ได้ไฟล์เก่า; index.html เก่า/ใหม่ชี้ assets ที่ไม่มี = **เว็บขาว**
- 2026-09-22 CDN ของ Hostinger เคยขัดข้องจนเว็บล่ม — `uptime-check.sh` จึงยิงทดสอบ origin ตรงเพื่อแยกว่าพังที่ CDN หรือ Hosting
- API (VPS) ไม่ผ่าน CDN

## 3. Deploy Frontend (admin / user — ขั้นตอนเดียวกัน)

```bash
cd frontend_admin   # หรือ frontend-user
git status && git branch --show-current     # ต้องเป็น v7 และ commit แล้ว
npm run build                               # → dist/
```

1. hPanel → File Manager → `public_html` ของโดเมนนั้น
2. อัปโหลด **`dist/assets/` ก่อน** (เลือก Overwrite)
3. อัปโหลด **`dist/index.html`** ทีหลัง (Overwrite)
4. **Purge cache** ของโดเมนนั้น
5. ตรวจ: เปิดเว็บ + เทียบ**ขนาดไฟล์** asset บนเว็บกับใน `dist/` — HTTP 200 อย่างเดียวไม่พอ
   เพราะ server ตอบ index.html (200) แทนไฟล์ที่ไม่มี (SPA fallback ผ่าน `.htaccess` บนเซิร์ฟเวอร์ — ไม่มีใน repo ห้ามลบ)
6. ไฟล์ assets เก่าใน `public_html/assets/` ลบทีหลังได้ (ชื่อมี hash ไม่ชนกัน) — อย่าลบก่อนอัป index.html ใหม่

## 4. Deploy Backend (VPS)

```bash
ssh -i ~/.ssh/loaneasy_vps root@<vps-ip>
cd /var/www/loaneasy
git status && git log --oneline -1          # ดูว่าตอนนี้รันอะไรอยู่ (จดไว้ใช้ rollback)
git pull origin v7
docker compose up -d --build                # Docker Compose v2 เท่านั้น
docker compose logs -f --tail=100           # ดู log ตอนสตาร์ท (seed master data, cron, DB connect)
curl -s https://api.loanspsc.com/health
```

- **ห้ามใช้ `docker-compose` (v1, 1.29)** — พังกับ Docker ใหม่ error `KeyError: 'ContainerConfig'`
- **ห้าม `docker compose down -v`** — `-v` ลบ volume
- `.env` อยู่บน VPS ที่ `/var/www/loaneasy/.env` เท่านั้น (ไม่อยู่ใน git) — เพิ่มตัวแปรใหม่ต้องแก้ทั้ง `.env` บน VPS และ `.env.example` ใน repo
- container: `loaneasy-api`, `restart: unless-stopped`, `network_mode: host`, port 3000, TZ Asia/Bangkok
- Dockerfile multi-stage: golang:1.21-alpine build → alpine:3.19 run (รัน `swag init` ตอน build; Swagger ปิดใน prod)
- nginx บน VPS ทำ TLS + reverse proxy ไป `127.0.0.1:3000` และส่ง `X-Real-IP` (backend เชื่อเฉพาะ proxy localhost)
- เปลี่ยน CORS/cookie: origin ของทั้ง admin และ user ต้องอยู่ใน `ALLOWED_ORIGINS` และ `WEB_APP_URL`

Rollback: `git checkout <commit เดิม>` แล้ว `docker compose up -d --build` (หรือ revert commit แล้ว pull ใหม่)

## 5. ตัวแปร .env ที่สำคัญ (ดูครบใน `.env.example`)

| กลุ่ม | ตัวแปร |
|---|---|
| โหมด/พอร์ต | `APP_MODE=prod`, `PORT=3000` |
| DB | `PROD_DB_HOST/PORT/USER/PASS/NAME` |
| JWT/session | `PROD_JWT_SECRET`, `PROD_JWT_REFRESH_SECRET` (prod ห้ามใช้ค่า default — backend ปฏิเสธ), `ACCESS_TOKEN_MINUTES=15`, `REFRESH_TOKEN_DAYS=7`, `PROD_COOKIE_SECURE=true`, `COOKIE_SAMESITE`, `COOKIE_DOMAIN` |
| CORS/ลิงก์ | `ALLOWED_ORIGINS`, `WEB_APP_URL` |
| LINE | `LINE_CHANNEL_ID`, `LIFF_CHANNEL_ID`, `LINE_CHANNEL_SECRET`, `LINE_CALLBACK_URL`, `LINE_CHANNEL_ACCESS_TOKEN` |
| แจ้งเตือน ops | `ALERT_LINE_TO` (LINE user ID ผู้รับ, คั่น `,`) |
| Audit/PDPA | `AUDIT_VIEWER_MEMB_NOS` (เลขสมาชิก ADMIN ที่ดู audit log ได้), `AUDIT_LOG_RETENTION_DAYS=90` |
| Backup | `BACKUP_PASSPHRASE` — **หายแล้วกู้ backup ไม่ได้เลย** ต้องเก็บสำเนานอกเครื่อง |
| Sync | `SYNC_API_KEY` (agent MSSQL on-prem) |
| SMS | `SMS_*` (SMSMKT — ปิดใช้งานอยู่) |

## 6. งานอัตโนมัติ

ใน container (Go cron, Asia/Bangkok — `internal/core/services/cron_service.go`):
- 08:30 ทุกวัน — LINE แจ้งเตือนสมาชิกที่มีนัดพรุ่งนี้
- 03:15 ทุกวัน — ลบ audit log เก่ากว่า `AUDIT_LOG_RETENTION_DAYS`

บน VPS host (crontab ของ root — ตรวจด้วย `crontab -l`):
- `scripts/monitor/uptime-check.sh` ทุก 5 นาที — admin/user/api ต้องได้ 200; แจ้ง LINE เฉพาะตอนสถานะเปลี่ยน
  (ล่ม/กลับมาปกติ) และบอกว่าพังที่ CDN/DNS หรือ Hosting. state อยู่ `/var/lib/loaneasy-monitor`. ทดสอบ: `--test`
- `scripts/ops/db-backup.sh` — `mysqldump --single-transaction | gzip | openssl aes-256-cbc (pbkdf2)` →
  `/root/db-backups/` (chmod 600) เก็บ 14 ชุด, ตรวจไฟล์หลังสำรองทุกครั้ง, พลาดแจ้ง LINE. ทดสอบ: `--test`
- สคริปต์ทั้งสองอ่าน `.env` เฉพาะ key ที่ใช้ และส่ง LINE ผ่าน `scripts/lib/line-notify.sh`

นอกระบบ: agent Windows บนเครื่อง MSSQL ของสหกรณ์ sync Flommast ทุกวัน 09:00 (ดูผลในหน้า admin → นำเข้า Flommast → Auto Sync)

## 7. สำรอง / กู้คืนฐานข้อมูล

```bash
bash /var/www/loaneasy/scripts/ops/db-backup.sh          # สำรองทันที
# กู้คืน (ทับข้อมูลปัจจุบัน! ทำ backup ใหม่ก่อน)
# ต้องใส่ -iter 200000 ให้ตรงกับตอนเข้ารหัส — ไม่ใส่จะได้ "not in gzip format" (ทดสอบแล้ว 2026-12-04)
openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 -in <ไฟล์.sql.gz.enc> -pass env:BACKUP_PASSPHRASE | gunzip | mysql -h<host> -u<user> -p <db>
# ดึงไฟล์ออกมาเก็บนอก VPS เป็นระยะ
scp -i ~/.ssh/loaneasy_vps root@<vps-ip>:/root/db-backups/<ไฟล์> .
```

ห้ามเก็บ `.sql`/`.zip`/`.tar.gz` ไว้ในโฟลเดอร์ repo — เก็บนอก เช่น `D:\File_Claude\_archives\EasyLoan-backend\`

## 8. Security ที่ทำแล้ว (2026-09-22 ถึง 09-24) — อย่าย้อน

- session: httpOnly cookie, access 15 นาที, refresh 7 วัน (rotate, hash SHA256 ใน DB), refresh token ไม่อยู่ใน JSON อีก,
  เลิกรับ `?token=` ใน URL, frontend ไม่เก็บ token ใน localStorage
- rate limit (auth / OTP / refresh แยกกัน, ไม่นับ OPTIONS), ปิด swagger ใน prod, ไม่ส่ง error ภายในให้ client, ไม่ log OTP
- สิทธิ์ `/users`, `/master` ปิดช่องโหว่แล้ว; ถอด LINE link/unlink
- audit log (PDPA): บันทึกว่าใครดู/แก้อะไร, ดูได้เฉพาะ `AUDIT_VIEWER_MEMB_NOS`, เก็บ 90 วัน
- frontend admin ปิดบังเลขบัตร/เบอร์/เลขบัญชีบนจอเป็นค่าเริ่มต้น
- ความเสี่ยงที่ผู้ใช้ยอมรับไว้: OTP ลงทะเบียนแสดงบนจอ (ถามก่อนเปลี่ยน)
- ค้างตรวจ: commit `d131bb8` คง body fallback ของ `/auth/refresh` ไว้ถึง 2026-10-02 — เลยกำหนดแล้ว ถอดออกได้ (ตรวจโค้ดก่อน)

## 9. Checklist ทุกครั้งที่ build/deploy

- [ ] commit + push branch `v7` ของ repo ที่แก้แล้ว
- [ ] backend: pull บน VPS + `docker compose up -d --build` + เช็ก `/health` และ log
- [ ] frontend: อัป `assets/` → `index.html` (Overwrite) → **Purge cache** → เทียบขนาดไฟล์
- [ ] ถามผู้ใช้: "อัพโหลดขึ้น Hostinger แล้วหรือยัง?" และ "กด Purge cache แล้วหรือยัง?"
