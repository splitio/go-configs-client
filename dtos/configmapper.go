package dtos

import (
	"encoding/json"
	"fmt"

	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine/evaluator/impressionlabels"
)

const (
	// Hardcoded algorithm to Murmur3 (value 2)
	defaultAlgorithm = 2
	// Default status for converted configs
	defaultStatus = "ACTIVE"
	// Default traffic type name
	defaultTrafficTypeName = "user"
	// Matcher type for ALL_KEYS condition
	matcherAllKeys = "ALL_KEYS"
)

// ConvertConfigToDefinition converts a ConfigDTO to a SplitDTO that can be used by the evaluator.
// This allows the configs SDK to reuse the existing Definition evaluation engine.
//
// Key conversions:
// - Config identifier → Definition name
// - Variants → Definition treatments with stringified definitions as configurations
// - Targeting conditions → Definition conditions with the same matcher logic
// - Empty targeting → Automatic ALL_KEYS condition to return default variant
func ConvertConfigToDefinition(config ConfigDTO) (*dtos.SplitDTO, error) {
	if config.Identifier == "" {
		return nil, fmt.Errorf("config identifier cannot be empty")
	}

	// Build the configurations map: variant name → stringified definition
	configurations := make(map[string]string)
	treatments := make([]string, 0, len(config.Variants))

	// If no variants defined, we'll collect variant from targeting rules later
	// This allows configs to work like flags (treatments without configurations)
	if len(config.Variants) > 0 {
		for variantName, definition := range config.Variants {
			if variantName == "" {
				return nil, fmt.Errorf("variant name cannot be empty")
			}

			treatments = append(treatments, variantName)

			// Stringify the variant definition
			configStr, err := stringifyDefinition(definition)
			if err != nil {
				return nil, fmt.Errorf("failed to stringify variant %s: %w", variantName, err)
			}
			configurations[variantName] = configStr
		}
	}

	// Convert targeting to conditions
	var conditions []dtos.ConditionDTO
	var seed int64
	var trafficAllocation int
	var trafficAllocationSeed int64
	var defaultTreatment string
	var prerequisites []dtos.Prerequisite

	if config.Targeting != nil && len(config.Targeting.Conditions) > 0 {
		// Use seed, traffic allocation, and default from targeting
		seed = config.Targeting.Seed
		defaultTreatment = config.Targeting.Default

		// Traffic allocation defaults to 100 if not specified
		trafficAllocation = config.Targeting.TrafficAllocation
		if trafficAllocation == 0 {
			trafficAllocation = 100
		}
		trafficAllocationSeed = config.Targeting.TrafficAllocationSeed
		if trafficAllocationSeed == 0 {
			// Use seed as fallback for traffic allocation seed
			trafficAllocationSeed = seed
		}

		conditions = make([]dtos.ConditionDTO, 0, len(config.Targeting.Conditions))

		for _, configCond := range config.Targeting.Conditions {
			condition, err := convertConfigCondition(configCond)
			if err != nil {
				return nil, fmt.Errorf("failed to convert condition: %w", err)
			}
			conditions = append(conditions, condition)
		}

		// Convert prerequisites if present
		if len(config.Targeting.Prerequisites) > 0 {
			prerequisites = make([]dtos.Prerequisite, 0, len(config.Targeting.Prerequisites))
			for _, prereq := range config.Targeting.Prerequisites {
				prerequisites = append(prerequisites, dtos.Prerequisite{
					FeatureFlagName: prereq.ConfigIdentifier,
					Treatments:      prereq.Variants,
				})
			}
		}

		// If no variants were defined, collect variant names from targeting rules
		// and create empty configurations for them (flag-style behavior)
		if len(config.Variants) == 0 {
			treatmentSet := make(map[string]bool)
			treatmentSet[defaultTreatment] = true

			for _, cond := range config.Targeting.Conditions {
				for _, part := range cond.Partitions {
					treatmentSet[part.Variant] = true
				}
			}

			// Create empty JSON object "{}" for each treatment
			for treatment := range treatmentSet {
				configurations[treatment] = "{}"
				treatments = append(treatments, treatment)
			}
		}
	} else {
		// No targeting rules: create an ALL_KEYS condition that returns the default variant
		// Use root-level default as fallback, or first variant if no default specified
		defaultTreatment = config.Default
		if defaultTreatment == "" && len(treatments) > 0 {
			defaultTreatment = treatments[0]
		}
		seed = config.ChangeNumber
		trafficAllocation = 100
		trafficAllocationSeed = config.ChangeNumber
		conditions = []dtos.ConditionDTO{
			createAllKeysCondition(defaultTreatment),
		}
	}

	definition := &dtos.SplitDTO{
		Name:                  config.Identifier,
		Seed:                  seed,
		Status:                defaultStatus,
		Killed:                false,
		DefaultTreatment:      defaultTreatment,
		TrafficTypeName:       defaultTrafficTypeName,
		Algo:                  defaultAlgorithm, // Hardcoded to Murmur3
		Conditions:            conditions,
		Configurations:        configurations,
		ChangeNumber:          config.ChangeNumber,
		Sets:                  config.Sets,
		TrafficAllocation:     trafficAllocation,
		TrafficAllocationSeed: trafficAllocationSeed,
		Prerequisites:         prerequisites,
		// Carry the config's classification onto the definition so it survives storage and
		// evaluation. EffectiveType/EffectiveSubtype apply the wire defaults (empty type →
		// standard; AI with empty subtype → llm_call).
		Type:    string(config.EffectiveType()),
		Subtype: string(config.EffectiveSubtype()),
	}

	return definition, nil
}

