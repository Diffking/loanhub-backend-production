/**
 * EasyLoan — Cloudflare Worker หน้าประกาศปิดปรับปรุง
 *
 * Routes: admin. / user.easyloanspsc.org/* (ดู wrangler.toml — ไม่ครอบ api. เพื่อประหยัดโควตา)
 * ปกติ: ส่งต่อ request ไปเครื่อง REMOT ผ่าน Tunnel ตามเดิม (ไม่แก้อะไร)
 * เครื่องดับ / Tunnel ขาด (Cloudflare ตอบ 502–504, 52x, 530/1033):
 *   - หน้าเว็บ → หน้าประกาศ (ภาษาไทย ทางการ + ภาพเคลื่อนไหว) ตรวจทุก 30 วิ กลับมาแล้วโหลดระบบให้เอง
 *   - api.   → JSON 503 { success:false, message }
 *
 * ตัวเฝ้าระบบจากภายนอก (cron ทุก 5 นาที — แทน UptimeRobot):
 *   ตรวจ https://api.easyloanspsc.org/health → ล่มติดกัน 2 รอบ = แจ้ง LINE ถึง ALERT_LINE_TO, กลับมา = แจ้งอีกครั้ง
 *   ช่วงปิดเครื่องตามตาราง (nextOpening) ไม่แจ้ง · เลย 08:00 แล้วยังไม่ขึ้น = เตือนให้เปิดเครื่อง
 *   ต้องมี: KV binding STATE, secrets LINE_TOKEN + ALERT_LINE_TO (wrangler secret put)
 *
 * แก้ไข: แก้ไฟล์นี้ใน repo แล้ว deploy ในโฟลเดอร์นี้: npx wrangler deploy
 */

const DOWN_STATUSES = new Set([502, 503, 504, 520, 521, 522, 523, 524, 525, 526, 527, 530]);
const ORG = "สหกรณ์ออมทรัพย์สาธารณสุขสงขลา จำกัด";
const API_MESSAGE =
  "ขออภัยในความไม่สะดวก ขณะนี้ระบบอยู่ระหว่างการปรับปรุงฐานข้อมูลและบริการ กรุณาเข้าใช้งานใหม่ภายหลัง";

/**
 * ตารางเปิด–ปิดเครื่อง REMOT — กฎเดียวกับ officer (D:\File_Docker\officer\scripts\night_shutdown.ps1
 * และ officer/cloudflare/offline_worker.js):
 *   - ปิดอัตโนมัติ 23:00 เฉพาะคืน จ/อ/พ/พฤ ที่ "พรุ่งนี้เป็นวันทำการ" (ต้องมีคนมากดเปิดเครื่อง)
 *   - คืน ศ/ส/อา และคืนก่อนวันหยุดสหกรณ์ → ไม่ปิด (เปิด 24 ชม.)
 *   - เช้าวันทำการ IT กดเปิดเครื่อง ปกติก่อน 08:00
 * ⚠️ อัปเดตวันหยุดปีละครั้ง (ให้ตรงกับ officer HOLIDAYS / ตาราง cooperative_holidays)
 */
const HOLIDAYS = new Set([
  "2026-12-07", // ชดเชย วันพ่อแห่งชาติ
  "2026-12-10", // วันรัฐธรรมนูญ
  "2026-12-31", // วันสิ้นปี
]);
const SHUTDOWN_AT = 23;      // ชั่วโมงที่ปิดเครื่อง
const OPEN_AT_MIN = 8 * 60;  // เวลาเปิดที่แจ้งผู้ใช้ (08:00)
const BKK_OFFSET_MS = 7 * 3600 * 1000; // ไทยไม่มี DST
const DAY_MS = 86400000;

// d = วันที่แบบ "เที่ยงคืนเวลาไทย" ในรูป UTC (อ่านด้วย getUTC*)
const ymd = (d) => d.toISOString().slice(0, 10);
const isWorkday = (d) => d.getUTCDay() >= 1 && d.getUTCDay() <= 5 && !HOLIDAYS.has(ymd(d));
const closesNight = (d) => d.getUTCDay() >= 1 && d.getUTCDay() <= 4 && isWorkday(new Date(d.getTime() + DAY_MS));

