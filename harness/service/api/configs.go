package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/splitio/go-configs-client/harness/auth"
	localDtos "github.com/splitio/go-configs-client/harness/dtos"
	"github.com/splitio/go-split-commons/v9/conf"
	"github.com/splitio/go-split-commons/v9/dtos"
	"github.com/splitio/go-split-commons/v9/service"
	"github.com/splitio/go-split-commons/v9/service/api"
	"github.com/splitio/go-toolkit/v5/logging"
)

const (
	// Default configs endpoint path (v1 API)
	configsEndpointPath = "/api/v1/configs"
)

// configsFetchOptions wraps FlagRequestParams to add custom headers for Harness FME
type configsFetchOptions struct {
	base       *service.FlagRequestParams
	sdkVersion string
}

// Apply applies the fetch options to the HTTP request, including custom headers
func (c *configsFetchOptions) Apply(req *http.Request) error {
	// Apply base options if present
	if c.base != nil {
		if err := c.base.Apply(req); err != nil {
			return err
		}
	}
	// Remove the SplitSDKVersion header (added by commons library)
	// For Harness FME, auth and configs endpoints should only use x-harness-fme-sdk-version
	req.Header.Del("SplitSDKVersion")

	// Add Harness FME SDK version header
	if c.sdkVersion != "" {
		req.Header.Set("x-harness-fme-sdk-version", c.sdkVersion)
	}

	// MS1: Remove rbSince and s parameters from query string
	// Rule-based segments are not supported in Milestone 1
	// The s parameter (spec version) is also not used
	if req.URL != nil {
		query := req.URL.Query()
		query.Del("rbSince")
		query.Del("s")
		req.URL.RawQuery = query.Encode()
	}

	return nil
}

// ChangeNumber returns the change number from base options
func (c *configsFetchOptions) ChangeNumber() int64 {
	if c.base != nil {
		return c.base.ChangeNumber()
	}
	return -1
}

// httpFetcherBase provides common functionality for HTTP-based fetchers
type httpFetcherBase struct {
	client       api.Client
	authProvider auth.AuthProvider
	logger       logging.LoggerInterface
	apikey       string
	cfg          conf.AdvancedConfig
	metadata     dtos.Metadata
}

// fetchRaw performs the HTTP request and returns the raw response body with 401 retry logic
func (h *httpFetcherBase) fetchRaw(path string, fetchOptions *service.FlagRequestParams) ([]byte, error) {
	changeNumber := int64(-1)
	if fetchOptions != nil {
		changeNumber = fetchOptions.ChangeNumber()
	} else {
		// Create default fetchOptions if nil
		fetchOptions = service.MakeFlagRequestParams().WithChangeNumber(-1)
	}

	url := fmt.Sprintf("%s?since=%d", path, changeNumber)

	// Try to fetch with current credential
	data, err := h.fetchWithAuth(url, fetchOptions)
	if err != nil {
		// Check if it's a 401 error - retry once with new token
		if h.is401Error(err) {
			h.logger.Warning("Received 401 error, invalidating token and retrying once")

			// Invalidate the cached credential
			h.authProvider.Invalidate()

			// Retry once with fresh credential
			data, retryErr := h.fetchWithAuth(url, fetchOptions)
			if retryErr != nil {
				h.logger.Error(fmt.Sprintf("Failed to fetch after token refresh: %v", retryErr))
				return nil, retryErr
			}
			return data, nil
		}
		return nil, err
	}

	return data, nil
}

// fetchWithAuth performs a single fetch attempt with JWT authentication
func (h *httpFetcherBase) fetchWithAuth(url string, fetchOptions *service.FlagRequestParams) ([]byte, error) {
	// Get JWT credential from auth provider
	credential, err := h.authProvider.Credential()
	if err != nil {
		h.logger.Error(fmt.Sprintf("Failed to get JWT credential: %v", err))
		return nil, err
	}

	// Create HTTP client with JWT token
	client := api.NewHTTPClient(credential.Token, h.cfg, h.cfg.SdkURL, h.logger, h.metadata)

	h.logger.Debug(fmt.Sprintf("Fetching from %s with JWT", url))

	// Create custom fetch options that include the Harness FME SDK version header
	customFetchOptions := &configsFetchOptions{
		base:       fetchOptions,
		sdkVersion: h.metadata.SDKVersion,
	}

	data, err := client.Get(url, customFetchOptions)
	if err != nil {
		return nil, err
	}

	return data, nil
}

