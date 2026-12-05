#!/usr/bin/env bash
# ============================================================
# ตัวตั้งเวลาของ container easyloan-ops (แทน crontab บน VPS เดิม)
#   ทุก 5 นาที  → uptime-check.sh
#   ทุกวัน 22:30 → scripts/ops/db-backup.sh (สำรองฐานข้อมูล เข้ารหัส เก็บ 14 ชุด)
#   (ไม่ใช้ 02:00 — คืน จ–พฤ เครื่องปิด 23:00 ตามตาราง officer/scripts/night_shutdown.ps1)
# เวลาเป็น Asia/Bangkok — log ดูได้ด้วย: docker logs easyloan-ops
# ============================================================
set -u
export TZ=Asia/Bangkok

log() { echo "$(date '+%F %T') $*"; }
log "ops-loop started (uptime ทุก 5 นาที, backup ${BACKUP_AT:-22:30})"

last_backup_day=""
while true; do
  # รอให้ถึงต้นนาทีถัดไป
  sleep $((60 - $(date +%-S)))
  hm="$(date +%H:%M)"; m="$(date +%-M)"; day="$(date +%F)"

  if [ $((m % 5)) -eq 0 ]; then
    bash /ops/uptime-check.sh | sed "s/^/[uptime] /"
  fi

  if [ "$hm" = "${BACKUP_AT:-22:30}" ] && [ "$last_backup_day" != "$day" ]; then
    last_backup_day="$day"
    log "[backup] start"
    bash /scripts/ops/db-backup.sh 2>&1 | sed "s/^/[backup] /"
  fi
done
