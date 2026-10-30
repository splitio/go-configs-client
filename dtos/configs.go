package dtos

// ConfigsResponseDTO represents the top-level response from the Configs API
type ConfigsResponseDTO struct {
	Configs ConfigsDTO           `json:"configs"`
	RBS     RuleBasedSegmentsDTO `json:"rbs"`
}

// ConfigsDTO represents the response from the Configs API containing all configs.
type ConfigsDTO struct {
	Type    string      `json:"type"`
	Updated []ConfigDTO `json:"updated"`
	Removed []string    `json:"removed"`
	Since   int64       `json:"since"`
	Till    int64       `json:"till"`
}

// RuleBasedSegmentsDTO represents the RBS section from the Configs API.
// It has the same structure as ConfigsDTO (incremental updates).
type RuleBasedSegmentsDTO struct {
	Type    string                   `json:"type"`
	Updated []RuleBasedSegmentAPIDTO `json:"updated"`
	Removed []string                 `json:"removed"`
	Since   int64                    `json:"since"`
	Till    int64                    `json:"till"`
}

// RuleBasedSegmentAPIDTO represents a single rule-based segment from the Configs API.
// The API format differs from commons format and requires conversion via ConvertRBSToDTO.
type RuleBasedSegmentAPIDTO struct {
	Identifier      string           `json:"identifier"`
	TrafficTypeName string           `json:"trafficTypeName"`
	ChangeNumber    int64            `json:"changeNumber"`
	Targeting       *RBSTargetingDTO `json:"targeting,omitempty"`
}

// RBSTargetingDTO contains the targeting rules for a rule-based segment.
// Conditions and excluded keys/segments determine segment membership.
type RBSTargetingDTO struct {
	Conditions []ConfigConditionDTO `json:"conditions"` // Reuse existing config condition structure
	Excluded   ExcludedDTO          `json:"excluded"`
}

// ExcludedDTO represents keys and segments that are explicitly excluded from a rule-based segment.
type ExcludedDTO struct {
	Keys     []string             `json:"keys"`
	Segments []ExcludedSegmentDTO `json:"segments"`
}

// ExcludedSegmentDTO represents a reference to another segment that is excluded.
type ExcludedSegmentDTO struct {
	Type string `json:"type"` // e.g., "rule-based"
	Name string `json:"name"`
}

// ConfigType distinguishes a standard config from an AI config.
// An absent/empty value on the wire means ConfigTypeStandard.
type ConfigType string

const (
	ConfigTypeStandard ConfigType = "standard"
	ConfigTypeAI       ConfigType = "ai"
)

// ConfigSubtype identifies the specific kind of AI config.
// It only carries meaning when the config's type is ConfigTypeAI; on the wire, an absent/empty
// value on an AI config means ConfigSubtypeLLMCall (the only value in Phase 1).
type ConfigSubtype string

const (
	ConfigSubtypeLLMCall ConfigSubtype = "llm_call"
)

// ConfigTypeInfo is the classification of a stored config, read back from the definition after
// evaluation. It is the hook a future GetAiConfig and the impression entity-type change use to
// distinguish AI configs from standard ones.
type ConfigTypeInfo struct {
	Type    ConfigType
	Subtype ConfigSubtype
}

// ConfigDTO represents a single configuration (internally called a "directive").
// It includes the config identifier, targeting rules, variants, and the default variant.
type ConfigDTO struct {
	Identifier   string                 `json:"identifier"`
	Targeting    *TargetingDTO          `json:"targeting,omitempty"`
	Variants     map[string]interface{} `json:"variants"` // Map where key is variant name, value is definition
	Default      string                 `json:"default"`
	ChangeNumber int64                  `json:"changeNumber"`
	Sets         []string               `json:"sets,omitempty"`
	Type         ConfigType             `json:"type,omitempty"`
	Subtype      ConfigSubtype          `json:"subtype,omitempty"`
	Status       string                 `json:"status,omitempty"` // only present on instant updates; "ARCHIVED" means removed
}

// EffectiveType returns the config's type, defaulting to ConfigTypeStandard when unset.
func (c ConfigDTO) EffectiveType() ConfigType {
	if c.Type == "" {
		return ConfigTypeStandard
	}
	return c.Type
}

// EffectiveSubtype returns the config's subtype, defaulting to ConfigSubtypeLLMCall when the
// config is AI-typed and unset. For non-AI configs it returns "", since subtype only carries
// meaning when EffectiveType() == ConfigTypeAI.
func (c ConfigDTO) EffectiveSubtype() ConfigSubtype {
	if c.EffectiveType() != ConfigTypeAI {
		return ""
	}
	if c.Subtype == "" {
		return ConfigSubtypeLLMCall
	}
	return c.Subtype
}

// TargetingDTO contains the targeting rules for a config.
// When empty/nil, the default variant is returned for all users.
type TargetingDTO struct {
	Default               string               `json:"default"`
	Seed                  int64                `json:"seed"`
	TrafficAllocation     int                  `json:"trafficAllocation"`
	TrafficAllocationSeed int64                `json:"trafficAllocationSeed"`
	Conditions            []ConfigConditionDTO `json:"conditions"`
	Prerequisites         []PrerequisiteDTO    `json:"prerequisites,omitempty"`
}

// PrerequisiteDTO represents a prerequisite config that must be satisfied.
type PrerequisiteDTO struct {
	ConfigIdentifier string   `json:"n"`  // Config identifier (name)
	Variants         []string `json:"ts"` // Config variants (treatments)
}

// ConfigConditionDTO represents a targeting condition with type and matchers.
type ConfigConditionDTO struct {
	Type       string             `json:"type"`
	Combiner   string             `json:"combiner"`
	Label      string             `json:"label,omitempty"`
	Partitions []PartitionDTO     `json:"partitions"`
	Matchers   []ConfigMatcherDTO `json:"matchers"`
}

// ConfigMatcherDTO represents a targeting matcher from the Configs API.
type ConfigMatcherDTO struct {
	Type      string                 `json:"type"`
	Attribute *string                `json:"attribute,omitempty"`
	Negate    bool                   `json:"negate,omitempty"`
	Data      map[string]interface{} `json:"data,omitempty"`
}

// PartitionDTO represents a traffic allocation partition.
type PartitionDTO struct {
	Variant string `json:"variant"`
	Size    int    `json:"size"`
}

// VariantDTO represents a config variant with its configuration data.
type VariantDTO struct {
	Name       string      `json:"name"`
	Definition interface{} `json:"definition"` // Flexible field - can be any JSON structure
}
