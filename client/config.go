package client

// Config represents the result of a configuration evaluation.
// Per MS1 spec, it provides access to the variant name and the configuration value.
type Config interface {
	// Variant returns the variant (treatment) name for this config
	Variant() string

	// Value returns the entire config value as a map
	Value() map[string]interface{}
}

// configImpl is the internal implementation of the Config interface.
// It contains only the variant and value data, no logger.
type configImpl struct {
	variant string
	value   map[string]interface{}
}

// newConfig creates a new Config instance from a variant and value map.
// This is an internal constructor used by the client.
func newConfig(variant string, value map[string]interface{}) Config {
	if value == nil {
		value = make(map[string]interface{})
	}
	return &configImpl{
		variant: variant,
		value:   value,
	}
}

// Variant returns the variant (treatment) name for this config
func (c *configImpl) Variant() string {
	if c == nil {
		return "control"
	}
	return c.variant
}

// Value returns the entire config value as a map
func (c *configImpl) Value() map[string]interface{} {
	if c == nil || c.value == nil {
		return make(map[string]interface{})
	}
	return c.value
}
