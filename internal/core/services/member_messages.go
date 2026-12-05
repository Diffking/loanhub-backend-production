package services

import (
	"log"
	"os"
)

// memberMessagesEnabled — สวิตช์รวมของทุกข้อความที่ออกไปถึงสมาชิก (LINE push/flex, SMS)
// MEMBER_MESSAGES_ENABLED=false → ไม่ส่งจริง แค่บันทึก log แล้วถือว่าสำเร็จ
// ใช้กับระบบทดสอบที่รันคู่ production (ข้อมูลสมาชิกจริง) กันสมาชิกได้ข้อความ/เสียค่า SMS
// ไม่ตั้งค่า = ส่งตามปกติ
func memberMessagesEnabled() bool {
	return os.Getenv("MEMBER_MESSAGES_ENABLED") != "false"
}

// logBlockedMemberMessage บันทึกว่าข้อความถูกระงับ (ปิดบังผู้รับ)
func logBlockedMemberMessage(channel, maskedTo string) {
	log.Printf("🔇 Member message blocked (MEMBER_MESSAGES_ENABLED=false): %s → %s", channel, maskedTo)
}

// maskLineUserID ปิดบัง LINE user ID ใน log
func maskLineUserID(id string) string {
	if len(id) <= 6 {
		return "***"
	}
	return id[:5] + "***"
}