/** เวลาเปิดเครื่องที่คาดไว้ (Date) — null ถ้าตอนนี้ไม่ใช่ช่วงปิดตามตาราง (= ดับแบบไม่คาดคิด) */
function nextOpening(now = new Date()) {
  const bkk = new Date(now.getTime() + BKK_OFFSET_MS); // ใช้ getUTC* = เวลาไทย
  const today = new Date(Date.UTC(bkk.getUTCFullYear(), bkk.getUTCMonth(), bkk.getUTCDate()));
  const nowMin = bkk.getUTCHours() * 60 + bkk.getUTCMinutes();
  const openOn = (d) => new Date(d.getTime() + OPEN_AT_MIN * 60000 - BKK_OFFSET_MS);

  // คืนนี้ปิด และเลย 23:00 แล้ว → เปิดเช้าพรุ่งนี้
  if (nowMin >= SHUTDOWN_AT * 60 && closesNight(today)) return openOn(new Date(today.getTime() + DAY_MS));
  // หลังเที่ยงคืนของคืนที่ปิด ยังไม่ถึงเวลาเปิด → เปิดเช้าวันนี้
  if (nowMin < OPEN_AT_MIN && closesNight(new Date(today.getTime() - DAY_MS))) return openOn(today);
  return null;
}

/** "วันพุธที่ 10 ธันวาคม 2569 เวลา 07.00 น." */
function thaiDateTime(d) {
  const date = d.toLocaleDateString("th-TH", {
    timeZone: "Asia/Bangkok", weekday: "long", day: "numeric", month: "long", year: "numeric",
  });
  const time = d.toLocaleTimeString("en-GB", { timeZone: "Asia/Bangkok", hour: "2-digit", minute: "2-digit" }).replace(":", ".");
  return { date, time: `${time} น.` };
}

export default {
  async fetch(request) {
    let res;
    try {
      res = await fetch(request);
    } catch (e) {
      return maintenance(request);
    }
    if (DOWN_STATUSES.has(res.status)) return maintenance(request);
    return res;
  },

  async scheduled(event, env, ctx) {
    ctx.waitUntil(watchdog(env));
  },
};

// ── ตัวเฝ้าระบบ (cron) ─────────────────────────────────────────────────────
const HEALTH_URL = "https://api.easyloanspsc.org/health";
const FAILS_TO_ALERT = 2;     // ล่มติดกันกี่รอบ (รอบละ 5 นาที) ถึงจะแจ้ง — กันแจ้งเพราะสะดุดชั่วคราว
const MORNING_GRACE_FAILS = 6; // เช้าหลังปิดเครื่องตามตาราง: รอ ~30 นาที (ถึง ~08:30) ก่อนเตือนว่ายังไม่เปิดเครื่อง

async function watchdog(env, now = new Date()) {
  if (!env.STATE) return;
  let up = false, detail = "";
  try {
    const r = await fetch(HEALTH_URL, { cf: { cacheTtl: 0 }, signal: AbortSignal.timeout(10000) });
    up = r.ok;
    detail = `HTTP ${r.status}`;
  } catch (e) {
    detail = String((e && e.message) || e).slice(0, 80);
  }

  const prev = (await env.STATE.get("watch", "json")) || { state: "up", fails: 0, since: now.getTime() };
  const save = (v) => env.STATE.put("watch", JSON.stringify(v));
  const at = thaiDateTime(now).time;

  if (up) {
    if (prev.state === "down") {
      const mins = Math.round((now.getTime() - prev.since) / 60000);
      await notify(env, `✅ EasyLoan กลับมาใช้งานได้แล้ว (${at})\nใช้งานไม่ได้ประมาณ ${mins} นาที`);
    }
    if (prev.state !== "up" || prev.fails) await save({ state: "up", fails: 0, since: now.getTime() });
    return;
  }

  // ปิดเครื่องตามตาราง — ไม่ใช่ปัญหา ไม่แจ้ง
  if (nextOpening(now)) {
    if (prev.state !== "off") await save({ state: "off", fails: 0, since: now.getTime() });
    return;
  }

  if (prev.state === "down") return; // แจ้งไปแล้ว รอจนกลับมา
  const fails = (prev.fails || 0) + 1;
  if (fails < (prev.state === "off" ? MORNING_GRACE_FAILS : FAILS_TO_ALERT)) {
    await save({ ...prev, fails });
    return;
  }
  await save({ state: "down", fails, since: now.getTime() });
  const why = prev.state === "off"
    ? "เลยเวลาเปิดเครื่องแล้ว ระบบยังไม่กลับมา — ตรวจว่าเปิดเครื่อง REMOT (192.168.100.142) แล้วหรือยัง"
    : "เครื่อง REMOT ดับ / Docker หยุด / Tunnel หลุด (ดู docker logs easyloan-ops)";
  await notify(env, `🔴 EasyLoan ใช้งานไม่ได้ (${at})\nตรวจจาก Cloudflare: ${detail}\n${why}`);
}