// stringifyDefinition converts a variant definition to a JSON string.
// If the definition is nil or empty, returns an empty JSON object "{}".
func stringifyDefinition(definition interface{}) (string, error) {
	if definition == nil {
		return "{}", nil
	}

	bytes, err := json.Marshal(definition)
	if err != nil {
		return "", err
	}

	// If the result is "null", return empty object instead
	if string(bytes) == "null" {
		return "{}", nil
	}

	return string(bytes), nil
}

// convertConfigCondition converts a ConfigConditionDTO to a ConditionDTO for the evaluator.
func convertConfigCondition(configCond ConfigConditionDTO) (dtos.ConditionDTO, error) {
	if len(configCond.Matchers) == 0 {
		return dtos.ConditionDTO{}, fmt.Errorf("condition must have at least one matcher")
	}

	// Convert matchers
	matchers := make([]dtos.MatcherDTO, 0, len(configCond.Matchers))
	for _, matcher := range configCond.Matchers {
		convertedMatcher, err := convertMatcher(matcher)
		if err != nil {
			return dtos.ConditionDTO{}, err
		}
		matchers = append(matchers, convertedMatcher)
	}

	// Convert partitions
	partitions := make([]dtos.PartitionDTO, 0, len(configCond.Partitions))
	cumulativeSize := 0

	for _, partition := range configCond.Partitions {
		partitions = append(partitions, dtos.PartitionDTO{
			Treatment: partition.Variant,
			Size:      partition.Size,
		})
		cumulativeSize += partition.Size
	}

	// Validate total size doesn't exceed 100%
	if cumulativeSize > 100 {
		return dtos.ConditionDTO{}, fmt.Errorf("partition sizes exceed 100%%")
	}

	// Set condition type - default to ROLLOUT if not specified
	conditionType := configCond.Type
	if conditionType == "" {
		conditionType = "ROLLOUT"
	}

	// Set combiner - default to AND if not specified
	combiner := configCond.Combiner
	if combiner == "" {
		combiner = "AND"
	}

	condition := dtos.ConditionDTO{
		ConditionType: conditionType,
		MatcherGroup: dtos.MatcherGroupDTO{
			Combiner: combiner,
			Matchers: matchers,
		},
		Partitions: partitions,
		Label:      configCond.Label,
	}

	return condition, nil
}

