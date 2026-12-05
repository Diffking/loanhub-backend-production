package services

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"spsc-loaneasy/internal/adapters/persistence/models"
	"spsc-loaneasy/internal/config"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ============================================================
// ตรวจความปลอดภัย (Security checks) — หน้า Admin /admin/security
//
// แหล่งผลตรวจ 2 ทาง:
//   1) API ตรวจเอง: ค่าตั้งของระบบ + ข้อมูลในฐานข้อมูล (สด ทุกครั้งที่เปิดหน้า)
//   2) เครื่อง REMOT: deploy/onprem/ops/security-scan.ps1 เขียน host-scan.json
//      (สำรองข้อมูล, Docker ports, Windows Defender/Firewall, ช่องโหว่ไลบรารี ฯลฯ)
//      mount เข้า container ที่ /security
//
// ทุกข้อมีรหัส SEC-xxx + ระบบที่เกี่ยวข้อง + ความรุนแรง → กำหนดแก้ตามเกณฑ์ (SecurityCriteria)
// ผู้ดูแลกดคัดลอกคำสั่ง PowerShell ไปรัน หรือคัดลอก "SEC-xxx ok" ไปสั่ง Claude ให้แก้แล้วรายงานผล
// ============================================================

// Finding statuses
const (
	SecFail     = "fail"     // ต้องแก้
	SecWarn     = "warn"     // ควรตรวจสอบ
	SecPass     = "pass"     // ผ่าน
	SecAccepted = "accepted" // ผู้ดูแลตัดสินใจยอมรับความเสี่ยง (มีวันทบทวน)
)

// SecurityLevel is one row of the urgency criteria table
type SecurityLevel struct {
	Severity string `json:"severity"`
	Label    string `json:"label"`
	Days     int    `json:"days"` // แก้ให้เสร็จภายในกี่วันนับจากวันที่พบ
	Deadline string `json:"deadline"`
	Meaning  string `json:"meaning"`
}

// SecurityCriteria — เกณฑ์ความเร่งด่วน (หน้าเว็บแสดงจากค่านี้ ให้ backend/หน้าเว็บตรงกันเสมอ)
var SecurityCriteria = []SecurityLevel{
	{"critical", "วิกฤต", 1, "ภายใน 24 ชั่วโมง", "ข้อมูลสมาชิกรั่วหรือระบบถูกยึดได้ทันที — หยุดงานอื่นแล้วแก้"},
	{"high", "สูง", 7, "ภายใน 7 วัน", "มีช่องให้โจมตีได้จริง หรือสำรองข้อมูลไม่ทำงาน"},
	{"medium", "กลาง", 30, "ภายใน 30 วัน", "ลดชั้นการป้องกัน แต่ต้องมีเงื่อนไขอื่นร่วมจึงจะเกิดความเสียหาย"},
	{"low", "ต่ำ", 90, "ภายใน 90 วัน / รอบปรับปรุงถัดไป", "แนวปฏิบัติที่ดี ทำเมื่อมีโอกาส"},
}

// AcceptedReviewDays — ความเสี่ยงที่ยอมรับไว้ ต้องทบทวนทุก 180 วัน
const AcceptedReviewDays = 180

// SecuritySystems — ระบบที่ผลตรวจสังกัด
var SecuritySystems = map[string]string{
	"api":       "API (backend)",
	"admin_web": "เว็บเจ้าหน้าที่",
	"user_web":  "เว็บสมาชิก",
	"database":  "ฐานข้อมูล",
	"server":    "เครื่อง REMOT",
	"network":   "Cloudflare / เครือข่าย",
	"backup":    "สำรองข้อมูล",
}

