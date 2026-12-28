package middleware

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/agnathor/finances-go/internal/interfaces/api/dto"
	"github.com/agnathor/finances-go/internal/interfaces/api/validator"
	"github.com/agnathor/finances-go/pkg/logger"
	"github.com/agnathor/finances-go/pkg/response"
)

func TestValidationFailureIsUsefulWithoutExposingValues(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	oldProvider := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(oldProvider)
		_ = provider.Shutdown(context.Background())
	})

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = writer
	logger.InitWithFormat("info", "json", "production")
	t.Cleanup(func() {
		os.Stdout = oldStdout
		_ = writer.Close()
		_ = reader.Close()
		logger.InitWithFormat("info", "json", "production")
	})

	telemetry, err := RequestTelemetry()
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	app.Use(telemetry)
	app.Post("/api/v1/auth/register", func(c *fiber.Ctx) error {
		var req dto.RegisterRequest
		if err := validator.ValidateRequest(c, &req); err != nil {
			if validationErr, ok := err.(*validator.ValidationError); ok {
				return response.ValidationError(c, validationErr.Errors)
			}
			return response.Error(c, fiber.StatusBadRequest, "invalid body")
		}
		return c.SendStatus(fiber.StatusCreated)
	})

	request := httptest.NewRequest("POST", "/api/v1/auth/register", strings.NewReader(`{"email":"private-email","password":"secret","name":"x"}`))
	request.Header.Set("Content-Type", "application/json")
	result, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(result.Body)
	_ = result.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if result.StatusCode != fiber.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want 422", result.StatusCode)
	}
	for _, expected := range []string{"email", "password", "name", "min=8"} {
		if !strings.Contains(string(body), expected) {
			t.Errorf("response missing %q: %s", expected, body)
		}
	}
	for _, secret := range []string{"private-email", "secret"} {
		if strings.Contains(string(body), secret) {
			t.Errorf("response leaked %q", secret)
		}
	}

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want one", len(spans))
	}
	attrs := make(map[string]string)
	for _, attr := range spans[0].Attributes() {
		attrs[string(attr.Key)] = attr.Value.Emit()
	}
	if attrs["failure.reason"] != "validation_failed" || !strings.Contains(attrs["validation.failures"], "password:min=8") || !strings.Contains(attrs["validation.failures"], "email:email") {
		t.Errorf("missing validation diagnostics: %v", attrs)
	}
	for _, value := range attrs {
		if strings.Contains(value, "secret") || strings.Contains(value, "private-email") {
			t.Error("span leaked request values")
		}
	}

	_ = writer.Close()
	logs, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"validation_failed", "password:min=8", "email:email", "trace_id", "request_id"} {
		if !strings.Contains(string(logs), expected) {
			t.Errorf("log missing %q: %s", expected, logs)
		}
	}
	if strings.Contains(string(logs), "secret") || strings.Contains(string(logs), "private-email") {
		t.Error("log leaked request values")
	}
}

func TestInvalidBodyHasSafeFailureReason(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	oldProvider := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(oldProvider)
		_ = provider.Shutdown(context.Background())
	})

	telemetry, err := RequestTelemetry()
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	app.Use(telemetry)
	app.Post("/register", func(c *fiber.Ctx) error {
		var req dto.RegisterRequest
		if validator.ValidateRequest(c, &req) != nil {
			return response.Error(c, fiber.StatusBadRequest, "invalid body")
		}
		return c.SendStatus(fiber.StatusCreated)
	})
	request := httptest.NewRequest("POST", "/register", strings.NewReader(`{"password":"secret`))
	request.Header.Set("Content-Type", "application/json")
	result, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = result.Body.Close()
	if result.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("got status %d, want 400", result.StatusCode)
	}
	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want one", len(spans))
	}
	found := false
	for _, attr := range spans[0].Attributes() {
		if string(attr.Key) == "failure.reason" && attr.Value.AsString() == "invalid_request_body" {
			found = true
		}
		if strings.Contains(attr.Value.Emit(), "secret") {
			t.Error("span leaked malformed request body")
		}
	}
	if !found {
		t.Error("span missing invalid_request_body reason")
	}
}
