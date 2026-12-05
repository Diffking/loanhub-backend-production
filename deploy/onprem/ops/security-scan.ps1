# ============================================================
# EasyLoan — สแกนความปลอดภัยของเครื่อง REMOT (ส่วนที่ API ใน container มองไม่เห็น)
#
# ผล → deploy\onprem\security\host-scan.json  (mount เข้า easyloan-api ที่ /security)
#      แสดงในเว็บเจ้าหน้าที่ เมนู "ตรวจความปลอดภัย" รวมกับผลที่ API ตรวจเอง
# รันโดย Task Scheduler "EasyLoan-SecurityScan" ทุกวัน 09:00 (StartWhenAvailable)
# พบข้อ "วิกฤต/สูง" ใหม่ที่ไม่ผ่าน → แจ้ง LINE ผู้ดูแล (ALERT_LINE_TO) ผ่าน easyloan-ops
#
# รันมือ:  powershell -ExecutionPolicy Bypass -File D:\File_Docker\EasyLoan\backend-vps\deploy\onprem\ops\security-scan.ps1
# รหัสข้อ (SEC-xxx) ต้องไม่ซ้ำกับที่ API ตรวจ (A/D/U/B02/N02/S00 อยู่ใน security_service.go)
# ============================================================
param(
  [string]$Root      = "D:\File_Docker\EasyLoan",
  [string]$OutFile   = "D:\File_Docker\EasyLoan\backend-vps\deploy\onprem\security\host-scan.json",
  [string]$DriveDir  = "G:\My Drive\EasyLoan-backup\db-daily",
  [switch]$NoAlert
)
$ErrorActionPreference = "Continue"
$OutputEncoding = New-Object System.Text.UTF8Encoding $false
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false

$backend  = Join-Path $Root "backend-vps"
$onprem   = Join-Path $backend "deploy\onprem"
$backupDir = Join-Path $Root "Backup\db-daily"
$compose  = Join-Path $onprem "docker-compose.yml"
$checks   = New-Object System.Collections.ArrayList

function Add-Check {
  param($Code, $Title, $System, $Severity, $Status, $Detail, $Fix, $PowerShell = "")
  $c = [ordered]@{
    code = $Code; title = $Title; system = $System; severity = $Severity; status = $Status
    detail = "$Detail"; fix = $Fix; powershell = $PowerShell
  }
  # ความเสี่ยงที่ผู้ดูแลยอมรับไว้ (ตั้ง $script:Accept ก่อนเรียก) — ทบทวนทุก 180 วัน; เลยรอบ = กลับมาเป็น warn
  if ($script:Accept -and $Status -eq "fail") {
    $review = (Get-Date $script:Accept.Decided).AddDays(180)
    $c.decision = $script:Accept.Decision
    $c.due_at = $review.ToString("yyyy-MM-ddT00:00:00zzz")
    if ((Get-Date) -gt $review) {
      $c.status = "warn"; $c.overdue = $true
      $c.detail += " — ถึงรอบทบทวนการยอมรับความเสี่ยงแล้ว"
    } else { $c.status = "accepted" }
  }
  $script:Accept = $null
  [void]$checks.Add($c)
  $Status = $c.status
  Write-Output ("[{0,-8}] {1} {2} — {3}" -f $Status, $Code, $Title, $Detail)
}

function Get-AgeText($t) {
  $h = ((Get-Date) - $t).TotalHours
  if ($h -lt 48) { return "{0:N0} ชม.ก่อน" -f $h }
  return "{0:N0} วันก่อน" -f ($h / 24)
}