// SecurityCheck is one finding returned to the admin page
type SecurityCheck struct {
	Code       string     `json:"code"`
	Title      string     `json:"title"`
	System     string     `json:"system"`
	Severity   string     `json:"severity"`
	Status     string     `json:"status"`
	Detail     string     `json:"detail"`
	Fix        string     `json:"fix"`                  // วิธีแก้ (ภาษาคน) — Claude ใช้เป็นแนวทางเมื่อได้รับ "SEC-xxx ok"
	PowerShell string     `json:"powershell,omitempty"` // คำสั่งตรวจ/แก้ที่รันบน REMOT ได้เลย
	Source     string     `json:"source"`               // api | host
	FirstSeen  *time.Time `json:"first_seen,omitempty"`
	DueAt      *time.Time `json:"due_at,omitempty"`
	Overdue    bool       `json:"overdue"`
	Decision   string     `json:"decision,omitempty"` // เหตุผลที่ยอมรับความเสี่ยง
	Prompt     string     `json:"prompt"`             // ข้อความสั่ง Claude
}

// SecurityReport is the full payload of GET /admin/security-checks
type SecurityReport struct {
	GeneratedAt   time.Time         `json:"generated_at"`
	HostScannedAt *time.Time        `json:"host_scanned_at,omitempty"`
	Criteria      []SecurityLevel   `json:"criteria"`
	Systems       map[string]string `json:"systems"`
	Summary       map[string]int    `json:"summary"`
	Checks        []SecurityCheck   `json:"checks"`
}

// SecurityService runs the checks
type SecurityService struct {
	db           *gorm.DB
	cfg          *config.Config
	hostScanPath string
	mu           sync.Mutex
}

// NewSecurityService creates the service; host scan file from SECURITY_SCAN_FILE (default /security/host-scan.json)
func NewSecurityService(db *gorm.DB, cfg *config.Config) *SecurityService {
	p := strings.TrimSpace(os.Getenv("SECURITY_SCAN_FILE"))
	if p == "" {
		p = "/security/host-scan.json"
	}
	return &SecurityService{db: db, cfg: cfg, hostScanPath: p}
}

// Report runs every check, records first-seen dates and applies the urgency criteria
func (s *SecurityService) Report(ctx context.Context) (*SecurityReport, error) {
	now := time.Now()
	checks := s.configChecks()
	checks = append(checks, s.databaseChecks(ctx)...)
	checks = append(checks, acceptedRisks(now)...)

	hostChecks, scannedAt := s.hostChecks(now)
	checks = append(checks, hostChecks...)

	if err := s.track(ctx, checks, now); err != nil {
		return nil, err
	}

	sort.SliceStable(checks, func(i, j int) bool {
		a, b := checks[i], checks[j]
		if statusRank(a.Status) != statusRank(b.Status) {
			return statusRank(a.Status) < statusRank(b.Status)
		}
		if sevRank(a.Severity) != sevRank(b.Severity) {
			return sevRank(a.Severity) < sevRank(b.Severity)
		}
		return a.Code < b.Code
	})

	summary := map[string]int{"total": len(checks)}
	for _, c := range checks {
		summary[c.Status]++
		if c.Status == SecFail || c.Status == SecWarn {
			summary["open_"+c.Severity]++
			if c.Overdue {
				summary["overdue"]++
			}
		}
	}

	return &SecurityReport{
		GeneratedAt:   now,
		HostScannedAt: scannedAt,
		Criteria:      SecurityCriteria,
		Systems:       SecuritySystems,
		Summary:       summary,
		Checks:        checks,
	}, nil
}

// ------------------------------------------------------------
// 1) ค่าตั้งของ API
// ------------------------------------------------------------

