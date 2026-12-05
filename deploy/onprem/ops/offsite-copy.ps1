# ============================================================
# EasyLoan — ส่งสำเนาไฟล์สำรองฐานข้อมูลออกนอกเครื่อง (Google Drive for Desktop)
# รันโดย Windows Task Scheduler ทุกวัน 22:45 (หลัง easyloan-ops สำรองเสร็จ 22:30)
#
#   ต้นทาง : ไฟล์ *.sql.gz.enc ใน BACKUP_HOST_DIR (ค่าเริ่มต้น D:\File_Docker\EasyLoan\Backup\db-daily)
#   ปลายทาง: G:\My Drive\EasyLoan-backup\db-daily  (Google Drive อัปโหลดขึ้น cloud ให้เอง)
#   เก็บบน Drive 60 วัน (บนเครื่องเก็บ 14 ชุด)
#   ไฟล์เข้ารหัสอยู่แล้ว — ห้ามเก็บ BACKUP_PASSPHRASE ไว้ใน Drive
#
# พลาดเมื่อไหร่ แจ้ง LINE ผู้ดูแล (ALERT_LINE_TO) ผ่าน container easyloan-ops
#
# ทดสอบมือ:  powershell -ExecutionPolicy Bypass -File offsite-copy.ps1
# ============================================================
param(
  [string]$Source = "D:\File_Docker\EasyLoan\Backup\db-daily",
  [string]$Dest   = "G:\My Drive\EasyLoan-backup\db-daily",
  [int]$KeepDays  = 60
)
$ErrorActionPreference = "Stop"
$OutputEncoding = New-Object System.Text.UTF8Encoding $false   # ส่งภาษาไทยเข้า docker exec ให้ถูก
$log = Join-Path $Source "offsite-copy.log"

function Write-Log($msg) {
  $line = "{0} {1}" -f (Get-Date -Format "yyyy-MM-dd HH:mm:ss"), $msg
  Add-Content -Path $log -Value $line -Encoding UTF8
  Write-Output $line
}

function Send-Alert($msg) {
  # ส่งผ่านสคริปต์ LINE ตัวเดียวกับ ops (อ่าน token / ALERT_LINE_TO ใน container)
  $text = "🔴 [EasyLoan] ส่งไฟล์สำรองขึ้น Google Drive ไม่สำเร็จ ($(Get-Date -Format 'yyyy-MM-dd HH:mm'))`n$msg"
  $text | docker exec -i easyloan-ops bash -c '. /scripts/lib/line-notify.sh; line_notify "$(cat)"' | Out-Null
}

try {
  $driveRoot = Split-Path $Dest -Qualifier
  if (-not (Test-Path "$driveRoot\")) { throw "ไม่พบไดรฟ์ $driveRoot — Google Drive for Desktop ไม่ได้ทำงาน/ไม่ได้ login" }
  if (-not (Test-Path $Source)) { throw "ไม่พบโฟลเดอร์ต้นทาง $Source" }
  New-Item -ItemType Directory -Force -Path $Dest | Out-Null

  # ไฟล์ล่าสุดต้องไม่เก่ากว่า 26 ชม. (ถ้าเก่า = งานสำรอง 02:00 ไม่ได้ทำงาน)
  $latest = Get-ChildItem $Source -Filter *.sql.gz.enc | Sort-Object LastWriteTime -Descending | Select-Object -First 1
  if (-not $latest) { throw "ไม่มีไฟล์สำรองใน $Source" }
  if ($latest.LastWriteTime -lt (Get-Date).AddHours(-26)) { throw "ไฟล์สำรองล่าสุดเก่าเกิน 26 ชม. ($($latest.Name)) — ตรวจ docker logs easyloan-ops" }

  # copy เฉพาะไฟล์ใหม่/เปลี่ยน (ไม่ลบของบน Drive ตามเครื่อง)
  robocopy $Source $Dest *.sql.gz.enc /XO /R:2 /W:10 /NP /NJH /NJS | Out-Null
  if ($LASTEXITCODE -ge 8) { throw "robocopy ล้มเหลว (exit $LASTEXITCODE)" }

  $copied = Get-Item (Join-Path $Dest $latest.Name) -ErrorAction SilentlyContinue
  if (-not $copied -or $copied.Length -ne $latest.Length) { throw "ไฟล์บน Drive ไม่ครบ ($($latest.Name))" }

  $old = Get-ChildItem $Dest -Filter *.sql.gz.enc | Where-Object { $_.LastWriteTime -lt (Get-Date).AddDays(-$KeepDays) }
  $old | Remove-Item -Force
  $count = (Get-ChildItem $Dest -Filter *.sql.gz.enc).Count
  Write-Log "OK: $($latest.Name) ($([math]::Round($latest.Length/1KB)) KB) — บน Drive $count ไฟล์, ลบเก่า $($old.Count)"
  exit 0
}
catch {
  Write-Log "ERROR: $($_.Exception.Message)"
  try { Send-Alert $_.Exception.Message } catch {}
  exit 1
}
