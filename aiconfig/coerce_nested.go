package aiconfig

// Package-private, best-effort helpers for the nested wire values of the AI config schema (the
// "prompt" and "model_parameters" objects and the message list), complementing the scalar helpers
// in coerce.go. As there, a malformed value yields nil for that value only.

// asMap coerces v to a map[string]any. Any other type, including nil, yields nil.
func asMap(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m
}

// asSlice coerces v to a []any. Any other type, including nil, yields nil.
func asSlice(v any) []any {
	s, ok := v.([]any)
	if !ok {
		return nil
	}
	return s
}

// asStringSlice coerces v to a []string, all-or-nothing: if v is not a list, or any element is not
// a string, the whole list yields nil rather than dropping the offending element. The lists in the
// schema are allowlists, where silently reading only part of one would under- or over-permit the
// model.
//
// An empty list yields a non-nil, empty slice, so "no entries" stays distinguishable from "no
// list". Mirrors the JavaScript SDK's strArr.
func asStringSlice(v any) []string {
	items := asSlice(v)
	if items == nil {
		return nil
	}

	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil
		}
		out = append(out, s)
	}
	return out
}