func (s *SecurityService) configChecks() []SecurityCheck {
	cfg := s.cfg
	var out []SecurityCheck
	add := func(c SecurityCheck) { c.Source = "api"; out = append(out, c) }
	verify := `docker exec easyloan-api printenv | Select-String -Pattern '^(APP_MODE|PROD_COOKIE_SECURE|COOKIE_SAMESITE|ALLOWED_ORIGINS|TRUSTED_PROXIES|ACCESS_TOKEN_MINUTES|REFRESH_TOKEN_DAYS|AUDIT_LOG_RETENTION_DAYS)='`

	// SEC-A01 โหมด production
	st, d := SecPass, "APP_MODE=prod"
	if !cfg.IsProd() {
		st, d = SecFail, "APP_MODE="+cfg.AppMode+" — โหมด dev เปิด Swagger และ CORS กว้าง"
	}
	add(SecurityCheck{Code: "SEC-A01", Title: "API รันในโหมด production", System: "api", Severity: "critical", Status: st, Detail: d,
		Fix: "ตั้ง APP_MODE=prod ใน deploy/onprem/api.env แล้ว docker compose up -d api", PowerShell: verify})

	// SEC-A02 ความยาว JWT secret
	st, d = SecPass, "ยาวพอ (≥ 32 ตัวอักษร)"
	if len(cfg.JWT.Secret) < 32 || len(cfg.JWT.RefreshSecret) < 32 {
		st, d = SecFail, fmt.Sprintf("สั้นเกินไป (access %d / refresh %d ตัวอักษร) — เดาเพื่อปลอม token ADMIN ได้ง่ายขึ้น", len(cfg.JWT.Secret), len(cfg.JWT.RefreshSecret))
	}
	add(SecurityCheck{Code: "SEC-A02", Title: "รหัสลับสำหรับเซ็น token (JWT secret) ยาวพอ", System: "api", Severity: "high", Status: st, Detail: d,
		Fix: "สร้างค่าใหม่ 64 ตัวอักษรใส่ PROD_JWT_SECRET / PROD_JWT_REFRESH_SECRET ใน api.env แล้วรีสตาร์ต api (ทุกคนต้อง login ใหม่)"})

	// SEC-A03 cookie Secure
	st, d = SecPass, fmt.Sprintf("Secure=%v, SameSite=%s", cfg.Cookie.Secure, cfg.Cookie.SameSite)
	if !cfg.Cookie.Secure {
		st, d = SecFail, "cookie session ส่งผ่าน http ธรรมดาได้ (Secure=false)"
	}
	add(SecurityCheck{Code: "SEC-A03", Title: "Cookie session ส่งผ่าน HTTPS เท่านั้น", System: "api", Severity: "high", Status: st, Detail: d,
		Fix: "ตั้ง PROD_COOKIE_SECURE=true ใน api.env แล้วรีสตาร์ต api", PowerShell: verify})

	// SEC-A04 CORS
	origins := cfg.GetAllowedOrigins()
	st, d = SecPass, origins
	switch {
	case strings.Contains(origins, "*"):
		st, d = SecFail, "ALLOWED_ORIGINS มี * — เว็บใดก็เรียก API พร้อม cookie ได้"
	case strings.Contains(origins, "localhost") || strings.Contains(origins, "http://"):
		st, d = SecWarn, "มี origin ที่ไม่ใช่ https ของระบบจริง: "+origins
	case strings.Contains(origins, "loanspsc.com"):
		st, d = SecWarn, "ยังมีโดเมนเก่า loanspsc.com (เลิกใช้แล้ว): "+origins
	}
	add(SecurityCheck{Code: "SEC-A04", Title: "CORS อนุญาตเฉพาะเว็บของระบบ", System: "api", Severity: "medium", Status: st, Detail: d,
		Fix: "ALLOWED_ORIGINS ใน api.env ให้เหลือ https://admin.easyloanspsc.org,https://user.easyloanspsc.org", PowerShell: verify})

	// SEC-A05 TRUSTED_PROXIES
	tp := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	st, d = SecPass, tp
	if tp == "" || strings.Contains(tp, "0.0.0.0/0") {
		st, d = SecWarn, "ไม่ได้จำกัด proxy ที่เชื่อถือ — ปลอม IP เพื่อหลบ rate limit / audit log ได้"
	}
	add(SecurityCheck{Code: "SEC-A05", Title: "เชื่อ IP จริงเฉพาะจาก nginx ของระบบ", System: "api", Severity: "medium", Status: st, Detail: d,
		Fix: "TRUSTED_PROXIES=172.30.40.0/24 ใน docker-compose.yml (service api)", PowerShell: verify})

	// SEC-A06 SYNC_API_KEY
	k := cfg.Sync.APIKey
	st, d = SecPass, "ตั้งไว้แล้ว ยาวพอ"
	if k == "" {
		st, d = SecWarn, "ไม่ได้ตั้ง — sync สมาชิกอัตโนมัติจะใช้ไม่ได้ (ปลอดภัย แต่ข้อมูลไม่อัปเดต)"
	} else if len(k) < 32 {
		st, d = SecFail, fmt.Sprintf("สั้นเกินไป (%d ตัวอักษร) — เป็นกุญแจเขียนข้อมูลสมาชิกทั้งหมด", len(k))
	}
	add(SecurityCheck{Code: "SEC-A06", Title: "กุญแจ sync ข้อมูลสมาชิก (SYNC_API_KEY) แข็งแรง", System: "api", Severity: "high", Status: st, Detail: d,
		Fix: "สร้างค่าสุ่ม 64 ตัวอักษรใส่ทั้ง api.env และ sync-agent แล้วรีสตาร์ตทั้งสองฝั่ง"})

	// SEC-A07 อายุ session
	st, d = SecPass, fmt.Sprintf("access %d นาที / refresh %d วัน", cfg.JWT.AccessTokenMins, cfg.JWT.RefreshTokenDays)
	if cfg.JWT.AccessTokenMins > 60 || cfg.JWT.RefreshTokenDays > 14 {
		st = SecWarn
		d += " — นานเกินไป ถ้า token หลุดจะใช้ได้นาน"
	}
	add(SecurityCheck{Code: "SEC-A07", Title: "อายุ session สั้นตามมาตรฐาน", System: "api", Severity: "medium", Status: st, Detail: d,
		Fix: "ACCESS_TOKEN_MINUTES=15, REFRESH_TOKEN_DAYS=7 ใน api.env", PowerShell: verify})

	// SEC-A08 audit log
	ret, _ := strconv.Atoi(os.Getenv("AUDIT_LOG_RETENTION_DAYS"))
	if ret <= 0 {
		ret = DefaultAuditLogRetentionDays
	}
	st, d = SecPass, fmt.Sprintf("เก็บ %d วัน, ผู้มีสิทธิ์ดู %d คน", ret, len(cfg.AuditViewers))
	if ret < 90 {
		st, d = SecFail, fmt.Sprintf("เก็บแค่ %d วัน — พ.ร.บ.คอมพิวเตอร์ฯ ม.26 กำหนดอย่างน้อย 90 วัน", ret)
	} else if len(cfg.AuditViewers) == 0 {
		st, d = SecWarn, "ไม่มีผู้มีสิทธิ์ดูประวัติการเข้าถึง (AUDIT_VIEWER_MEMB_NOS ว่าง)"
	}
	add(SecurityCheck{Code: "SEC-A08", Title: "ประวัติการเข้าถึงข้อมูล (audit log) เก็บครบตามกฎหมาย", System: "api", Severity: "medium", Status: st, Detail: d,
		Fix: "AUDIT_LOG_RETENTION_DAYS ≥ 90 และ AUDIT_VIEWER_MEMB_NOS มีผู้ดูแลอย่างน้อย 1 คน", PowerShell: verify})

	return out
}

