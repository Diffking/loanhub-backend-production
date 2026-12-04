package main

import (
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"spsc-loaneasy/internal/adapters/http/middleware"
	"spsc-loaneasy/internal/adapters/http/routes"
	"spsc-loaneasy/internal/adapters/persistence/models"
	"spsc-loaneasy/internal/config"
	"spsc-loaneasy/internal/core/services"

	"github.com/gofiber/fiber/v2"

	_ "spsc-loaneasy/docs" // Swagger docs
)

// @title SPSC loanEasy API
// @version 1.0
// @description ระบบสินเชื่อสหกรณ์ SPSC loanEasy v1.0 API
// @termsOfService http://swagger.io/terms/

// @contact.name API Support
// @contact.email support@spsc.or.th

// @license.name Apache 2.0
// @license.url http://www.apache.org/licenses/LICENSE-2.0.html

// @host api.loanspsc.com
// @BasePath /api/v1
// @schemes https

// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Type "Bearer" followed by a space and JWT token.

func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("❌ Failed to load configuration: %v", err)
	}

	// Connect to database
	db, err := config.ConnectDatabase(cfg)
	if err != nil {
		log.Fatalf("❌ Failed to connect to database: %v", err)
	}
	defer config.CloseDatabase()

	// Auto migrate (creates tables if not exist)
	// Note: This only migrates new tables, NOT the legacy flommast table
	if err := models.AutoMigrate(db); err != nil {
		log.Fatalf("❌ Failed to auto migrate: %v", err)
	}
	log.Println("✅ Database migration completed")

	// Seed master data (Phase 4)
	if err := config.SeedMasterData(db); err != nil {
		log.Printf("⚠️ Warning: Failed to seed master data: %v", err)
	}

	// Start Cron Service for LINE reminders (08:30 daily)
	cronService := services.NewCronService(db)
	cronService.Start()
	defer cronService.Stop()

	// Create Fiber app
	app := fiber.New(fiber.Config{
		AppName:      "SPSC loanEasy API v1.0",
		ErrorHandler: middleware.CustomErrorHandler,
		BodyLimit:    12 * 1024 * 1024, // 12 MB — สำหรับ flommast SQL import (default 4MB ไม่พอ)

		// อยู่หลัง nginx → อ่าน IP จริงจาก X-Real-IP
		// เชื่อ header เฉพาะ request ที่มาจาก nginx กันปลอม header ยิงตรงพอร์ต
		// VPS: nginx อยู่ localhost (ค่าเริ่มต้น) / Docker on-prem: ตั้ง TRUSTED_PROXIES เป็น subnet ของ network
		// ถ้าไม่มี header / IP ไม่ valid → fallback เป็น remote IP เดิม
		ProxyHeader:             "X-Real-IP",
		EnableTrustedProxyCheck: true,
		TrustedProxies:          trustedProxies(),
		EnableIPValidation:      true,
	})

	// Setup middlewares
	middleware.Setup(app, cfg)

	// Setup routes (pass db and cfg for dependency injection)
	routes.Setup(app, db, cfg)

	// Graceful shutdown
	go gracefulShutdown(app)

	// Start server
	log.Printf("🚀 Server starting on port %s [MODE: %s]", cfg.Port, cfg.AppMode)
	if err := app.Listen(":" + cfg.Port); err != nil {
		log.Fatalf("❌ Failed to start server: %v", err)
	}
}

// gracefulShutdown handles graceful shutdown
func gracefulShutdown(app *fiber.App) {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("🛑 Shutting down server...")
	if err := app.Shutdown(); err != nil {
		log.Printf("❌ Error during shutdown: %v", err)
	}
	log.Println("✅ Server stopped gracefully")
}

// trustedProxies — IP/CIDR ที่ยอมเชื่อ X-Real-IP (คั่นด้วย ,) จาก env TRUSTED_PROXIES
// ไม่ตั้ง = localhost เท่านั้น (nginx บน VPS เดียวกัน)
func trustedProxies() []string {
	v := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	if v == "" {
		return []string{"127.0.0.1", "::1"}
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
