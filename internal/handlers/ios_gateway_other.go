//go:build !linux

package handlers

import (
	"net/http"
	"time"
)

// newGatewayHTTPClient is not supported on non-Linux platforms; it falls back
// to a regular HTTP client.
func newGatewayHTTPClient(device string) *http.Client {
	return &http.Client{Timeout: 30 * time.Second}
}
