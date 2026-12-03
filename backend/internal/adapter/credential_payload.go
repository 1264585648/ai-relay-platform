package adapter

import (
	"encoding/json"
	"strings"
)

// decodeCredentialObject accepts the JSON credential envelopes used by cloud
// providers. A small key=value fallback keeps imports from older supplier
// exports compatible without ever logging the credential contents.
func decodeCredentialObject(raw string) (map[string]any, bool) {
	var obj map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &obj) == nil && obj != nil {
		return obj, true
	}
	obj = map[string]any{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == ',' || r == ';' }) {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 {
			obj[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}
	return obj, len(obj) > 0
}

func credentialString(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := obj[key]; ok {
			switch v := value.(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			case json.Number:
				return v.String()
			}
		}
	}
	return ""
}

func credentialObject(obj map[string]any, keys ...string) (map[string]any, bool) {
	for _, key := range keys {
		if value, ok := obj[key]; ok {
			switch v := value.(type) {
			case map[string]any:
				return v, true
			case string:
				var nested map[string]any
				if json.Unmarshal([]byte(v), &nested) == nil && nested != nil {
					return nested, true
				}
			}
		}
	}
	return nil, false
}