# ---------- สำรองข้อมูล ----------
try {
  $latest = Get-ChildItem $backupDir -Filter "*.sql.gz.enc" -ErrorAction Stop | Sort-Object LastWriteTime -Descending | Select-Object -First 1
  if (-not $latest) { throw "ไม่พบไฟล์สำรองใน $backupDir" }
  $age = ((Get-Date) - $latest.LastWriteTime).TotalHours
  $st = if ($age -le 50 -and $latest.Length -gt 100KB) { "pass" } else { "fail" }
  Add-Check "SEC-B01" "สำรองฐานข้อมูลรายวันทำงาน (เข้ารหัส)" "backup" "high" $st `
    ("ล่าสุด {0} ({1}, {2:N0} KB)" -f $latest.Name, (Get-AgeText $latest.LastWriteTime), ($latest.Length / 1KB)) `
    "ตรวจ container easyloan-ops (สำรอง 22:30) และพื้นที่ดิสก์ — รันสำรองมือได้ด้วยคำสั่งด้านล่าง" `
    "docker exec easyloan-ops bash /scripts/db-backup.sh; Get-ChildItem $backupDir | Sort-Object LastWriteTime -Descending | Select-Object -First 3"
} catch {
  Add-Check "SEC-B01" "สำรองฐานข้อมูลรายวันทำงาน (เข้ารหัส)" "backup" "high" "fail" $_.Exception.Message `
    "ตรวจ container easyloan-ops และโฟลเดอร์ Backup" "docker logs --tail=50 easyloan-ops"
}

try {
  if (-not (Test-Path (Split-Path $DriveDir -Qualifier))) { throw "ไม่พบไดรฟ์ G: — Google Drive for Desktop ไม่ได้ทำงาน/หลุด login" }
  $off = Get-ChildItem $DriveDir -Filter "*.sql.gz.enc" -ErrorAction Stop | Sort-Object LastWriteTime -Descending | Select-Object -First 1
  if (-not $off) { throw "ไม่มีไฟล์ใน $DriveDir" }
  $age = ((Get-Date) - $off.LastWriteTime).TotalHours
  $st = if ($age -le 50) { "pass" } else { "fail" }
  Add-Check "SEC-B03" "สำเนาไฟล์สำรองขึ้น Google Drive (นอกเครื่อง)" "backup" "medium" $st `
    ("ล่าสุด {0} ({1})" -f $off.Name, (Get-AgeText $off.LastWriteTime)) `
    "เปิด Google Drive for Desktop ให้ login อยู่ แล้วรันส่งสำเนามือ" `
    "powershell -ExecutionPolicy Bypass -File $onprem\ops\offsite-copy.ps1"
} catch {
  Add-Check "SEC-B03" "สำเนาไฟล์สำรองขึ้น Google Drive (นอกเครื่อง)" "backup" "medium" "fail" $_.Exception.Message `
    "เปิด Google Drive for Desktop ให้ login อยู่ แล้วรันส่งสำเนามือ" "powershell -ExecutionPolicy Bypass -File $onprem\ops\offsite-copy.ps1"
}

