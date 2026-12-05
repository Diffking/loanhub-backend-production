package handlers

import (
	"spsc-loaneasy/internal/core/services"
	"spsc-loaneasy/internal/pkg/response"

	"github.com/gofiber/fiber/v2"
)

// SecurityHandler serves the admin security-check page
type SecurityHandler struct {
	svc *services.SecurityService
}

// NewSecurityHandler creates a new security handler
func NewSecurityHandler(svc *services.SecurityService) *SecurityHandler {
	return &SecurityHandler{svc: svc}
}

// Report runs all security checks (Admin + audit viewer only)
func (h *SecurityHandler) Report(c *fiber.Ctx) error {
	rep, err := h.svc.Report(c.UserContext())
	if err != nil {
		return response.InternalError(c, "ตรวจความปลอดภัยไม่สำเร็จ", err)
	}
	return response.Success(c, "ok", rep)
}
