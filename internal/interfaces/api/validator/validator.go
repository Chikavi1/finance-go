package validator

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
)

var validate = validator.New()

// Diagnostics must never contain request values, including map keys or tokens.
var safeDiagnosticName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

const (
	TelemetryReason       = "telemetry.validation_reason"
	TelemetryFailures     = "telemetry.validation_failures"
	maxDiagnosticFailures = 16
)

func init() {
	validate.RegisterValidation("iso_currency", func(fl validator.FieldLevel) bool {
		switch strings.ToUpper(fl.Field().String()) {
		case "USD", "EUR", "BRL", "GBP", "JPY", "MXN":
			return true
		}
		return false
	})
}

func ValidateRequest(c *fiber.Ctx, req interface{}) error {
	if err := c.BodyParser(req); err != nil {
		c.Locals(TelemetryReason, "invalid_request_body")
		return fmt.Errorf("invalid request body: %w", err)
	}

	if err := validate.Struct(req); err != nil {
		validationErrors, ok := err.(validator.ValidationErrors)
		if !ok {
			return fmt.Errorf("validate request: %w", err)
		}
		fields := make(map[string]string)
		failures := make([]string, 0, len(validationErrors))
		for _, fieldErr := range validationErrors {
			field := strings.ToLower(fieldErr.StructField())
			rule := fieldErr.Tag()
			if !safeDiagnosticName.MatchString(field) {
				field = "unknown"
			}
			if !safeDiagnosticName.MatchString(rule) {
				rule = "invalid"
			}
			detail := rule
			switch rule {
			case "min", "max", "gt", "gte", "lt", "lte":
				param := fieldErr.Param()
				if len(param) <= 16 {
					if _, err := strconv.ParseFloat(param, 64); err == nil {
						detail += "=" + param
					}
				}
			}
			fields[field] = fmt.Sprintf("failed %s validation", detail)
			if len(failures) < maxDiagnosticFailures {
				failures = append(failures, field+":"+detail)
			}
		}
		c.Locals(TelemetryReason, "validation_failed")
		c.Locals(TelemetryFailures, failures)
		return &ValidationError{Errors: fields}
	}

	return nil
}

type ValidationError struct {
	Errors map[string]string
}

func (e *ValidationError) Error() string {
	return "validation failed"
}
