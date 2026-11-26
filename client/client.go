package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/splitio/go-configs-client/auth"
	localDtos "github.com/splitio/go-configs-client/dtos"
	configAPI "github.com/splitio/go-configs-client/service/api"
	"github.com/splitio/go-configs-client/settings"
	"github.com/splitio/go-configs-client/version"
	"github.com/splitio/go-split-commons/v10/conf"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine"
	"github.com/splitio/go-split-commons/v10/engine/evaluator"
	"github.com/splitio/go-split-commons/v10/engine/grammar"
	"github.com/splitio/go-split-commons/v10/flagsets"
	"github.com/splitio/go-split-commons/v10/healthcheck/application"
	"github.com/splitio/go-split-commons/v10/provisional"
	"github.com/splitio/go-split-commons/v10/provisional/strategy"
	"github.com/splitio/go-split-commons/v10/service"
	commonsAPI "github.com/splitio/go-split-commons/v10/service/api"
	"github.com/splitio/go-split-commons/v10/service/api/specs"
	"github.com/splitio/go-split-commons/v10/storage"
	"github.com/splitio/go-split-commons/v10/storage/filter"
	"github.com/splitio/go-split-commons/v10/storage/inmemory"
	"github.com/splitio/go-split-commons/v10/storage/inmemory/mutexmap"
	"github.com/splitio/go-split-commons/v10/storage/inmemory/mutexqueue"
	"github.com/splitio/go-split-commons/v10/synchronizer"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/event"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/impression"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/segment"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/split"
	"github.com/splitio/go-split-commons/v10/tasks"
	"github.com/splitio/go-split-commons/v10/telemetry"
	"github.com/splitio/go-toolkit/v5/logging"
)

const (
	sdkStatusDestroyed = iota
	sdkStatusInitializing
	sdkStatusReady

	sdkInitializationFailed = -1

	// MS1: Internal constants (not user-configurable)
	defaultSegmentWorkers   = 10   // Internal: Segment fetch workers
	defaultSegmentQueueSize = 500  // Internal: Segment queue size
	configUpdateQueueSize   = 5000 // Internal: enables CONFIG_UPDATE streaming (commons requires >= 5000)
)

const (
	entityTypeConfig   = "config"
	entityTypeAiConfig = "ai-config"
)

const (
	// notReadyLabel is the impression label for an evaluation attempted before the SDK is ready.
	notReadyLabel = "not ready"
	// fallbackLabelPrefix marks an impression label whose variant came from a configured fallback
	// config, matching the prefix go-split-commons' fallback calculator adds.
	fallbackLabelPrefix = "fallback - "
)

// entityTypeFor derives the wire "et" impression field from the evaluated definition's type, so
// the config's declared type — not which method (GetConfig vs GetAiConfig) read it — determines
// the entity type. An empty/"standard" type (the wire default) maps to entityTypeConfig.
func entityTypeFor(configType string) string {
	if configType == string(localDtos.ConfigTypeAI) {
		return entityTypeAiConfig
	}
	return entityTypeConfig
}

type sdkStorages struct {
	splits              storage.SplitStorageConsumer
	segments            storage.SegmentStorageConsumer
	ruleBasedSegments   storage.RuleBasedSegmentStorageConsumer
	impressionsConsumer storage.ImpressionStorageConsumer
	impressions         storage.ImpressionStorageProducer
	events              storage.EventStorageProducer
	initTelemetry       storage.TelemetryConfigProducer
	runtimeTelemetry    storage.TelemetryRuntimeProducer
	evaluationTelemetry storage.TelemetryEvaluationProducer
	impressionsCount    storage.ImpressionsCountProducer
}

// ConfigsClient is the main entry point for interacting with the Configs SDK. Construct one with
// NewClient.
type ConfigsClient struct {
	startTime             time.Time
	logger                logging.LoggerInterface
	evaluator             evaluator.Interface
	storages              sdkStorages
	apikey                string
	status                atomic.Value
	readinessSubscriptors map[int]chan int
	operationMode         string
	mutex                 sync.Mutex
	cfg                   *settings.ConfigsClientSettings
	syncManager           synchronizer.Manager
	telemetrySync         telemetry.TelemetrySynchronizer
	impressionManager     provisional.ImpressionManager
	fallbackCalculator    dtos.FallbackTreatmentCalculator
	authProvider          auth.AuthProvider
	// Internal fields (not from config)
	impressionsMode    string
	ipAddress          string
	instanceName       string
	ipAddressesEnabled bool
	labelsEnabled      bool
}

