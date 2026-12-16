package applekit

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxAdamIdLength = 19
)

var adamIdPathPattern = regexp.MustCompile(`(?i)(?:^|/)id(\d+)(?:$|/)`)

// ParseAppStoreId reads the numeric adam id from an App Store URL
// (for example https://apps.apple.com/ru/app/name/id123456789) or a plain id.
func ParseAppStoreId(value string) (int64, bool) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 1_024 {
		return 0, false
	}
	if strings.Trim(value, "0123456789") == "" {
		return parseAdamId(value)
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return 0, false
	}
	host := strings.ToLower(u.Hostname())
	if host != "apps.apple.com" && host != "itunes.apple.com" {
		return 0, false
	}
	if match := adamIdPathPattern.FindStringSubmatch(u.Path); len(match) == 2 {
		return parseAdamId(match[1])
	}
	if id := u.Query().Get("id"); id != "" {
		return parseAdamId(id)
	}
	return 0, false
}

func parseAdamId(value string) (int64, bool) {
	if value == "" || len(value) > maxAdamIdLength || len(value) > 1 && value[0] == '0' || strings.Trim(value, "0123456789") != "" {
		return 0, false
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}
