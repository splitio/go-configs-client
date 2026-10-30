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

// ParseUntyped implements UntypedParser, so a ParserFunc can be passed to either form of
// GetAiConfig.
func (f ParserFunc[T]) ParseUntyped(source ParseSource) (any, error) {
	return untypedResult(f(source))
}

// UntypedParser is the non-generic counterpart of Parser, taken by the ConfigsClient.GetAiConfig
// method: Go methods cannot declare type parameters, so the method can't accept a Parser[T]. Its
// payload comes back as an any that callers recover with a type assertion.
//
// ParseUntyped follows the same contract as Parser.Parse. When there is no payload, return an
// untyped nil rather than a nil pointer: a nil pointer stored in an any reads as "payload present".
// The built-in LlmCallParser and ParserFunc implement UntypedParser; wrap any other Parser[T] with
// Untyped.
type UntypedParser interface {
	ParseUntyped(source ParseSource) (any, error)
}

// Untyped adapts a Parser[T] to UntypedParser. A nil *T from p is surfaced as an untyped nil.
func Untyped[T any](p Parser[T]) UntypedParser {
	if p == nil {
		return nil
	}
	return untypedParser[T]{parser: p}
}

type untypedParser[T any] struct {
	parser Parser[T]
}

func (u untypedParser[T]) ParseUntyped(source ParseSource) (any, error) {
	return untypedResult(u.parser.Parse(source))
}

// untypedResult boxes a typed parser result in an any, turning a nil *T into an untyped nil.
func untypedResult[T any](parsed *T, err error) (any, error) {
	if parsed == nil {
		return nil, err
	}
	return parsed, err
}