// ------------------------------------------------------------
// 2) ข้อมูลในฐานข้อมูล (สัญญาณการโจมตี / สิทธิ์เกิน)
// ------------------------------------------------------------

func (s *SecurityService) databaseChecks(ctx context.Context) []SecurityCheck {
	db := s.db.WithContext(ctx)
	var out []SecurityCheck
	add := func(c SecurityCheck) { c.Source = "api"; out = append(out, c) }
	since := time.Now().Add(-24 * time.Hour)
	auditPS := `docker exec easyloan-mysql sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" spsc_loaneasy -e "%s"'`

	// SEC-D01 จำนวนผู้ดูแลระบบ
	var admins []struct {
		MembNo   string
		Username string
	}
	db.Raw("SELECT memb_no, username FROM users WHERE role = 'ADMIN' AND is_active = 1 AND deleted_at IS NULL").Scan(&admins)
	names := make([]string, 0, len(admins))
	for _, a := range admins {
		names = append(names, a.MembNo)
	}
	st, d := SecPass, fmt.Sprintf("%d คน: %s", len(admins), strings.Join(names, ", "))
	if len(admins) == 0 {
		st, d = SecWarn, "ไม่มีผู้ดูแลระบบที่ใช้งานได้"
	} else if len(admins) > 3 {
		st = SecWarn
		d += " — มากกว่า 3 คน ตรวจว่าทุกคนยังจำเป็นต้องมีสิทธิ์สูงสุด"
	}
	add(SecurityCheck{Code: "SEC-D01", Title: "จำนวนผู้มีสิทธิ์ผู้ดูแลระบบ (ADMIN) เหมาะสม", System: "database", Severity: "medium", Status: st, Detail: d,
		Fix: "ลดสิทธิ์ผู้ที่ไม่จำเป็นเป็น OFFICER ที่หน้า จัดการผู้ใช้",
		PowerShell: fmt.Sprintf(auditPS, "SELECT memb_no, username, full_name, role FROM users WHERE role IN ('ADMIN','OFFICER') AND deleted_at IS NULL")})

	// SEC-D02 การเดารหัส / OTP / login ล้มเหลวจาก IP เดียว
	var brute []struct {
		IP string
		N  int
	}
	db.Raw(`SELECT ip, COUNT(*) AS n FROM audit_logs
	         WHERE created_at >= ? AND action LIKE 'auth.%' AND status_code IN (400,401,403,423,429)
	         GROUP BY ip HAVING n >= 20 ORDER BY n DESC LIMIT 5`, since).Scan(&brute)
	st, d = SecPass, "ไม่พบ IP ที่พยายามเข้าระบบผิดซ้ำ ๆ ใน 24 ชม."
	if len(brute) > 0 {
		parts := make([]string, 0, len(brute))
		for _, b := range brute {
			parts = append(parts, fmt.Sprintf("%s (%d ครั้ง)", b.IP, b.N))
		}
		st, d = SecFail, "พยายามเข้าระบบ/ขอ OTP ผิดซ้ำ ๆ ใน 24 ชม.: "+strings.Join(parts, ", ")
	}
	add(SecurityCheck{Code: "SEC-D02", Title: "ไม่มีการเดารหัส / ยิง OTP ซ้ำจาก IP เดียว", System: "api", Severity: "high", Status: st, Detail: d,
		Fix: "ดู audit log ของ IP นั้น ถ้าเป็นการโจมตีให้บล็อก IP ที่ Cloudflare (Security → WAF → IP Access Rules)",
		PowerShell: fmt.Sprintf(auditPS, "SELECT ip, action, status_code, COUNT(*) n FROM audit_logs WHERE created_at >= NOW() - INTERVAL 1 DAY AND action LIKE 'auth.%' AND status_code >= 400 GROUP BY ip, action, status_code ORDER BY n DESC LIMIT 20")})

	// SEC-D03 ดูข้อมูลสมาชิกจำนวนมากผิดปกติ (ดูดข้อมูล — PDPA)
	var heavy []struct {
		Username string
		N        int
	}
	db.Raw(`SELECT COALESCE(NULLIF(username,''), memb_no) AS username, COUNT(DISTINCT target_id) AS n FROM audit_logs
	         WHERE created_at >= ? AND action IN ('member.view','member.view_collateral','user.view','mortgage.view')
	         GROUP BY user_id, username, memb_no HAVING n >= 150 ORDER BY n DESC LIMIT 5`, since).Scan(&heavy)
	st, d = SecPass, "ไม่มีผู้ใช้คนใดเปิดดูข้อมูลสมาชิกเกิน 150 รายใน 24 ชม."
	if len(heavy) > 0 {
		parts := make([]string, 0, len(heavy))
		for _, h := range heavy {
			parts = append(parts, fmt.Sprintf("%s (%d ราย)", h.Username, h.N))
		}
		st, d = SecFail, "เปิดดูข้อมูลสมาชิกจำนวนมากผิดปกติ: "+strings.Join(parts, ", ")
	}
	add(SecurityCheck{Code: "SEC-D03", Title: "ไม่มีการดึงข้อมูลสมาชิกจำนวนมากผิดปกติ (PDPA)", System: "database", Severity: "critical", Status: st, Detail: d,
		Fix: "สอบถามผู้ใช้คนนั้น ถ้าไม่ได้ทำเอง: ระงับบัญชีที่หน้า จัดการผู้ใช้ + เปลี่ยนรหัส + ตรวจ audit log ย้อนหลัง (อาจต้องแจ้งเหตุตาม PDPA ภายใน 72 ชม.)",
		PowerShell: fmt.Sprintf(auditPS, "SELECT username, memb_no, action, COUNT(DISTINCT target_id) n FROM audit_logs WHERE created_at >= NOW() - INTERVAL 1 DAY AND action IN ('member.view','member.view_collateral','user.view','mortgage.view') GROUP BY username, memb_no, action ORDER BY n DESC LIMIT 20")})

	// SEC-D04 audit log ยังบันทึกอยู่
	var recent int64
	db.Model(&models.AuditLog{}).Where("created_at >= ?", time.Now().AddDate(0, 0, -7)).Count(&recent)
	st, d = SecPass, fmt.Sprintf("บันทึก %d รายการใน 7 วัน", recent)
	if recent == 0 {
		st, d = SecFail, "ไม่มีบันทึกเลยใน 7 วัน — audit log อาจหยุดทำงาน"
	}
	add(SecurityCheck{Code: "SEC-D04", Title: "ระบบบันทึกการเข้าถึงข้อมูลทำงานอยู่", System: "api", Severity: "high", Status: st, Detail: d,
		Fix: "ตรวจ log ของ api ว่าเขียน audit_logs ไม่ได้เพราะอะไร",
		PowerShell: `docker compose -f D:\File_Docker\EasyLoan\backend-vps\deploy\onprem\docker-compose.yml logs --tail=100 api | Select-String -Pattern 'audit'`})

	// SEC-D05 refresh token ที่หมดอายุค้างในฐานข้อมูล
	var stale int64
	db.Model(&models.RefreshToken{}).Where("expires_at < ? OR revoked_at IS NOT NULL", time.Now()).Count(&stale)
	st, d = SecPass, fmt.Sprintf("ค้าง %d แถว", stale)
	if stale > 5000 {
		st, d = SecWarn, fmt.Sprintf("refresh token ที่หมดอายุ/ยกเลิกแล้วค้าง %d แถว — ควรลบทิ้งเป็นระยะ", stale)
	}
	add(SecurityCheck{Code: "SEC-D05", Title: "ลบ session ที่หมดอายุแล้วออกจากฐานข้อมูล", System: "database", Severity: "low", Status: st, Detail: d,
		Fix: "เพิ่มงาน cron ลบ refresh_tokens ที่หมดอายุเกิน 30 วัน",
		PowerShell: fmt.Sprintf(auditPS, "DELETE FROM refresh_tokens WHERE expires_at < NOW() - INTERVAL 30 DAY OR revoked_at < NOW() - INTERVAL 30 DAY")})

	return out
}

