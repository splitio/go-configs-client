package settings

import (
	"testing"

	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine/grammar"
	"github.com/splitio/go-split-commons/v10/engine/grammar/constants"
	"github.com/splitio/go-split-commons/v10/engine/grammar/datatypes"
	"github.com/splitio/go-toolkit/v5/logging"
)

func TestDefault(t *testing.T) {
	cfg := Default()

	if cfg == nil {
		t.Fatal("Default() returned nil")
	}

	if cfg.BlockUntilReady != 10 {
		t.Errorf("expected BlockUntilReady to be 10, got %d", cfg.BlockUntilReady)
	}

	if cfg.TaskPeriods.PollingRate != 60 {
		t.Errorf("expected PollingRate to be 60, got %d", cfg.TaskPeriods.PollingRate)
	}

	if cfg.TaskPeriods.PushRate != 60 {
		t.Errorf("expected PushRate to be 60, got %d", cfg.TaskPeriods.PushRate)
	}

	if cfg.Advanced.QueueSize != 10000 {
		t.Errorf("expected QueueSize to be 10000, got %d", cfg.Advanced.QueueSize)
	}

	if cfg.Advanced.SyncMode != SyncModeStreaming {
		t.Errorf("expected SyncMode to be %q, got %q", SyncModeStreaming, cfg.Advanced.SyncMode)
	}

	if cfg.Advanced.StreamingURL != "https://streaming.split.io" {
		t.Errorf("expected StreamingURL to be https://streaming.split.io, got %s", cfg.Advanced.StreamingURL)
	}
}

func TestInSplitTreatmentIsAnUnsupportedMatcher(t *testing.T) {
	builder := grammar.NewRuleBuilder(nil, nil, nil, GetConfigRules(), GetConfigRules(), logging.NewLogger(nil), nil)

	_, err := builder.BuildMatcher(&dtos.MatcherDTO{
		MatcherType: constants.MatcherTypeInSplitTreatment,
		Dependency:  &dtos.DependencyMatcherDataDTO{Split: "other", Treatments: []string{"on"}},
	})
	if _, ok := err.(datatypes.UnsupportedMatcherError); !ok {
		t.Error("IN_SPLIT_TREATMENT should be an unsupported matcher for configs. got: ", err)
	}

	// a supported matcher is still built
	if _, err := builder.BuildMatcher(&dtos.MatcherDTO{MatcherType: constants.MatcherTypeAllKeys}); err != nil {
		t.Error("ALL_KEYS should be supported. got: ", err)
	}
}
