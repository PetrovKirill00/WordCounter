package crawler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Проверяем правила фильтрации IPv4 и IPv6 без сетевых запросов.
func TestIsAllowedIP(t *testing.T) {
	tests := []struct {
		name string
		ip   string
		want bool
	}{
		{"public IPv4", "8.8.8.8", true},
		{"public IPv6", "2606:4700:4700::1111", true},
		{"mapped public IPv4", "::ffff:8.8.8.8", true},
		{"private 10/8", "10.0.0.1", false},
		{"private 172.16/12 first", "172.16.0.0", false},
		{"private 172.16/12 last", "172.31.255.255", false},
		{"before private 172.16/12", "172.15.255.255", true},
		{"after private 172.16/12", "172.32.0.0", true},
		{"private 192.168/16", "192.168.0.10", false},
		{"loopback IPv4", "127.0.0.1", false},
		{"another loopback IPv4", "127.20.30.40", false},
		{"link-local IPv4", "169.254.1.1", false},
		{"CGNAT first", "100.64.0.0", false},
		{"CGNAT last", "100.127.255.255", false},
		{"before CGNAT", "100.63.255.255", true},
		{"after CGNAT", "100.128.0.0", true},
		{"multicast IPv4", "224.0.0.1", false},
		{"unspecified IPv4", "0.0.0.0", false},
		{"broadcast IPv4", "255.255.255.255", false},
		{"loopback IPv6", "::1", false},
		{"private IPv6 fc00", "fc00::1", false},
		{"private IPv6 fd00", "fd00::1", false},
		{"link-local IPv6", "fe80::1", false},
		{"IPv6 with zone", "fe80::1%eth0", false},
		{"global IPv6 with zone", "2606:4700:4700::1111%eth0", false},
		{"multicast IPv6", "ff02::1", false},
		{"unspecified IPv6", "::", false},
		{"mapped private IPv4", "::ffff:192.168.0.1", false},
		{"mapped loopback IPv4", "::ffff:127.0.0.1", false},
		{"mapped CGNAT IPv4", "::ffff:100.64.0.1", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ip := netip.MustParseAddr(tt.ip)
			if got := isAllowedIP(ip); got != tt.want {
				t.Errorf("isAllowedIP(%s) = %v, want %v", ip, got, tt.want)
			}
		})
	}

	if isAllowedIP(netip.Addr{}) {
		t.Error("invalid IP must be rejected")
	}
}

// Проверяем отказ именно из-за фильтрации, а не отсутствия сервера.
func TestSafeDialContextRejectsLocal(t *testing.T) {
	for _, address := range []string{
		"127.0.0.1:80",
		"[::1]:80",
		"[::ffff:127.0.0.1]:80",
		"localhost:80",
	} {
		t.Run(address, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			conn, err := safeDialContext(ctx, "tcp", address)
			if conn != nil {
				conn.Close()
				t.Fatal("unexpected connection to local address")
			}
			if err == nil || !strings.Contains(err.Error(), "no allowed IP addresses") {
				t.Fatalf("error = %v, want IP filtering error", err)
			}
		})
	}
}

// Проверяем обработку некорректного адреса до DNS-разрешения.
func TestSafeDialContextInvalidAddress(t *testing.T) {
	conn, err := safeDialContext(context.Background(), "tcp", "127.0.0.1")
	if conn != nil {
		conn.Close()
		t.Fatal("unexpected connection")
	}
	if err == nil || !strings.Contains(err.Error(), "split address:") {
		t.Fatalf("error = %v, want split address error", err)
	}
}

// Проверяем, что настоящий HTTP-транспорт использует защиту.
func TestRateLimitedTransportBlocksLocalHTTP(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	transport, err := NewRateLimitedTransport(time.Second, "WordCount/1.0 (test)")
	if err != nil {
		t.Fatal(err)
	}

	base, ok := transport.transport.(*http.Transport)
	if !ok {
		t.Fatal("expected *http.Transport")
	}
	defer base.CloseIdleConnections()
	if base.Proxy != nil {
		t.Fatal("HTTP proxy must be disabled")
	}

	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	resp, err := client.Get(srv.URL)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "no allowed IP addresses") {
		t.Errorf("error = %v, want IP filtering error", err)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("HTTP requests = %d, want 0", got)
	}
}
