package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/splitio/go-configs-client/auth"
	"github.com/splitio/go-split-commons/v10/conf"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/service"
	commonsApi "github.com/splitio/go-split-commons/v10/service/api"
	"github.com/splitio/go-toolkit/v5/logging"
)

const (
	segmentChangesEndpointPath = "/api/v1/segmentChanges"
)

// SegmentFetcher fetches segments from the Harness Configs API with JWT authentication.
// It implements service.SegmentFetcher interface from commons.
type SegmentFetcher struct {
	httpFetcherBase // Reuse auth/retry logic from configs fetcher
}

// NewSegmentFetcher creates a new SegmentFetcher instance that implements service.SegmentFetcher.
//
// Parameters:
//   - authProvider: JWT authentication provider
//   - logger: Logger instance
//   - cfg: Advanced configuration settings (contains SdkURL)
//   - metadata: SDK metadata (contains SDK version)
//
// Returns:
//   - *SegmentFetcher: Fetcher instance that can be used with commons segment synchronizer
func NewSegmentFetcher(
	authProvider auth.AuthProvider,
	logger logging.LoggerInterface,
	cfg conf.AdvancedConfig,
	metadata dtos.Metadata,
) *SegmentFetcher {
	return &SegmentFetcher{
		httpFetcherBase: httpFetcherBase{
			authProvider: authProvider,
			logger:       logger,
			cfg:          cfg,
			metadata:     metadata,
		},
	}
}

// Fetch retrieves a segment from the Configs API with incremental sync support.
// Implements service.SegmentFetcher.Fetch interface.
//
// Parameters:
//   - name: Segment name
//   - fetchOptions: Fetch options containing changeNumber (since parameter)
//
// Returns:
//   - *dtos.SegmentChangesDTO: Segment changes with added/removed keys
//   - error: Error if fetch fails
func (s *SegmentFetcher) Fetch(
	name string,
	fetchOptions *service.SegmentRequestParams,
) (*dtos.SegmentChangesDTO, error) {
	changeNumber := int64(-1)
	if fetchOptions != nil {
		changeNumber = fetchOptions.ChangeNumber()
	}

	// Build URL: /api/v1/segmentChanges/{name}; since/till query params and cache headers come from fetchOptions
	path := fmt.Sprintf("%s/%s", segmentChangesEndpointPath, name)

	s.logger.Debug(fmt.Sprintf("Fetching segment %s with since=%d", name, changeNumber))

	// Fetch with JWT auth and 401 retry
	data, err := s.fetchSegmentRaw(path, fetchOptions)
	if err != nil {
		s.logger.Error(fmt.Sprintf("Failed to fetch segment %s: %v", name, err))
		return nil, err
	}

	// Unmarshal response
	var segmentChanges dtos.SegmentChangesDTO
	if err := json.Unmarshal(data, &segmentChanges); err != nil {
		s.logger.Error(fmt.Sprintf("Failed to unmarshal segment response for %s: %v", name, err))
		return nil, fmt.Errorf("failed to unmarshal segment response: %w", err)
	}

	s.logger.Debug(fmt.Sprintf(
		"Segment %s fetched successfully: till=%d, added=%d, removed=%d",
		name,
		segmentChanges.Till,
		len(segmentChanges.Added),
		len(segmentChanges.Removed),
	))

	return &segmentChanges, nil
}

// fetchSegmentRaw performs the HTTP request for segments with 401 retry logic
func (s *SegmentFetcher) fetchSegmentRaw(url string, params *service.SegmentRequestParams) ([]byte, error) {
	// Try to fetch with current credential
	data, err := s.fetchSegmentWithAuth(url, params)
	if err != nil {
		// Check if it's a 401 error - retry once with new token
		if s.httpFetcherBase.is401Error(err) {
			s.logger.Warning("Received 401 error, invalidating token and retrying once")

			// Invalidate the cached credential
			s.authProvider.Invalidate()

			// Retry once with fresh credential
			data, retryErr := s.fetchSegmentWithAuth(url, params)
			if retryErr != nil {
				s.logger.Error(fmt.Sprintf("Failed to fetch after token refresh: %v", retryErr))
				return nil, retryErr
			}
			return data, nil
		}
		return nil, err
	}

	return data, nil
}

// fetchSegmentWithAuth performs a single segment fetch attempt with JWT authentication
func (s *SegmentFetcher) fetchSegmentWithAuth(url string, params *service.SegmentRequestParams) ([]byte, error) {
	// Get JWT credential from auth provider
	credential, err := s.authProvider.Credential()
	if err != nil {
		s.logger.Error(fmt.Sprintf("Failed to get JWT credential: %v", err))
		return nil, err
	}

	// Create HTTP client with JWT token
	client := commonsApi.NewHTTPClient(credential.Token, s.cfg, s.cfg.SdkURL, s.logger, s.metadata)

	s.logger.Debug(fmt.Sprintf("Fetching from %s with JWT", url))

	// Create custom fetch options for segments (no additional query params)
	customFetchOptions := &segmentFetchOptions{
		sdkVersion: s.metadata.SDKVersion,
		params:     params,
	}

	data, err := client.Get(url, customFetchOptions)
	if err != nil {
		return nil, err
	}

	return data, nil
}

// segmentFetchOptions implements service.RequestParams for segment fetching
type segmentFetchOptions struct {
	sdkVersion string
	params     *service.SegmentRequestParams
}

// Apply applies custom headers for Harness FME
func (s *segmentFetchOptions) Apply(req *http.Request) error {
	// since/till query params and Cache-Control: no-cache (on-demand fetches)
	if s.params != nil {
		if err := s.params.Apply(req); err != nil {
			return err
		}
	}
	// Set Harness FME SDK version header
	req.Header.Set("x-harness-fme-sdk-version", s.sdkVersion)
	// Remove Split SDK version header (not needed for Harness)
	req.Header.Del("SplitSDKVersion")
	return nil
}
