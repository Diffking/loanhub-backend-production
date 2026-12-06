# EasyLoan on-prem — ย้ายจาก Hostinger มาเครื่อง REMOT (192.168.100.142)

เครื่อง: Windows 10 + Docker Desktop (WSL2) — มีระบบอื่นรันอยู่แล้ว (qgeniuscoop, fincoop, officer, chatbot, coopmeeting)
EasyLoan เป็นชุดแยกของตัวเอง: project `easyloan`, network `easyloan-net` (172.30.40.0/24), พอร์ต 8040–8041 (localhost เท่านั้น)

```
ผู้ใช้ ─► Cloudflare ─► Tunnel (easyloan-cloudflared) ─► easyloan-web (nginx :80)
                                                         ├ api.*   ─► easyloan-api (Go :3000) ─► easyloan-mysql (8.0)
                                                         ├ admin.* ─► frontend_admin/dist
                                                         └ user.*  ─► frontend-user/dist
```

| ไฟล์ | ใช้ทำอะไร | git |
|---|---|---|
| `docker-compose.yml` | ชุด container ทั้งหมด | ✅ |
| `nginx/easyloan.conf`, `nginx/spa.inc` | แยกเว็บตาม subdomain, cache, ส่ง IP จริงให้ API | ✅ |
| `.env.example` | แม่แบบตัวแปร compose | ✅ |
| `.env` | รหัส MySQL root/user, Tunnel token | ❌ ห้าม commit |
| `api.env` | ค่า backend (คัดจาก `Backup/2026-12-04/vps-config/backend.env`) | ❌ ห้าม commit |

---

## แผนงานเป็นเฟส (ทำทีละขั้น ✔ เมื่อเสร็จ)

### Phase 1 — เตรียมไฟล์ (ไม่กระทบระบบที่ใช้งานอยู่)
- [x] 1.1 backend: ให้ตั้ง IP ของ proxy ได้ผ่าน env `TRUSTED_PROXIES` (เดิม fix ไว้ 127.0.0.1)
- [x] 1.2 สร้าง `docker-compose.yml`, nginx config, `.env.example`
- [x] 1.3 commit + push ขึ้น branch `v7` (`9565997`, `7e7ebe7` — 2026-12-04)

### Phase 2 — ค่าตั้งและความลับ
- [x] 2.1 สร้าง `api.env` จาก backend.env สำรอง (ค่า DB host ถูกทับใน compose ให้แล้ว)
- [x] 2.2 สร้าง `.env` — สุ่ม `MYSQL_ROOT_PASSWORD`, ใส่ DB_USER/DB_PASS ให้ตรงกับ api.env

### Phase 3 — ฐานข้อมูล + API (ข้อมูลชุดทดสอบ จาก dump 2026-12-04)
- [x] 3.1 `docker compose up -d mysql` → รอ healthy
- [x] 3.2 ถอดรหัส dump แล้ว import (pipe ตรง ไม่เขียนไฟล์ .sql ทิ้งไว้)
- [x] 3.3 ตรวจ 22 ตาราง + นับแถวตารางหลัก
- [x] 3.4 `docker compose up -d --build api` → `curl http://127.0.0.1:8040/health`

### Phase 4 — หน้าเว็บ + Cloudflare Tunnel — โดเมน **easyloanspsc.org** (แทน loanspsc.com)
- [x] 4.1 โดเมน: `easyloanspsc.org` (DNS บน Cloudflare) — loanspsc.com ไม่ต่ออายุ (หมด 2027-01-15)
- [x] 4.2 frontend ตั้ง LIFF ID/ลิงก์ผ่าน env (admin `2f1f3b0`, user `e403864`) แล้ว build:
      `VITE_API_URL=https://api.easyloanspsc.org VITE_USER_SITE_URL=https://user.easyloanspsc.org [VITE_LIFF_ID=...] npx vite build`
      ⚠️ `dist/` ตอนนี้ชี้ API ใหม่ — ถ้าต้อง hotfix ขึ้น Hostinger ให้ build ใหม่แบบไม่ตั้งตัวแปร
- [x] 4.3 `docker compose up -d web` → ตรวจแล้ว: admin/user/api 200, โดเมนอื่น 404, index no-cache,
      assets immutable, asset ไม่มี = 404, IP จริงจาก CF-Connecting-IP, CORS โดเมนใหม่
