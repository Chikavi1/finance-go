package middleware

import (
	"github.com/agnathor/finances-go/pkg/response"
	"github.com/gofiber/fiber/v2"
)

func Recovery() fiber.Handler {
	return func(c *fiber.Ctx) error {
		defer func() {
			if r := recover(); r != nil {
				c.Locals("telemetry.panic", true)
				_ = response.Error(c, fiber.StatusInternalServerError, "internal server error")
			}
		}()
		return c.Next()
	}
}