// Key represents the targeting key for config evaluation.
type Key struct {
	// MatchingKey is the primary identifier (required)
	MatchingKey string
	// BucketingKey is an optional bucketing key
	BucketingKey *string
}

// Target represents the targeting attributes for config evaluation.
type Target struct {
	// Key is the targeting key (required)
	Key Key

	// Attributes contains additional targeting criteria for rule evaluation (optional)
	Attributes map[string]interface{}
}

// EvaluationOptions contains optional parameters for config evaluation.
type EvaluationOptions struct {
	// Properties contains optional properties for impressions
	Properties map[string]interface{}
}

// NewClient creates a new ConfigsClient instance
func NewClient(apikey string, cfg *settings.ConfigsClientSettings) (*ConfigsClient, error) {
	// Validate user-provided configuration
	if err := validateUserConfig(cfg); err != nil {
		return nil, err
	}

	// Setup logger
	logger := setupLogger(cfg)

	// MS1: Internal values - always set these, never from user config
	operationMode := settings.InMemoryStandAlone
	impressionsMode := conf.ImpressionsModeDebug
	ipAddress := ""    // MS1: IP addresses not sent
	instanceName := "" // MS1: Instance name not sent

	// Create metadata
	metadata := dtos.Metadata{
		SDKVersion:  "GoConfigs-" + version.Version,
		MachineIP:   ipAddress,
		MachineName: instanceName,
	}

	// Validate operation mode (internal check)
	switch operationMode {
	case settings.InMemoryStandAlone:
		return setupInMemoryClient(apikey, cfg, logger, metadata, impressionsMode)
	default:
		return nil, fmt.Errorf("Invalid operation mode \"%s\"", operationMode)
	}
}

