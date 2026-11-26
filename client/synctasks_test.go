package client

import (
	"testing"

	"github.com/splitio/go-configs-client/settings"
	"github.com/splitio/go-split-commons/v10/healthcheck/application"
	"github.com/splitio/go-split-commons/v10/synchronizer"
	"github.com/splitio/go-toolkit/v5/logging"
)

func TestNewSplitTasksPerSyncMode(t *testing.T) {
	tests := []struct {
		mode      string
		wantFetch bool
	}{
		{settings.SyncModeStreaming, true},
		{settings.SyncModePolling, true},
		{settings.SyncModeSingleSync, false},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			cfg := settings.Default()
			cfg.Advanced.SyncMode = tt.mode
			advanced, _ := settings.NormalizeSDKConf(cfg.Advanced)

			got := newSplitTasks(cfg, advanced, synchronizer.Workers{}, nil, &application.Dummy{}, logging.NewLogger(nil))

			if hasFetch := got.SplitSyncTask != nil; hasFetch != tt.wantFetch {
				t.Errorf("SplitSyncTask present = %v, want %v", hasFetch, tt.wantFetch)
			}
			if hasFetch := got.SegmentSyncTask != nil; hasFetch != tt.wantFetch {
				t.Errorf("SegmentSyncTask present = %v, want %v", hasFetch, tt.wantFetch)
			}
			// Reporting is independent of the sync mode.
			if got.EventSyncTask == nil || got.ImpressionSyncTask == nil {
				t.Errorf("event/impression tasks must exist in every mode, got events=%v impressions=%v", got.EventSyncTask, got.ImpressionSyncTask)
			}
			if got.TelemetrySyncTask != nil {
				t.Error("telemetry task must stay disabled")
			}
		})
	}
}
