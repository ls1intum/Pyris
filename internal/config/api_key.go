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
func NormalizeBaseURL(baseURL string) (string, bool) {
	if strings.ContainsAny(baseURL, "?#\\") || strings.IndexFunc(baseURL, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) != -1 {
		return "", false
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.User != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if strings.ContainsAny(parsed.Host, "[]") || strings.Contains(host, ":") {
		if net.ParseIP(host) == nil || !strings.Contains(host, ":") || !strings.HasPrefix(parsed.Host, "[") {
			return "", false
		}
		host = "[" + host + "]"
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return "", false
		}
		if !(parsed.Scheme == "http" && number == 80 || parsed.Scheme == "https" && number == 443) {
			host += ":" + strconv.FormatUint(number, 10)
		}
	}
	return parsed.Scheme + "://" + host + strings.TrimRight(parsed.EscapedPath(), "/"), true
}

func (k *APIKey) Permits(baseURL string) bool {
	if len(k.AllowedBaseURLs) == 0 {
		return true
	}
	requested, valid := NormalizeBaseURL(baseURL)
	if !valid {
		return false
	}
	for _, allowed := range k.AllowedBaseURLs {
		if normalized, ok := NormalizeBaseURL(allowed); ok && normalized == requested {
			return true
		}
	}
	return false
}
