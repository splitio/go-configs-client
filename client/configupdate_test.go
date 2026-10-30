package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	localDtos "github.com/splitio/go-configs-client/dtos"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/flagsets"
	"github.com/splitio/go-split-commons/v10/storage/inmemory/mutexmap"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/split"
)

// capturingLogger records every message passed to it (as a single concatenated string per
// call) so tests can assert on what was/wasn't logged, e.g. that no config payload ever appears.
type capturingLogger struct {
	messages []string
}

func (l *capturingLogger) record(msg ...interface{}) {
	l.messages = append(l.messages, fmt.Sprint(msg...))
}
func (l *capturingLogger) Error(msg ...interface{})   { l.record(msg...) }
func (l *capturingLogger) Warning(msg ...interface{}) { l.record(msg...) }
func (l *capturingLogger) Info(msg ...interface{})    { l.record(msg...) }
func (l *capturingLogger) Debug(msg ...interface{})   { l.record(msg...) }
func (l *capturingLogger) Verbose(msg ...interface{}) { l.record(msg...) }

func (l *capturingLogger) all() string {
	return strings.Join(l.messages, "\n")
}

func newTestSplitStorage() *mutexmap.MMSplitStorage {
	return mutexmap.NewMMSplitStorage(flagsets.NewFlagSetFilter([]string{}))
}

func i64(v int64) *int64 { return &v }

func configJSON(t *testing.T, identifier string, changeNumber int64) string {
	t.Helper()
	return fmt.Sprintf(`{"identifier":%q,"default":"on","changeNumber":%d,"variants":{"on":{}}}`, identifier, changeNumber)
}

func newUpdate(changeNumber int64, pcn *int64, definition *string) *dtos.ConfigChangeUpdate {
	base := dtos.NewBaseUpdate(dtos.NewBaseMessage(0, "configs"), changeNumber)
	return dtos.NewConfigChangeUpdate(base, pcn, definition, nil)
}

func TestConfigUpdateHandlerAppliesImmediatelyWhenNotInStorage(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{}
	logger := &capturingLogger{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, logger)

	def := configJSON(t, "cfg1", 10)
	update := newUpdate(10, nil, &def)

	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	stored := storage.Split("cfg1")
	if stored == nil {
		t.Fatal("expected cfg1 to be written to storage")
	}
	if stored.ChangeNumber != 10 {
		t.Errorf("expected stored config change number 10, got %d", stored.ChangeNumber)
	}
	if fetcher.called {
		t.Error("expected no fetch when the update applied immediately")
	}
}

func TestConfigUpdateHandlerSyncsNewlyReferencedSegmentsAfterIFFApply(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{}
	segmentUpdater := &mockSegmentUpdater{}
	segmentStorage := &mockSegmentStorage{segments: map[string]bool{"cached-seg": true}}
	handler := NewConfigUpdateHandler(storage, fetcher, segmentUpdater, segmentStorage, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	config := localDtos.ConfigDTO{
		Identifier:   "cfg1",
		ChangeNumber: 10,
		Variants:     map[string]interface{}{"on": map[string]interface{}{}},
		Targeting: &localDtos.TargetingDTO{
			Default: "on",
			Conditions: []localDtos.ConfigConditionDTO{
				{
					Type:       "ROLLOUT",
					Combiner:   "AND",
					Partitions: []localDtos.PartitionDTO{{Variant: "on", Size: 100}},
					Matchers: []localDtos.ConfigMatcherDTO{
						{Type: "IN_SEGMENT", Data: map[string]interface{}{"value": "cached-seg"}},
						{Type: "IN_SEGMENT", Data: map[string]interface{}{"value": "new-seg"}},
					},
				},
			},
		},
	}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("failed to marshal test config: %v", err)
	}
	def := string(raw)
	update := newUpdate(10, nil, &def)

	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if len(segmentUpdater.syncedSegments) != 1 || segmentUpdater.syncedSegments[0] != "new-seg" {
		t.Errorf("expected only new-seg (not already cached) to be synced, got: %v", segmentUpdater.syncedSegments)
	}
}

