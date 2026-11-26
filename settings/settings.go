// Package settings contains configuration structures used to setup the SDK
package settings

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine/grammar/constants"
	"github.com/splitio/go-toolkit/v5/logging"
)

const (
	// InMemoryStandAlone mode
	InMemoryStandAlone = "inmemory-standalone"

	// Max Flag name length
	MaxFlagNameLength = 100
	// Max Treatment length
	MaxTreatmentLength = 100
	// Treatment regexp
	TreatmentRegexp = "^[0-9]+[.a-zA-Z0-9_-]*$|^[a-zA-Z]+[a-zA-Z0-9_-]*$"

	// SyncModeStreaming synchronizes with the backend via streaming (SSE), falling back to polling on failure
	SyncModeStreaming = "streaming"
	// SyncModePolling synchronizes with the backend via polling only
	SyncModePolling = "polling"
	// SyncModeSingleSync fetches configuration once at initialization (retrying on failure per
	// RetryEnabled) and never synchronizes again: no streaming connection and no polling.
	// Impressions and events are still reported.
	SyncModeSingleSync = "singleSync"
)

// MS1: Internal matcher rules (not user-configurable).
// IN_SPLIT_TREATMENT is intentionally absent: configs have no dependencies, so it is handled as an unsupported matcher.
var configRules = []string{constants.MatcherTypeAllKeys, constants.MatcherTypeInSegment, constants.MatcherTypeWhitelist, constants.MatcherTypeEqualTo, constants.MatcherTypeGreaterThanOrEqualTo, constants.MatcherTypeLessThanOrEqualTo, constants.MatcherTypeBetween,
	constants.MatcherTypeEqualToSet, constants.MatcherTypePartOfSet, constants.MatcherTypeContainsAllOfSet, constants.MatcherTypeContainsAnyOfSet, constants.MatcherTypeStartsWith, constants.MatcherTypeEndsWith, constants.MatcherTypeContainsString,
	constants.MatcherTypeEqualToBoolean, constants.MatcherTypeMatchesString, constants.MatcherEqualToSemver, constants.MatcherTypeGreaterThanOrEqualToSemver, constants.MatcherTypeLessThanOrEqualToSemver, constants.MatcherTypeBetweenSemver, constants.MatcherTypeInListSemver,
	constants.MatcherTypeInRuleBasedSegment}
var ruleBasedSegmentRules = []string{constants.MatcherTypeAllKeys, constants.MatcherTypeInSegment, constants.MatcherTypeWhitelist, constants.MatcherTypeEqualTo, constants.MatcherTypeGreaterThanOrEqualTo, constants.MatcherTypeLessThanOrEqualTo, constants.MatcherTypeBetween,
	constants.MatcherTypeEqualToSet, constants.MatcherTypePartOfSet, constants.MatcherTypeContainsAllOfSet, constants.MatcherTypeContainsAnyOfSet, constants.MatcherTypeStartsWith, constants.MatcherTypeEndsWith, constants.MatcherTypeContainsString,
	constants.MatcherTypeEqualToBoolean, constants.MatcherTypeMatchesString, constants.MatcherEqualToSemver, constants.MatcherTypeGreaterThanOrEqualToSemver, constants.MatcherTypeLessThanOrEqualToSemver, constants.MatcherTypeBetweenSemver, constants.MatcherTypeInListSemver,
	constants.MatcherTypeInRuleBasedSegment}

// GetConfigRules returns the internal config matcher rules (MS1: not user-configurable)
func GetConfigRules() []string {
	return configRules
}

// GetRuleBasedSegmentRules returns the internal rule-based segment matcher rules (MS1: not user-configurable)
func GetRuleBasedSegmentRules() []string {
	return ruleBasedSegmentRules
}

// ConfigsClientSettings struct ...
// struct used to setup a Configs SDK client.
//
// MS1 Public Parameters (user-configurable):
// - BlockUntilReady: Timeout in seconds for SDK ready (-1 for indefinite, or >= 1)
// - LoggerConfig: Logger configuration (logLevel: NONE, ERROR, WARN, INFO, DEBUG)
// - TaskPeriods: Polling and push rates
// - Advanced: Advanced configuration (URLs, queue size, fallback configs)
type ConfigsClientSettings struct {
	// MS1 Public fields (user-configurable)
	BlockUntilReady int                   // Timeout in seconds (-1 for indefinite, >= 1)
	LoggerConfig    logging.LoggerOptions // Logger configuration (logLevel)
	TaskPeriods     TaskPeriods           // Polling and push rates
	Advanced        AdvancedConfig        // Advanced configuration
}

