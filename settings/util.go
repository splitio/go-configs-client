package settings

import (
	"strings"

	"github.com/splitio/go-split-commons/v10/conf"
)

// NormalizeSDKConf compares against SDK Config to set defaults
func NormalizeSDKConf(sdkConfig AdvancedConfig) (conf.AdvancedConfig, []error) {
	config := conf.GetDefaultAdvancedConfig()
	if sdkConfig.HTTPTimeout > 0 {
		config.HTTPTimeout = sdkConfig.HTTPTimeout
	}
	// MS1: Internal BulkSize defaults (not user-settable)
	config.EventsBulkSize = 5000
	config.ImpressionsBulkSize = 5000

	// Use unified QueueSize for both events and impressions
	if sdkConfig.QueueSize > 0 {
		config.EventsQueueSize = sdkConfig.QueueSize
		config.ImpressionsQueueSize = sdkConfig.QueueSize
	}

	// MS1: Internal segment defaults (not user-settable)
	config.SegmentQueueSize = 500
	config.SegmentWorkers = 10

	if strings.TrimSpace(sdkConfig.EventsURL) != "" {
		config.EventsURL = sdkConfig.EventsURL
	}
	if strings.TrimSpace(sdkConfig.ConfigsURL) != "" {
		config.SdkURL = sdkConfig.ConfigsURL
	}
	if strings.TrimSpace(sdkConfig.AuthServiceURL) != "" {
		config.AuthServiceURL = sdkConfig.AuthServiceURL
	}

	// MS1: Streaming and Telemetry not supported (internal defaults)
	config.StreamingServiceURL = ""
	config.TelemetryServiceURL = ""
	config.StreamingEnabled = false

	return config, nil
}