func TestConfigUpdateHandlerFetchesMissingReferencedRuleBasedSegmentAfterIFFApply(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{result: &split.UpdateResult{}}
	rbsStorage := &mockRuleBasedSegmentStorage{} // nothing present
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, rbsStorage, &capturingLogger{})

	config := localDtos.ConfigDTO{
		Identifier:   "cfg1",
		ChangeNumber: 10,
		Variants:     map[string]interface{}{"on": map[string]interface{}{}},
		Targeting: &localDtos.TargetingDTO{
			Default: "on",
			Conditions: []localDtos.ConfigConditionDTO{
				{
					Type:       "ROLLOUT",
					Combiner:   "AND",
					Partitions: []localDtos.PartitionDTO{{Variant: "on", Size: 100}},
					Matchers: []localDtos.ConfigMatcherDTO{
						{Type: "IN_RULE_BASED_SEGMENT", Data: map[string]interface{}{"value": "missing-rbs"}},
					},
				},
			},
		},
	}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("failed to marshal test config: %v", err)
	}
	def := string(raw)
	update := newUpdate(10, nil, &def)

	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	stored := storage.Split("cfg1")
	if stored == nil || stored.ChangeNumber != 10 {
		t.Errorf("expected cfg1 to still be applied immediately via IFF, got: %+v", stored)
	}
	if !fetcher.called {
		t.Fatal("expected a backfill resync when a referenced rule-based segment isn't in storage yet")
	}
	if fetcher.lastTill != nil {
		t.Errorf("expected the RBS backfill to use till=nil (a full resync), got: %v", *fetcher.lastTill)
	}
}

func TestConfigUpdateHandlerSyncsSegmentsReferencedFromWithinBackfilledRuleBasedSegment(t *testing.T) {
	storage := newTestSplitStorage()
	// The RBS backfill's resync reports a segment referenced from within the newly-fetched RBS's
	// own conditions/excluded list, not from cfg1's own matchers — commons folds this in via
	// getSegmentsFromRuleBasedSegments, and it must be synced same as any other referenced segment.
	fetcher := &mockConfigFetcher{result: &split.UpdateResult{ReferencedSegments: []string{"seg-inside-rbs"}}}
	rbsStorage := &mockRuleBasedSegmentStorage{} // "missing-rbs" not present yet
	segmentUpdater := &mockSegmentUpdater{}
	segmentStorage := &mockSegmentStorage{segments: map[string]bool{}}
	handler := NewConfigUpdateHandler(storage, fetcher, segmentUpdater, segmentStorage, rbsStorage, &capturingLogger{})

	config := localDtos.ConfigDTO{
		Identifier:   "cfg1",
		ChangeNumber: 10,
		Variants:     map[string]interface{}{"on": map[string]interface{}{}},
		Targeting: &localDtos.TargetingDTO{
			Default: "on",
			Conditions: []localDtos.ConfigConditionDTO{
				{
					Type:       "ROLLOUT",
					Combiner:   "AND",
					Partitions: []localDtos.PartitionDTO{{Variant: "on", Size: 100}},
					Matchers: []localDtos.ConfigMatcherDTO{
						{Type: "IN_RULE_BASED_SEGMENT", Data: map[string]interface{}{"value": "missing-rbs"}},
					},
				},
			},
		},
	}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("failed to marshal test config: %v", err)
	}
	def := string(raw)
	update := newUpdate(10, nil, &def)

	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if !fetcher.called {
		t.Fatal("expected a backfill resync when the referenced rule-based segment isn't in storage yet")
	}
	if len(segmentUpdater.syncedSegments) != 1 || segmentUpdater.syncedSegments[0] != "seg-inside-rbs" {
		t.Errorf("expected seg-inside-rbs (referenced from within the backfilled RBS) to be synced, got: %v", segmentUpdater.syncedSegments)
	}
}

func TestConfigUpdateHandlerAppliesImmediatelyWhenReferencedRuleBasedSegmentIsPresent(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{}
	rbsStorage := &mockRuleBasedSegmentStorage{present: map[string]bool{"present-rbs": true}}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, rbsStorage, &capturingLogger{})

	config := localDtos.ConfigDTO{
		Identifier:   "cfg1",
		ChangeNumber: 10,
		Variants:     map[string]interface{}{"on": map[string]interface{}{}},
		Targeting: &localDtos.TargetingDTO{
			Default: "on",
			Conditions: []localDtos.ConfigConditionDTO{
				{
					Type:       "ROLLOUT",
					Combiner:   "AND",
					Partitions: []localDtos.PartitionDTO{{Variant: "on", Size: 100}},
					Matchers: []localDtos.ConfigMatcherDTO{
						{Type: "IN_RULE_BASED_SEGMENT", Data: map[string]interface{}{"value": "present-rbs"}},
					},
				},
			},
		},
	}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("failed to marshal test config: %v", err)
	}
	def := string(raw)
	update := newUpdate(10, nil, &def)

	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	stored := storage.Split("cfg1")
	if stored == nil || stored.ChangeNumber != 10 {
		t.Errorf("expected cfg1 applied immediately since its referenced RBS is already present, got: %+v", stored)
	}
	if fetcher.called {
		t.Error("expected no fetch when the referenced rule-based segment is already present")
	}
}

