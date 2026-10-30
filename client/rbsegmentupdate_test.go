package client

import (
	"encoding/json"
	"testing"

	localDtos "github.com/splitio/go-configs-client/dtos"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/push"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/split"
	"github.com/splitio/go-toolkit/v5/common"
	"github.com/splitio/go-toolkit/v5/datautils"
	sseMocks "github.com/splitio/go-toolkit/v5/sse/mocks"
)

// buildRBSegmentUpdateSSEEvent builds a raw SSE "message" event shaped exactly like a real
// RB_SEGMENT_UPDATE notification, except its inline `d` payload is encoded using Harness's wire
// format for a rule-based segment (localDtos.RuleBasedSegmentAPIDTO: "identifier" + nested
// "targeting") rather than commons' native dtos.RuleBasedSegmentDTO shape ("name" + top-level
// "conditions"/"excluded"). This mirrors what commons' push.NotificationParserImpl actually
// receives over the wire from the Configs streaming channel. withPayload controls whether the
// notification carries an inline `d` payload at all: some RB_SEGMENT_UPDATE notifications arrive
// with no payload, relying entirely on the RequiresFetch fallback.
func buildRBSegmentUpdateSSEEvent(t *testing.T, changeNumber int64, previousChangeNumber int64, withPayload bool) *sseMocks.RawEventMock {
	t.Helper()

	var definition *string
	var compressType *int
	if withPayload {
		harnessShaped := localDtos.RuleBasedSegmentAPIDTO{
			Identifier:      "test-rbs",
			TrafficTypeName: "user",
			ChangeNumber:    changeNumber,
			Targeting: &localDtos.RBSTargetingDTO{
				Conditions: []localDtos.ConfigConditionDTO{},
				Excluded:   localDtos.ExcludedDTO{},
			},
		}
		raw, err := json.Marshal(harnessShaped)
		if err != nil {
			t.Fatalf("failed to marshal Harness-shaped RBS payload: %v", err)
		}
		encoded, err := datautils.Encode(raw, datautils.Base64)
		if err != nil {
			t.Fatalf("failed to base64-encode RBS payload: %v", err)
		}
		definition = common.StringRef(encoded)
		compressType = common.IntRef(datautils.None)
	}

	// Mirrors commons' unexported push.genericMessageData wire shape.
	nested := struct {
		Type                 string  `json:"type"`
		ChangeNumber         int64   `json:"changeNumber"`
		PreviousChangeNumber int64   `json:"pcn"`
		CompressType         *int    `json:"c"`
		Definition           *string `json:"d"`
	}{
		Type:                 split.UpdateTypeRuleBasedChange,
		ChangeNumber:         changeNumber,
		PreviousChangeNumber: previousChangeNumber,
		CompressType:         compressType,
		Definition:           definition,
	}
	nestedJSON, err := json.Marshal(nested)
	if err != nil {
		t.Fatalf("failed to marshal nested message data: %v", err)
	}

	// Mirrors commons' unexported push.genericData wire shape.
	outer := struct {
		Timestamp int64  `json:"timestamp"`
		Channel   string `json:"channel"`
		Data      string `json:"data"`
	}{
		Timestamp: 123,
		Channel:   "sarasa_splits",
		Data:      string(nestedJSON),
	}
	outerJSON, err := json.Marshal(outer)
	if err != nil {
		t.Fatalf("failed to marshal outer SSE event data: %v", err)
	}

	return &sseMocks.RawEventMock{
		IDCall:      func() string { return "abc" },
		EventCall:   func() string { return dtos.SSEEventTypeMessage },
		DataCall:    func() string { return string(outerJSON) },
		RetryCall:   func() int64 { return 0 },
		IsErrorCall: func() bool { return false },
		IsEmptyCall: func() bool { return false },
	}
}