func setupInMemoryClient(
	apikey string,
	cfg *settings.ConfigsClientSettings,
	logger logging.LoggerInterface,
	metadata dtos.Metadata,
	impressionsMode string,
) (*ConfigsClient, error) {
	advanced, warnings := settings.NormalizeSDKConf(cfg.Advanced)
	// Configs API does not use spec versioning (no "s=X.X" query param)
	advanced.AuthSpecVersion = specs.FLAG_V1_3 // Auth still uses v1.3 for rbSince support
	advanced.FlagsSpecVersion = ""             // Empty = no spec version in URL
	// commons only spins up the CONFIG_UPDATE worker when this is set; irrelevant when streaming
	// is disabled since the push manager (and its config worker) are never created in that case.
	advanced.ConfigUpdateQueueSize = configUpdateQueueSize
	printWarnings(logger, warnings)

	inMememoryFullQueue := make(chan string, 2)

	// Create storages
	// MS1: FlagSetsFilter is empty (not user-configurable)
	flagSetFilter := flagsets.NewFlagSetFilter([]string{})
	definitionsStorage := mutexmap.NewMMSplitStorage(flagSetFilter)
	segmentStorage := mutexmap.NewMMSegmentStorage()
	ruleBasedSegmentStorage := mutexmap.NewRuleBasedSegmentsStorage()
	telemetryStorage, err := inmemory.NewTelemetryStorage()
	if err != nil {
		return nil, err
	}
	impressionsStorage := mutexqueue.NewMQImpressionsStorage(cfg.Advanced.QueueSize, inMememoryFullQueue, logger, telemetryStorage)
	eventsStorage := mutexqueue.NewMQEventsStorage(cfg.Advanced.QueueSize, inMememoryFullQueue, logger, telemetryStorage)

	var dummyHC = &application.Dummy{}

	// Create JWT AuthProvider
	authProvider := createAuthProvider(apikey, advanced, logger, metadata, cfg.Advanced.AuthFetchAttemptPeriod)

	// Create API clients
	configAPI := newConfigAPI(apikey, advanced, logger, metadata, authProvider)

	// Create fallback treatment calculator
	fallbackCalculator := createFallbackTreatmentCalculator(&cfg.Advanced, logger)

	// MS1: Get internal matcher rules (not user-configurable)
	configRules := settings.GetConfigRules()
	ruleBasedSegmentRules := settings.GetRuleBasedSegmentRules()

	// Create evaluator (nil for large segment storage - not needed for configs)
	eval := evaluator.NewEvaluator(
		definitionsStorage,
		segmentStorage,
		ruleBasedSegmentStorage,
		nil, // Large segment storage not needed
		engine.NewEngine(logger),
		logger,
		configRules,
		ruleBasedSegmentRules,
		fallbackCalculator,
	)

	// Create rule builder (nil for large segment storage - not needed for configs)
	ruleBuilder := grammar.NewRuleBuilder(
		segmentStorage,
		ruleBasedSegmentStorage,
		nil, // Large segment storage not needed
		configRules,
		ruleBasedSegmentRules,
		logger,
		eval,
	)

	// Create impression manager based on impressions mode
	impressionManager := createImpressionManager(impressionsMode, telemetryStorage, logger)

	// Create workers
	workers := synchronizer.Workers{
		SplitUpdater:       split.NewSplitUpdater(definitionsStorage, ruleBasedSegmentStorage, configAPI.SplitFetcher, logger, telemetryStorage, dummyHC, flagSetFilter, ruleBuilder, false, advanced.FlagsSpecVersion),
		SegmentUpdater:     segment.NewSegmentUpdater(definitionsStorage, segmentStorage, ruleBasedSegmentStorage, configAPI.SegmentFetcher, logger, telemetryStorage, dummyHC),
		EventRecorder:      event.NewEventRecorderSingle(eventsStorage, configAPI.EventRecorder, logger, metadata, telemetryStorage),
		ImpressionRecorder: impression.NewRecorderSingle(impressionsStorage, configAPI.ImpressionRecorder, logger, metadata, impressionsMode, telemetryStorage),
		TelemetryRecorder:  &telemetry.NoOp{}, // MS1: Telemetry disabled - use NoOp instead of real synchronizer
	}

	// Create tasks using unified polling/push rates
	splitTasks := newSplitTasks(cfg, advanced, workers, segmentStorage, dummyHC, logger)

	// Prepare storages struct
	storages := sdkStorages{
		splits:              definitionsStorage,
		events:              eventsStorage,
		impressionsConsumer: impressionsStorage,
		impressions:         impressionsStorage,
		segments:            segmentStorage,
		ruleBasedSegments:   ruleBasedSegmentStorage,
		initTelemetry:       telemetryStorage,
		evaluationTelemetry: telemetryStorage,
		runtimeTelemetry:    telemetryStorage,
	}

	// Create synchronizer
	syncImpl := synchronizer.NewSynchronizer(
		advanced,
		splitTasks,
		workers,
		logger,
		inMememoryFullQueue,
	)

	// Wrap the synchronizer so CONFIG_UPDATE notifications (routed by commons' push manager
	// through SynchronizeConfig) refresh configs, instead of hitting commons' no-op default.
	configUpdateHandler := NewConfigUpdateHandler(definitionsStorage, workers.SplitUpdater, workers.SegmentUpdater, segmentStorage, ruleBasedSegmentStorage, logger)
	configSync := &configSynchronizer{Synchronizer: syncImpl, handler: configUpdateHandler}

	readyChannel := make(chan int, 1)
	clientKey := apikey[len(apikey)-4:]
	syncManager, err := synchronizer.NewSynchronizerManager(
		configSync,
		logger,
		advanced,
		configAPI.AuthClient,
		definitionsStorage,
		readyChannel,
		telemetryStorage,
		metadata,
		&clientKey,
		dummyHC,
	)
	if err != nil {
		return nil, err
	}

	// Create client
	client := &ConfigsClient{
		startTime:             time.Now().UTC(),
		apikey:                apikey,
		cfg:                   cfg,
		logger:                logger,
		evaluator:             eval,
		operationMode:         settings.InMemoryStandAlone,
		storages:              storages,
		readinessSubscriptors: make(map[int]chan int),
		syncManager:           syncManager,
		telemetrySync:         workers.TelemetryRecorder,
		fallbackCalculator:    fallbackCalculator,
		impressionManager:     impressionManager,
		authProvider:          authProvider,
	}
	client.status.Store(sdkStatusInitializing)

	// Track factory instance
	setFactory(client.apikey, client.logger)

	// Start initialization manager
	go client.initializationManager(readyChannel)

	return client, nil
}