// convertMatcher converts a ConfigMatcherDTO (from configs API) to a MatcherDTO (for definitions evaluator).
func convertMatcher(matcher ConfigMatcherDTO) (dtos.MatcherDTO, error) {
	// Special handling for ALL_KEYS with attribute:
	// ALL_KEYS normally matches everything, but when an attribute is specified,
	// it should only match when that attribute exists. Since the commons library's
	// AllKeysMatcher doesn't check attributes, we convert it to a regex matcher
	// that matches any value but requires the attribute to exist.
	matcherType := matcher.Type
	if matcherType == "ALL_KEYS" && matcher.Attribute != nil {
		// Convert to MATCHES_STRING with a pattern that matches everything
		matcherType = "MATCHES_STRING"
		// We'll set the regex pattern below
	}

	definitionMatcher := dtos.MatcherDTO{
		MatcherType: matcherType,
		Negate:      matcher.Negate,
	}

	// Set KeySelector based on attribute
	// For matchers without an attribute, create an empty KeySelector (matches on the key)
	if matcher.Attribute != nil {
		definitionMatcher.KeySelector = &dtos.KeySelectorDTO{
			Attribute: matcher.Attribute,
		}
	} else {
		// For matchers that operate on the key itself (no attribute)
		definitionMatcher.KeySelector = &dtos.KeySelectorDTO{
			Attribute: nil,
		}
	}

	// If we converted ALL_KEYS with attribute to MATCHES_STRING, set a permissive regex
	if matcher.Type == "ALL_KEYS" && matcher.Attribute != nil {
		// Match any string (including empty string)
		pattern := ".*"
		definitionMatcher.String = &pattern
		return definitionMatcher, nil
	}

	// Parse the data field based on matcher type
	if len(matcher.Data) > 0 {
		switch matcher.Type {
		case "IN_SEGMENT", "IN_RULE_BASED_SEGMENT":
			// Segment matcher expects a segment name in "value" field
			// IN_RULE_BASED_SEGMENT reuses the same structure as IN_SEGMENT
			if segmentName, ok := matcher.Data["value"].(string); ok {
				definitionMatcher.UserDefinedSegment = &dtos.UserDefinedSegmentMatcherDataDTO{
					SegmentName: segmentName,
				}
			} else if segmentName, ok := matcher.Data["segment"].(string); ok {
				// Fallback for old format
				definitionMatcher.UserDefinedSegment = &dtos.UserDefinedSegmentMatcherDataDTO{
					SegmentName: segmentName,
				}
			}
		case "WHITELIST", "STARTS_WITH", "ENDS_WITH", "CONTAINS_STRING":
			// These matchers expect a values array (from configs API)
			var stringValues []string

			// Try "values" first (configs API format)
			if valuesData, ok := matcher.Data["values"].([]interface{}); ok {
				stringValues = make([]string, 0, len(valuesData))
				for _, v := range valuesData {
					if str, ok := v.(string); ok {
						stringValues = append(stringValues, str)
					}
				}
			} else if stringsData, ok := matcher.Data["strings"].([]interface{}); ok {
				// Fallback to "strings" (definitions API format)
				stringValues = make([]string, 0, len(stringsData))
				for _, v := range stringsData {
					if str, ok := v.(string); ok {
						stringValues = append(stringValues, str)
					}
				}
			}

			if len(stringValues) > 0 {
				definitionMatcher.Whitelist = &dtos.WhitelistMatcherDataDTO{
					Whitelist: stringValues,
				}
			}
		case "EQUAL_TO_SET", "CONTAINS_ANY_OF_SET", "CONTAINS_ALL_OF_SET", "PART_OF_SET":
			// Set matchers - same format as whitelist
			var stringValues []string
			if valuesData, ok := matcher.Data["values"].([]interface{}); ok {
				stringValues = make([]string, 0, len(valuesData))
				for _, v := range valuesData {
					if str, ok := v.(string); ok {
						stringValues = append(stringValues, str)
					}
				}
			}
			if len(stringValues) > 0 {
				definitionMatcher.Whitelist = &dtos.WhitelistMatcherDataDTO{
					Whitelist: stringValues,
				}
			}
		case "EQUAL_TO", "GREATER_THAN_OR_EQUAL_TO", "LESS_THAN_OR_EQUAL_TO":
			// Numeric matchers
			if value, ok := matcher.Data["value"].(float64); ok {
				dataType := "NUMBER" // Default to NUMBER when not specified
				if typeVal, ok := matcher.Data["type"].(string); ok && typeVal != "" {
					dataType = typeVal
				}
				definitionMatcher.UnaryNumeric = &dtos.UnaryNumericMatcherDataDTO{
					DataType: dataType,
					Value:    int64(value),
				}
			}
		case "BETWEEN":
			// Between matcher for numbers or dates
			if value1, ok1 := matcher.Data["value1"].(float64); ok1 {
				if value2, ok2 := matcher.Data["value2"].(float64); ok2 {
					dataType := "NUMBER" // Default to NUMBER when not specified
					if typeVal, ok := matcher.Data["type"].(string); ok && typeVal != "" {
						dataType = typeVal
					}
					definitionMatcher.Between = &dtos.BetweenMatcherDataDTO{
						DataType: dataType,
						Start:    int64(value1),
						End:      int64(value2),
					}
				}
			}
		case "EQUAL_TO_SEMVER", "GREATER_THAN_OR_EQUAL_TO_SEMVER", "LESS_THAN_OR_EQUAL_TO_SEMVER":
			// Semver matchers with single value
			if value, ok := matcher.Data["value"].(string); ok {
				definitionMatcher.String = &value
			}
		case "BETWEEN_SEMVER":
			// Semver between matcher
			if value1, ok1 := matcher.Data["value1"].(string); ok1 {
				if value2, ok2 := matcher.Data["value2"].(string); ok2 {
					definitionMatcher.BetweenString = &dtos.BetweenStringMatcherDataDTO{
						Start: &value1,
						End:   &value2,
					}
				}
			}
		case "IN_LIST_SEMVER":
			// Semver list matcher
			var stringValues []string
			if valuesData, ok := matcher.Data["values"].([]interface{}); ok {
				stringValues = make([]string, 0, len(valuesData))
				for _, v := range valuesData {
					if str, ok := v.(string); ok {
						stringValues = append(stringValues, str)
					}
				}
			}
			if len(stringValues) > 0 {
				definitionMatcher.Whitelist = &dtos.WhitelistMatcherDataDTO{
					Whitelist: stringValues,
				}
			}
		case "MATCHES_STRING":
			// Regex matcher
			if value, ok := matcher.Data["value"].(string); ok {
				definitionMatcher.String = &value
			}
		case "EQUAL_TO_BOOLEAN":
			// Boolean matcher
			if value, ok := matcher.Data["value"].(bool); ok {
				definitionMatcher.Boolean = &value
			}
		default:
			// For other matchers (ALL_KEYS, UNSUPPORTED_MATCHER, etc.), data might be empty or unused
			// The evaluator will handle them based on the matcher type
		}
	}

	return definitionMatcher, nil
}