// is401Error checks if the error is a 401 Unauthorized error
func (h *httpFetcherBase) is401Error(err error) bool {
	if err == nil {
		return false
	}
	// Check if error message contains 401 or Unauthorized
	errStr := err.Error()
	return containsAny(errStr, "401", "Unauthorized", "unauthorized")
}

// containsAny checks if a string contains any of the given substrings
func containsAny(s string, substrs ...string) bool {
	for _, substr := range substrs {
		if len(s) >= len(substr) {
			for i := 0; i <= len(s)-len(substr); i++ {
				if s[i:i+len(substr)] == substr {
					return true
				}
			}
		}
	}
	return false
}

// HTTPConfigsFetcher fetches configs from the Harness Configs API and converts them to Definition format.
// This allows the configs SDK to reuse the existing Harness evaluation engine.
type HTTPConfigsFetcher struct {
	httpFetcherBase
}

// NewHTTPConfigsFetcher creates a new HTTPConfigsFetcher instance that implements service.SplitFetcher.
//
// Parameters:
//   - apikey: Split API key (used for initial HTTP client, JWT replaces it)
//   - cfg: Advanced configuration settings
//   - logger: Logger instance
//   - metadata: SDK metadata (should contain SDK version "go-configs-1.0.0")
//   - authProvider: JWT authentication provider
//
// Returns:
//   - service.SplitFetcher: Fetcher instance that can be used with the synchronizer
func NewHTTPConfigsFetcher(
	apikey string,
	cfg conf.AdvancedConfig,
	logger logging.LoggerInterface,
	metadata dtos.Metadata,
	authProvider auth.AuthProvider,
) service.SplitFetcher {
	return &HTTPConfigsFetcher{
		httpFetcherBase: httpFetcherBase{
			client:       api.NewHTTPClient(apikey, cfg, cfg.SdkURL, logger, metadata),
			authProvider: authProvider,
			logger:       logger,
			apikey:       apikey,
			cfg:          cfg,
			metadata:     metadata,
		},
	}
}

// Fetch retrieves configs from the API and converts them to FFResponse format.
// This implements the SplitFetcher interface, allowing it to be used interchangeably
// with the standard split fetcher.
//
// Parameters:
//   - fetchOptions: Request parameters including change number and flag sets filter
//
// Returns:
//   - dtos.FFResponse: Converted configs in feature flag response format
//   - error: Any error that occurred during fetching or conversion
func (f *HTTPConfigsFetcher) Fetch(fetchOptions *service.FlagRequestParams) (dtos.FFResponse, error) {
	changeNumber := int64(-1)
	if fetchOptions != nil {
		changeNumber = fetchOptions.ChangeNumber()
	}

	f.logger.Debug(fmt.Sprintf("Fetching configs from API (since: %d)", changeNumber))

	// Use fetchRaw to get the response body
	data, err := f.fetchRaw(configsEndpointPath, fetchOptions)
	if err != nil {
		return nil, err
	}

	// Unmarshal the response - configs are wrapped in a "configs" object
	var response localDtos.ConfigsResponseDTO
	if err := json.Unmarshal(data, &response); err != nil {
		f.logger.Error(fmt.Sprintf("Failed to unmarshal configs response: %v", err))
		return nil, err
	}

	configsResponse := response.Configs
	f.logger.Debug(fmt.Sprintf("Fetched %d configs", len(configsResponse.Updated)))

	// Convert configs to DefinitionResponse
	return f.convertToDefinitionResponse(configsResponse, changeNumber)
}

