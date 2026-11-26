package aiconfig

// LlmCall is the any-provider LLM-call payload. It models the whole LLM-call schema except
// "guardrails", which is not exposed yet and stays reachable through the config's raw value
// (AiConfig.Value()), along with any provider-specific key the schema does not define.
//
// Every field is optional, so an unset one — nil for pointers and slices, "" for strings — means
// the config does not govern it and the caller's own default applies. A field whose wire value is
// of an unexpected type is unset as well, which never affects its siblings.
//
// The five fields of the legacy schema are kept as deprecated aliases of their counterparts here.
// Each pair is resolved together, from the current field when it holds a valid value and from the
// legacy one otherwise, so the two always agree and a caller can read either. This mirrors the
// JavaScript SDK's LlmCall.
type LlmCall struct {
	// Provider is the LLM provider ("provider"), e.g. "anthropic".
	Provider string
	// Model is the provider's model ID ("model").
	Model string
	// Effort is the reasoning effort ("effort"), exactly as received: it is not validated against
	// a set of levels nor normalized (no case folding or trimming). "low", "medium" and "high" are
	// the known values, and the schema allows any other string. It is always top-level, never a
	// "model_parameters" key.
	Effort string
	// Prompt is the prompt to send ("prompt"). It is nil only when the config supplies neither a
	// system prompt nor a message list, in either schema.
	Prompt *Prompt
	// Limits are the budgets that bound a run or a session ("limits"), which the SDK only reports:
	// enforcing them is up to the caller. It is non-nil whenever the config carries a "limits"
	// object, even an empty one.
	Limits *Limits
	// ModelParameters are the parameters to pass to the provider as-is ("model_parameters"), under
	// the provider's own key names. The SDK interprets only the three it aliases below; every other
	// key is carried through untouched.
	//
	// It is a copy, safe for the caller to modify, and it always agrees with Temperature, MaxTokens
	// and TopP: a parameter resolved from the legacy schema is written into it, and one whose nested
	// value was malformed is replaced by the legacy value that stood in for it. It is therefore
	// non-nil whenever any of those three resolved, even if the config carries no
	// "model_parameters" object at all.
	ModelParameters map[string]any
	// Tools is the allowlist of tools the model may call ("tools"). A nil Tools means the config
	// does not restrict tools, which is not the same as a non-nil Tools with an empty Allowed:
	// that one allows none.
	Tools *Tools
	// CustomProperties are complementary app-side values ("custom_properties"), never sent to the
	// LLM. The SDK does not interpret them.
	CustomProperties map[string]any

	// SystemPrompt is the system prompt.
	//
	// Deprecated: it will be removed in the next breaking change. Use Prompt.System instead, which
	// is an alias. Set from "prompt"."system" when valid, or else from the legacy "system_prompt".
	SystemPrompt string
	// UserPrompt is the user prompt.
	//
	// Deprecated: it will be removed in the next breaking change. Use Prompt.Messages instead:
	// this is an alias of the content of its last message with role "user". A conversation whose
	// last turns are not the user's still resolves to that message, and one with no user message
	// at all leaves this unset.
	UserPrompt string
	// Temperature is the sampling temperature.
	//
	// Deprecated: it will be removed in the next breaking change. Use
	// ModelParameters["temperature"] instead, which is an alias.
	Temperature *float64
	// MaxTokens is the per-call token cap.
	//
	// Deprecated: it will be removed in the next breaking change. Use
	// ModelParameters["max_tokens"] instead, which is an alias. A provider that spells it
	// differently, such as OpenAI's reasoning models with "max_completion_tokens", leaves this
	// unset — that key is carried in ModelParameters but not aliased here.
	MaxTokens *int
	// TopP is the nucleus-sampling threshold.
	//
	// Deprecated: it will be removed in the next breaking change. Use ModelParameters["top_p"]
	// instead, which is an alias.
	TopP *float64
}

// Prompt is the prompt of an LLM call ("prompt"): a system prompt and a conversation.
type Prompt struct {
	// System is the system prompt ("prompt"."system"), or the legacy "system_prompt".
	System string
	// Messages is the conversation ("prompt"."messages"), in order, or a single user message built
	// from the legacy "user_prompt". It is nil when the config supplies no usable message list;
	// note that a non-nil, empty Messages is a conversation the config deliberately left empty.
	//
	// The list is all-or-nothing: one entry that is not an object, or whose "role" or "content" is
	// not a string, discards the whole list rather than being skipped, since a partially read
	// conversation would silently change the call. The legacy "user_prompt" then stands in for it
	// if present.
	Messages []Message
}

// Message is one turn of a conversation ("prompt"."messages"[]).
type Message struct {
	// Role is the message's author ("role"), exactly as received and not normalized. "user" and
	// "assistant" are the known roles, and the schema allows any role the provider defines.
	Role string
	// Content is the message's text ("content").
	Content string
}

// Limits are the budgets of an LLM call ("limits"). The schema defines the fields below and allows
// any other key, each holding a number or a string.
type Limits struct {
	// MaxRunTokens is the token budget for one user request, across all of its model calls.
	MaxRunTokens *int
	// MaxSessionTokens is the token budget for a whole conversation.
	MaxSessionTokens *int
	// MaxSteps is the cap on model calls in one run.
	MaxSteps *int
	// FallbackResponse is the response to send when a budget is exhausted.
	FallbackResponse string
	// Extra holds every other key of the object, verbatim, with the number or string the config
	// gave it; a key of any other type is dropped. One of the keys above whose value is of the
	// other allowed type — "max_steps" as a string, say — is not promoted to its field and is kept
	// here instead, so nothing the config set is lost.
	Extra map[string]any
}

// Tools is the tool allowlist of an LLM call ("tools").
type Tools struct {
	// Allowed lists the tool names the model may call ("tools"."allowed"). It is all-or-nothing:
	// one non-string entry discards the list, leaving LlmCall.Tools nil, since a partially read
	// allowlist would under- or over-permit the model.
	Allowed []string
}

// LlmCallParser is the built-in Parser for LlmCall. Use LlmCallParserInstance, or a zero
// LlmCallParser{}; both behave identically since the type holds no state.
type LlmCallParser struct{}

// LlmCallParserInstance is the shared LlmCallParser value, mirroring Java's LlmCallParser.INSTANCE.
var LlmCallParserInstance = LlmCallParser{}

var (
	_ Parser[LlmCall] = LlmCallParser{}
	_ UntypedParser   = LlmCallParser{}
)

// Parse builds an LlmCall from source. It never fails: every field of the schema is optional, so
// there is nothing a config can omit that would make it invalid. A nil source, or a source with a
// nil/empty value map, is not an error either: it yields a non-nil LlmCall with every field unset.
//
// Parsing is best-effort per field. A field that is absent, null, or of the wrong type binds as
// unset without affecting its siblings, and keys the parser does not recognize are ignored. Both
// schemas are read — the current one's "prompt" and "model_parameters" objects, and the legacy
// "system_prompt"/"user_prompt"/"temperature"/"max_tokens"/"top_p" — with each pair of aliases
// resolved together. See fromConfigValue.
func (LlmCallParser) Parse(source ParseSource) (*LlmCall, error) {
	var value map[string]any
	if source != nil {
		value = source.Value()
	}

	return fromConfigValue(value), nil
}

// ParseUntyped implements UntypedParser, so LlmCallParserInstance can also be passed to the
// ConfigsClient.GetAiConfig method. The payload is a *LlmCall.
func (p LlmCallParser) ParseUntyped(source ParseSource) (any, error) {
	return untypedResult(p.Parse(source))
}