async function notify(env, text) {
  if (!env.LINE_TOKEN || !env.ALERT_LINE_TO) return;
  // ALERT_LINE_TO คั่นหลายคนด้วย , ได้ (เหมือน ops/uptime-check.sh)
  for (const to of env.ALERT_LINE_TO.split(",").map((s) => s.trim()).filter(Boolean)) {
    try {
      const r = await fetch("https://api.line.me/v2/bot/message/push", {
        method: "POST",
        headers: { "Content-Type": "application/json", Authorization: `Bearer ${env.LINE_TOKEN}` },
        body: JSON.stringify({ to, messages: [{ type: "text", text }] }),
      });
      if (!r.ok) console.log("notify HTTP", r.status);
    } catch (e) {
      console.log("notify failed", String(e)); // ดูได้ด้วย npx wrangler tail
    }
  }
}

function maintenance(request) {
  const url = new URL(request.url);
  const resume = nextOpening();
  const headers = {
    "Cache-Control": "no-store",
    "Retry-After": "300",
    "X-EasyLoan-Maintenance": "1",
  };

  if (url.hostname.startsWith("api.")) {
    const origin = request.headers.get("Origin");
    if (origin && /^https:\/\/(admin|user)\.easyloanspsc\.org$/.test(origin)) {
      headers["Access-Control-Allow-Origin"] = origin;
      headers["Access-Control-Allow-Credentials"] = "true";
      headers["Vary"] = "Origin";
    }
    return new Response(
      JSON.stringify({
        success: false, maintenance: true,
        message: resume ? `${API_MESSAGE} (ระบบจะกลับมาให้บริการ${thaiDateTime(resume).date} เวลา ${thaiDateTime(resume).time})` : API_MESSAGE,
        resume_at: resume ? resume.toISOString() : null,
      }),
      { status: 503, headers: { ...headers, "Content-Type": "application/json; charset=utf-8" } },
    );
  }

  const wantsHtml = (request.headers.get("Accept") || "").includes("text/html") || request.method === "GET";
  if (!wantsHtml || url.pathname.startsWith("/assets/")) {
    return new Response("Service temporarily unavailable", { status: 503, headers });
  }
  const isAdmin = url.hostname.startsWith("admin.");
  return new Response(page(isAdmin, resume), {
    status: 503,
    headers: { ...headers, "Content-Type": "text/html; charset=utf-8" },
  });
}