// GetConfig retrieves a config by configName for the given target.
func (c *ConfigsClient) GetConfig(configName string, target *Target, evaluationOptions *EvaluationOptions) Config {
	// Check if SDK has been destroyed - always return control per spec
	if c.IsDestroyed() {
		c.logger.Warning("GetConfig: SDK has been destroyed, returning fallback config")
		return c.getFallbackConfig(configName)
	}

	// Check if SDK is ready
	if !c.IsReady() {
		c.logger.Warning("GetConfig: SDK is not ready")
		config := c.getFallbackConfig(configName)
		c.recordNotReadyImpression(configName, target, config, evaluationOptions)
		return config
	}

	// Validate config name
	if configName == "" {
		c.logger.Error("GetConfig: config name cannot be empty")
		return c.getFallbackConfig(configName)
	}

	// If no target provided, get default variant
	if target == nil {
		return c.getDefaultConfig(configName)
	}

	// Validate target
	if target.Key.MatchingKey == "" {
		c.logger.Error("GetConfig: target matching key cannot be empty")
		return c.getFallbackConfig(configName)
	}

	// Determine bucketing key
	bucketingKey := &target.Key.MatchingKey
	if target.Key.BucketingKey != nil && *target.Key.BucketingKey != "" {
		bucketingKey = target.Key.BucketingKey
	}

	// Evaluate config using the evaluator
	result := c.evaluator.EvaluateFeature(
		target.Key.MatchingKey,
		bucketingKey,
		configName,
		target.Attributes,
	)

	// Check if evaluation was successful
	if result == nil {
		c.logger.Warning(fmt.Sprintf("GetConfig: evaluation failed for config '%s'", configName))
		return c.getFallbackConfig(configName)
	}

	// Record impression
	c.recordImpression(configName, target, result, evaluationOptions)

	// Parse the config from the result
	configData := c.parseConfigFromResult(result.Config)

	return newConfig(result.Treatment, configData)
}

// configType returns the effective type/subtype of a stored config, read from its definition in
// storage. A config not in storage (or whose type is empty) defaults to standard, matching the
// wire default. This is the hook a future GetAiConfig and the impression entity-type change read
// to distinguish AI configs from standard ones after evaluation.
func (c *ConfigsClient) configType(configName string) localDtos.ConfigTypeInfo {
	if c.storages.splits != nil {
		if def := c.storages.splits.Split(configName); def != nil && def.Type != "" {
			return localDtos.ConfigTypeInfo{
				Type:    localDtos.ConfigType(def.Type),
				Subtype: localDtos.ConfigSubtype(def.Subtype),
			}
		}
	}
	return localDtos.ConfigTypeInfo{Type: localDtos.ConfigTypeStandard}
}

// getDefaultConfig returns the default variant config when no target is provided
// According to the spec, when there's no target, we return the default treatment without evaluation
func (c *ConfigsClient) getDefaultConfig(configName string) Config {
	// Try to get from storage first (for proper behavior per spec)
	if c.storages.splits != nil {
		config := c.storages.splits.Split(configName)
		if config != nil {
			// Return the default treatment with its configuration
			defaultTreatment := config.DefaultTreatment
			configStr := config.Configurations[defaultTreatment]
			configData := c.parseConfigFromResult(&configStr)
			return newConfig(defaultTreatment, configData)
		}
	}

	// Config not in storage - use fallback
	// Note: We don't use the evaluator here to avoid side effects (telemetry, etc.)
	// when there's no target provided (per spec: no impressions for environment-level configs)
	c.logger.Warning(fmt.Sprintf("GetConfig: config %s not found in storage, using fallback", configName))
	return c.getFallbackConfig(configName)
}

// getFallbackConfig returns the fallback config from settings or empty object with "control"
func (c *ConfigsClient) getFallbackConfig(configName string) Config {
	// Use the fallback calculator if available
	if c.fallbackCalculator != nil {
		fallback := c.fallbackCalculator.Resolve(configName, nil)
		configData := c.parseConfigFromResult(fallback.Config)
		treatment := "control"
		if fallback.Treatment != nil {
			treatment = *fallback.Treatment
		}
		return newConfig(treatment, configData)
	}

	// Return empty config with "control" variant
	return newConfig("control", make(map[string]interface{}))
}

// parseConfigFromResult parses the config string from evaluation result
func (c *ConfigsClient) parseConfigFromResult(configStr *string) map[string]interface{} {
	if configStr == nil || *configStr == "" {
		return make(map[string]interface{})
	}

	var configData map[string]interface{}
	if err := json.Unmarshal([]byte(*configStr), &configData); err != nil {
		c.logger.Warning(fmt.Sprintf("GetConfig: failed to parse config JSON: %v", err))
		return make(map[string]interface{})
	}

	return configData
}

// recordNotReadyImpression records an impression for a GetConfig call made before the SDK is ready.
// Only recorded when a config name and a target key are provided, as in the ready path.
// The label is "not ready", prefixed with "fallback - " when a configured fallback config was returned instead of control.
func (c *ConfigsClient) recordNotReadyImpression(configName string, target *Target, config Config, options *EvaluationOptions) {
	if configName == "" || target == nil || target.Key.MatchingKey == "" {
		return
	}
	label := notReadyLabel
	if config.Variant() != "control" {
		label = fallbackLabelPrefix + label
	}
	c.recordImpression(configName, target, &evaluator.Result{Treatment: config.Variant(), Label: label}, options)
}