- [x] 4.4 (ผู้ใช้) Cloudflare Zero Trust → สร้าง Tunnel `easyloan` → Public hostnames
      `api.` / `admin.` / `user.easyloanspsc.org` ทั้งหมดชี้ไป `http://easyloan-web:80` → ส่ง token มาใส่ `.env`
- [x] 4.5 `docker compose --profile tunnel up -d` — tunnel `easyloan` (53e93202…) 4 connections; ทดสอบภายนอกผ่านครบ 3 โดเมน (2026-12-05)
- [x] 4.6 `api.env`: `ALLOWED_ORIGINS`, `LINE_CALLBACK_URL` → โดเมนใหม่; `WEB_APP_URL=https://user.easyloanspsc.org`
      (ค่าเดียว — เดิมเป็นรายการคั่น `,` ทำให้ลิงก์ในการ์ดแจ้งนัดหมายเสีย)
- [x] 4.7 (ผู้ใช้) LINE Developers → channel LINE Login เดิม → เพิ่ม LIFF app ทดสอบ 2 ตัว
      (admin / user) Endpoint `https://admin.easyloanspsc.org` / `https://user.easyloanspsc.org`
      → build ใหม่ด้วย `VITE_LIFF_ID` (ไม่แตะ LIFF production) — ทดสอบ: admin `2008944641-BsAUUjge`, user `2008944602-ovZffDV8`
      (production: admin `2008944641-AEUHmSWl`, user `2008944602-9ZeFomU2` → ยังชี้ loanspsc.com)

### Phase 5 — ทดสอบจริง (ยังไม่ประกาศใช้)
- [x] 5.1 เว็บเจ้าหน้าที่: login (ADMIN), Dashboard, รายการคำขอ, พิมพ์เอกสาร, รายงาน, audit log — ผู้ใช้ยืนยัน 2026-12-05
- [x] 5.2 เว็บสมาชิก: login, เปิดจากแอป LINE บนมือถือ, โปรไฟล์, PDPA/consent — ผู้ใช้ยืนยัน 2026-12-05
- [x] 5.3 ตรวจ IP จริงใน audit log — `auth.liff_login` บันทึก IP สาธารณะ (IPv6) ไม่ใช่ 172.30.40.x; API ไม่มี 4xx/5xx

### Phase 6 — งานอัตโนมัติ (แทน crontab บน VPS)
container `easyloan-ops` (image mysql:8.0, `ops/ops-loop.sh`) — log: `docker logs easyloan-ops`
- [x] 6.1 สำรองฐานข้อมูลทุกวัน 22:30 (เดิม 02:00 — เครื่องปิด 23:00 คืน จ–พฤ) ด้วย `scripts/ops/db-backup.sh` ตัวเดิม (เข้ารหัส + ตรวจถอดรหัสได้ + เก็บ 14 ชุด
      + แจ้ง LINE เมื่อพลาด) → `EasyLoan/Backup/db-daily/` (เปลี่ยนได้ด้วย `BACKUP_HOST_DIR` ใน .env) — ทดสอบผ่าน 2026-12-05
- [x] 6.1b สำเนาออกนอกเครื่อง → Google Drive ของผู้ดูแล: `ops/offsite-copy.ps1` — task `EasyLoan-OffsiteBackup` ทุกวัน 22:45 (เก็บ 60 วัน, พลาดแจ้ง LINE) — ติดตั้ง Drive + ทดสอบจริงผ่าน 2026-12-05
- [x] 6.2 เช็กเว็บล่มทุก 5 นาที (`ops/uptime-check.sh`) → LINE ถึง `ALERT_LINE_TO` เฉพาะตอนสถานะเปลี่ยน;
      ถ้าภายนอกพังจะตรวจภายใน Docker ต่อเพื่อบอกว่าเป็นที่ Cloudflare หรือที่เครื่องนี้ — ทดสอบจำลองผ่าน
- [x] 6.2b ตัวเฝ้าจากภายนอก: cron ใน Worker `easyloan-maintenance` ทุก 5 นาที (รู้ตารางปิดเครื่อง ไม่แจ้งตอนกลางคืน; เลย ~08:30 ยังไม่เปิด = เตือน)
      secrets `LINE_TOKEN`, `ALERT_LINE_TO` ตั้งแล้ว 2026-12-05 (คำสั่งตั้งใหม่อยู่ใน `cloudflare/wrangler.toml`)
