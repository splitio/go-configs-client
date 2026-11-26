package client

import (
	"fmt"
	"strings"

	"github.com/splitio/go-configs-client/aiconfig"
	localDtos "github.com/splitio/go-configs-client/dtos"
	"github.com/splitio/go-split-commons/v10/engine/evaluator"
	"github.com/splitio/go-split-commons/v10/engine/evaluator/impressionlabels"
	"github.com/splitio/go-toolkit/v5/logging"
)

// AiConfig is the result of GetAiConfig: a Config-like wrapper that additionally exposes the
// parsed payload T. It is never nil. ParsedValue() is nil whenever the config resolved to
// "control", or the caller-supplied parser returned no payload.
type AiConfig[T any] interface {
	Config
	// ParsedValue returns the parser's output, or nil when evaluation resolved to "control" or the
	// parser produced no payload (either by returning nil or by failing).
	ParsedValue() *T
}

type aiConfigImpl[T any] struct {
	variant     string
	value       map[string]interface{}
	parsedValue *T
}

func (c *aiConfigImpl[T]) Variant() string {
	return c.variant
}

func (c *aiConfigImpl[T]) Value() map[string]interface{} {
	if c.value == nil {
		return make(map[string]interface{})
	}
	return c.value
}

func (c *aiConfigImpl[T]) ParsedValue() *T {
	return c.parsedValue
}

// controlAiConfig is the wrapper returned when GetAiConfig can't even reach the fallback
// calculator: a nil parser or a client that isn't *ConfigsClient. It is indistinguishable from
// a resolved-but-empty AI config except that ParsedValue() is nil.
func controlAiConfig[T any]() AiConfig[T] {
	return &aiConfigImpl[T]{variant: "control", value: make(map[string]interface{})}
}

// evaluateAiConfig runs the shared early-exit and evaluation logic for GetAiConfig, before the
// type/subtype gate. It returns (nil, false) when the caller must return the fallback config
// (control if none is configured) immediately and track no impression: SDK destroyed, blank config
// name, empty matching key, and definition-not-found all fall here. It returns (result, track)
// otherwise.
//
// track is false only for the no-target path, where the default treatment is read straight from
// storage (mirroring getDefaultConfig) and, per spec, is never tracked as an impression regardless
// of what the caller resolves. When the SDK is not ready and a target key is provided, it returns a
// synthesized control result labeled "not ready" so that, as in GetConfig, the caller resolves the
// fallback and tracks it.
func (c *ConfigsClient) evaluateAiConfig(configName string, target *Target) (*evaluator.Result, bool) {
	if c.IsDestroyed() {
		c.logger.Warning("GetAiConfig: SDK has been destroyed, returning fallback config")
		return nil, false
	}

	if !c.IsReady() {
		c.logger.Warning("GetAiConfig: SDK is not ready, returning fallback config")
		if strings.TrimSpace(configName) == "" || target == nil || target.Key.MatchingKey == "" {
			return nil, false
		}
		return &evaluator.Result{Treatment: evaluator.Control, Label: notReadyLabel, Type: string(localDtos.ConfigTypeAI)}, true
	}

	if strings.TrimSpace(configName) == "" {
		c.logger.Error("GetAiConfig: config name cannot be blank")
		return nil, false
	}

	if target == nil {
		if c.storages.splits == nil {
			return nil, false
		}
		def := c.storages.splits.Split(configName)
		if def == nil {
			return nil, false
		}
		treatmentConfig := def.Configurations[def.DefaultTreatment]
		return &evaluator.Result{
			Treatment: def.DefaultTreatment,
			Config:    &treatmentConfig,
			Type:      def.Type,
			Subtype:   def.Subtype,
		}, false
	}

	if target.Key.MatchingKey == "" {
		c.logger.Error("GetAiConfig: target matching key cannot be empty")
		return nil, false
	}

	bucketingKey := &target.Key.MatchingKey
	if target.Key.BucketingKey != nil && *target.Key.BucketingKey != "" {
		bucketingKey = target.Key.BucketingKey
	}

	result := c.evaluator.EvaluateFeature(target.Key.MatchingKey, bucketingKey, configName, target.Attributes)
	if result == nil || strings.Contains(result.Label, impressionlabels.SplitNotFound) {
		return nil, false
	}

	return result, true
}

