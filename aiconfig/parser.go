package aiconfig

// ParseSource wraps the raw config value map handed to a Parser. It exists so fields (e.g. a
// subtype discriminator) can be added later without breaking every Parser implementation's
// signature, mirroring Java's ParseSource.
type ParseSource interface {
	// Value returns the raw, uncoerced wire map for the config being parsed.
	Value() map[string]any
}

type parseSource struct {
	value map[string]any
}

func (s parseSource) Value() map[string]any {
	return s.value
}

// NewParseSource wraps value in a ParseSource. A nil value is preserved as-is; parsers are
// expected to treat a nil or empty map as "no fields set" rather than an error.
func NewParseSource(value map[string]any) ParseSource {
	return parseSource{value: value}
}

// Parser resolves a ParseSource into a typed payload T, returning (nil, nil) when the source
// simply has no usable data, or (nil, err) when parsing fails outright. A panicking Parser is
// recovered by the caller and treated the same as an error.
type Parser[T any] interface {
	Parse(source ParseSource) (*T, error)
}

// ParserFunc adapts a plain func to Parser, the Go analog of Java's @FunctionalInterface Parser.
type ParserFunc[T any] func(source ParseSource) (*T, error)

func (f ParserFunc[T]) Parse(source ParseSource) (*T, error) {
	return f(source)
}
