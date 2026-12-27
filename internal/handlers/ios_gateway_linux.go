//go:build linux

package handlers

import (
	"net"
	"net/http"
	"syscall"
	"time"
)

// newGatewayHTTPClient returns an HTTP client that binds outgoing connections
// to the given network interface (e.g. an iPhone USB tether or a Jio ODU WAN
// interface). Requires CAP_NET_RAW (or root) when binding to a device.
func newGatewayHTTPClient(device string) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	if device != "" {
		dialer.Control = func(network, address string, c syscall.RawConn) error {
			var setErr error
			ctrlErr := c.Control(func(fd uintptr) {
				setErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, device)
			})
			if ctrlErr != nil {
				return ctrlErr
			}
			return setErr
		}
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
			ForceAttemptHTTP2:     true,
		},
	}
}