// resolveAiFallback returns the fallback config for configName — by-name first, then global — as
// a variant, value, and label, where label is prefixed with "fallback - " when a fallback is
// configured. With none configured it returns control, an empty value, and label unchanged.
//
// A label that already carries the prefix is returned as-is with result's own config: the
// evaluator resolves fallbacks itself for a control evaluation, so resolving again would only
// double the prefix.
func (c *ConfigsClient) resolveAiFallback(configName string, result *evaluator.Result, label string) (string, map[string]interface{}, string) {
	if result != nil && strings.HasPrefix(label, fallbackLabelPrefix) {
		return result.Treatment, c.parseConfigFromResult(result.Config), label
	}
	if c.fallbackCalculator == nil {
		return evaluator.Control, nil, label
	}

	fallback := c.fallbackCalculator.Resolve(configName, &label)
	treatment := evaluator.Control
	if fallback.Treatment != nil {
		treatment = *fallback.Treatment
	}
	if fallback.Label() != nil {
		label = *fallback.Label()
	}
	return treatment, c.parseConfigFromResult(fallback.Config), label
}

// isSupportedAiConfig reports whether result identifies an AI config of a subtype this SDK knows
// how to parse. An absent subtype on an AI-typed definition defaults to llm_call (the wire
// default; see dtos.ConfigDTO.EffectiveSubtype).
//
// Unlike Java, which enforces this at storage time via an AI-only cache partition (so a mismatch
// there is a plain DEFINITION_NOT_FOUND cache miss), Go — like JavaScript — stores every config in
// one partition and only knows the type/subtype after evaluation. Both Go and JavaScript degrade a
// mismatch to a control treatment with an "exception" label rather than dropping it silently: the
// definition genuinely exists, so its evaluation is still tracked as an impression, just with the
// parser never invoked.
func isSupportedAiConfig(result *evaluator.Result) bool {
	return result.Type == string(localDtos.ConfigTypeAI) && effectiveSubtype(result.Subtype) == string(localDtos.ConfigSubtypeLLMCall)
}

// effectiveSubtype defaults an empty subtype to llm_call, mirroring ConfigDTO.EffectiveSubtype:
// on the wire, an AI config with no subtype means llm_call (the only subtype in Phase 1).
func effectiveSubtype(subtype string) string {
	if subtype == "" {
		return string(localDtos.ConfigSubtypeLLMCall)
	}
	return subtype
}

// GetAiConfig resolves an AI config into the payload produced by parser, for the given target.
// It never returns nil: on any failure — nil client or parser, SDK destroyed or not ready, blank
// config name, or a missing definition — it returns a control wrapper with ParsedValue() == nil
// and tracks no impression.
//
// As in GetConfig, every other failure returns the fallback config for configName (control when
// none is configured): SDK destroyed or not ready, blank config name, empty matching key, a missing
// definition, a control evaluation, and a definition that isn't an AI config of a supported
// subtype. A fallback's value is run through parser like any resolved value, so ParsedValue() is
// populated whenever the fallback variant isn't control and parser accepts it.
//
// Early exits track no impression, except "not ready" with a target key, which — matching
// GetConfig — is tracked with the "not ready" label. An unsupported definition genuinely exists,
// so its evaluation is still tracked, with the "exception" label and the entity type reflecting
// the definition's real type. Labels are prefixed with "fallback - " whenever a configured
// fallback was returned.
//
// A parser that returns an error or panics degrades only ParsedValue() to nil; the treatment and
// label are left as whatever evaluation produced, since the config itself resolved fine. The
// failure is logged at Warning level. The built-in aiconfig.LlmCallParser never fails, so this
// applies to caller-supplied parsers.
//
// This is a package-level function, not a method on ConfigsClient, because Go methods cannot
// declare their own type parameters; T is inferred from parser, so callers never write it
// explicitly. ConfigsClient.GetAiConfig is the method form, with an untyped payload.
func GetAiConfig[T any](client *ConfigsClient, configName string, parser aiconfig.Parser[T], target *Target, evaluationOptions *EvaluationOptions) AiConfig[T] {
	if client == nil || parser == nil {
		return controlAiConfig[T]()
	}

	result, track := client.evaluateAiConfig(configName, target)
	if result == nil {
		treatment, value, _ := client.resolveAiFallback(configName, nil, "")
		return newAiConfig(client.logger, configName, parser, treatment, value)
	}

	treatment, label := result.Treatment, result.Label
	var value map[string]interface{}
	switch {
	case treatment == evaluator.Control:
		treatment, value, label = client.resolveAiFallback(configName, result, label)
	case !isSupportedAiConfig(result):
		treatment, value, label = client.resolveAiFallback(configName, nil, impressionlabels.Exception)
	default:
		value = client.parseConfigFromResult(result.Config)
	}

	if track {
		result.Treatment = treatment
		result.Label = label
		client.recordImpression(configName, target, result, evaluationOptions)
	}

	return newAiConfig(client.logger, configName, parser, treatment, value)
}