// recordImpression records an impression for the config evaluation
// Per spec: Only record impressions for existing configs with a target key.
// Do not record impressions when the config doesn't exist (label = "definition not found")
func (c *ConfigsClient) recordImpression(
	configName string,
	target *Target,
	result *evaluator.Result,
	options *EvaluationOptions,
) {
	if c.impressionManager == nil {
		return
	}

	// Skip impressions for non-existent configs
	// When a config doesn't exist, the evaluator returns label containing "definition not found"
	// (it could be "definition not found" or "fallback - definition not found")
	if strings.Contains(result.Label, "definition not found") {
		return
	}

	impression := c.buildImpression(configName, target, result, options)
	if impression != nil {
		shouldQueue := c.impressionManager.ProcessSingle(impression)
		if shouldQueue {
			// Log the impression to storage for backend sync
			err := c.storages.impressions.LogImpressions([]dtos.Impression{*impression})
			if err != nil {
				c.logger.Error(fmt.Sprintf("Failed to queue impression: %v", err))
			}
		}
	}
}

// buildImpression creates an impression object from evaluation result
func (c *ConfigsClient) buildImpression(
	configName string,
	target *Target,
	result *evaluator.Result,
	options *EvaluationOptions,
) *dtos.Impression {
	impression := &dtos.Impression{
		KeyName:        target.Key.MatchingKey,
		Treatment:      result.Treatment,
		DefinitionName: configName,
		Label:          result.Label,
		ChangeNumber:   result.SplitChangeNumber,
		Time:           time.Now().UTC().UnixMilli(),
		EntityType:     entityTypeFor(result.Type),
	}

	// Set bucketing key if different from matching key
	if target.Key.BucketingKey != nil && *target.Key.BucketingKey != "" {
		impression.BucketingKey = *target.Key.BucketingKey
	}

	// Serialize properties if provided
	if options != nil && options.Properties != nil && len(options.Properties) > 0 {
		if bytes, err := json.Marshal(options.Properties); err == nil {
			impression.Properties = string(bytes)
		} else {
			c.logger.Warning(fmt.Sprintf("Failed to serialize impression properties: %v", err))
		}
	}

	return impression
}

// Track records an event for analytics.
func (c *ConfigsClient) Track(key string, trafficType string, eventType string, value *float64, properties map[string]interface{}) bool {
	// Check if SDK has been destroyed
	if c.IsDestroyed() {
		c.logger.Warning("Track: SDK has been destroyed")
		return false
	}

	// Events tracked before the SDK is ready are queued and flushed once it is
	// Validate required parameters
	if key == "" {
		c.logger.Error("Track: key cannot be empty")
		return false
	}
	if trafficType == "" {
		c.logger.Error("Track: trafficType cannot be empty")
		return false
	}
	if eventType == "" {
		c.logger.Error("Track: eventType cannot be empty")
		return false
	}
	// Create event DTO
	event := dtos.EventDTO{
		Key:             key,
		TrafficTypeName: trafficType,
		EventTypeID:     eventType,
		Timestamp:       time.Now().UTC().UnixMilli(),
		Properties:      properties,
	}
	// Only set Value if it's not nil to avoid typed nil in interface{}
	if value != nil {
		event.Value = value
	}
	// Push event to storage
	err := c.storages.events.Push(event, event.Size())
	if err != nil {
		c.logger.Error(fmt.Sprintf("Track: failed to queue event: %v", err))
		return false
	}
	return true
}

// IsReady returns true if the SDK is ready
func (c *ConfigsClient) IsReady() bool {
	return c.status.Load() == sdkStatusReady
}

// IsDestroyed returns true if the client has been destroyed
func (c *ConfigsClient) IsDestroyed() bool {
	return c.status.Load() == sdkStatusDestroyed
}

// Destroy stops all async tasks and clears all storages
func (c *ConfigsClient) Destroy() {
	if !c.IsDestroyed() {
		removeInstanceFromTracker(c.apikey)
	}
	c.status.Store(sdkStatusDestroyed)
	if c.storages.runtimeTelemetry != nil {
		c.storages.runtimeTelemetry.RecordSessionLength(time.Since(c.startTime).Milliseconds())
	}
	// Stop the auth provider first to cancel any in-flight or background auth fetches.
	// Otherwise, syncManager.Stop() blocks until an initial sync stuck in auth retries gives up.
	if c.authProvider != nil {
		c.authProvider.Stop()
	}
	if c.syncManager != nil {
		c.syncManager.Stop()
	}
}