// TaskPeriods struct is used to configure the period for each synchronization task
// MS1 Public fields (user-configurable): PollingRate, PushRate
type TaskPeriods struct {
	PollingRate int // Polling rate for configs, segments, and RBS refresh (seconds)
	PushRate    int // Push rate for events and impressions (seconds)
}

// FallbackConfig represents a single fallback config entry with variant and value
type FallbackConfig struct {
	Variant string                 `json:"variant"`
	Value   map[string]interface{} `json:"value"`
}

// FallbackConfigs contains global and per-config fallback settings
type FallbackConfigs struct {
	Global *FallbackConfig           `json:"global"`
	ByName map[string]FallbackConfig `json:"byName"`
}

// AdvancedConfig exposes more configurable parameters that can be used to further tailor the sdk to the user's needs
// MS1 public fields:
// - HTTPTimeout - Timeout for HTTP requests when doing synchronization
// - AuthServiceURL - URL for authentication service
// - ConfigsURL - URL for configs service
// - EventsURL - URL for events service
// - QueueSize - Queue size for events and impressions (must be >= 1000)
// - AuthFetchAttemptPeriod - Period to wait before retrying auth fetch after all retries exhausted (default: 2 hours)
// - RetryEnabled - Enable/disable retry logic
// - FallbackConfigs - Fallback configurations to use when evaluation fails
// - SyncMode - Sync mode with the backend: SyncModeStreaming (default), SyncModePolling or
// SyncModeSingleSync. Values match exactly (case-sensitive); an empty value means the default and an
// unknown value falls back to the default with a warning. With SyncModeSingleSync, PollingRate and
// StreamingURL are ignored, while PushRate, QueueSize, EventsURL and RetryEnabled still apply.
// - StreamingURL - Base URL for the streaming (SSE) service
type AdvancedConfig struct {
	HTTPTimeout            int
	AuthServiceURL         string
	ConfigsURL             string
	EventsURL              string
	QueueSize              int           // Queue size for events and impressions (must be >= 1000)
	AuthFetchAttemptPeriod time.Duration // Period to wait before retrying auth after all retries exhausted
	RetryEnabled           bool
	FallbackConfigs        *FallbackConfigs // Fallback configurations for when evaluation fails
	SyncMode               string           // Sync mode with the backend: SyncModeStreaming (default), SyncModePolling or SyncModeSingleSync
	StreamingURL           string           // Base URL for the streaming (SSE) service
}

// Default returns a ConfigsClientSettings struct with all the default values
func Default() *ConfigsClientSettings {
	return &ConfigsClientSettings{
		// MS1 Public fields
		BlockUntilReady: 10, // MS1: Default timeout 10 seconds
		LoggerConfig:    logging.LoggerOptions{},
		TaskPeriods: TaskPeriods{
			PollingRate: defaultTaskPeriod, // 60 seconds for configs/segments polling
			PushRate:    defaultTaskPeriod, // 60 seconds for events/impressions push
		},
		Advanced: AdvancedConfig{
			HTTPTimeout:            defaultHTTPTimeout,
			AuthServiceURL:         "https://auth.split.io",    // MS1: Default auth endpoint
			ConfigsURL:             "https://configs.split.io", // MS1: Default configs endpoint
			EventsURL:              "https://events.split.io",  // MS1: Default events endpoint
			QueueSize:              10000,                      // Queue size for events and impressions
			AuthFetchAttemptPeriod: 2 * time.Hour,              // Default: 2 hours between auth retry attempts
			RetryEnabled:           true,
			SyncMode:               defaultSyncMode,
			StreamingURL:           defaultStreamingServiceURL, // Default streaming endpoint
		},
	}
}

