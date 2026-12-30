package registry

import (
	"strings"
)

// Parameters are quoted strings, which can contain commas, or bare tokens.
func bearerParams(challenges []string) (map[string]string, bool) {
	for _, c := range challenges {
		scheme, rest, _ := strings.Cut(strings.TrimSpace(c), " ")
		if !strings.EqualFold(scheme, "bearer") {
			continue
		}
		params := map[string]string{}
		for rest = strings.TrimLeft(rest, " ,"); rest != ""; rest = strings.TrimLeft(rest, " ,") {
			key, after, ok := strings.Cut(rest, "=")
			if !ok {
				break
			}
			var value string
			value, rest = quotedOrToken(after)
			params[strings.ToLower(strings.TrimSpace(key))] = value
		}
		return params, true
	}
	return nil, false
}

func quotedOrToken(s string) (value, rest string) {
	if !strings.HasPrefix(s, `"`) {
		value, rest, _ = strings.Cut(s, ",")
		return strings.TrimSpace(value), rest
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		case s[i] == '"':
			return b.String(), s[i+1:]
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String(), ""
}