// BlockUntilReady blocks until the SDK is ready or timeout occurs (uses config.BlockUntilReady setting)
func (c *ConfigsClient) BlockUntilReady() error {
	if c.IsReady() {
		return nil
	}
	timer := c.cfg.BlockUntilReady
	if timer <= 0 {
		return errors.New("SDK Initialization: timer must be positive number")
	}
	if c.IsDestroyed() {
		return errors.New("SDK Initialization: Client is destroyed")
	}
	block := make(chan int, 1)

	// Atomically get subscriptor name and register the channel to prevent race conditions
	c.mutex.Lock()
	subscriptorName := len(c.readinessSubscriptors)
	c.readinessSubscriptors[subscriptorName] = block
	c.mutex.Unlock()

	defer func() {
		if block != nil {
			c.unsubscribe(subscriptorName)
			close(block)
		}
	}()

	select {
	case status := <-block:
		switch status {
		case sdkStatusReady:
			break
		case sdkInitializationFailed:
			return errors.New("SDK Initialization failed")
		}
	case <-time.After(time.Second * time.Duration(timer)):
		c.storages.initTelemetry.RecordBURTimeout()
		return fmt.Errorf("SDK Initialization: time of %d exceeded", timer)
	}

	return nil
}

// newSplitTasks builds the periodic tasks for the configured sync mode. In single sync mode the
// configs and segments fetch tasks are left nil: commons' manager still runs one full sync at
// startup (and its retries), but StartPeriodicFetching then has nothing to start, so no polling
// runs. Streaming is turned off separately by settings.NormalizeSDKConf, so no push manager exists
// either. The events and impressions tasks are always created, since reporting is independent of
// the sync mode.
func newSplitTasks(
	cfg *settings.ConfigsClientSettings,
	advanced conf.AdvancedConfig,
	workers synchronizer.Workers,
	segmentStorage storage.SegmentStorageConsumer,
	hc application.MonitorProducerInterface,
	logger logging.LoggerInterface,
) synchronizer.SplitTasks {
	splitTasks := synchronizer.SplitTasks{
		EventSyncTask:      tasks.NewRecordEventsTask(workers.EventRecorder, advanced.EventsBulkSize, cfg.TaskPeriods.PushRate, logger),
		ImpressionSyncTask: tasks.NewRecordImpressionsTask(workers.ImpressionRecorder, cfg.TaskPeriods.PushRate, logger, advanced.ImpressionsBulkSize),
		TelemetrySyncTask:  nil, // MS1: Telemetry disabled - no telemetry sync task
	}

	if cfg.Advanced.SyncMode == settings.SyncModeSingleSync {
		logger.Info("Configs SDK starting in single sync mode: configuration is fetched once at initialization; no streaming or polling will run")
		return splitTasks
	}

	splitTasks.SplitSyncTask = NewFetchConfigsWithSegmentsTask(workers.SplitUpdater, workers.SegmentUpdater, segmentStorage, cfg.TaskPeriods.PollingRate, logger)
	splitTasks.SegmentSyncTask = tasks.NewFetchSegmentsTask(workers.SegmentUpdater, cfg.TaskPeriods.PollingRate, defaultSegmentWorkers, defaultSegmentQueueSize, logger, hc)
	return splitTasks
}

// initializationManager starts the background sync
func (c *ConfigsClient) initializationManager(readyChannel chan int) {
	go c.syncManager.StartBGSync(readyChannel, c.cfg.Advanced.RetryEnabled, func() {
		c.broadcastReadiness(sdkStatusReady, make([]string, 0))
	})
}

// broadcastReadiness broadcasts the ready status to all subscribers
func (c *ConfigsClient) broadcastReadiness(status int, tags []string) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.status.Load() == sdkStatusInitializing && status == sdkStatusReady {
		c.status.Store(sdkStatusReady)
	}
	for _, subscriptor := range c.readinessSubscriptors {
		subscriptor <- status
	}
}

// unsubscribe removes a particular subscriptor from the list
func (c *ConfigsClient) unsubscribe(name int) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	_, ok := c.readinessSubscriptors[name]
	if ok {
		delete(c.readinessSubscriptors, name)
	}
}

// Helper functions

func setupLogger(cfg *settings.ConfigsClientSettings) logging.LoggerInterface {
	return logging.NewLogger(&cfg.LoggerConfig)
}

