package config

// This file authenticates an Artemis installation and compares its address with
// the addresses that belong to the key.

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// allowlist is a list that restricts nothing when it is empty. An operator who
// writes only the name of the setting and forgets the values would therefore
// remove the restriction. The YAML reader refuses such a list, see [normalize].
type allowlist []string

// APIKey is one entry of api_keys: the secret of an Artemis installation.
type APIKey struct {
	// Token is the complete value of the Authorization header.
	Token string `yaml:"token"`
	// AllowedBaseURLs are the Artemis addresses that the key may name in a
	// request. Empty means all addresses.
	AllowedBaseURLs allowlist `yaml:"allowed_base_urls"`
}

// Authenticate returns the first configured key with this token, or nil if
// there is none.
//
// It compares hashes in constant time and always looks at all keys, so that the
// response time tells nothing about a configured token.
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

// NormalizeBaseURL returns the address of an Artemis installation in a form
// that can be compared: scheme and host in lower case, no default port and no
// slash at the end. The result is false if baseURL is not a plain HTTP or HTTPS
// address. Credentials, a query and a fragment are not allowed.
//
// Use the result only to compare addresses. Rows in the vector database are
// stored under the address exactly as Artemis sent it, and a query has to use
// the same text.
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

// Permits reports whether a request with this key may act for the installation
// at baseURL.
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
