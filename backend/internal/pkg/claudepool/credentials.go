package claudepool

import (
	"encoding/base64"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	accessKeyPattern = regexp.MustCompile(`^gwak_[0-9a-fA-F]{24}$`)
	secretKeyPattern = regexp.MustCompile(`^gwsk_[a-zA-Z0-9_-]{43}$`)
)

// ValidateOrigin checks whether the value represents an HTTPS origin.
func ValidateOrigin(value string) error {
	_, err := NormalizeOrigin(value)
	return err
}

// NormalizeOrigin accepts an HTTPS origin with an optional port or single trailing slash.
func NormalizeOrigin(value string) (string, error) {
	value = strings.TrimSpace(value)
	u, err := url.Parse(value)
	invalidOrigin := errors.New("api_url must be an HTTPS origin")
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" || strings.ContainsAny(value, "?#") {
		return "", invalidOrigin
	}
	if strings.HasPrefix(u.Host, "[") {
		if !strings.Contains(u.Hostname(), ":") || net.ParseIP(u.Hostname()) == nil {
			return "", invalidOrigin
		}
	} else if strings.ContainsAny(u.Hostname(), ":[]%") {
		return "", invalidOrigin
	}
	if port := u.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return "", invalidOrigin
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", invalidOrigin
	}
	return strings.TrimSuffix(value, "/"), nil
}

func ValidateAccessKey(value string) error {
	if !accessKeyPattern.MatchString(value) {
		return errors.New("invalid gateway access key format")
	}
	return nil
}

func ValidateSecretKey(value string) error {
	secret, err := decodeSecretKey(value)
	clear(secret)
	return err
}

func decodeSecretKey(value string) ([]byte, error) {
	if secretKeyPattern.MatchString(value) {
		secret, err := base64.RawURLEncoding.Strict().DecodeString(value[len("gwsk_"):])
		if err == nil && len(secret) == 32 {
			return secret, nil
		}
		clear(secret)
	}
	return nil, errors.New("invalid gateway secret key format")
}
