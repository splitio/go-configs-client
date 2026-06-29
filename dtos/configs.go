package dtos

// ConfigsResponseDTO represents the top-level response from the Configs API
type ConfigsResponseDTO struct {
	Configs ConfigsDTO `json:"configs"`
}

// ConfigsDTO represents the response from the Configs API containing all configs.
type ConfigsDTO struct {
	Type    string      `json:"type"`
	Updated []ConfigDTO `json:"updated"`
	Removed []string    `json:"removed"`
	Since   int64       `json:"since"`
	Till    int64       `json:"till"`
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
}

// TargetingDTO contains the targeting rules for a config.
// When empty/nil, the default variant is returned for all users.
type TargetingDTO struct {
	Default               string                `json:"default"`
	Seed                  int64                 `json:"seed"`
	TrafficAllocation     int                   `json:"trafficAllocation"`
	TrafficAllocationSeed int64                 `json:"trafficAllocationSeed"`
	Conditions            []ConfigConditionDTO  `json:"conditions"`
	Prerequisites         []PrerequisiteDTO     `json:"prerequisites,omitempty"`
}

// PrerequisiteDTO represents a prerequisite config that must be satisfied.
type PrerequisiteDTO struct {
	ConfigIdentifier string   `json:"n"`  // Config identifier (name)
	Variants         []string `json:"ts"` // Config variants (treatments)
}

// ConfigConditionDTO represents a targeting condition with type and matchers.
type ConfigConditionDTO struct {
	Type       string                 `json:"type"`
	Combiner   string                 `json:"combiner"`
	Label      string                 `json:"label,omitempty"`
	Partitions []PartitionDTO         `json:"partitions"`
	Matchers   []ConfigMatcherDTO     `json:"matchers"`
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
