package crawler

import (
	"net"
	"net/url"
	"strings"
)

// urlOrigin возвращает нормализованную комбинацию
// схемы, хоста и порта.
func urlOrigin(u *url.URL) string {
	originURL := &url.URL{
		Scheme: u.Scheme,
		Host:   u.Host,
	}

	return strings.TrimSuffix(
		normalizeURL(originURL),
		"/",
	)
}

// normalizeURL приводит абсолютный HTTP/HTTPS URL
// к единому строковому представлению.
// Не изменяет исходную структуру URL.
func normalizeURL(u *url.URL) string {
	normalized := *u

	// Нормализуем схему.
	normalized.Scheme = strings.ToLower(normalized.Scheme)

	// Получаем имя хоста и порт.
	hostname := strings.ToLower(normalized.Hostname())
	port := normalized.Port()

	// Удаляем стандартные порты.
	if (normalized.Scheme == "http" && port == "80") ||
		(normalized.Scheme == "https" && port == "443") {
		port = ""
	}

	// Собираем Host заново.
	if port != "" {
		normalized.Host = net.JoinHostPort(hostname, port)
	} else if strings.Contains(hostname, ":") {
		// IPv6 без порта.
		normalized.Host = "[" + hostname + "]"
	} else {
		// Доменное имя или IPv4 без порта.
		normalized.Host = hostname
	}

	// Нормализуем пустой путь.
	if normalized.Path == "" {
		normalized.Path = "/"
		normalized.RawPath = ""
	}

	// Удаляем фрагмент.
	normalized.Fragment = ""
	normalized.RawFragment = ""

	return normalized.String()
}
