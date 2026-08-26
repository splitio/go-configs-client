package api

import (
	"encoding/json"

	"github.com/splitio/go-split-commons/v10/conf"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/service"
	"github.com/splitio/go-split-commons/v10/service/api"
	"github.com/splitio/go-split-commons/v10/service/api/specs"
	"github.com/splitio/go-toolkit/v5/logging"
)

// ConfigsAuthAPIClient struct is responsible for authenticating client for configs API
// This is a wrapper around the commons AuthAPIClient but uses the v3 auth endpoint with capabilities
type ConfigsAuthAPIClient struct {
	client       api.Client
	fetchOptions *service.AuthRequestParams
	logger       logging.LoggerInterface
}

// NewConfigsAuthAPIClient instantiates and returns a ConfigsAuthAPIClient for the configs SDK
func NewConfigsAuthAPIClient(apikey string, cfg conf.AdvancedConfig, logger logging.LoggerInterface, metadata dtos.Metadata) service.AuthClient {
	return &ConfigsAuthAPIClient{
		client:       api.NewHTTPClient(apikey, cfg, cfg.AuthServiceURL, logger, metadata),
		fetchOptions: service.MakeAuthRequestParams(specs.Match(cfg.AuthSpecVersion)),
		logger:       logger,
	}
}

// Authenticate performs authentication for configs API using v3 auth endpoint with capabilities
func (a *ConfigsAuthAPIClient) Authenticate() (*dtos.Token, error) {
	raw, err := a.client.Get("/api/v3/auth?capabilities=config,aiconfig", a.fetchOptions)
	if err != nil {
		a.logger.Error("Error while authenticating for configs", err)
		return nil, err
	}

	token := dtos.Token{}
	err = json.Unmarshal(raw, &token)
	if err != nil {
		return nil, err
	}
	return &token, nil
}
