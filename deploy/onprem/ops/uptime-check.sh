#!/usr/bin/env bash
# ============================================================
# EasyLoan on-prem uptime watchdog — แจ้งเตือนผู้ดูแลทาง LINE (ALERT_LINE_TO)
# รันใน container easyloan-ops ทุก 5 นาที (ops-loop.sh)
#
# 1) ภายนอก: https://admin. / user. / api.<โดเมน>/health ผ่าน Cloudflare ต้องได้ 200
# 2) ถ้าภายนอกพัง → ตรวจภายใน Docker (nginx / api ตรง) เพื่อบอกว่าปัญหาอยู่ที่
#    Cloudflare/Tunnel/อินเทอร์เน็ต (ภายในปกติ) หรือที่ระบบบนเครื่องนี้
#
# แจ้งเฉพาะตอนสถานะเปลี่ยน (ปกติ → มีปัญหา, มีปัญหา → กลับมาปกติ)
# ข้อจำกัด: ถ้าเครื่อง/Docker ดับทั้งเครื่อง สคริปต์นี้ก็ดับด้วย — ต้องมีตัวเฝ้าจากภายนอกอีกชั้น
#
#   uptime-check.sh          ตรวจ + แจ้งเมื่อสถานะเปลี่ยน
#   uptime-check.sh --test   ส่งข้อความทดสอบ + แสดงผลตรวจ
# ============================================================
set -u

DOMAIN="${DOMAIN:-easyloanspsc.org}"
STATE_DIR="${STATE_DIR:-/state}"
NL="
"

# line_notify / line_env_get (อ่าน LINE_CHANNEL_ACCESS_TOKEN, ALERT_LINE_TO จาก $ENV_FILE)
# shellcheck source=/dev/null
. /scripts/lib/line-notify.sh

code_of() { curl -sS -o /dev/null -w '%{http_code}' -m 15 "$@" 2>/dev/null; }

check() {   # check <ชื่อ> <url> [curl args...]
  local name="$1" url="$2" c; shift 2
  c="$(code_of "$@" "$url")"
  if [ "$c" != "200" ]; then sleep 10; c="$(code_of "$@" "$url")"; fi   # กันสะดุดชั่วคราว
  [ "$c" = "200" ] && return 0
  echo "$name → ${c:-timeout}"
  return 1
}

problems=""
for h in admin user api; do
  path="/"; [ "$h" = api ] && path="/health"
  if ! msg="$(check "https://$h.$DOMAIN$path" "https://$h.$DOMAIN$path")"; then
    problems="${problems}- ${msg}${NL}"
  fi
done

if [ -n "$problems" ]; then
  inside=""
  for h in admin user api; do
    path="/"; [ "$h" = api ] && path="/health"
    if ! m="$(check "ภายใน nginx $h" "http://web$path" -H "Host: $h.$DOMAIN")"; then inside="${inside}- ${m}${NL}"; fi
  done
  if ! m="$(check "ภายใน api ตรง" "http://api:3000/health")"; then inside="${inside}- ${m}${NL}"; fi
  if [ -z "$inside" ]; then
    problems="${problems}ภายในเครื่อง REMOT ปกติ → ปัญหาที่ Cloudflare / Tunnel / อินเทอร์เน็ตของสหกรณ์${NL}"
    problems="${problems}ตรวจ: docker logs easyloan-cloudflared${NL}"
  else
    problems="${problems}ภายในเครื่องก็มีปัญหา:${NL}${inside}ตรวจ: docker compose ps (deploy/onprem)${NL}"
  fi
fi

now="$(TZ=Asia/Bangkok date '+%Y-%m-%d %H:%M')"

if [ "${1:-}" = "--test" ]; then
  if [ -z "$problems" ]; then result="ทุกอย่างปกติ ✅"; else result="พบปัญหา:${NL}${problems}"; fi
  echo "$result"
  line_notify "🧪 [EasyLoan on-prem] ทดสอบแจ้งเตือน ($now)${NL}${result}"
  exit 0
fi

mkdir -p "$STATE_DIR"
state_file="$STATE_DIR/uptime-state"
prev="$(cat "$state_file" 2>/dev/null || echo OK)"

if [ -n "$problems" ]; then
  echo "DOWN" > "$state_file"
  echo "$now DOWN${NL}${problems}"
  [ "$prev" != "DOWN" ] && line_notify "🔴 [EasyLoan] ระบบมีปัญหา ($now)${NL}${problems}"
else
  echo "OK" > "$state_file"
  [ "$prev" = "DOWN" ] && line_notify "🟢 [EasyLoan] ระบบกลับมาปกติแล้ว ($now)"
fi
exit 0