// newAiConfig wraps a resolved variant and value, running parser over value unless the variant is
// control, which never carries a parsed payload.
func newAiConfig[T any](logger logging.LoggerInterface, configName string, parser aiconfig.Parser[T], treatment string, value map[string]interface{}) AiConfig[T] {
	var parsedValue *T
	if treatment != evaluator.Control {
		parsedValue = resolveTyped(logger, configName, parser, value)
	}
	return &aiConfigImpl[T]{variant: treatment, value: value, parsedValue: parsedValue}
}

// resolveTyped runs parser.Parse over value, recovering a panic and treating it the same as a
// returned error: both degrade to a nil payload. Neither touches the label — the config itself
// resolved fine, the parser just couldn't produce a payload from it.
//
// The failure is not invisible, though: an error or panic is logged at Warning level, like the
// other degraded paths of GetAiConfig, so a nil ParsedValue() can be diagnosed. Logging never
// changes the returned payload, the variant or the impression. The built-in LlmCallParser never
// fails, so this only ever reports a caller-supplied parser.
func resolveTyped[T any](logger logging.LoggerInterface, configName string, parser aiconfig.Parser[T], value map[string]interface{}) *T {
	var parsed *T
	func() {
		defer func() {
			if r := recover(); r != nil {
				parsed = nil
				if logger != nil {
					logger.Warning(fmt.Sprintf("GetAiConfig: parser panicked for config %q, ParsedValue() will be nil: %v", configName, r))
				}
			}
		}()
		var err error
		parsed, err = parser.Parse(aiconfig.NewParseSource(value))
		if err != nil {
			// An error discards whatever payload came with it, like a panic does.
			parsed = nil
			if logger != nil {
				logger.Warning(fmt.Sprintf("GetAiConfig: parser failed for config %q, ParsedValue() will be nil: %v", configName, err))
			}
		}
	}()

	return parsed
}

// UntypedAiConfig is the result of the ConfigsClient.GetAiConfig method: an AiConfig whose payload
// is returned as an any, to be recovered with a type assertion (a *aiconfig.LlmCall for the
// built-in parser). It is never nil, and ParsedValue() is nil in the same cases as
// AiConfig.ParsedValue().
type UntypedAiConfig interface {
	Config
	// ParsedValue returns the parser's output, or nil when evaluation resolved to "control" or the
	// parser produced no payload (either by returning nil or by failing).
	ParsedValue() any
}

type untypedAiConfigImpl struct {
	AiConfig[any]
}

func (c untypedAiConfigImpl) ParsedValue() any {
	if parsed := c.AiConfig.ParsedValue(); parsed != nil {
		return *parsed
	}
	return nil
}

// erasedParser adapts an UntypedParser to Parser[any], so the method form can reuse the generic
// GetAiConfig unchanged.
type erasedParser struct {
	parser aiconfig.UntypedParser
}

func (p erasedParser) Parse(source aiconfig.ParseSource) (*any, error) {
	parsed, err := p.parser.ParseUntyped(source)
	if parsed == nil {
		return nil, err
	}
	return &parsed, err
}

// GetAiConfig is the method form of the package-level GetAiConfig, for callers that prefer not to
// pass the client as an argument. It behaves identically — same fallbacks, impressions, and
// failure handling — except that the payload comes back untyped: Go methods cannot declare type
// parameters, so parser is an aiconfig.UntypedParser and ParsedValue() returns an any.
//
//	res := cli.GetAiConfig("my_ai_config", aiconfig.LlmCallParserInstance, target, nil)
//	llmCall, ok := res.ParsedValue().(*aiconfig.LlmCall)
func (c *ConfigsClient) GetAiConfig(configName string, parser aiconfig.UntypedParser, target *Target, evaluationOptions *EvaluationOptions) UntypedAiConfig {
	var typed aiconfig.Parser[any]
	if parser != nil {
		typed = erasedParser{parser: parser}
	}
	return untypedAiConfigImpl{AiConfig: GetAiConfig(c, configName, typed, target, evaluationOptions)}
}
