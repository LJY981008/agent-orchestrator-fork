package ladologwatch

import (
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	err := certsCheckCertificates([]byte("not a certificate"), "CA")
	errorstest.RequireOriginStack(t, err, "service/ladologwatch")
	errorstest.RequireStackless(t, ErrCertInvalid)
	errorstest.RequireStackless(t, ErrCertKeyEncrypted)
	if !errors.Is(err, ErrCertInvalid) {
		t.Fatalf("lost the invalid certificate sentinel: %v", err)
	}
}
