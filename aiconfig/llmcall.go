package aiconfig

// LlmCall is the any-provider LLM-call payload: the seven fields common to every provider, each
// unset (nil for numeric fields, "" for strings) when the wire value is absent or fails coercion.
type LlmCall struct {
	Provider     string
	Model        string
	SystemPrompt string
	UserPrompt   string
	Temperature  *float64
	TopP         *float64
	MaxTokens    *int
}

// LlmCallParser is the built-in Parser for LlmCall. Use LlmCallParserInstance, or a zero
// LlmCallParser{}; both behave identically since the type holds no state.
type LlmCallParser struct{}

// LlmCallParserInstance is the shared LlmCallParser value, mirroring Java's LlmCallParser.INSTANCE.
var LlmCallParserInstance = LlmCallParser{}

// Parse builds an LlmCall from source. A nil source, or a source with a nil/empty value map, is
// not an error: it yields a non-nil LlmCall with every field unset.
func (LlmCallParser) Parse(source ParseSource) (*LlmCall, error) {
	var value map[string]any
	if source != nil {
		value = source.Value()
	}

	raw := fromConfigValue(value)
	return &LlmCall{
		Provider:     raw.provider,
		Model:        raw.model,
		SystemPrompt: raw.systemPrompt,
		UserPrompt:   raw.userPrompt,
		Temperature:  raw.temperature,
		TopP:         raw.topP,
		MaxTokens:    raw.maxTokens,
	}, nil
}

// ParseUntyped implements UntypedParser, so LlmCallParserInstance can also be passed to the
// ConfigsClient.GetAiConfig method. The payload is a *LlmCall.
func (p LlmCallParser) ParseUntyped(source ParseSource) (any, error) {
	return untypedResult(p.Parse(source))
}
