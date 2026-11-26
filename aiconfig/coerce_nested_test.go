package aiconfig

import (
	"reflect"
	"testing"
)

func TestAsMap(t *testing.T) {
	in := map[string]any{"a": 1}
	if got := asMap(in); !reflect.DeepEqual(got, in) {
		t.Errorf("asMap(map) = %v, want %v", got, in)
	}
	for _, bad := range []any{nil, "x", 1, []any{}} {
		if got := asMap(bad); got != nil {
			t.Errorf("asMap(%v) = %v, want nil", bad, got)
		}
	}
}

func TestAsSlice(t *testing.T) {
	in := []any{1, "a"}
	if got := asSlice(in); !reflect.DeepEqual(got, in) {
		t.Errorf("asSlice(slice) = %v, want %v", got, in)
	}
	for _, bad := range []any{nil, "x", 1, map[string]any{}} {
		if got := asSlice(bad); got != nil {
			t.Errorf("asSlice(%v) = %v, want nil", bad, got)
		}
	}
}
