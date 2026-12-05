# HOSTING.md — Hosting / Deploy / Ops ของ EasyLoan

คู่มือโครงสร้างเซิร์ฟเวอร์และขั้นตอน deploy ทั้งระบบ (backend + 2 frontend) สำหรับ AI/คนที่มาทำงานต่อ
อัปเดตล่าสุด: 2026-12-05 (ย้ายจาก Hostinger มา on-prem แล้ว) · ทุก repo อยู่ branch `v7`

> ภาพรวม + กฎโปรเจกต์: `../CLAUDE.md` · โค้ด backend: `CLAUDE.md` (ไฟล์ข้างๆ) ·
> `../frontend_admin/CLAUDE.md` · `../frontend-user/CLAUDE.md` ·
> รายละเอียดการย้าย + checklist ทีละเฟส: [deploy/onprem/README.md](deploy/onprem/README.md)

## 1. ภาพรวม (ตั้งแต่ 2026-12-05 ~10:41)

```
สมาชิก (แอป LINE / LIFF) ─► user.easyloanspsc.org  ─┐
เจ้าหน้าที่ (LIFF/เบราว์เซอร์) ─► admin.easyloanspsc.org ─┤  Cloudflare (DNS + Worker easyloan-maintenance)
                                api.easyloanspsc.org ─┘
        │ Cloudflare Tunnel `easyloan` (53e93202…)
        ▼
เครื่อง REMOT 192.168.100.142 (Windows 10 + Docker Desktop) — compose project `easyloan`
  easyloan-cloudflared ─► easyloan-web (nginx :80, แยกตาม subdomain)
                            ├ api.*   ─► easyloan-api (Go/Fiber :3000) ─► easyloan-mysql (8.0, volume)
                            ├ admin.* ─► ../frontend_admin/dist (bind mount)
                            └ user.*  ─► ../frontend-user/dist  (bind mount)
  easyloan-ops (uptime ทุก 5 นาที + backup 22:30)
MSSQL on-prem ─ sync-agent (D:\File_Docker\sync-agent, container coop-bifrost) 09:00 ─► POST /api/v1/admin/flommast/sync
```

| ส่วน | ที่อยู่ | วิธี deploy |
|---|---|---|
| Admin | https://admin.easyloanspsc.org — LIFF `2008944641-BsAUUjge` | `npm run build` ใน `frontend_admin` (dist ถูก mount ตรง) |
| User | https://user.easyloanspsc.org — LIFF `2008944602-ovZffDV8` | `npm run build` ใน `frontend-user` |
| API | https://api.easyloanspsc.org | `docker compose up -d --build api` ใน `deploy/onprem` |
| DNS / Tunnel / Worker | Cloudflare (บัญชีเดียวกับ coopsmile.org) | Zero Trust → Tunnels; Worker ด้วย `npx wrangler deploy` |

- โดเมนเดิม `loanspsc.com` + Hostinger Web Hosting หมดอายุ 2027-01-15 (ไม่ต่อ) · Hostinger VPS หยุด API แล้ว
  (จ่ายถึง 2027-12-05, crontab เดิมสำรองที่ `/root/crontab.before-cutover-20261205`, SSH key `~/.ssh/loaneasy_vps_remot`)
- **ไม่มี Hostinger upload / Purge cache อีกแล้ว** — build เสร็จ = ขึ้นจริงทันที
- `docker-compose.yml` ที่ root ของ repo เป็นของ VPS เดิม (network_mode host) — ระบบจริงใช้ `deploy/onprem/docker-compose.yml`

## 2. ตารางเปิด–ปิดเครื่อง REMOT

