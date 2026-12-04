package crawler

import (
	"context"
	"fmt"
	"net"
	"net/netip"
)

var sharedAddressRange = netip.MustParsePrefix("100.64.0.0/10")

// isAllowedIP проверяет допустимость IP-адреса
// для исходящего HTTP-соединения.
func isAllowedIP(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}

	ip = ip.Unmap()

	return ip.IsGlobalUnicast() &&
		!ip.IsPrivate() &&
		!sharedAddressRange.Contains(ip)
}

// safeDialContext устанавливает соединение
// только с разрешённым IP-адресом.
func safeDialContext(
	ctx context.Context,
	network string,
	address string,
) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, httpDialTimeout)
	defer cancel()

	// 1. Разделяем адрес на хост и порт.
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("split address: %w", err)
	}

	// 2. Получаем IP-адреса хоста.
	ips, err := net.DefaultResolver.LookupNetIP(
		ctx,
		"ip",
		host,
	)
	if err != nil {
		return nil, fmt.Errorf("resolve host %q: %w", host, err)
	}

	dialer := &net.Dialer{}

	var lastErr error

	// 3. Перебираем полученные IP-адреса.
	for _, ip := range ips {
		if !isAllowedIP(ip) {
			continue
		}

		// 4. Формируем адрес подключения.
		target := net.JoinHostPort(
			ip.Unmap().String(),
			port,
		)

		// 5. Подключаемся непосредственно к IP.
		conn, err := dialer.DialContext(
			ctx,
			network,
			target,
		)
		if err == nil {
			return conn, nil
		}

		lastErr = err

		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}

	if lastErr != nil {
		return nil, fmt.Errorf(
			"connect to %q: %w",
			host,
			lastErr,
		)
	}

	return nil, fmt.Errorf(
		"no allowed IP addresses for %q",
		host,
	)
}