function page(isAdmin, resume) {
    const r = resume ? thaiDateTime(resume) : null;
  const resumeHtml = r
    ? `<div class="resume"><span class="resume-label">เปิดให้บริการอีกครั้ง</span>
        <span class="resume-date">${r.date}</span><span class="resume-time">เวลา ${r.time}</span></div>`
    : `<div class="resume"><span class="resume-label">เปิดให้บริการอีกครั้ง</span>
        <span class="resume-date">โดยเร็วที่สุด</span></div>`;
  return `<!DOCTYPE html>
<html lang="th">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="robots" content="noindex">
<meta name="theme-color" content="#0f766e">
<title>ระบบอยู่ระหว่างการปรับปรุง | EasyLoan</title>
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Sarabun:wght@400;500;600;700&display=swap" rel="stylesheet">
<style>
  :root{
    --teal-900:#134e4a; --teal-700:#0f766e; --teal-600:#0d9488; --teal-500:#14b8a6;
    --cyan-500:#06b6d4; --ink:#0f2f2d; --muted:#4b6b68; --line:#d5ece9;
  }
  *{box-sizing:border-box;margin:0;padding:0}
  html,body{height:100%}
  body{
    font-family:"Sarabun","Noto Sans Thai","Leelawadee UI","Tahoma",sans-serif;
    color:var(--ink); line-height:1.75; -webkit-font-smoothing:antialiased;
    background:linear-gradient(160deg,#f0fdfa 0%,#ecfeff 45%,#f8fafc 100%);
    min-height:100vh; display:flex;
    padding:24px 16px; overflow-x:hidden; position:relative;
  }
  /* แสงพื้นหลังเคลื่อนช้า ๆ */
  .glow{position:fixed;border-radius:50%;filter:blur(60px);opacity:.45;z-index:0;pointer-events:none}
  .glow.a{width:420px;height:420px;background:#99f6e4;top:-120px;left:-120px;animation:drift 18s ease-in-out infinite}
  .glow.b{width:360px;height:360px;background:#a5f3fc;bottom:-120px;right:-100px;animation:drift 22s ease-in-out infinite reverse}
  @keyframes drift{0%,100%{transform:translate(0,0)}50%{transform:translate(40px,30px)}}

  .card{
    position:relative; z-index:1; width:100%; max-width:560px; margin:auto; text-align:center;
    background:rgba(255,255,255,.86); backdrop-filter:blur(10px);
    border:1px solid var(--line); border-radius:24px;
    padding:40px 32px 32px; box-shadow:0 20px 50px -20px rgba(15,118,110,.25);
    animation:rise .8s cubic-bezier(.2,.8,.2,1) both;
  }
  @keyframes rise{from{opacity:0;transform:translateY(16px)}to{opacity:1;transform:none}}

  .art{width:168px;height:168px;margin:0 auto 20px;display:block}
  .ring{fill:none;stroke:var(--teal-500);stroke-width:1.5;opacity:0;transform-origin:84px 84px;animation:pulse 3.6s ease-out infinite}
  .ring.r2{animation-delay:1.2s}.ring.r3{animation-delay:2.4s}
  @keyframes pulse{0%{transform:scale(.55);opacity:.55}100%{transform:scale(1);opacity:0}}
  .disk{animation:bob 3s ease-in-out infinite}
  .disk.d2{animation-delay:.25s}.disk.d3{animation-delay:.5s}
  @keyframes bob{0%,100%{transform:translateY(0)}50%{transform:translateY(-3px)}}
  .led{animation:blink 1.6s ease-in-out infinite}
  .led.l2{animation-delay:.5s}.led.l3{animation-delay:1s}
  @keyframes blink{0%,100%{opacity:.25}50%{opacity:1}}
  .gear{transform-origin:122px 118px;animation:spin 8s linear infinite}
  @keyframes spin{to{transform:rotate(360deg)}}

  .badge{display:inline-block;font-size:13px;font-weight:600;letter-spacing:.3px;color:var(--teal-700);
    background:#ccfbf1;border-radius:999px;padding:4px 14px;margin-bottom:14px}
  h1{font-size:28px;font-weight:700;color:var(--teal-900);line-height:1.4}
  h2{font-size:18px;font-weight:500;color:var(--teal-600);line-height:1.5;margin:2px 0 4px}
  p{font-size:16.5px;color:var(--muted)}
  p+p{margin-top:10px}
  .resume{margin:20px auto 0;max-width:380px;display:flex;flex-direction:column;gap:2px;padding:14px 18px;
    border-radius:16px;background:linear-gradient(135deg,#0d9488,#06b6d4);color:#fff;
    box-shadow:0 12px 28px -14px rgba(13,148,136,.7);animation:rise .8s .2s cubic-bezier(.2,.8,.2,1) both}
  .resume-label{font-size:13.5px;opacity:.9}
  .resume-date{font-size:19px;font-weight:700;line-height:1.45}
  .resume-time{font-size:16px;font-weight:600}
  p.hours{margin-top:12px;font-size:14px;color:#6b8a87}
  .org{margin-top:24px;padding-top:16px;border-top:1px solid var(--line);font-size:15px;color:var(--ink)}
  .org strong{font-weight:600}

  .status{margin-top:22px;max-width:100%;display:inline-flex;text-align:left;align-items:center;gap:10px;font-size:14px;color:var(--teal-700);
    background:#f0fdfa;border:1px solid var(--line);border-radius:12px;padding:8px 16px}
  .dots{display:inline-flex;gap:5px}
  .dots i{width:7px;height:7px;border-radius:50%;background:var(--teal-500);animation:dot 1.4s ease-in-out infinite}
  .dots i:nth-child(2){animation-delay:.2s}.dots i:nth-child(3){animation-delay:.4s}
  @keyframes dot{0%,80%,100%{transform:scale(.6);opacity:.4}40%{transform:scale(1);opacity:1}}
  .retry{margin-top:16px}
  .retry button{font:inherit;font-size:15px;font-weight:600;color:#fff;cursor:pointer;border:0;border-radius:12px;
    padding:10px 26px;background:linear-gradient(135deg,var(--teal-600),var(--cyan-500));
    box-shadow:0 8px 20px -8px rgba(13,148,136,.6);transition:transform .15s}
  .retry button:hover{transform:translateY(-1px)}
  .foot{margin-top:18px;font-size:12.5px;color:#7c9a97}

  @media (max-width:480px){.card{padding:32px 20px 26px;border-radius:20px}h1{font-size:24px}h2{font-size:17px}p{font-size:15.5px}.art{width:132px;height:132px;margin-bottom:14px}}
  @media (prefers-reduced-motion:reduce){*,*::before,*::after{animation:none!important}.ring{opacity:.25}}
</style>
</head>
<body>
<div class="glow a"></div><div class="glow b"></div>
<main class="card" role="main">
  <svg class="art" viewBox="0 0 168 168" aria-hidden="true">
    <defs>
      <linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0" stop-color="#14b8a6"/><stop offset="1" stop-color="#06b6d4"/>
      </linearGradient>
    </defs>
    <circle class="ring" cx="84" cy="84" r="80"/>
    <circle class="ring r2" cx="84" cy="84" r="80"/>
    <circle class="ring r3" cx="84" cy="84" r="80"/>
    <circle cx="84" cy="84" r="58" fill="#f0fdfa" stroke="#ccfbf1" stroke-width="2"/>
    <g class="disk"><rect x="52" y="52" width="64" height="18" rx="6" fill="url(#g)"/><circle class="led" cx="62" cy="61" r="2.6" fill="#fff"/></g>
    <g class="disk d2"><rect x="52" y="75" width="64" height="18" rx="6" fill="url(#g)" opacity=".85"/><circle class="led l2" cx="62" cy="84" r="2.6" fill="#fff"/></g>
    <g class="disk d3"><rect x="52" y="98" width="64" height="18" rx="6" fill="url(#g)" opacity=".7"/><circle class="led l3" cx="62" cy="107" r="2.6" fill="#fff"/></g>
    <g class="gear">
      <circle cx="122" cy="118" r="15" fill="#ffffff" stroke="#0f766e" stroke-width="2"/>
      <path d="M122 99v6M122 131v6M103 118h6M135 118h6M108.6 104.6l4.2 4.2M131.2 127.2l4.2 4.2M108.6 131.4l4.2-4.2M131.2 108.8l4.2-4.2" stroke="#0f766e" stroke-width="3" stroke-linecap="round"/>
      <circle cx="122" cy="118" r="5" fill="#0f766e"/>
    </g>
  </svg>

  <h1>ขออภัยในความไม่สะดวก</h1>
  <h2>ระบบอยู่ระหว่างปรับปรุงฐานข้อมูล</h2>
  ${resumeHtml}
  <div class="status" aria-live="polite"><span class="dots"><i></i><i></i><i></i></span><span id="st">ตรวจสอบอัตโนมัติ</span></div>
  <div class="retry"><button type="button" onclick="location.reload()">ลองอีกครั้ง</button></div>
  <div class="org">${ORG}</div>
</main>
<script>
  // ตรวจทุก 30 วินาที — ถ้าระบบกลับมา (ไม่มี header ปิดปรับปรุง) โหลดหน้าระบบให้เอง
  (function(){
    var st=document.getElementById('st');
    function probe(){
      fetch(location.href,{cache:'no-store',headers:{'Accept':'text/html'}}).then(function(r){
        if(r.ok && !r.headers.get('X-EasyLoan-Maintenance')){st.textContent='ระบบพร้อมแล้ว กำลังเข้าสู่ระบบ…';setTimeout(function(){location.reload()},800);}
      }).catch(function(){});
    }
    setInterval(probe,30000);
  })();
</script>
</body>
</html>`;
}
