//go:build !darwin

package portable

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
)

func (Native) Open(_ context.Context, _ string, r *Report) (*Channel, error) {
	r.Stage = "macos-required"
	return nil, domain.ErrDenied
}
