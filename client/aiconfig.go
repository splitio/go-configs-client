package client

import (
	"strings"

	"github.com/splitio/go-configs-client/aiconfig"
	localDtos "github.com/splitio/go-configs-client/dtos"
	"github.com/splitio/go-split-commons/v10/engine/evaluator"
	"github.com/splitio/go-split-commons/v10/engine/evaluator/impressionlabels"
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

// controlAiConfig is the wrapper returned for every early-exit failure GetAiConfig can have:
// destroyed, not ready, blank name, nil parser, foreign client, or definition not found. It is
// indistinguishable from a resolved-but-empty AI config except that ParsedValue() is nil.
func controlAiConfig[T any]() AiConfig[T] {
	return &aiConfigImpl[T]{variant: "control", value: make(map[string]interface{})}
}

// evaluateAiConfig runs the shared early-exit and evaluation logic for GetAiConfig, before the
// type/subtype gate. It returns (nil, false) when the caller must return a control wrapper
// immediately and track no impression: SDK destroyed, SDK not ready, blank config name, and
// definition-not-found all fall here. It returns (result, hasTarget) otherwise; hasTarget is
// false only for the no-target path, where the default treatment is read straight from storage
// (mirroring getDefaultConfig) and, per spec, is never tracked as an impression regardless of
// what the caller resolves.
//
// Unlike GetConfig, no fallback config is applied on any of these early exits: fallback configs
// are not defined for AI configs.
func (c *ConfigsClientImpl) evaluateAiConfig(configName string, target *Target) (*evaluator.Result, bool) {
	if c.IsDestroyed() {
		c.logger.Warning("GetAiConfig: SDK has been destroyed, returning control")
		return nil, false
	}

	if !c.IsReady() {
		c.logger.Warning("GetAiConfig: SDK is not ready, returning control")
		return nil, false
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
// It never returns nil: on any failure — SDK destroyed or not ready, blank config name, nil
// parser, a client that isn't *ConfigsClientImpl, or a missing definition — it returns a control
// wrapper with ParsedValue() == nil and tracks no impression.
//
// A definition that exists but isn't an AI config of a supported subtype is handled differently,
// matching JavaScript: the treatment is downgraded to "control" with an "exception" label, but
// since the definition genuinely exists, the evaluation is still tracked as an impression (with
// the entity type reflecting the definition's real type) — the parser is simply never invoked.
//
// A parser that returns an error or panics degrades only ParsedValue() to nil; the treatment and
// label are left as whatever evaluation produced, since the config itself resolved fine.
//
// Unlike GetConfig, fallback configs are not applied.
//
// This is a package-level function, not a method on ConfigsClient, because Go methods cannot
// declare their own type parameters; T is inferred from parser, so callers never write it
// explicitly.
func GetAiConfig[T any](client ConfigsClient, configName string, parser aiconfig.Parser[T], target *Target, evaluationOptions *EvaluationOptions) AiConfig[T] {
	if parser == nil {
		return controlAiConfig[T]()
	}

	impl, ok := client.(*ConfigsClientImpl)
	if !ok {
		return controlAiConfig[T]()
	}

	result, hasTarget := impl.evaluateAiConfig(configName, target)
	if result == nil {
		return controlAiConfig[T]()
	}

	treatment := result.Treatment
	label := result.Label
	var parsedValue *T
	var value map[string]interface{}
	switch {
	case treatment == evaluator.Control:
		// Control resolves no config; the label already reflects the real reason.
	case !isSupportedAiConfig(result):
		treatment = evaluator.Control
		label = impressionlabels.Exception
	default:
		value = impl.parseConfigFromResult(result.Config)
		parsedValue, label = resolveTyped(parser, value, label)
	}

	if hasTarget {
		result.Treatment = treatment
		result.Label = label
		impl.recordImpression(configName, target, result, evaluationOptions)
	}

	return &aiConfigImpl[T]{variant: treatment, value: value, parsedValue: parsedValue}
}

// resolveTyped runs parser.Parse over value, recovering a panic and treating it the same as a
// returned error: both degrade to a nil payload, but the label is left untouched either way —
// the config itself resolved fine, the parser just couldn't produce a payload from it.
func resolveTyped[T any](parser aiconfig.Parser[T], value map[string]interface{}, label string) (*T, string) {
	var parsed *T
	func() {
		defer func() {
			if r := recover(); r != nil {
				parsed = nil
			}
		}()
		parsed, _ = parser.Parse(aiconfig.NewParseSource(value))
	}()

	return parsed, label
}
