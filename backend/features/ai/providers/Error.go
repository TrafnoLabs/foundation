// Package providers holds what every AI provider (Gemini, OpenAI, Azure AI, ...)
// shares; each provider lives in its own subpackage.
package providers

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features/logging"
)

// Error is a provider failure carrying the HTTP status the services report.
type Error struct {
	Code    uint16
	Message string
	// Busy is the provider refusing for load (Gemini's 503 "overloaded",
	// or 429 for its rate): worth trying again after a wait, unlike a
	// missing key, which is also 503 (forge 06g)
	Busy bool
	// Reason is the error code of a refusal that is Axiom's own rather than
	// the provider's, such as a tenant's AI credits being used up (forge
	// 250b-1)
	Reason string
}

// BusyCode is the error code of a busy provider's failure.
const BusyCode = "provider_busy"

func (e *Error) Error() string {
	return e.Message
}

func Errorf(code uint16, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrNotConfigured is returned by a provider without credentials.
var ErrNotConfigured = &Error{Code: http.StatusServiceUnavailable, Message: "AI provider is not configured"}

// Code is err's status: its own for an *Error, 502 for any other upstream failure.
func Code(err error) uint16 {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return http.StatusBadGateway
}

// Log is the ai feature's logging and error builder.
var Log = logging.In("ai")

// Wrap makes a provider failure an oops error that shows users the
// provider's own message; Code(err) still gives its status.
func Wrap(err error) error {
	code := "provider_failed"
	if errors.Is(err, ErrNotConfigured) {
		code = "provider_not_configured"
	}
	if e, ok := errors.AsType[*Error](err); ok && e.Busy {
		code = BusyCode
	} else if ok && e.Reason != "" {
		code = e.Reason
	}
	return Log.Code(code).Public(err.Error()).Wrap(err)
}
