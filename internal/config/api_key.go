package config

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// allowlist restricts nothing when it is empty. The configuration reader
// therefore rejects a list without values that the file only announces.
type allowlist []string

type APIKey struct {
	Token           string    `yaml:"token"`
	AllowedBaseURLs allowlist `yaml:"allowed_base_urls"`
}

func (c *Config) Authenticate(token string) *APIKey {
	digest := sha256.Sum256([]byte(token))
	var match *APIKey
	for i := range c.APIKeys {
		want := sha256.Sum256([]byte(c.APIKeys[i].Token))
		if subtle.ConstantTimeCompare(digest[:], want[:]) == 1 && match == nil {
			match = &c.APIKeys[i]
		}
	}
	return match
}

// NormalizeBaseURL is used only for authorization and discovery. Keep the
// unmodified installation URL for exact matches against existing vectors.
func NormalizeBaseURL(raw string) (string, bool) {
	if strings.ContainsAny(raw, "?#\\") || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) != -1 {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if strings.ContainsAny(u.Host, "[]") || strings.Contains(host, ":") {
		if net.ParseIP(host) == nil || !strings.Contains(host, ":") || !strings.HasPrefix(u.Host, "[") {
			return "", false
		}
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return "", false
		}
		if !(u.Scheme == "http" && n == 80 || u.Scheme == "https" && n == 443) {
			host += ":" + strconv.FormatUint(n, 10)
		}
	}
	return u.Scheme + "://" + host + strings.TrimRight(u.EscapedPath(), "/"), true
}

func (k *APIKey) Permits(raw string) bool {
	if len(k.AllowedBaseURLs) == 0 {
		return true
	}
	value, valid := NormalizeBaseURL(raw)
	if !valid {
		return false
	}
	for _, base := range k.AllowedBaseURLs {
		if normalized, ok := NormalizeBaseURL(base); ok && normalized == value {
			return true
		}
	}
	return false
}