$taskProblems = @()
foreach ($tn in @("EasyLoan-OffsiteBackup", "EasyLoan-SecurityScan")) {
  $t = Get-ScheduledTask -TaskName $tn -ErrorAction SilentlyContinue
  if (-not $t) { $taskProblems += "$tn ไม่มี"; continue }
  if ($t.State -eq "Disabled") { $taskProblems += "$tn ถูกปิด"; continue }
  $i = Get-ScheduledTaskInfo -TaskName $tn
  if ($i.LastRunTime -gt (Get-Date "2000-01-01") -and $i.LastTaskResult -notin 0, 267009, 267011) {
    $taskProblems += ("{0} รันล่าสุดผิดพลาด (0x{1:X})" -f $tn, $i.LastTaskResult)
  }
}
Add-Check "SEC-B04" "งานตั้งเวลาของ EasyLoan บนเครื่องครบ" "server" "medium" $(if ($taskProblems) { "fail" } else { "pass" }) `
  $(if ($taskProblems) { $taskProblems -join "; " } else { "EasyLoan-OffsiteBackup, EasyLoan-SecurityScan ปกติ" }) `
  "ลงทะเบียน/เปิดงานใน Task Scheduler ตาม deploy\onprem\README.md (6.1b, 6.5)" `
  "Get-ScheduledTask -TaskName 'EasyLoan-*' | Get-ScheduledTaskInfo | Format-Table TaskName, LastRunTime, LastTaskResult, NextRunTime"

# ---------- Docker ----------
$ps = docker ps --filter "label=com.docker.compose.project=easyloan" --format "{{.Names}}|{{.Ports}}" 2>$null
$exposed = @($ps | Where-Object { $_ -match "0\.0\.0\.0:|\[::\]:|:::" })
Add-Check "SEC-H01" "พอร์ตของระบบไม่เปิดออกนอกเครื่อง (เข้าทาง Cloudflare Tunnel เท่านั้น)" "server" "critical" `
  $(if ($exposed) { "fail" } else { "pass" }) `
  $(if ($exposed) { "เปิดออกทุก IP: " + ($exposed -join "; ") } else { "ทุกพอร์ตผูกกับ 127.0.0.1" }) `
  "แก้ ports ใน docker-compose.yml ให้ขึ้นต้นด้วย 127.0.0.1: แล้ว docker compose up -d" `
  "docker ps --filter label=com.docker.compose.project=easyloan --format 'table {{.Names}}\t{{.Ports}}'"

$names = @($ps | ForEach-Object { ($_ -split "\|")[0] })
$expect = "easyloan-mysql", "easyloan-api", "easyloan-web", "easyloan-ops", "easyloan-cloudflared"
$missing = @($expect | Where-Object { $_ -notin $names })
Add-Check "SEC-H02" "container ของระบบทำงานครบ (รวมตัวเฝ้าระวัง/สำรอง)" "server" "high" `
  $(if ($missing) { "fail" } else { "pass" }) `
  $(if ($missing) { "ไม่ทำงาน: " + ($missing -join ", ") } else { "ครบ 5 ตัว" }) `
  "สั่งเปิดชุด easyloan (ห้ามใช้ down -v)" `
  "docker compose -f $compose up -d; docker compose -f $compose ps"

# ---------- ไฟล์ลับไม่หลุดเข้า git ----------
$leaks = @()
foreach ($repo in @($backend, (Join-Path $Root "frontend_admin"), (Join-Path $Root "frontend-user"))) {
  $files = git -C $repo ls-files 2>$null | Where-Object { $_ -match "(^|/)(\.env|api\.env|.*\.pem|.*\.key|cert\.pem)$" -and $_ -notmatch "\.example$" }
  foreach ($f in $files) { $leaks += "$(Split-Path $repo -Leaf)/$f" }
}
Add-Check "SEC-H03" "ไฟล์รหัสลับ (.env / api.env / กุญแจ) ไม่ถูกเก็บใน git" "server" "critical" `
  $(if ($leaks) { "fail" } else { "pass" }) `
  $(if ($leaks) { "อยู่ใน git: " + ($leaks -join ", ") } else { "ไม่พบไฟล์ลับใน git ทั้ง 3 repo" }) `
  "git rm --cached ไฟล์นั้น + เพิ่มใน .gitignore + เปลี่ยนรหัสลับทุกตัวในไฟล์ (ถือว่าหลุดแล้ว เพราะอยู่บน GitHub)" `
  "foreach (`$r in 'backend-vps','frontend_admin','frontend-user') { git -C $Root\`$r ls-files | Select-String -Pattern '\.env$|\.pem$|\.key$' }"

$dirty = @(git -C $backend status --porcelain 2>$null | Where-Object { $_ -notmatch "^\?\?" })
# เครื่องนี้ push ผ่าน HTTPS+gh (ไม่มี SSH key) → ref origin/v7 ในเครื่องไม่อัปเดต จึงถาม GitHub ตรง
$remoteSha = gh api repos/Diffking/loanhub-backend-production/branches/v7 --jq .commit.sha 2>$null
$headSha = git -C $backend rev-parse HEAD 2>$null
$unpushed = $remoteSha -and ($remoteSha -ne $headSha)
$h04 = @()
if ($dirty) { $h04 += "แก้ค้างยังไม่ commit $($dirty.Count) ไฟล์" }
if ($unpushed) { $h04 += "commit ล่าสุดยังไม่ push ขึ้น GitHub" }
if (-not $remoteSha) { $h04 += "(ตรวจ GitHub ไม่ได้ — gh ไม่ได้ login?)" }
Add-Check "SEC-H04" "โค้ด backend ที่รันจริงตรงกับ git (ไม่มีแก้ค้าง)" "api" "low" `
  $(if ($dirty -or $unpushed) { "warn" } else { "pass" }) `
  $(if ($h04) { $h04 -join ", " } else { "สะอาด และ push แล้ว" }) `
  "commit + push branch v7 ของ backend-vps" "git -C $backend status --short; git -C $backend log --oneline -3"

# ---------- Windows ----------
try {
  $mp = Get-MpComputerStatus -ErrorAction Stop
  $ok = $mp.RealTimeProtectionEnabled -and $mp.AntivirusSignatureAge -le 7
  Add-Check "SEC-H05" "Windows Defender เปิดและฐานข้อมูลไวรัสเป็นปัจจุบัน" "server" "high" $(if ($ok) { "pass" } else { "fail" }) `
    ("ป้องกันแบบ real-time: {0}, signature อายุ {1} วัน" -f $mp.RealTimeProtectionEnabled, $mp.AntivirusSignatureAge) `
    "เปิด real-time protection และอัปเดต signature" "Update-MpSignature; Get-MpComputerStatus | Select-Object RealTimeProtectionEnabled, AntivirusSignatureAge"
} catch {
  Add-Check "SEC-H05" "Windows Defender เปิดและฐานข้อมูลไวรัสเป็นปัจจุบัน" "server" "high" "warn" "อ่านสถานะ Defender ไม่ได้ (ใช้โปรแกรมป้องกันไวรัสตัวอื่น?)" `
    "ตรวจว่ามีโปรแกรมป้องกันไวรัสที่ทำงานอยู่" "Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntivirusProduct | Select-Object displayName, productState"
}

$fw = @(Get-NetFirewallProfile -ErrorAction SilentlyContinue | Where-Object { -not $_.Enabled } | ForEach-Object { $_.Name })
Add-Check "SEC-H06" "Windows Firewall เปิดทุกโปรไฟล์" "server" "high" $(if ($fw) { "fail" } else { "pass" }) `
  $(if ($fw) { "ปิดอยู่: " + ($fw -join ", ") } else { "Domain / Private / Public เปิดครบ" }) `
  "เปิด firewall ทุกโปรไฟล์ (ต้องรัน PowerShell แบบ Administrator)" "Set-NetFirewallProfile -All -Enabled True"

$hf = Get-HotFix -ErrorAction SilentlyContinue | Where-Object { $_.InstalledOn } | Sort-Object InstalledOn -Descending | Select-Object -First 1
if ($hf) {
  $days = ((Get-Date) - $hf.InstalledOn).Days
  $os = (Get-CimInstance Win32_OperatingSystem).Caption
  # Windows 10 หมดอายุการสนับสนุน 2025-10-14 — ถ้าอัปเดตค้างหลังวันนั้น = ไม่ได้ลง ESU → ไม่มีแพตช์ความปลอดภัยอีก
  $win10Eol = $os -match "Windows 10" -and $days -gt 60 -and (Get-Date) -gt (Get-Date "2025-10-14")
  $detail = "{0} — อัปเดตล่าสุด {1} ({2:yyyy-MM-dd}, {3} วันก่อน)" -f $os, $hf.HotFixID, $hf.InstalledOn, $days
  $fix = "เปิด Settings → Windows Update → Check for updates (ทำช่วงเย็นวันศุกร์ เพราะอาจต้องรีสตาร์ต — เครื่องนี้รัน Officer ด้วย)"
  if ($win10Eol) {
    $detail += " — Windows 10 หมดการสนับสนุนแล้ว (14 ต.ค. 2568) ไม่มีแพตช์ความปลอดภัยใหม่"
    $fix = "ถ้าจะอัปเดต: เย็นวันศุกร์ เปิด Windows Update ชั่วคราว (ESU) → อัปเดต → แก้ rdpwrap.ini ให้ตรง termsrv.dll รุ่นใหม่ → ตรวจด้วย RDPConf.exe + ให้ pc1/pc2 ลองเข้า → ปิด Windows Update กลับ (ไม่อัปเกรด Windows 11)"
  }
  # ผู้ดูแลยอมรับความเสี่ยง 2026-12-05: ปิด Windows Update ไว้โดยตั้งใจ เพราะอัปเดตทำให้ RDP Wrapper (ผู้ใช้หลายคนพร้อมกัน) ใช้ไม่ได้
  # ทดสอบขั้นตอนอัปเดตกับโปรเจกต์/เครื่องอื่นก่อน — ถ้าเลิกยอมรับ ให้ลบบรรทัด $script:Accept นี้
  $script:Accept = @{
    Decided  = "2026-12-05"
    Decision = "ผู้ดูแลตัดสินใจ 2026-12-05: ไม่อัปเกรด Windows 11 และคงการปิด Windows Update ไว้ เพราะการอัปเดตทำให้ RDP Wrapper (pc1/pc2/car ใช้งานพร้อมกัน) ใช้ไม่ได้ — ชดเชยด้วย Defender อัปเดตทุกวัน, Firewall, ไม่เปิดพอร์ตออกนอกเครื่อง (Cloudflare Tunnel), RDP บังคับ NLA; ผู้ดูแลจะทดสอบขั้นตอนอัปเดตกับโปรเจกต์อื่นก่อน"
  }
  Add-Check "SEC-H07" "Windows ได้รับอัปเดตความปลอดภัยสม่ำเสมอ" "server" $(if ($win10Eol) { "high" } else { "medium" }) `
    $(if ($days -le 60) { "pass" } else { "fail" }) $detail $fix "start ms-settings:windowsupdate"
}

$rdpOn = (Get-ItemProperty "HKLM:\System\CurrentControlSet\Control\Terminal Server" -ErrorAction SilentlyContinue).fDenyTSConnections -eq 0
if ($rdpOn) {
  $nla = (Get-ItemProperty "HKLM:\System\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp" -ErrorAction SilentlyContinue).UserAuthentication -eq 1
  Add-Check "SEC-H08" "Remote Desktop บังคับยืนยันตัวตนก่อนเชื่อมต่อ (NLA)" "server" "medium" $(if ($nla) { "pass" } else { "fail" }) `
    $(if ($nla) { "เปิด RDP พร้อม NLA" } else { "เปิด RDP แต่ไม่บังคับ NLA" }) `
    "เปิด NLA: System Properties → Remote → Allow connections only with Network Level Authentication" `
    "Get-ItemProperty 'HKLM:\System\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp' | Select-Object UserAuthentication"
} else {
  Add-Check "SEC-H08" "Remote Desktop บังคับยืนยันตัวตนก่อนเชื่อมต่อ (NLA)" "server" "medium" "pass" "ปิด Remote Desktop อยู่" "" ""
}

# ---------- ช่องโหว่ไลบรารี ----------
$gv = Join-Path $env:USERPROFILE "go\bin\govulncheck.exe"
if (Test-Path $gv) {
  Push-Location $backend
  $out = (& $gv ./cmd/... ./internal/... 2>&1 | Out-String)
  Pop-Location
  $mods = @([regex]::Matches($out, "Found in: (\S+)") | ForEach-Object { $_.Groups[1].Value } | Select-Object -Unique)
  $fixed = @([regex]::Matches($out, "Fixed in: (\S+)") | ForEach-Object { $_.Groups[1].Value } | Select-Object -Unique)
  if ($out -match "affected by (\d+) vulnerabilit" -and [int]$Matches[1] -gt 0) {
    Add-Check "SEC-V01" "ไลบรารีของ backend ไม่มีช่องโหว่ที่โค้ดเรียกใช้" "api" "high" "fail" `
      ("พบ {0} ช่องโหว่ที่โค้ดเรียกใช้จริง — รุ่นที่มีปัญหา: {1} → แก้แล้วในรุ่น: {2}" -f $Matches[1], ($mods -join ", "), ($fixed -join ", ")) `
      "อัปเดต go.mod เป็นรุ่นที่แก้แล้ว (go get <module>@<รุ่น>, go mod tidy) → build/test → deploy api" `
      "cd $backend; & `$env:USERPROFILE\go\bin\govulncheck.exe ./cmd/... ./internal/..."
  } elseif ($out -match "No vulnerabilities found") {
    Add-Check "SEC-V01" "ไลบรารีของ backend ไม่มีช่องโหว่ที่โค้ดเรียกใช้" "api" "high" "pass" "govulncheck ไม่พบช่องโหว่" "" ""
  } else {
    Add-Check "SEC-V01" "ไลบรารีของ backend ไม่มีช่องโหว่ที่โค้ดเรียกใช้" "api" "high" "warn" "govulncheck รันไม่สำเร็จ (ไม่มีอินเทอร์เน็ต?)" "รันมือเพื่อดูข้อผิดพลาด" "cd $backend; & `$env:USERPROFILE\go\bin\govulncheck.exe ./cmd/... ./internal/..."
  }
} else {
  Add-Check "SEC-V01" "ไลบรารีของ backend ไม่มีช่องโหว่ที่โค้ดเรียกใช้" "api" "high" "warn" "ยังไม่ได้ติดตั้ง govulncheck" "ติดตั้งเครื่องมือตรวจ" "go install golang.org/x/vuln/cmd/govulncheck@latest"
}

