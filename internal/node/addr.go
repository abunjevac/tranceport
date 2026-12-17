package node

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// NormalizeAddr turns user input into a dialable "host:port" string.
// Accepts hostnames, IPv4, IPv6 literals (bare or bracketed) with an optional port.
// A link-local IPv6 zone ("fe80::1%eth0") is preserved.
func NormalizeAddr(in string, defaultPort int) (string, error) {
	in = strings.TrimSpace(in)

	if in == "" {
		return "", fmt.Errorf("address is empty")
	}

	if strings.ContainsAny(in, " /\\?#@") || strings.Contains(in, "://") {
		return "", fmt.Errorf("invalid address %q: enter a hostname or IP with an optional port", in)
	}

	host, port, err := splitHostPort(in, strconv.Itoa(defaultPort))
	if err != nil {
		return "", err
	}

	// zone IDs may be written percent-encoded in URLs ("%25"); accept that form
	host = strings.Replace(host, "%25", "%", 1)

	if host == "" {
		return "", fmt.Errorf("invalid address %q: host is empty", in)
	}

	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return "", fmt.Errorf("invalid port %q", port)
	}

	if err := validateHost(host, in); err != nil {
		return "", err
	}

	return net.JoinHostPort(host, port), nil
}

// splitHostPort separates the host from an optional port, which falls back to defPort.
func splitHostPort(in, defPort string) (string, string, error) {
	switch {
	case strings.HasPrefix(in, "["):
		h, p, splitErr := net.SplitHostPort(in)
		if splitErr == nil {
			return h, p, nil
		}

		// "[::1]" without port
		if strings.HasSuffix(in, "]") {
			return in[1 : len(in)-1], defPort, nil
		}

		return "", "", fmt.Errorf("invalid address %q", in)
	case strings.Count(in, ":") == 1:
		h, p, splitErr := net.SplitHostPort(in)
		if splitErr != nil {
			return "", "", fmt.Errorf("invalid address %q", in)
		}

		return h, p, nil
	}

	return in, defPort, nil
}

// validateHost checks an IPv6 literal (with optional zone) or a hostname.
func validateHost(host, in string) error {
	if !strings.Contains(host, ":") {
		if !validHostname(host) {
			return fmt.Errorf("invalid hostname %q", host)
		}

		return nil
	}

	ipPart, zone, hasZone := strings.Cut(host, "%")

	if hasZone && zone == "" {
		return fmt.Errorf("invalid IPv6 zone in %q", in)
	}

	if net.ParseIP(ipPart) == nil {
		return fmt.Errorf("invalid IPv6 address %q", host)
	}

	return nil
}

func validHostname(h string) bool {
	if len(h) > 253 {
		return false
	}

	for _, r := range h {
		if r != '.' && r != '-' && r != '_' && r <= 127 && !isASCIIAlnum(r) {
			return false
		}
	}

	return true
}
