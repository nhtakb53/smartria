//go:build !linux

package mate

import (
	"context"
	"errors"
	"log/slog"
)

// Client talks to the mat through BlueZ, so only on Linux (the Jetson).
type Client struct {
	Addr  string
	ID    [6]byte
	Tries int
	Log   *slog.Logger
}

// Do is not available off Linux.
func (c *Client) Do(ctx context.Context, want *bool) (Status, error) {
	return Status{}, errors.New("mate: Bluetooth only on Linux")
}
