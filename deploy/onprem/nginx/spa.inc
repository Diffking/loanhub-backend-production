# ใช้ร่วมกันของเว็บ admin / user (Vite SPA)

# index.html ห้าม cache — กันเคสหน้าขาว (index ใหม่ชี้ assets ที่ยังไม่มี / CDN ถือ index เก่า)
location = /index.html {
    # security headers (SEC-N01) — nginx ไม่สืบทอด add_header จากชั้นนอกเมื่อ location มี add_header เอง จึงใส่ทุก location
    add_header Strict-Transport-Security "max-age=31536000" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header X-Frame-Options "DENY" always;
    add_header Content-Security-Policy "frame-ancestors 'none'" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
    add_header Cache-Control "no-cache, no-store, must-revalidate" always;
}

# รหัสรุ่นล่าสุด — แอปเช็กไฟล์นี้เพื่อโหลดเวอร์ชันใหม่เอง (frontend-user src/utils/autoUpdate.js)
location = /version.json {
    # security headers (SEC-N01) — nginx ไม่สืบทอด add_header จากชั้นนอกเมื่อ location มี add_header เอง จึงใส่ทุก location
    add_header Strict-Transport-Security "max-age=31536000" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header X-Frame-Options "DENY" always;
    add_header Content-Security-Policy "frame-ancestors 'none'" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
    add_header Cache-Control "no-store" always;
    try_files $uri =404;
}

# ไฟล์ใน assets/ มี hash ในชื่อ → cache ได้นาน
location /assets/ {
    # security headers (SEC-N01) — nginx ไม่สืบทอด add_header จากชั้นนอกเมื่อ location มี add_header เอง จึงใส่ทุก location
    add_header Strict-Transport-Security "max-age=31536000" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header X-Frame-Options "DENY" always;
    add_header Content-Security-Policy "frame-ancestors 'none'" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
    add_header Cache-Control "public, max-age=31536000, immutable" always;
    try_files $uri =404;     # ไฟล์ไม่มี = 404 จริง ไม่ส่ง index.html แทน
}

location / {
    # security headers (SEC-N01) — nginx ไม่สืบทอด add_header จากชั้นนอกเมื่อ location มี add_header เอง จึงใส่ทุก location
    add_header Strict-Transport-Security "max-age=31536000" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header X-Frame-Options "DENY" always;
    add_header Content-Security-Policy "frame-ancestors 'none'" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
    try_files $uri $uri/ /index.html;
}