// ------------------------------------------------------------
// 3) ความเสี่ยงที่ผู้ดูแลตัดสินใจยอมรับไว้ (มีรอบทบทวน)
// ------------------------------------------------------------

func acceptedRisks(now time.Time) []SecurityCheck {
	day := func(s string) time.Time {
		t, _ := time.ParseInLocation("2006-01-02", s, now.Location())
		return t
	}
	list := []struct {
		c       SecurityCheck
		decided time.Time
		until   time.Time // หลังวันนี้ความเสี่ยงหมดไปเอง (zero = ไม่มี)
	}{
		{SecurityCheck{Code: "SEC-U01", Title: "รหัส OTP ลงทะเบียนแสดงบนหน้าจอ (ไม่ส่ง SMS)", System: "user_web", Severity: "high",
			Detail:   "คนที่รู้เลขสมาชิก + เบอร์ + เลขท้ายบัตร 4 หลัก ผูก LINE แทนเจ้าของได้",
			Decision: "ผู้ดูแลตัดสินใจคงไว้ 2026-09-22 (ต้นทุน SMS) — มี rate limit + ล็อก 30 นาทีเมื่อกรอกผิด 5 ครั้งช่วยลดความเสี่ยง",
			Fix:      "ถ้าจะแก้: เปิด SMS (SMSMKT) แล้วเลิกส่ง otp_code ใน response ของ /auth/liff/otp/request"},
			day("2026-09-22"), time.Time{}},
		{SecurityCheck{Code: "SEC-B02", Title: "รหัสถอดไฟล์สำรอง (BACKUP_PASSPHRASE) มีที่เดียวบน REMOT", System: "backup", Severity: "medium",
			Detail:   "ถ้าดิสก์ REMOT เสียทั้งลูก ไฟล์สำรองบน Google Drive จะถอดรหัสไม่ได้",
			Decision: "ผู้ดูแลตัดสินใจเก็บไว้ใน api.env บนเครื่องนี้เท่านั้น 2026-12-05",
			Fix:      "ถ้าจะแก้: จดรหัสเก็บใน password manager หรือกระดาษในตู้เซฟ (ห้ามเก็บใน Google Drive)"},
			day("2026-12-05"), time.Time{}},
		{SecurityCheck{Code: "SEC-N02", Title: "โดเมนเก่า loanspsc.com ยังเปิดเว็บรุ่นเก่าบน Hostinger", System: "network", Severity: "low",
			Detail:   "ผู้ที่กดลิงก์เก่าจะเห็นเว็บเก่าที่ใช้งานไม่ได้ จนกว่า Hostinger หมดอายุ 2027-01-15",
			Decision: "ผู้ดูแลตัดสินใจปล่อยให้หมดอายุเอง 2026-12-05",
			Fix:      "ถ้าจะแก้: ใส่ .htaccess redirect 301 ไปโดเมนใหม่ใน hPanel"},
			day("2026-12-05"), day("2027-01-16")},
	}
	out := make([]SecurityCheck, 0, len(list))
	for _, r := range list {
		c := r.c
		c.Source = "api"
		if !r.until.IsZero() && now.After(r.until) {
			c.Status = SecPass
			c.Detail = "หมดไปแล้ว (เลย " + r.until.Format("2006-01-02") + ")"
		} else {
			c.Status = SecAccepted
			review := r.decided.AddDate(0, 0, AcceptedReviewDays)
			c.DueAt = &review
			if now.After(review) {
				c.Status = SecWarn
				c.Overdue = true
				c.Detail += " — ถึงรอบทบทวนการยอมรับความเสี่ยงแล้ว"
			}
		}
		out = append(out, c)
	}
	return out
}