// createAllKeysCondition creates an ALL_KEYS condition that returns the specified treatment.
// This is used when a config has no targeting rules.
func createAllKeysCondition(defaultVariant string) dtos.ConditionDTO {
	return dtos.ConditionDTO{
		ConditionType: "ROLLOUT", // Use ROLLOUT for ALL_KEYS conditions
		MatcherGroup: dtos.MatcherGroupDTO{
			Combiner: "AND",
			Matchers: []dtos.MatcherDTO{
				{
					MatcherType: matcherAllKeys,
					Negate:      false,
					KeySelector: nil, // ALL_KEYS doesn't need a key selector
				},
			},
		},
		Partitions: []dtos.PartitionDTO{
			{
				Treatment: defaultVariant,
				Size:      100,
			},
		},
		// Matches unconditionally, mirroring a real condition list that falls through to the
		// default treatment: same "default rule" label, not the empty string.
		Label: impressionlabels.NoConditionMatched,
	}
}

// ConvertRBSToDTO converts a RuleBasedSegmentAPIDTO to commons dtos.RuleBasedSegmentDTO.
//
// This conversion is necessary because the API format differs from the commons format:
// - API uses "identifier", commons uses "Name"
// - API nests conditions/excluded in "targeting", commons has them at top level
// - API doesn't provide "status" (we default to "ACTIVE")
// - API conditions are flat, commons expects nested MatcherGroup
func ConvertRBSToDTO(rbs RuleBasedSegmentAPIDTO) (*dtos.RuleBasedSegmentDTO, error) {
	if rbs.Identifier == "" {
		return nil, fmt.Errorf("RBS identifier cannot be empty")
	}

	// Convert conditions
	var conditions []dtos.RuleBasedConditionDTO
	if rbs.Targeting != nil && len(rbs.Targeting.Conditions) > 0 {
		conditions = make([]dtos.RuleBasedConditionDTO, 0, len(rbs.Targeting.Conditions))

		for _, cond := range rbs.Targeting.Conditions {
			// Convert matchers (reuse existing convertMatcher function)
			matchers := make([]dtos.MatcherDTO, 0, len(cond.Matchers))
			for _, matcher := range cond.Matchers {
				convertedMatcher, err := convertMatcher(matcher)
				if err != nil {
					return nil, fmt.Errorf("failed to convert matcher: %w", err)
				}
				matchers = append(matchers, convertedMatcher)
			}

			// Set defaults
			conditionType := cond.Type
			if conditionType == "" {
				conditionType = "ROLLOUT"
			}
			combiner := cond.Combiner
			if combiner == "" {
				combiner = "AND"
			}

			// Build RuleBasedConditionDTO (simpler than ConditionDTO - no partitions)
			rbCondition := dtos.RuleBasedConditionDTO{
				ConditionType: conditionType,
				MatcherGroup: dtos.MatcherGroupDTO{
					Combiner: combiner,
					Matchers: matchers,
				},
			}
			conditions = append(conditions, rbCondition)
		}
	}

	// Convert excluded
	var excluded dtos.ExcludedDTO
	if rbs.Targeting != nil {
		// Keys can be nil or empty, so check length > 0
		if len(rbs.Targeting.Excluded.Keys) > 0 {
			excluded.Keys = rbs.Targeting.Excluded.Keys
		}

		// Convert excluded segments
		if len(rbs.Targeting.Excluded.Segments) > 0 {
			excluded.Segments = make([]dtos.ExcludedSegmentDTO, len(rbs.Targeting.Excluded.Segments))
			for i, seg := range rbs.Targeting.Excluded.Segments {
				excluded.Segments[i] = dtos.ExcludedSegmentDTO{
					Type: seg.Type,
					Name: seg.Name,
				}
			}
		}
	}

	return &dtos.RuleBasedSegmentDTO{
		Name:            rbs.Identifier,
		ChangeNumber:    rbs.ChangeNumber,
		TrafficTypeName: rbs.TrafficTypeName,
		Status:          "ACTIVE", // Default to ACTIVE (API doesn't provide this)
		Conditions:      conditions,
		Excluded:        excluded,
	}, nil
}
