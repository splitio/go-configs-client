package aiconfig

import (
	"testing"
)

func TestAsString(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"string", "hello", "hello"},
		{"empty string", "", ""},
		{"wrong type", 42, ""},
		{"nil", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := asString(c.in); got != c.want {
				t.Errorf("asString(%v) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestAsFloat64(t *testing.T) {
	if got := asFloat64(0.5); got == nil || *got != 0.5 {
		t.Errorf("asFloat64(0.5) = %v, want 0.5", got)
	}
	if got := asFloat64(5); got == nil || *got != 5.0 {
		t.Errorf("asFloat64(int 5) = %v, want 5.0", got)
	}
	if got := asFloat64(int64(5)); got == nil || *got != 5.0 {
		t.Errorf("asFloat64(int64 5) = %v, want 5.0", got)
	}
	if got := asFloat64("0.5"); got != nil {
		t.Errorf("asFloat64(string) = %v, want nil", *got)
	}
	if got := asFloat64(nil); got != nil {
		t.Errorf("asFloat64(nil) = %v, want nil", *got)
	}
}

func TestAsInt(t *testing.T) {
	if got := asInt(float64(512)); got == nil || *got != 512 {
		t.Errorf("asInt(512.0) = %v, want 512", got)
	}
	if got := asInt(100.9); got == nil || *got != 100 {
		t.Errorf("asInt(100.9) = %v, want 100 (truncation)", got)
	}
	if got := asInt(5); got == nil || *got != 5 {
		t.Errorf("asInt(int 5) = %v, want 5", got)
	}
	if got := asInt(int64(5)); got == nil || *got != 5 {
		t.Errorf("asInt(int64 5) = %v, want 5", got)
	}
	if got := asInt("100"); got != nil {
		t.Errorf("asInt(string) = %v, want nil", *got)
	}
	if got := asInt(nil); got != nil {
		t.Errorf("asInt(nil) = %v, want nil", *got)
	}
}
