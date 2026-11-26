package aiconfig

// Package-private, best-effort coercion helpers used by fromConfigValue. A malformed value never
// affects sibling fields; it yields the zero value / nil for that field only.

// asString coerces v to a string. Any other type yields "".
func asString(v any) string {
	s, _ := asStringOK(v)
	return s
}

// asStringOK coerces v to a string, also reporting whether v was a string at all. It tells an
// absent or malformed value apart from an empty one, which resolving the two schemas needs: an
// explicitly empty "prompt"."system" is a value the config supplies, so it wins over the legacy
// "system_prompt", whereas a missing or non-string one falls back to it.
func asStringOK(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// asFloat64 coerces v to *float64. encoding/json always produces float64 for JSON numbers; int
// and int64 are accepted too, for values built directly (e.g. in tests). Any other type yields nil.
func asFloat64(v any) *float64 {
	switch n := v.(type) {
	case float64:
		return &n
	case int:
		f := float64(n)
		return &f
	case int64:
		f := float64(n)
		return &f
	default:
		return nil
	}
}

// asInt coerces v to *int, truncating toward zero (matching Java's Number.intValue()). Any other
// type yields nil.
func asInt(v any) *int {
	switch n := v.(type) {
	case float64:
		i := int(n)
		return &i
	case int:
		return &n
	case int64:
		i := int(n)
		return &i
	default:
		return nil
	}
}
