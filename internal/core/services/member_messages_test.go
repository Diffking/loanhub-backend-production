package services

import "testing"

// สวิตช์ปิด → ต้องไม่ส่งจริงและคืน nil (ถ้าหลุดไปส่ง จะ error เพราะ endpoint/token ปลอม)
func TestMemberMessagesDisabled(t *testing.T) {
	t.Setenv("MEMBER_MESSAGES_ENABLED", "false")

	sms := NewSMSMKTProvider("k", "s", "T")
	sms.baseURL = "http://127.0.0.1:1"
	if err := sms.SendSMS("0812345678", "test"); err != nil {
		t.Fatalf("SMS should be blocked, got error: %v", err)
	}

	line := &LINEService{}
	if err := line.SendPushMessage("Utest000000", "test", "fake-token"); err != nil {
		t.Fatalf("LINE push should be blocked, got error: %v", err)
	}
	if err := line.SendFlexMessage("Utest000000", map[string]interface{}{}, "fake-token"); err != nil {
		t.Fatalf("LINE flex should be blocked, got error: %v", err)
	}
}

func TestMemberMessagesDefaultOn(t *testing.T) {
	t.Setenv("MEMBER_MESSAGES_ENABLED", "")
	if !memberMessagesEnabled() {
		t.Fatal("unset must mean enabled (production behaviour unchanged)")
	}
	sms := NewSMSMKTProvider("k", "s", "T")
	sms.baseURL = "http://127.0.0.1:1"
	if err := sms.SendSMS("0812345678", "test"); err == nil {
		t.Fatal("enabled SMS to a dead endpoint should fail, proving it really tries to send")
	}
}