func TestConfigUpdateHandlerIFFDoesNotAdvanceStorageChangeNumber(t *testing.T) {
	storage := newTestSplitStorage()
	// Seed the environment-wide change number, independent of any single config's.
	storage.Update([]dtos.SplitDTO{{Name: "unrelated", ChangeNumber: 100}}, nil, 100)

	fetcher := &mockConfigFetcher{}
	logger := &capturingLogger{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, logger)

	before, err := storage.ChangeNumber()
	if err != nil {
		t.Fatalf("unexpected error reading change number: %v", err)
	}

	def := configJSON(t, "cfg1", 10)
	update := newUpdate(10, nil, &def)
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	after, err := storage.ChangeNumber()
	if err != nil {
		t.Fatalf("unexpected error reading change number: %v", err)
	}
	if before != after {
		t.Errorf("expected storage change number to remain %d after an IFF apply, got %d", before, after)
	}
}

func TestConfigUpdateHandlerAppliesImmediatelyWhenNewer(t *testing.T) {
	storage := newTestSplitStorage()
	storage.Update([]dtos.SplitDTO{{Name: "cfg1", ChangeNumber: 5}}, nil, 5)

	fetcher := &mockConfigFetcher{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	def := configJSON(t, "cfg1", 10)
	update := newUpdate(10, nil, &def)
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	stored := storage.Split("cfg1")
	if stored == nil || stored.ChangeNumber != 10 {
		t.Errorf("expected cfg1 updated to change number 10, got: %+v", stored)
	}
	if fetcher.called {
		t.Error("expected no fetch when the update applied immediately")
	}
}

func TestConfigUpdateHandlerAppliesImmediatelyWhenPreviousChangeNumberChains(t *testing.T) {
	storage := newTestSplitStorage()
	storage.Update([]dtos.SplitDTO{{Name: "cfg1", ChangeNumber: 10}}, nil, 10)

	fetcher := &mockConfigFetcher{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	// Not strictly newer than the stored change number, but its previous change number chains
	// directly onto what's stored, so it must still apply immediately per the truth table.
	def := configJSON(t, "cfg1", 8)
	update := newUpdate(8, i64(10), &def)
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	stored := storage.Split("cfg1")
	if stored == nil || stored.ChangeNumber != 8 {
		t.Errorf("expected cfg1 updated to change number 8, got: %+v", stored)
	}
	if fetcher.called {
		t.Error("expected no fetch when the update applied immediately")
	}
}

func TestConfigUpdateHandlerDiscardsOutOfOrderUpdateWithoutWriteOrFetch(t *testing.T) {
	storage := newTestSplitStorage()
	storage.Update([]dtos.SplitDTO{{Name: "cfg1", ChangeNumber: 10}}, nil, 10)

	fetcher := &mockConfigFetcher{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	def := configJSON(t, "cfg1", 5)
	update := newUpdate(5, i64(3), &def) // neither newer nor chained from stored (10)
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	stored := storage.Split("cfg1")
	if stored == nil || stored.ChangeNumber != 10 {
		t.Errorf("expected cfg1 to remain at change number 10, got: %+v", stored)
	}
	if fetcher.called {
		t.Error("expected out-of-order updates to be discarded without a fetch")
	}
}

func TestConfigUpdateHandlerDuplicateUpdateIsIdempotent(t *testing.T) {
	storage := newTestSplitStorage()
	storage.Update([]dtos.SplitDTO{{Name: "cfg1", ChangeNumber: 10}}, nil, 10)

	fetcher := &mockConfigFetcher{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	def := configJSON(t, "cfg1", 10)
	update := newUpdate(10, i64(9), &def) // same change number as already stored; pcn doesn't chain
	for i := 0; i < 2; i++ {
		if err := handler.Handle(update); err != nil {
			t.Fatalf("expected no error on iteration %d, got: %v", i, err)
		}
	}

	stored := storage.Split("cfg1")
	if stored == nil || stored.ChangeNumber != 10 {
		t.Errorf("expected cfg1 to remain at change number 10, got: %+v", stored)
	}
	if fetcher.called {
		t.Error("expected a duplicate notification to be discarded without a fetch")
	}
}

func TestConfigUpdateHandlerFetchFallbackSyncsNewlyReferencedSegments(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{result: &split.UpdateResult{ReferencedSegments: []string{"cached-seg", "new-seg"}}}
	segmentUpdater := &mockSegmentUpdater{}
	segmentStorage := &mockSegmentStorage{segments: map[string]bool{"cached-seg": true}}
	handler := NewConfigUpdateHandler(storage, fetcher, segmentUpdater, segmentStorage, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	update := newUpdate(7, nil, nil) // absent definition forces the fetch fallback
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if len(segmentUpdater.syncedSegments) != 1 || segmentUpdater.syncedSegments[0] != "new-seg" {
		t.Errorf("expected only new-seg (not already cached) to be synced after the fetch fallback, got: %v", segmentUpdater.syncedSegments)
	}
}

func TestConfigUpdateHandlerFallsBackToFetchOnMissingDefinition(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{result: &split.UpdateResult{}}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	update := newUpdate(7, nil, nil) // absent definition (malformed/unsupported compression upstream)
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if !fetcher.called {
		t.Fatal("expected a fetch fallback when the definition is absent")
	}
	if fetcher.lastTill == nil || *fetcher.lastTill != 7 {
		t.Errorf("expected fetch till=7, got: %v", fetcher.lastTill)
	}
}

func TestConfigUpdateHandlerFallsBackToFetchOnMalformedJSON(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{result: &split.UpdateResult{}}
	logger := &capturingLogger{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, logger)

	malformed := `{not-json`
	update := newUpdate(7, nil, &malformed)
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if !fetcher.called {
		t.Fatal("expected a fetch fallback when the definition fails to decode")
	}
	if fetcher.lastTill == nil || *fetcher.lastTill != 7 {
		t.Errorf("expected fetch till=7, got: %v", fetcher.lastTill)
	}
	if strings.Contains(logger.all(), malformed) {
		t.Error("expected the raw config payload to never appear in logs")
	}
}

func TestConfigUpdateHandlerFallsBackToFetchOnConvertFailureWithWarning(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{result: &split.UpdateResult{}}
	logger := &capturingLogger{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, logger)

	// Empty identifier makes ConvertConfigToDefinition fail even though the JSON decodes fine.
	def := configJSON(t, "", 7)
	update := newUpdate(7, nil, &def)
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if !fetcher.called {
		t.Fatal("expected a fetch fallback when ConvertConfigToDefinition fails")
	}
	if fetcher.lastTill == nil || *fetcher.lastTill != 7 {
		t.Errorf("expected fetch till=7, got: %v", fetcher.lastTill)
	}
	if len(logger.messages) == 0 {
		t.Error("expected a warning to be logged when ConvertConfigToDefinition fails")
	}
	if strings.Contains(logger.all(), def) {
		t.Error("expected the raw config payload to never appear in logs")
	}
}

func TestConfigUpdateHandlerPropagatesFetchError(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{err: errors.New("fetch failed")}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	update := newUpdate(7, nil, nil)
	if err := handler.Handle(update); err == nil {
		t.Error("expected the fetch error to propagate")
	}
}

func TestConfigUpdateHandlerNeverLogsDefinitionOnSuccessfulIFFApply(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{}
	logger := &capturingLogger{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, logger)

	def := configJSON(t, "cfg1", 10)
	update := newUpdate(10, nil, &def)
	if err := handler.Handle(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if strings.Contains(logger.all(), def) || strings.Contains(logger.all(), "cfg1") {
		t.Errorf("expected no config payload in logs, got: %q", logger.all())
	}
}

// mockConfigFetcher (below) augments the existing tasks_test.go mock with call tracking; it's
// defined here as a distinct type so as not to conflict with the assertions other tests rely on.

func TestConfigSynchronizerDelegatesConfigUpdatesToHandler(t *testing.T) {
	storage := newTestSplitStorage()
	fetcher := &mockConfigFetcher{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})
	inner := &mockSynchronizer{}
	wrapped := &configSynchronizer{Synchronizer: inner, handler: handler}

	def := configJSON(t, "cfg1", 10)
	update := newUpdate(10, nil, &def)
	if err := wrapped.SynchronizeConfig(update); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if storage.Split("cfg1") == nil {
		t.Error("expected the wrapper to delegate to the handler and apply the update")
	}

	// The rest of the interface must still be served by the embedded synchronizer.
	if err := wrapped.SyncAll(); err != nil {
		t.Fatalf("expected no error from embedded SyncAll, got: %v", err)
	}
	if !inner.syncAllCalled {
		t.Error("expected SyncAll to be delegated to the embedded synchronizer")
	}
}

// mockSynchronizer embeds nothing and only implements the methods configSynchronizer relies on
// via composition being exercised in these tests: SynchronizeConfig is overridden, everything
// else should be satisfied by the embedded synchronizer.Synchronizer.
type mockSynchronizer struct {
	syncAllCalled bool
	syncAllErr    error

	ffSynchronizeCalled bool
	lastFFChange        *dtos.SplitChangeUpdate
}

func (m *mockSynchronizer) SyncAll() error {
	m.syncAllCalled = true
	return m.syncAllErr
}
func (m *mockSynchronizer) SynchronizeFeatureFlags(ffChange *dtos.SplitChangeUpdate) error {
	m.ffSynchronizeCalled = true
	m.lastFFChange = ffChange
	return nil
}
func (m *mockSynchronizer) LocalKill(splitName string, defaultTreatment string, changeNumber int64) {}
func (m *mockSynchronizer) SynchronizeSegment(segmentName string, till *int64) error                { return nil }
func (m *mockSynchronizer) StartPeriodicFetching()                                                  {}
func (m *mockSynchronizer) StopPeriodicFetching()                                                   {}
func (m *mockSynchronizer) StartPeriodicDataRecording()                                             {}
func (m *mockSynchronizer) StopPeriodicDataRecording()                                              {}
func (m *mockSynchronizer) RefreshRates() (splitsRate, segmentsRate time.Duration)                  { return 0, 0 }
func (m *mockSynchronizer) SynchronizeLargeSegment(name string, till *int64) error                  { return nil }
func (m *mockSynchronizer) SynchronizeLargeSegmentUpdate(lsRFDResponseDTO *dtos.LargeSegmentRFDResponseDTO) error {
	return nil
}
func (m *mockSynchronizer) SynchronizeConfig(update *dtos.ConfigChangeUpdate) error {
	// This should never be reached: configSynchronizer overrides SynchronizeConfig and must
	// route to the handler instead of falling through to the embedded implementation.
	return errors.New("embedded SynchronizeConfig should not be called")
}

func TestConfigUpdateHandlerFetchesFromPreviousChangeNumberWhenAhead(t *testing.T) {
	storage := newTestSplitStorage()
	storage.Update([]dtos.SplitDTO{{Name: "cfg1", ChangeNumber: 5}}, nil, 100)

	fetcher := &mockConfigFetcher{result: &split.UpdateResult{}}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	// pcn (60) is above the config's stored change number (5) but below the storage one (100)
	def := configJSON(t, "cfg1", 120)
	if err := handler.Handle(newUpdate(120, i64(60), &def)); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if !fetcher.called {
		t.Fatal("expected a fetch when pcn is ahead of the stored config")
	}
	if cn, _ := storage.ChangeNumber(); cn != 60 {
		t.Errorf("expected the fetch to start from pcn (60), storage change number is %d", cn)
	}
	if stored := storage.Split("cfg1"); stored.ChangeNumber != 5 {
		t.Errorf("expected cfg1 not to be applied from the payload, got: %+v", stored)
	}
}

func TestConfigUpdateHandlerIgnoresStalePreviousChangeNumber(t *testing.T) {
	storage := newTestSplitStorage()
	storage.Update([]dtos.SplitDTO{{Name: "cfg1", ChangeNumber: 20}}, nil, 20)

	fetcher := &mockConfigFetcher{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	def := configJSON(t, "cfg1", 25)
	if err := handler.Handle(newUpdate(25, i64(10), &def)); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if fetcher.called {
		t.Error("expected no fetch for a stale pcn")
	}
	if stored := storage.Split("cfg1"); stored.ChangeNumber != 20 {
		t.Errorf("expected cfg1 to remain at 20, got: %+v", stored)
	}
}

func TestConfigUpdateHandlerIgnoresFetchNotificationOlderThanStorage(t *testing.T) {
	storage := newTestSplitStorage()
	storage.Update(nil, nil, 100)

	fetcher := &mockConfigFetcher{}
	handler := NewConfigUpdateHandler(storage, fetcher, &mockSegmentUpdater{}, &mockSegmentStorage{segments: map[string]bool{}}, &mockRuleBasedSegmentStorage{}, &capturingLogger{})

	if err := handler.Handle(newUpdate(50, nil, nil)); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if fetcher.called {
		t.Error("expected no fetch for a notification older than the storage change number")
	}
}