- [x] 6.4 หน้าประกาศปิดปรับปรุง: Worker `easyloan-maintenance` (`cloudflare/maintenance-worker.js` + `wrangler.toml`, deploy `npx wrangler deploy`)
      route เฉพาะ admin./user. (ไม่ครอบ api — ประหยัดโควตาฟรี 100k/วัน ที่ใช้ร่วมกับ officer) — ทดสอบหยุด tunnel ได้ 503 + หน้าประกาศ (2026-12-05)
- [x] 6.3 Docker Desktop AutoStart=True + Windows AutoAdminLogon=1 (ตรวจ 2026-12-05) — container ทุกตัว `restart: unless-stopped`
- [ ] 6.3b UPS (ผู้ใช้ตรวจฮาร์ดแวร์)
- [x] 6.5 สแกนความปลอดภัย: `ops/security-scan.ps1` → `security/host-scan.json` → หน้า admin "ตรวจความปลอดภัย"
      task `EasyLoan-SecurityScan` ทุกวัน 09:00 (ลงทะเบียน 2026-12-05) — ดู HOSTING.md ข้อ 8.1

หมายเหตุ: ไฟล์ `.sh` ต้องเป็น LF — `.gitattributes` บังคับไว้แล้ว (เครื่องนี้ `core.autocrlf=true`)

### Phase 7 — สลับใช้งานจริง (cutover) *นัดเวลานอกเวลาทำการ*
- [x] 7.1 หยุด API บน Hostinger VPS (2026-12-05 ~10:41; crontab เดิมสำรองที่ `/root/crontab.before-cutover-20261205`)
- [x] 7.2a ตั้ง `LINE_REMINDER_ENABLED=true` และ `MEMBER_MESSAGES_ENABLED=true` ใน .env แล้ว `docker compose up -d api`
- [x] 7.2 dump ฐานข้อมูลล่าสุดจาก VPS → import ทับที่นี่ (22 ตาราง จำนวนแถวตรงกันทุกตาราง)
- [x] 7.3 Flommast sync agent: `API_ENDPOINT` → `https://api.easyloanspsc.org/...` (coop-bifrost สร้างใหม่แล้ว)
      ⚠ ตอนนั้นลืมแก้ `ALLOWED_API_HOSTS` ใน `sync-agent/sync.py` ทำให้รอบ 5 ธ.ค. 16:30 ถูกระบบกันรั่วหยุด → แก้แล้ว 2026-12-06
      (sync-agent PR #11 · `docs/INCIDENT-2026-12-05-endpoint-blocked.md`) — **เปลี่ยนโดเมน API ต้องแก้ทั้ง .env และ allowlist
      แล้ว build image ใหม่ + ทดสอบ `DRY_RUN=true` ทันที**
- [x] 7.4 LINE: ลบ LIFF เก่า; LIFF production = admin `2008944641-BsAUUjge`, user `2008944602-ovZffDV8`;
      Callback URL = root ของโดเมนใหม่ (frontend บังคับ `redirectUri` = `origin/`); rich menu → `https://liff.line.me/2008944602-ovZffDV8`
- [x] 7.5 ทดสอบกับข้อมูลจริง: สมาชิก 07337 เข้าจาก rich menu บนมือถือ — เว็บสมาชิก 11:19 + เว็บเจ้าหน้าที่ (ADMIN) 11:20 ทุก request 200, ไม่มี 5xx

### Phase 8 — ปิดงาน
- [ ] 8.1 เฝ้าดู 1–2 สัปดาห์ (VPS เก็บไว้ก่อน หมดอายุ 2027-12-05)
- [x] 8.2 อัปเดต `HOSTING.md`, `CLAUDE.md` ของทั้ง 3 repo + root ให้ตรงระบบใหม่ (2026-12-05)
- [x] 8.3 ตัดสินใจแล้ว (2026-12-05): ไม่ต่อ Hostinger web hosting + โดเมน loanspsc.com (หมด 2027-01-15), VPS ปล่อยว่างถึง 2027-12-05

---

## คำสั่งที่ใช้บ่อย (รันในโฟลเดอร์นี้)

```bash
docker compose ps
docker compose logs -f api
docker compose up -d --build api      # หลังแก้โค้ด backend
docker compose restart web            # หลัง build frontend ใหม่ (dist ถูก mount ตรง)
docker compose down                   # ห้ามใส่ -v
```