// ------------------------------------------------------------
// 4) ผลสแกนเครื่อง REMOT (security-scan.ps1 → host-scan.json)
// ------------------------------------------------------------

const scanCommand = `powershell -ExecutionPolicy Bypass -File D:\File_Docker\EasyLoan\backend-vps\deploy\onprem\ops\security-scan.ps1`

type hostScanFile struct {
	ScannedAt time.Time       `json:"scanned_at"`
	Checks    []SecurityCheck `json:"checks"`
}

func (s *SecurityService) hostChecks(now time.Time) ([]SecurityCheck, *time.Time) {
	stale := SecurityCheck{Code: "SEC-S00", Title: "ผลสแกนเครื่อง REMOT เป็นปัจจุบัน", System: "server", Severity: "medium", Source: "api",
		Fix: "รันสแกนใหม่ และตรวจ Task Scheduler งาน EasyLoan-SecurityScan", PowerShell: scanCommand}

	raw, err := os.ReadFile(s.hostScanPath)
	if err != nil {
		stale.Status, stale.Detail = SecWarn, "ยังไม่มีผลสแกนเครื่อง (ไม่พบ host-scan.json)"
		return []SecurityCheck{stale}, nil
	}
	var f hostScanFile
	if err := json.Unmarshal(bytesTrimBOM(raw), &f); err != nil {
		stale.Status, stale.Detail = SecWarn, "อ่านไฟล์ผลสแกนไม่ได้: "+err.Error()
		return []SecurityCheck{stale}, nil
	}
	age := now.Sub(f.ScannedAt)
	stale.Status, stale.Detail = SecPass, "สแกนล่าสุด "+f.ScannedAt.In(now.Location()).Format("2006-01-02 15:04")
	if age > 72*time.Hour {
		stale.Status = SecWarn
		stale.Detail += fmt.Sprintf(" (%d วันก่อน — ผลด้านล่างอาจไม่ตรงปัจจุบัน)", int(age.Hours()/24))
	}
	out := []SecurityCheck{stale}
	for _, c := range f.Checks {
		if c.Code == "" {
			continue
		}
		c.Source = "host"
		if c.PowerShell == "" {
			c.PowerShell = scanCommand
		}
		out = append(out, c)
	}
	scanned := f.ScannedAt
	return out, &scanned
}

func bytesTrimBOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

// ------------------------------------------------------------
// วันที่พบ + กำหนดแก้ตามเกณฑ์
// ------------------------------------------------------------

func (s *SecurityService) track(ctx context.Context, checks []SecurityCheck, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var rows []models.SecurityFinding
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return err
	}
	known := make(map[string]models.SecurityFinding, len(rows))
	for _, r := range rows {
		known[r.Code] = r
	}

	var upserts []models.SecurityFinding
	for i := range checks {
		c := &checks[i]
		c.Prompt = fmt.Sprintf("%s ok — EasyLoan ตรวจความปลอดภัย: %s", c.Code, c.Title)
		open := c.Status == SecFail || c.Status == SecWarn
		r, ok := known[c.Code]

		switch {
		case open && (!ok || r.ResolvedAt != nil):
			r = models.SecurityFinding{Code: c.Code, FirstSeen: now, LastSeen: now, LastStatus: c.Status}
			upserts = append(upserts, r)
		case open:
			r.LastSeen, r.LastStatus = now, c.Status
			upserts = append(upserts, r)
		case ok && r.ResolvedAt == nil && r.LastStatus != c.Status:
			t := now
			r.ResolvedAt, r.LastSeen, r.LastStatus = &t, now, c.Status
			upserts = append(upserts, r)
		}

		if open {
			first := r.FirstSeen
			c.FirstSeen = &first
			if c.DueAt == nil { // accepted-risk review overdue keeps its own due date
				due := first.AddDate(0, 0, severityDays(c.Severity))
				c.DueAt = &due
			}
			if now.After(*c.DueAt) {
				c.Overdue = true
			}
		}
	}
	if len(upserts) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&upserts).Error
}

func severityDays(sev string) int {
	for _, l := range SecurityCriteria {
		if l.Severity == sev {
			return l.Days
		}
	}
	return 90
}

func sevRank(sev string) int {
	for i, l := range SecurityCriteria {
		if l.Severity == sev {
			return i
		}
	}
	return len(SecurityCriteria)
}

func statusRank(st string) int {
	switch st {
	case SecFail:
		return 0
	case SecWarn:
		return 1
	case SecAccepted:
		return 2
	}
	return 3
}
