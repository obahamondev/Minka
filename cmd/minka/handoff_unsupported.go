//go:build !linux

package main

import (
	"context"
	"io"

	"github.com/obahamondev/Minka/internal/domain"
)

// Never redirect a strict Linux review to the portable pilot.
func handoffReview(context.Context, []string, io.Writer) error { return domain.ErrDenied }
