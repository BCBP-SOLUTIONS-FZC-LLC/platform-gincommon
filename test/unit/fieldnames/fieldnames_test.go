// Package fieldnames_test runs in its own process: it validates a request type
// before any middleware is built, which used to report Go field names.
package fieldnames_test

import (
	"errors"
	"testing"

	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"

	_ "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
)

func TestFieldNamesRegisteredBeforeAnyMiddleware(t *testing.T) {
	var req struct {
		Reason string `json:"reason" binding:"required"`
	}
	err := binding.Validator.ValidateStruct(&req)
	var ve validator.ValidationErrors
	if !errors.As(err, &ve) || len(ve) != 1 {
		t.Fatalf("err = %v", err)
	}
	if got := ve[0].Field(); got != "reason" {
		t.Errorf("field = %q, want the json name %q", got, "reason")
	}
}