// IsProxy returns false as this is not a proxy fetcher
func (f *HTTPConfigsFetcher) IsProxy() bool {
	return false
}

// convertToDefinitionResponse converts the configs API response to DefinitionResponse format.
func (f *HTTPConfigsFetcher) convertToDefinitionResponse(
	configsResponse localDtos.ConfigsDTO,
	previousChangeNumber int64,
) (dtos.FFResponse, error) {
	// Pre-allocate space for both updated and removed configs
	definitions := make([]dtos.SplitDTO, 0, len(configsResponse.Updated)+len(configsResponse.Removed))
	conversionErrors := 0

	// Process updated configs (convert to ACTIVE definitions)
	for _, config := range configsResponse.Updated {
		definition, err := localDtos.ConvertConfigToDefinition(config)
		if err != nil {
			f.logger.Warning(fmt.Sprintf("Failed to convert config '%s': %v", config.Identifier, err))
			conversionErrors++
			continue
		}
		definitions = append(definitions, *definition)
	}

	// Process removed configs (convert to ARCHIVED definitions)
	// The commons synchronizer will automatically remove ARCHIVED definitions from storage
	for _, configName := range configsResponse.Removed {
		if configName == "" {
			f.logger.Warning("Skipping empty config name in removed list")
			continue
		}

		// Create a minimal ARCHIVED definition
		// The synchronizer only needs Name and Status to remove it from storage
		archivedDefinition := dtos.SplitDTO{
			Name:             configName,
			Status:           "ARCHIVED",
			ChangeNumber:     configsResponse.Till,
			Killed:           false,
			DefaultTreatment: "control",
			TrafficTypeName:  "user",
		}
		definitions = append(definitions, archivedDefinition)
		f.logger.Debug(fmt.Sprintf("Marking config '%s' as ARCHIVED for removal", configName))
	}

	if conversionErrors > 0 {
		f.logger.Warning(fmt.Sprintf("Failed to convert %d configs", conversionErrors))
	}

	// Use the till from the API response
	// The API returns since/till to track incremental fetches
	till := configsResponse.Till
	since := configsResponse.Since

	// Create a configs response (similar to V1.3)
	// Note: Configs don't have separate rule-based segments, they're embedded in the config
	// So we set rbSince and rbTill to the same values as since/till to indicate they're synced
	response := &ConfigsDefinitionResponse{
		definitions: definitions,
		since:       since,
		till:        till,
		rbSince:     since,
		rbTill:      till,
	}

	f.logger.Debug(fmt.Sprintf("Converted %d configs to definitions (%d updated, %d removed) (since: %d, till: %d)",
		len(definitions), len(configsResponse.Updated), len(configsResponse.Removed), previousChangeNumber, till))

	return response, nil
}

// ConfigsDefinitionResponse implements dtos.FFResponse for configs
type ConfigsDefinitionResponse struct {
	definitions       []dtos.SplitDTO
	ruleBasedSegments []dtos.RuleBasedSegmentDTO
	since             int64
	till              int64
	rbSince           int64
	rbTill            int64
}

func (r *ConfigsDefinitionResponse) NeedsAnotherFetch() bool {
	// Return true to break the fetch loop (counterintuitive naming, but this is how the SDK works)
	// Configs are fetched in a single request, so we don't need multiple fetches
	return true
}

func (r *ConfigsDefinitionResponse) RuleBasedSegments() []dtos.RuleBasedSegmentDTO {
	return r.ruleBasedSegments
}

func (r *ConfigsDefinitionResponse) FeatureFlags() []dtos.SplitDTO {
	return r.definitions
}

func (r *ConfigsDefinitionResponse) FFTill() int64 {
	return r.till
}

func (r *ConfigsDefinitionResponse) RBTill() int64 {
	return r.rbTill
}

func (r *ConfigsDefinitionResponse) FFSince() int64 {
	return r.since
}

func (r *ConfigsDefinitionResponse) RBSince() int64 {
	return r.rbSince
}