เครื่องนี้ไม่ได้เปิด 24 ชม. — ตั้งโดยโปรเจกต์ officer (`D:\File_Docker\officer\scripts\`):
- `night_shutdown.ps1` (task CoopSmile-NightShutdown) ปิด **23:00 เฉพาะคืน จ–พฤ ที่พรุ่งนี้เป็นวันทำการ**
  (วันหยุดจากตาราง `cooperative_holidays` ใน DB officer) — คืน ศ/ส/อา และคืนก่อนวันหยุด เปิดตลอด
- เช้าวันทำการ IT กดเปิดเครื่อง (ปกติก่อน 08:00) → `morning_start.ps1` เปิด stack ทั้งหมด
- รายชื่อ stack ที่หยุด/เปิด: `docker_stacks.ps1` — **มี easyloan แล้ว** (หยุดแบบ graceful กัน MySQL เสีย)
- งานที่ต้องทำตอนเครื่องเปิด: backup 22:30 (ไม่ใช่ 02:00), reminder 08:30, Flommast 09:00;
  ลบ audit log 03:15 ทำได้เฉพาะคืนที่เครื่องไม่ปิด — พอ เพราะเก็บ 90 วัน

## 3. Deploy Frontend (admin / user — ขั้นตอนเดียวกัน)

```bash
cd frontend_admin   # หรือ frontend-user
git status && git branch --show-current     # ต้องเป็น v7 และ commit แล้ว
npx vite build                              # ไม่ต้องตั้ง env — ค่าเริ่มต้นในโค้ดชี้ระบบจริงแล้ว
```

- `dist/` ถูก mount เข้า easyloan-web ตรง → เปิดเว็บเห็นของใหม่ทันที (index.html no-cache, assets immutable)
- frontend-user: build เขียน `dist/version.json` → แอปที่เปิดค้างในมือถือเห็นรุ่นใหม่แล้วโหลดใหม่เอง (`src/utils/autoUpdate.js`)
- ตรวจ: `curl -s -o /dev/null -w "%{http_code}" https://user.easyloanspsc.org/` และลองเปิดจากแอป LINE
- LIFF login: Callback URL ใน LINE Developers ต้องเป็น root ของโดเมน — frontend บังคับ `redirectUri = origin/`
  (หน้าย่อยไม่อยู่ใน Callback URL → LINE ตอบ 400)

## 4. Deploy Backend (REMOT)

```bash
cd D:/File_Docker/EasyLoan/backend-vps/deploy/onprem
git -C ../.. log --oneline -1                 # จด commit ปัจจุบันไว้ rollback
docker compose up -d --build api              # Docker Compose v2 เท่านั้น
docker compose logs -f --tail=100 api
curl -s https://api.easyloanspsc.org/health
```

- **ห้าม `docker compose down -v`** — ลบ volume ฐานข้อมูล
- ค่าลับ: `deploy/onprem/.env` (MySQL root, DB user, TUNNEL_TOKEN, สวิตช์ข้อความสมาชิก) และ
  `deploy/onprem/api.env` (ค่าของ backend) — ทั้งคู่ไม่อยู่ใน git; เพิ่มตัวแปรใหม่ให้แก้ `.env.example` ด้วย
- compose ทับ `PROD_DB_HOST=mysql`, `TRUSTED_PROXIES=172.30.40.0/24` (IP จริงจาก `CF-Connecting-IP` → X-Real-IP)
- nginx ใช้ `resolver 127.0.0.11` + ตัวแปร upstream — สร้าง container api ใหม่แล้วไม่ 502
- push backend: เครื่องนี้ไม่มี SSH key ของ GitHub → ใช้ HTTPS + gh:
  `git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/Diffking/loanhub-backend-production.git v7:v7`
- ไฟล์ `.sh` ต้องเป็น LF (`.gitattributes` บังคับแล้ว — เครื่องนี้ `core.autocrlf=true`)

## 5. ตัวแปร api.env ที่สำคัญ (ดูครบใน `.env.example`)

| กลุ่ม | ตัวแปร |
|---|---|
| โหมด/พอร์ต | `APP_MODE=prod`, `PORT=3000` |
| DB | `PROD_DB_HOST/PORT/USER/PASS/NAME` (host ถูกทับเป็น `mysql` ใน compose) |
| JWT/session | `PROD_JWT_SECRET`, `PROD_JWT_REFRESH_SECRET` (prod ห้ามใช้ค่า default — backend ปฏิเสธ), `ACCESS_TOKEN_MINUTES=15`, `REFRESH_TOKEN_DAYS=7`, `PROD_COOKIE_SECURE=true`, `COOKIE_SAMESITE`, `COOKIE_DOMAIN` |
| CORS/ลิงก์ | `ALLOWED_ORIGINS` (admin + user .easyloanspsc.org), `WEB_APP_URL=https://user.easyloanspsc.org` (**ค่าเดียว** — ใช้ทำลิงก์ในการ์ด LINE) |
| LINE | `LINE_CHANNEL_ID`, `LIFF_CHANNEL_ID`, `LINE_CHANNEL_SECRET`, `LINE_CALLBACK_URL`, `LINE_CHANNEL_ACCESS_TOKEN` |
| สวิตช์ข้อความสมาชิก | `LINE_REMINDER_ENABLED`, `MEMBER_MESSAGES_ENABLED` (ใน `.env` ของ compose — ระบบจริง = true) |
| แจ้งเตือน ops | `ALERT_LINE_TO` (LINE user ID ผู้รับ, คั่น `,`) |
| Audit/PDPA | `AUDIT_VIEWER_MEMB_NOS`, `AUDIT_LOG_RETENTION_DAYS=90` |
| Backup | `BACKUP_PASSPHRASE` — **หายแล้วกู้ backup ไม่ได้เลย** เก็บสำเนานอกเครื่อง (ไม่ใส่ใน Google Drive คู่กับไฟล์ backup) |
| Sync | `SYNC_API_KEY` (ต้องตรงกับ `D:\File_Docker\sync-agent\.env`) |
| SMS | `SMS_*` (SMSMKT — ปิดใช้งานอยู่) |

## 6. งานอัตโนมัติ / เฝ้าระบบ

ใน easyloan-api (Go cron, Asia/Bangkok — `internal/core/services/cron_service.go`):
- 08:30 — LINE แจ้งเตือนสมาชิกที่มีนัดพรุ่งนี้ · 03:15 — ลบ audit log เก่า

ใน easyloan-ops (`deploy/onprem/ops/ops-loop.sh`, log: `docker logs easyloan-ops`):
- ทุก 5 นาที `ops/uptime-check.sh` — ตรวจภายนอก ถ้าพังตรวจภายในต่อ บอกว่าพังที่ Cloudflare หรือที่เครื่องนี้; LINE ถึง `ALERT_LINE_TO` เฉพาะตอนสถานะเปลี่ยน
- 22:30 `scripts/ops/db-backup.sh` → `D:\File_Docker\EasyLoan\Backup\db-daily\` (เข้ารหัส, ตรวจถอดได้, เก็บ 14 ชุด, พลาดแจ้ง LINE)
- สำเนาออกนอกเครื่อง: `ops/offsite-copy.ps1` → `G:\My Drive\EasyLoan-backup\db-daily` (task `EasyLoan-OffsiteBackup` 22:45, เก็บ 60 วัน)

Cloudflare Worker `easyloan-maintenance` (`deploy/onprem/cloudflare/`, deploy: `npx wrangler deploy`):
- route admin./user. — เครื่องดับ/tunnel ขาด → หน้าประกาศปิดปรับปรุง บอกเวลาเปิดตามตารางข้อ 2 (วันหยุดใน `HOLIDAYS` อัปเดตปีละครั้ง)
- cron ทุก 5 นาที ตรวจ `api/health` จากภายนอก (ทำงานแม้ REMOT ดับทั้งเครื่อง) — ไม่แจ้งช่วงปิดตามตาราง,
  เลย ~08:30 ยังไม่เปิดเครื่อง = เตือน. ส่ง LINE ด้วย secrets `LINE_TOKEN`, `ALERT_LINE_TO` (ตั้งแล้ว — คำสั่งตั้งใหม่ใน `wrangler.toml`)

## 7. สำรอง / กู้คืนฐานข้อมูล

```bash
cd D:/File_Docker/EasyLoan/backend-vps/deploy/onprem
docker exec easyloan-ops bash /scripts/ops/db-backup.sh      # สำรองทันที
# กู้คืน (ทับข้อมูลปัจจุบัน! สำรองใหม่ก่อน) — ต้องมี -iter 200000 ไม่งั้นได้ "not in gzip format"
openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 -in <ไฟล์.sql.gz.enc> -pass env:BACKUP_PASSPHRASE | gunzip \
  | docker exec -i easyloan-mysql mysql -u<user> -p<pass> <db>
```

ห้ามเก็บ `.sql`/`.zip`/`.tar.gz` ไว้ในโฟลเดอร์ repo — backup อยู่ที่ `D:\File_Docker\EasyLoan\Backup\` (นอก repo)

## 8. Security ที่ทำแล้ว (2026-09-22 ถึง 09-24) — อย่าย้อน

- session: httpOnly cookie, access 15 นาที, refresh 7 วัน (rotate, hash SHA256 ใน DB), refresh token ไม่อยู่ใน JSON อีก,
  เลิกรับ `?token=` ใน URL, frontend ไม่เก็บ token ใน localStorage
- rate limit (auth / OTP / refresh แยกกัน, ไม่นับ OPTIONS), ปิด swagger ใน prod, ไม่ส่ง error ภายในให้ client, ไม่ log OTP
- สิทธิ์ `/users`, `/master` ปิดช่องโหว่แล้ว; ถอด LINE link/unlink
- audit log (PDPA): บันทึกว่าใครดู/แก้อะไร, ดูได้เฉพาะ `AUDIT_VIEWER_MEMB_NOS`, เก็บ 90 วัน
- frontend admin ปิดบังเลขบัตร/เบอร์/เลขบัญชีบนจอเป็นค่าเริ่มต้น
- ความเสี่ยงที่ผู้ใช้ยอมรับไว้: OTP ลงทะเบียนแสดงบนจอ (ถามก่อนเปลี่ยน)
- `/auth/refresh` รับ refresh token จาก cookie เท่านั้น (ถอด body fallback 2026-12-05)

### 8.1 ระบบตรวจความปลอดภัย (2026-12-05)

เว็บเจ้าหน้าที่ เมนู **ตรวจความปลอดภัย** (`/admin/security`, สิทธิ์เดียวกับ audit log) ← `GET /api/v1/admin/security-checks`
- API ตรวจเอง (`internal/core/services/security_service.go`): ค่าตั้ง (SEC-A..), สัญญาณในฐานข้อมูล (SEC-D.. เดารหัส, ดึงข้อมูลสมาชิกผิดปกติ),
  ความเสี่ยงที่ยอมรับไว้ (SEC-U01 OTP บนจอ, SEC-B02 passphrase ที่เดียว, SEC-N02 โดเมนเก่า; ฝั่งเครื่อง SEC-H07 ปิด Windows Update
  เพราะ RDP Wrapper — ตั้งใน ps1 ด้วย `$script:Accept`) ทบทวนทุก 180 วัน
- เครื่อง REMOT: `deploy/onprem/ops/security-scan.ps1` (task `EasyLoan-SecurityScan` ทุกวัน 09:00) → `deploy/onprem/security/host-scan.json`
  (mount เข้า api ที่ `/security`, ไม่เก็บใน git): สำรองข้อมูล, Docker ports, ไฟล์ลับใน git, Defender/Firewall/Windows Update/RDP,
  govulncheck + npm audit, security headers, swagger. พบข้อวิกฤต/สูงใหม่ → LINE ถึง `ALERT_LINE_TO`
- เกณฑ์: วิกฤต 24 ชม. · สูง 7 วัน · กลาง 30 วัน · ต่ำ 90 วัน (นับจากวันที่พบครั้งแรก — ตาราง `security_findings`)
- ดำเนินการ: แต่ละข้อมีคำสั่ง PowerShell ให้คัดลอกไปรัน หรือคัดลอก `SEC-xxx ok` ไปสั่ง Claude (ดู `../CLAUDE.md`)
- เพิ่มข้อตรวจใหม่: ใน Go ถ้าดูได้จาก API/DB, ใน ps1 ถ้าต้องดูเครื่อง — รหัสห้ามซ้ำ

## 9. Checklist ทุกครั้งที่ build/deploy

- [ ] commit + push branch `v7` ของ repo ที่แก้
- [ ] backend: `docker compose up -d --build api` + เช็ก `/health` และ log
- [ ] frontend: `npx vite build` + เปิดเว็บจริง (มือถือ/แอป LINE สำหรับ user)
- [ ] แก้ worker: `npx wrangler deploy` ใน `deploy/onprem/cloudflare` แล้วเปิด admin./user. ว่ายังปกติ
