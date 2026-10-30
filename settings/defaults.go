package settings

const (
	defaultHTTPTimeout         = 30
	defaultTimeout             = 10   // Default SDK ready timeout (seconds) - MS1
	defaultTaskPeriod          = 60   // Default for both pollingRate and pushRate
	defaultConfigsRefreshRate  = 3600 // Configs refresh rate: 1 hour (deprecated, use pollingRate)
	defaultTelemetrySync       = 3600
	defaultQueueSize           = 10000 // Default queue size for events and impressions
	defaultBulkSize            = 5000  // Default bulk size for events and impressions (internal only)
	defaultSyncMode            = SyncModeStreaming
	defaultStreamingServiceURL = "https://streaming.split.io"
)

const (
	minPollingRate   = 5    // Minimum polling rate for configs/segments (seconds)
	minPushRate      = 60   // Minimum push rate for events/impressions (seconds)
	minQueueSize     = 1000 // Minimum queue size for events/impressions
	minTelemetrySync = 30
)