foreach ($fe in @(@{ Code = "SEC-V02"; Dir = "frontend_admin"; System = "admin_web"; Name = "เว็บเจ้าหน้าที่" },
                  @{ Code = "SEC-V03"; Dir = "frontend-user";  System = "user_web";  Name = "เว็บสมาชิก" })) {
  $dir = Join-Path $Root $fe.Dir
  $title = "ไลบรารีของ$($fe.Name)ไม่มีช่องโหว่ร้ายแรง"
  try {
    Push-Location $dir
    $json = (npm audit --omit=dev --json 2>$null | Out-String) | ConvertFrom-Json
    Pop-Location
    $v = $json.metadata.vulnerabilities
    $pkgs = @($json.vulnerabilities.PSObject.Properties | Where-Object { $_.Value.severity -in "high", "critical" } | ForEach-Object { $_.Name })
    $sev = if ($v.critical -gt 0) { "critical" } elseif ($v.high -gt 0) { "high" } else { "medium" }
    $st = if ($v.critical + $v.high -gt 0) { "fail" } elseif ($v.moderate -gt 0) { "warn" } else { "pass" }
    Add-Check $fe.Code $title $fe.System $sev $st `
      ("วิกฤต {0} / สูง {1} / กลาง {2}{3}" -f $v.critical, $v.high, $v.moderate, $(if ($pkgs) { " — แพ็กเกจ: " + ($pkgs -join ", ") } else { "" })) `
      "npm audit fix (ไม่ใช้ --force) → npx vite build → ทดสอบ login ผ่าน LINE" `
      "cd $dir; npm audit --omit=dev"
  } catch {
    Pop-Location -ErrorAction SilentlyContinue
    Add-Check $fe.Code $title $fe.System "high" "warn" "npm audit รันไม่สำเร็จ: $($_.Exception.Message)" "รันมือเพื่อดูข้อผิดพลาด" "cd $dir; npm audit --omit=dev"
  }
}

# ---------- ตรวจจากภายนอก (ผ่าน Cloudflare) ----------
$hdrProblems = @()
foreach ($site in "https://admin.easyloanspsc.org/", "https://user.easyloanspsc.org/") {
  try {
    $r = Invoke-WebRequest -Uri $site -UseBasicParsing -Method Head -TimeoutSec 20
    foreach ($h in "Strict-Transport-Security", "X-Content-Type-Options") {
      if (-not $r.Headers[$h]) { $hdrProblems += "$site ไม่มี $h" }
    }
    if (-not $r.Headers["X-Frame-Options"] -and -not ("$($r.Headers['Content-Security-Policy'])" -match "frame-ancestors")) {
      $hdrProblems += "$site ไม่กันการฝังหน้าใน iframe (clickjacking)"
    }
  } catch { $hdrProblems += "$site เปิดไม่ได้: $($_.Exception.Message)" }
}
Add-Check "SEC-N01" "เว็บส่ง security headers ครบ (HSTS, nosniff, กัน iframe)" "network" "medium" `
  $(if ($hdrProblems) { "fail" } else { "pass" }) `
  $(if ($hdrProblems) { $hdrProblems -join "; " } else { "admin./user. ครบทุกตัว" }) `
  "เพิ่ม add_header ใน deploy/onprem/nginx (spa.inc) แล้ว nginx -t && nginx -s reload หรือเปิด HSTS ใน Cloudflare (SSL/TLS → Edge Certificates)" `
  "curl.exe -sI https://admin.easyloanspsc.org/ | Select-String -Pattern 'strict-transport|x-frame|x-content-type|content-security'"

$swag = try { (Invoke-WebRequest -Uri "https://api.easyloanspsc.org/swagger/index.html" -UseBasicParsing -TimeoutSec 20).StatusCode } catch { [int]$_.Exception.Response.StatusCode }
Add-Check "SEC-N03" "เอกสาร API (Swagger) ไม่เปิดให้คนนอกเห็น" "network" "high" $(if ($swag -eq 200) { "fail" } else { "pass" }) `
  "https://api.easyloanspsc.org/swagger/ ตอบ $swag" "ตั้ง APP_MODE=prod (Swagger เปิดเฉพาะ dev)" `
  "curl.exe -s -o NUL -w '%{http_code}' https://api.easyloanspsc.org/swagger/index.html"

# ---------- เขียนผล + แจ้งเตือนข้อใหม่ ----------
$prevBad = @()
if (Test-Path $OutFile) {
  try {
    $prev = Get-Content $OutFile -Raw -Encoding UTF8 | ConvertFrom-Json
    $prevBad = @($prev.checks | Where-Object { $_.status -eq "fail" -and $_.severity -in "critical", "high" } | ForEach-Object { $_.code })
  } catch {}
}
New-Item -ItemType Directory -Force -Path (Split-Path $OutFile) | Out-Null
$doc = [ordered]@{ scanned_at = (Get-Date).ToString("yyyy-MM-ddTHH:mm:sszzz"); host = $env:COMPUTERNAME; checks = $checks }
[IO.File]::WriteAllText($OutFile, ($doc | ConvertTo-Json -Depth 5), (New-Object System.Text.UTF8Encoding $false))

$newBad = @($checks | Where-Object { $_.status -eq "fail" -and $_.severity -in "critical", "high" -and $_.code -notin $prevBad })
$fails = @($checks | Where-Object { $_.status -eq "fail" }).Count
Write-Output ("สแกนเสร็จ {0} ข้อ ไม่ผ่าน {1} ข้อ (วิกฤต/สูงที่พบใหม่ {2}) → {3}" -f $checks.Count, $fails, $newBad.Count, $OutFile)

if ($newBad -and -not $NoAlert) {
  $lines = $newBad | ForEach-Object { "• $($_.code) [$($_.severity)] $($_.title)" }
  $text = "🛡️ [EasyLoan] ตรวจความปลอดภัยพบปัญหาใหม่ ($(Get-Date -Format 'yyyy-MM-dd HH:mm'))`n" + ($lines -join "`n") + "`nดูรายละเอียด: https://admin.easyloanspsc.org/admin/security"
  $text | docker exec -i easyloan-ops bash -c '. /scripts/lib/line-notify.sh; line_notify "$(cat)"' | Out-Null
}