func SanitizeGlobalFallbackTreatment(global *dtos.FallbackTreatment, logger logging.LoggerInterface) *dtos.FallbackTreatment {
	if global == nil {
		return nil
	}
	if !isValidTreatment(global) {
		logger.Error(fmt.Sprintf("Fallback treatments - Discarded global fallback: Invalid treatment (max %d chars and comply with %s)", MaxTreatmentLength, TreatmentRegexp))
		return nil
	}
	return &dtos.FallbackTreatment{
		Treatment: global.Treatment,
		Config:    global.Config,
	}
}

func isValidTreatment(fallbackTreatment *dtos.FallbackTreatment) bool {
	if fallbackTreatment == nil || fallbackTreatment.Treatment == nil {
		return false
	}
	value := *fallbackTreatment.Treatment
	pattern := regexp.MustCompile(TreatmentRegexp)
	return len(value) <= MaxTreatmentLength && pattern.MatchString(value)
}

func SanitizeByFlagFallBackTreatment(byFlag map[string]dtos.FallbackTreatment, logger logging.LoggerInterface) map[string]dtos.FallbackTreatment {
	sanitized := map[string]dtos.FallbackTreatment{}
	if len(byFlag) == 0 {
		return sanitized
	}
	for flagName, treatment := range byFlag {
		if !isValidFlagName(&flagName) {
			logger.Error(fmt.Sprintf("Fallback treatments - Discarded flag: Invalid flag name (max %d chars, no spaces)", MaxFlagNameLength))
			continue
		}
		if !isValidTreatment(&treatment) {
			logger.Error(fmt.Sprintf("Fallback treatments - Discarded global fallback: Invalid treatment (max %d chars and comply with %s)", MaxTreatmentLength, TreatmentRegexp))
			continue
		}
		sanitized[flagName] = dtos.FallbackTreatment{
			Treatment: treatment.Treatment,
			Config:    treatment.Config,
		}
	}
	return sanitized
}

func isValidFlagName(flagName *string) bool {
	if flagName == nil {
		return false
	}
	return len(*flagName) <= MaxFlagNameLength && !strings.Contains(*flagName, " ")
}

// ConvertFallbackConfigsToTreatmentConfig converts FallbackConfigs to dtos.FallbackTreatmentConfig
// for use with the commons evaluator
func ConvertFallbackConfigsToTreatmentConfig(fallbackConfigs *FallbackConfigs, logger logging.LoggerInterface) *dtos.FallbackTreatmentConfig {
	if fallbackConfigs == nil {
		return nil
	}

	config := &dtos.FallbackTreatmentConfig{}

	// Convert Global fallback
	if fallbackConfigs.Global != nil {
		global := convertFallbackConfigToTreatment(fallbackConfigs.Global, logger)
		config.GlobalFallbackTreatment = SanitizeGlobalFallbackTreatment(global, logger)
	}

	// Convert ByName fallbacks
	if len(fallbackConfigs.ByName) > 0 {
		byFlag := make(map[string]dtos.FallbackTreatment)
		for name, fallbackConfig := range fallbackConfigs.ByName {
			treatment := convertFallbackConfigToTreatment(&fallbackConfig, logger)
			if treatment != nil {
				byFlag[name] = *treatment
			}
		}
		config.ByFlagFallbackTreatment = SanitizeByFlagFallBackTreatment(byFlag, logger)
	}

	return config
}

// convertFallbackConfigToTreatment converts a FallbackConfig to dtos.FallbackTreatment
func convertFallbackConfigToTreatment(fallbackConfig *FallbackConfig, logger logging.LoggerInterface) *dtos.FallbackTreatment {
	if fallbackConfig == nil {
		return nil
	}

	// Convert variant to treatment
	treatment := fallbackConfig.Variant

	// Stringify the value map to JSON for the Config field
	var configStr *string
	if fallbackConfig.Value != nil && len(fallbackConfig.Value) > 0 {
		bytes, err := json.Marshal(fallbackConfig.Value)
		if err != nil {
			logger.Error(fmt.Sprintf("Failed to marshal fallback config value: %v", err))
			return nil
		}
		str := string(bytes)
		configStr = &str
	}

	return &dtos.FallbackTreatment{
		Treatment: &treatment,
		Config:    configStr,
	}
}
