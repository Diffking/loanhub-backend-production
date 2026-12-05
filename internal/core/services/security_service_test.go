package services

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAcceptedRisks(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Bangkok")
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, loc)
	for _, c := range acceptedRisks(now) {
		if c.Status != SecAccepted || c.DueAt == nil || c.Decision == "" {
			t.Errorf("%s: want accepted with review date + decision, got %+v", c.Code, c)
		}
	}
	// โดเมนเก่าหมดอายุ → ผ่านเอง; OTP ถึงรอบทบทวน → warn + overdue
	later := time.Date(2027, 4, 1, 12, 0, 0, 0, loc)
	got := map[string]SecurityCheck{}
	for _, c := range acceptedRisks(later) {
		got[c.Code] = c
	}
	if got["SEC-N02"].Status != SecPass {
		t.Errorf("SEC-N02 after 2027-01-16 should pass, got %s", got["SEC-N02"].Status)
	}
	if c := got["SEC-U01"]; c.Status != SecWarn || !c.Overdue {
		t.Errorf("SEC-U01 past review should be overdue warn, got %s overdue=%v", c.Status, c.Overdue)
	}
}

func TestHostChecks(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "host-scan.json")
	s := &SecurityService{hostScanPath: p}
	now := time.Now()

	if out, at := s.hostChecks(now); len(out) != 1 || out[0].Status != SecWarn || at != nil {
		t.Fatalf("missing file: want single warn, got %+v", out)
	}

	scanned := now.Add(-2 * time.Hour).Format("2006-01-02T15:04:05-07:00")
	body := "\xEF\xBB\xBF" + `{"scanned_at":"` + scanned + `","host":"REMOT","checks":[
	 {"code":"SEC-H01","title":"t","system":"server","severity":"critical","status":"pass","detail":"ok","fix":"","powershell":"docker ps"},
	 {"code":"SEC-V02","title":"t","system":"admin_web","severity":"high","status":"fail","detail":"x","fix":"y","powershell":""}]}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out, at := s.hostChecks(now)
	if at == nil || len(out) != 3 || out[0].Status != SecPass {
		t.Fatalf("fresh scan: got %d checks, stale=%+v", len(out), out[0])
	}
	if out[2].Source != "host" || out[2].PowerShell != scanCommand {
		t.Errorf("host check should default PowerShell to rescan command, got %q", out[2].PowerShell)
	}

	// ไฟล์ผลสแกนจริงบนเครื่อง (ถ้ามี) ต้องอ่านได้
	if real := os.Getenv("SECURITY_SCAN_REAL"); real != "" {
		s.hostScanPath = real
		out, at := s.hostChecks(now)
		if at == nil {
			t.Fatalf("real scan unreadable: %+v", out[0])
		}
		for _, c := range out {
			t.Logf("%-8s %-8s %-8s %s", c.Status, c.Code, c.Severity, c.Title)
		}
	}
}

func TestSeverityOrder(t *testing.T) {
	if severityDays("critical") != 1 || severityDays("high") != 7 || severityDays("medium") != 30 || severityDays("low") != 90 {
		t.Error("severity deadlines changed — update the admin page criteria text too")
	}
	if !(sevRank("critical") < sevRank("high") && statusRank(SecFail) < statusRank(SecAccepted)) {
		t.Error("sort order broken")
	}
}