func validateUserConfig(cfg *settings.ConfigsClientSettings) error {
	// Validate BlockUntilReady (readyTimeout)
	// Must be either -1 (block indefinitely) or >= 1 (block for at least 1 second)
	if cfg.BlockUntilReady != -1 && cfg.BlockUntilReady < 1 {
		return fmt.Errorf("BlockUntilReady must be either -1 (block indefinitely) or >= 1 (seconds). Got: %d", cfg.BlockUntilReady)
	}

	// Validate and clamp PollingRate (for configs, segments, RBS)
	if cfg.TaskPeriods.PollingRate == 0 {
		cfg.TaskPeriods.PollingRate = 60 // default
	} else if cfg.TaskPeriods.PollingRate < 5 {
		fmt.Printf("PollingRate must be >= 5 seconds. Provided value %d is too low. Clamping to default 60.\n",
			cfg.TaskPeriods.PollingRate)
		cfg.TaskPeriods.PollingRate = 60
	}

	// Validate and clamp PushRate (for events and impressions)
	if cfg.TaskPeriods.PushRate == 0 {
		cfg.TaskPeriods.PushRate = 60 // default
	} else if cfg.TaskPeriods.PushRate < 60 {
		fmt.Printf("PushRate must be >= 60 seconds. Provided value %d is too low. Clamping to default 60.\n",
			cfg.TaskPeriods.PushRate)
		cfg.TaskPeriods.PushRate = 60
	}

	// Validate and clamp QueueSize (for events and impressions)
	if cfg.Advanced.QueueSize == 0 {
		cfg.Advanced.QueueSize = 10000 // default
	} else if cfg.Advanced.QueueSize < 1000 {
		fmt.Printf("QueueSize must be >= 1000. Provided value %d is too low. Clamping to default 10000.\n",
			cfg.Advanced.QueueSize)
		cfg.Advanced.QueueSize = 10000
	}

	// Validate SyncMode: empty means the default; unknown values warn and fall back to the default.
	// This runs before the streamingURL check so that check sees the resolved mode.
	switch cfg.Advanced.SyncMode {
	case settings.SyncModeStreaming, settings.SyncModePolling, settings.SyncModeSingleSync:
		// valid
	case "":
		cfg.Advanced.SyncMode = settings.SyncModeStreaming
	default:
		fmt.Printf("SyncMode %q is invalid. Valid values are %q, %q and %q. Falling back to default %q.\n",
			cfg.Advanced.SyncMode, settings.SyncModeStreaming, settings.SyncModePolling,
			settings.SyncModeSingleSync, settings.SyncModeStreaming)
		cfg.Advanced.SyncMode = settings.SyncModeStreaming
	}

	// Validate streamingURL; on failure, disable streaming and fall back to polling.
	// Only relevant in streaming mode: polling and singleSync never use the URL.
	if cfg.Advanced.SyncMode == settings.SyncModeStreaming {
		parsed, err := url.Parse(cfg.Advanced.StreamingURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			fmt.Printf("streamingURL %q is invalid. Disabling streaming; SDK will use polling.\n",
				cfg.Advanced.StreamingURL)
			cfg.Advanced.SyncMode = settings.SyncModePolling
		}
	}

	return nil
}

func printWarnings(logger logging.LoggerInterface, errs []error) {
	if len(errs) != 0 {
		for _, err := range errs {
			if errType, ok := err.(dtos.FlagSetValidatonError); ok {
				logger.Warning(errType.Message)
			}
		}
	}
}

func createFallbackTreatmentCalculator(advancedConfig *settings.AdvancedConfig, logger logging.LoggerInterface) dtos.FallbackTreatmentCalculator {
	var fallbackTreatmentConf *dtos.FallbackTreatmentConfig

	// Use FallbackConfigs if provided
	if advancedConfig.FallbackConfigs != nil {
		fallbackTreatmentConf = settings.ConvertFallbackConfigsToTreatmentConfig(advancedConfig.FallbackConfigs, logger)
	} else {
		fallbackTreatmentConf = &dtos.FallbackTreatmentConfig{}
	}

	return dtos.NewFallbackTreatmentCalculatorImp(fallbackTreatmentConf)
}

