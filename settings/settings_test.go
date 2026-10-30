package settings

import (
	"testing"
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