func TestConfigSynchronizerRebuildsHarnessShapedRBSegmentUpdateBeforeCommonsFastPath(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{result: &split.UpdateResult{}}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})
	inner := &mockSynchronizer{}
	wrapped := &configSynchronizer{Synchronizer: inner, handler: handler}

	event := buildRBSegmentUpdateSSEEvent(t, 123, 100, true)

	var captured *dtos.SplitChangeUpdate
	parser := push.NewNotificationParserImpl(
		&capturingLogger{},
		func(u *dtos.SplitChangeUpdate) error { captured = u; return wrapped.SynchronizeFeatureFlags(u) },
		func(*dtos.SplitKillUpdate) error { return nil },
		func(*dtos.SegmentChangeUpdate) error { return nil },
		func(*dtos.ControlUpdate) *int64 { return nil },
		func(*dtos.OccupancyMessage) *int64 { return nil },
		func(*dtos.AblyError) *int64 { return nil },
		func(*dtos.LargeSegmentChangeUpdate) error { return nil },
		func(*dtos.ConfigChangeUpdate) error { return nil },
	)

	if _, err := parser.ParseAndForward(event); err != nil {
		t.Fatalf("expected no error parsing the SSE event, got: %v", err)
	}

	if captured == nil {
		t.Fatal("expected onSplitUpdate to be invoked")
	}
	// Commons unmarshals the Harness-shaped payload directly into its own RuleBasedSegmentDTO, so
	// the name comes out empty even though the wire payload carried a real identifier ("test-rbs").
	if captured.RuleBasedSegment() == nil || captured.RuleBasedSegment().Name != "" {
		t.Fatalf("expected commons to misparse the Harness-shaped payload into an empty Name, got: %+v", captured.RuleBasedSegment())
	}

	// The synchronizer must not hand that misparsed segment to commons' fast path: it rebuilds the
	// update from the raw definition, so the embedded synchronizer sees the right name.
	if !inner.ffSynchronizeCalled || inner.lastFFChange == nil || inner.lastFFChange.RuleBasedSegment() == nil {
		t.Fatal("expected the rebuilt RB_SEGMENT_UPDATE to be delegated to the embedded synchronizer")
	}
	rebuilt := inner.lastFFChange.RuleBasedSegment()
	if rebuilt.Name != "test-rbs" || rebuilt.ChangeNumber != 123 {
		t.Errorf("expected the rebuilt rule-based segment to be test-rbs@123, got: %+v", rebuilt)
	}
	// The wire payload carries no status; commons parses it as "" and removes any non-ACTIVE segment.
	if rebuilt.Status != "ACTIVE" {
		t.Errorf("expected the rebuilt rule-based segment to be ACTIVE, got status %q", rebuilt.Status)
	}
	if pcn := inner.lastFFChange.PreviousChangeNumber(); pcn == nil || *pcn != 100 {
		t.Errorf("expected the previous change number 100 to be preserved, got: %v", pcn)
	}
	if fetcher.called {
		t.Error("expected no direct fetch: commons' fast path decides whether one is needed")
	}
}

// requiresFetchSynchronizer stands in for commons' real synchronizer.SynchronizerImpl for the one
// behavior this test depends on: when a SplitChangeUpdate carries no inline feature-flag or
// rule-based-segment payload (as happens for a RB_SEGMENT_UPDATE with no `d`), commons' real
// split.UpdaterImpl.SynchronizeFeatureFlags treats it as RequiresFetch and falls back to
// SynchronizeSplits on the same fetcher (synchronizer/worker/split/split.go's
// SynchronizeFeatureFlags: "if result.RequiresFetch { return s.SynchronizeSplits(...) }").
type requiresFetchSynchronizer struct {
	*mockSynchronizer
	fetcher *mockConfigFetcher
}

func (r *requiresFetchSynchronizer) SynchronizeFeatureFlags(update *dtos.SplitChangeUpdate) error {
	r.mockSynchronizer.SynchronizeFeatureFlags(update)
	if update.FeatureFlag() == nil && update.RuleBasedSegment() == nil {
		changeNumber := update.ChangeNumber()
		_, err := r.fetcher.SynchronizeSplits(&changeNumber)
		return err
	}
	return nil
}

func TestConfigSynchronizerFallsBackToFetchOnRBSegmentUpdateWithNoInlinePayload(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{result: &split.UpdateResult{}}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})
	inner := &requiresFetchSynchronizer{mockSynchronizer: &mockSynchronizer{}, fetcher: fetcher}
	wrapped := &configSynchronizer{Synchronizer: inner, handler: handler}

	event := buildRBSegmentUpdateSSEEvent(t, 123, 100, false)

	parser := push.NewNotificationParserImpl(
		&capturingLogger{},
		func(u *dtos.SplitChangeUpdate) error { return wrapped.SynchronizeFeatureFlags(u) },
		func(*dtos.SplitKillUpdate) error { return nil },
		func(*dtos.SegmentChangeUpdate) error { return nil },
		func(*dtos.ControlUpdate) *int64 { return nil },
		func(*dtos.OccupancyMessage) *int64 { return nil },
		func(*dtos.AblyError) *int64 { return nil },
		func(*dtos.LargeSegmentChangeUpdate) error { return nil },
		func(*dtos.ConfigChangeUpdate) error { return nil },
	)

	if _, err := parser.ParseAndForward(event); err != nil {
		t.Fatalf("expected no error parsing the SSE event, got: %v", err)
	}

	if !fetcher.called {
		t.Fatal("expected a RB_SEGMENT_UPDATE with no inline payload to fall back to fetching")
	}
	if fetcher.lastTill == nil || *fetcher.lastTill != 123 {
		t.Errorf("expected fetch till=123, got: %v", fetcher.lastTill)
	}
}

func TestConfigSynchronizerDelegatesFeatureFlagUpdatesToEmbeddedSynchronizer(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})
	inner := &mockSynchronizer{}
	wrapped := &configSynchronizer{Synchronizer: inner, handler: handler}

	update := dtos.NewSplitChangeUpdate(dtos.NewBaseUpdate(dtos.NewBaseMessage(0, "chan"), 5), nil, nil)
	if err := wrapped.SynchronizeFeatureFlags(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if !inner.ffSynchronizeCalled {
		t.Error("expected non-RB feature-flag updates to still be delegated to the embedded synchronizer")
	}
	if fetcher.called {
		t.Error("expected no direct fetch for a feature-flag update; that's the embedded synchronizer's job")
	}
}