func createImpressionManager(
	impressionsMode string,
	telemetryStorage storage.TelemetryRuntimeProducer,
	logger logging.LoggerInterface,
) provisional.ImpressionManager {
	var processStrategy strategy.ProcessStrategyInterface

	switch impressionsMode {
	case conf.ImpressionsModeDebug:
		// Create impression observer for debug mode
		impressionObserver, err := strategy.NewImpressionObserver(500000) // Default cache size
		if err != nil {
			logger.Error(fmt.Sprintf("Failed to create impression observer: %v", err))
			impressionObserver = nil
		}
		processStrategy = strategy.NewDebugImpl(impressionObserver, false)

	case conf.ImpressionsModeOptimized:
		// Create impression observer and counter for optimized mode
		impressionObserver, err := strategy.NewImpressionObserver(500000) // Default cache size
		if err != nil {
			logger.Error(fmt.Sprintf("Failed to create impression observer: %v", err))
			impressionObserver = nil
		}
		impressionsCounter := strategy.NewImpressionsCounter()
		processStrategy = strategy.NewOptimizedImpl(impressionObserver, impressionsCounter, telemetryStorage, false)

	case conf.ImpressionsModeNone:
		// Create impressions counter and unique keys tracker for none mode
		impressionsCounter := strategy.NewImpressionsCounter()
		bloomFilter := filter.NewBloomFilter(10000, 0.01) // 10k items, 1% false positive rate
		uniqueKeysTracker := strategy.NewUniqueKeysTracker(bloomFilter)
		processStrategy = strategy.NewNoneImpl(impressionsCounter, uniqueKeysTracker, false)

	default:
		logger.Warning(fmt.Sprintf("Invalid impressions mode '%s', defaulting to OPTIMIZED", impressionsMode))
		impressionObserver, err := strategy.NewImpressionObserver(500000)
		if err != nil {
			logger.Error(fmt.Sprintf("Failed to create impression observer: %v", err))
			impressionObserver = nil
		}
		impressionsCounter := strategy.NewImpressionsCounter()
		processStrategy = strategy.NewOptimizedImpl(impressionObserver, impressionsCounter, telemetryStorage, false)
	}

	return provisional.NewImpressionManager(processStrategy)
}

// configAPIClients holds all API clients for the configs SDK
type configAPIClients struct {
	SplitFetcher       service.SplitFetcher
	SegmentFetcher     service.SegmentFetcher
	EventRecorder      service.EventsRecorder
	ImpressionRecorder service.ImpressionsRecorder
	TelemetryRecorder  service.TelemetryRecorder
	AuthClient         service.AuthClient
}

func newConfigAPI(
	apikey string,
	cfg conf.AdvancedConfig,
	logger logging.LoggerInterface,
	metadata dtos.Metadata,
	authProvider auth.AuthProvider,
) configAPIClients {
	// Create configs fetcher
	configsFetcher := configAPI.NewHTTPConfigsFetcher(
		apikey,
		cfg,
		logger,
		metadata,
		authProvider,
	)

	// Create segment fetcher
	segmentFetcher := configAPI.NewSegmentFetcher(
		authProvider,
		logger,
		cfg,
		metadata,
	)

	// For impressions and events recorders, append /api to EventsURL
	// Commons library uses /testImpressions/bulk and /events/bulk (without /api prefix)
	// But configs SDK needs to use /api prefix for consistency with auth and configs endpoints
	eventsConf := cfg
	eventsConf.EventsURL = cfg.EventsURL + "/api"

	// Create event recorder
	eventRecorder := commonsAPI.NewHTTPEventsRecorder(
		apikey,
		eventsConf,
		logger,
	)

	// Create impression recorder
	impressionRecorder := commonsAPI.NewHTTPImpressionRecorder(
		apikey,
		eventsConf,
		logger,
	)

	// Create telemetry recorder
	telemetryRecorder := commonsAPI.NewHTTPTelemetryRecorder(
		apikey,
		cfg,
		logger,
	)

	// Auth client for streaming: backed by the auth provider, so the push manager reuses the
	// SDK's credential instead of issuing its own /auth request
	authClient := newProviderAuthClient(authProvider)

	return configAPIClients{
		SplitFetcher:       configsFetcher,
		SegmentFetcher:     segmentFetcher,
		EventRecorder:      eventRecorder,
		ImpressionRecorder: impressionRecorder,
		TelemetryRecorder:  telemetryRecorder,
		AuthClient:         authClient,
	}
}

func createAuthProvider(
	apikey string,
	cfg conf.AdvancedConfig,
	logger logging.LoggerInterface,
	metadata dtos.Metadata,
	authFetchAttemptPeriod time.Duration,
) auth.AuthProvider {
	// Create credential storage
	storage := auth.NewInMemoryCredentialStorage()

	// Create auth listener for logging
	listener := auth.NewLoggingAuthListener(logger)

	// Create HTTP credential fetcher
	fetcher := auth.NewHTTPCredentialFetcher(auth.HTTPCredentialFetcherConfig{
		APIKey:                 apikey,
		BaseURL:                cfg.AuthServiceURL,
		Logger:                 logger,
		HTTPClient:             nil, // Use default HTTP client
		AuthFetchAttemptPeriod: authFetchAttemptPeriod,
		SDKVersion:             metadata.SDKVersion,
	})

	// Create and return auth provider
	return auth.NewAuthProvider(fetcher, storage, listener)
}
