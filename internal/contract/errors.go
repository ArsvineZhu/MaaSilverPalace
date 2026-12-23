package contract

import (
	"errors"
	"fmt"
)

// Build holds the deterministic build stamp injected via -ldflags "-X github.com/ArsvineZhu/MaaSilverPalace/internal/contract.Build=...".
var Build = "dev"

// MaxSafeJSONInt is IEEE-754 / JavaScript Number.MAX_SAFE_INTEGER (2^53 - 1).
// Never emit integers larger than this across MXU PI v2 JSON or CLI --json envelopes.
const MaxSafeJSONInt int64 = 9007199254740991

// Exit codes matching MaaSilverPalace CLI contract.
const (
	ExitOK      = 0
	ExitRuntime = 1
	ExitUsage   = 2
	ExitRedline = 4
)

type ErrorCode string

const (
	ErrConfigInvalid        ErrorCode = "CONFIG_INVALID"
	ErrCancelled            ErrorCode = "CANCELLED"
	ErrSafetyRedlineBlocked ErrorCode = "SAFETY_REDLINE_BLOCKED"
	ErrUIPIPermissionDenied ErrorCode = "UIPI_PERMISSION_DENIED"
	ErrWindowNotFound       ErrorCode = "WINDOW_NOT_FOUND"
	ErrNavigationTimeout    ErrorCode = "NAVIGATION_TIMEOUT"
	ErrNavigationStuck      ErrorCode = "NAVIGATION_STUCK"
	ErrRecognitionFailed    ErrorCode = "RECOGNITION_FAILED"
	ErrControllerFailed     ErrorCode = "CONTROLLER_FAILED"
	ErrResourceInvalid      ErrorCode = "RESOURCE_INVALID"
	ErrInternal             ErrorCode = "INTERNAL_ERROR"
)

// Fault represents a structured error carrying an ErrorCode and deterministic CLI exit code.
type Fault struct {
	Code    ErrorCode
	Message string
	Cause   error
}

func (f *Fault) Error() string {
	if f.Cause != nil {
		return fmt.Sprintf("[%s] %s: %v", f.Code, f.Message, f.Cause)
	}
	return fmt.Sprintf("[%s] %s", f.Code, f.Message)
}

func (f *Fault) Unwrap() error { return f.Cause }

func NewFault(code ErrorCode, msg string) *Fault {
	return &Fault{Code: code, Message: msg}
}

func WrapFault(code ErrorCode, msg string, cause error) *Fault {
	return &Fault{Code: code, Message: msg, Cause: cause}
}

func CodeOf(err error) ErrorCode {
	if err == nil {
		return ""
	}
	var f *Fault
	if errors.As(err, &f) && f != nil {
		return f.Code
	}
	return ErrInternal
}

func ExitCodeOf(err error) int {
	if err == nil {
		return ExitOK
	}
	switch CodeOf(err) {
	case ErrSafetyRedlineBlocked, ErrUIPIPermissionDenied:
		return ExitRedline
	case ErrConfigInvalid, ErrCancelled:
		return ExitUsage
	default:
		return ExitRuntime
	}
}

func IsRedline(err error) bool {
	code := CodeOf(err)
	return code == ErrSafetyRedlineBlocked || code == ErrUIPIPermissionDenied
}
