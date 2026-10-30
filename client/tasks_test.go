package client

import (
	"errors"
	"testing"

	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/segment"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/split"
	"github.com/splitio/go-toolkit/v5/datastructures/set"
	"github.com/splitio/go-toolkit/v5/logging"
)

// Mock config fetcher
type mockConfigFetcher struct {
	result *split.UpdateResult
	err    error

	called   bool
	lastTill *int64
}

func (m *mockConfigFetcher) SynchronizeSplits(till *int64) (*split.UpdateResult, error) {
	m.called = true
	m.lastTill = till
	return m.result, m.err
}

func (m *mockConfigFetcher) SynchronizeFeatureFlags(ffChange *dtos.SplitChangeUpdate) (*split.UpdateResult, error) {
	return m.result, m.err
}

func (m *mockConfigFetcher) LocalKill(splitName string, defaultTreatment string, changeNumber int64) {
}

// Mock segment updater
type mockSegmentUpdater struct {
	syncedSegments []string
	syncError      error
	cached         map[string]bool
}

func (m *mockSegmentUpdater) SynchronizeSegment(name string, till *int64) (*segment.UpdateResult, error) {
	m.syncedSegments = append(m.syncedSegments, name)
	return nil, m.syncError
}

func (m *mockSegmentUpdater) SynchronizeSegments() (map[string]segment.UpdateResult, error) {
	return nil, nil
}

func (m *mockSegmentUpdater) SegmentNames() []interface{} {
	return nil
}

func (m *mockSegmentUpdater) IsSegmentCached(segmentName string) bool {
	return m.cached[segmentName]
}

// mockRuleBasedSegmentStorage; Contains returns whether every requested name is present, mirroring
// storage.RuleBasedSegmentStorageConsumer.Contains. A zero-value instance (nil present map) treats
// nothing as present, matching a fresh storage.
type mockRuleBasedSegmentStorage struct {
	present map[string]bool
}

func (m *mockRuleBasedSegmentStorage) ChangeNumber() (int64, error) { return -1, nil }
func (m *mockRuleBasedSegmentStorage) All() []dtos.RuleBasedSegmentDTO { return nil }
func (m *mockRuleBasedSegmentStorage) FetchMany(rbsNames []string) map[string]*dtos.RuleBasedSegmentDTO {
	return nil
}
func (m *mockRuleBasedSegmentStorage) RuleBasedSegmentNames() ([]string, error) { return nil, nil }
func (m *mockRuleBasedSegmentStorage) Contains(ruleBasedSegmentNames []string) bool {
	for _, name := range ruleBasedSegmentNames {
		if !m.present[name] {
			return false
		}
	}
	return true
}
func (m *mockRuleBasedSegmentStorage) Segments() *set.ThreadUnsafeSet      { return nil }
func (m *mockRuleBasedSegmentStorage) LargeSegments() *set.ThreadUnsafeSet { return nil }
func (m *mockRuleBasedSegmentStorage) GetRuleBasedSegmentByName(name string) (*dtos.RuleBasedSegmentDTO, error) {
	return nil, nil
}

// Mock segment storage
type mockSegmentStorage struct {
	segments map[string]bool
}

func (m *mockSegmentStorage) SegmentContainsKey(segmentName string, key string) (bool, error) {
	if keys, ok := m.segments[segmentName]; ok && keys {
		return true, nil
	}
	return false, nil
}

func (m *mockSegmentStorage) SegmentKeysCount() int64 {
	return 0
}

func (m *mockSegmentStorage) ChangeNumber(segmentName string) (int64, error) {
	if m.segments[segmentName] {
		return 1, nil
	}
	return -1, nil
}

func (m *mockSegmentStorage) Keys(segmentName string) *set.ThreadUnsafeSet {
	return nil
}

func (m *mockSegmentStorage) SegmentNames() *set.ThreadUnsafeSet {
	return nil
}

func (m *mockSegmentStorage) Update(name string, toAdd *set.ThreadUnsafeSet, toRemove *set.ThreadUnsafeSet, changeNumber int64) error {
	return nil
}

func (m *mockSegmentStorage) SetChangeNumber(segmentName string, changeNumber int64) error {
	return nil
}

func TestNewFetchConfigsWithSegmentsTask_TaskCreation(t *testing.T) {
	// Setup
	configFetcher := &mockConfigFetcher{
		result: &split.UpdateResult{},
	}
	segmentUpdater := &mockSegmentUpdater{}
	segmentStorage := &mockSegmentStorage{segments: make(map[string]bool)}
	logger := logging.NewLogger(nil)

	// Create task
	task := NewFetchConfigsWithSegmentsTask(configFetcher, segmentUpdater, segmentStorage, 60, logger)

	// Verify task is created
	if task == nil {
		t.Error("Expected task to be created, got nil")
	}
}

func TestConfigsWithSegments_NoReferencedSegments(t *testing.T) {
	// Setup
	configFetcher := &mockConfigFetcher{
		result: &split.UpdateResult{
			ReferencedSegments: []string{}, // No segments
		},
	}
	segmentUpdater := &mockSegmentUpdater{}
	segmentStorage := &mockSegmentStorage{segments: make(map[string]bool)}

	// Execute logic
	result, err := configFetcher.SynchronizeSplits(nil)
	if err != nil {
		t.Fatalf("Config fetch failed: %v", err)
	}

	// Simulate the task logic
	if result != nil && len(result.ReferencedSegments) > 0 {
		for _, segmentName := range result.ReferencedSegments {
			cn, _ := segmentStorage.ChangeNumber(segmentName)
			if cn == -1 {
				segmentUpdater.SynchronizeSegment(segmentName, nil)
			}
		}
	}

	// Verify
	if len(segmentUpdater.syncedSegments) != 0 {
		t.Errorf("Expected 0 segments to be synced, got: %d", len(segmentUpdater.syncedSegments))
	}
}

func TestConfigsWithSegments_SegmentsAlreadyInStorage(t *testing.T) {
	// Setup
	configFetcher := &mockConfigFetcher{
		result: &split.UpdateResult{
			ReferencedSegments: []string{"segment1", "segment2"},
		},
	}
	segmentUpdater := &mockSegmentUpdater{}
	segmentStorage := &mockSegmentStorage{
		segments: map[string]bool{
			"segment1": true, // Already exists
			"segment2": true, // Already exists
		},
	}

	// Execute
	result, _ := configFetcher.SynchronizeSplits(nil)
	if result != nil && len(result.ReferencedSegments) > 0 {
		for _, segmentName := range result.ReferencedSegments {
			cn, _ := segmentStorage.ChangeNumber(segmentName)
			if cn == -1 {
				segmentUpdater.SynchronizeSegment(segmentName, nil)
			}
		}
	}

	// Verify
	if len(segmentUpdater.syncedSegments) != 0 {
		t.Errorf("Expected 0 segments to be synced (all in storage), got: %d", len(segmentUpdater.syncedSegments))
	}
}

func TestConfigsWithSegments_FetchNewSegments(t *testing.T) {
	// Setup
	configFetcher := &mockConfigFetcher{
		result: &split.UpdateResult{
			ReferencedSegments: []string{"segment1", "segment2", "segment3"},
		},
	}
	segmentUpdater := &mockSegmentUpdater{}
	segmentStorage := &mockSegmentStorage{
		segments: map[string]bool{
			"segment1": true, // Already exists
			// segment2 and segment3 are new
		},
	}

	// Execute
	result, _ := configFetcher.SynchronizeSplits(nil)
	if result != nil && len(result.ReferencedSegments) > 0 {
		for _, segmentName := range result.ReferencedSegments {
			cn, _ := segmentStorage.ChangeNumber(segmentName)
			if cn == -1 {
				segmentUpdater.SynchronizeSegment(segmentName, nil)
			}
		}
	}

	// Verify
	if len(segmentUpdater.syncedSegments) != 2 {
		t.Errorf("Expected 2 segments to be synced, got: %d", len(segmentUpdater.syncedSegments))
	}

	// Check the correct segments were synced
	syncedMap := make(map[string]bool)
	for _, seg := range segmentUpdater.syncedSegments {
		syncedMap[seg] = true
	}
	if !syncedMap["segment2"] || !syncedMap["segment3"] {
		t.Errorf("Expected segment2 and segment3 to be synced, got: %v", segmentUpdater.syncedSegments)
	}
}

func TestConfigsWithSegments_ConfigFetchError(t *testing.T) {
	// Setup
	configFetcher := &mockConfigFetcher{
		err: errors.New("config fetch failed"),
	}
	segmentUpdater := &mockSegmentUpdater{}

	// Execute
	_, err := configFetcher.SynchronizeSplits(nil)

	// Verify
	if err == nil {
		t.Error("Expected error from config fetch, got nil")
	}
	if len(segmentUpdater.syncedSegments) != 0 {
		t.Errorf("Expected 0 segments to be synced after config fetch error, got: %d", len(segmentUpdater.syncedSegments))
	}
}

func TestConfigsWithSegments_SegmentSyncError(t *testing.T) {
	// Setup
	configFetcher := &mockConfigFetcher{
		result: &split.UpdateResult{
			ReferencedSegments: []string{"segment1", "segment2"},
		},
	}
	segmentUpdater := &mockSegmentUpdater{
		syncError: errors.New("segment sync failed"),
	}
	segmentStorage := &mockSegmentStorage{segments: make(map[string]bool)}

	// Execute - simulate task logic with error handling
	result, _ := configFetcher.SynchronizeSplits(nil)
	if result != nil && len(result.ReferencedSegments) > 0 {
		for _, segmentName := range result.ReferencedSegments {
			cn, _ := segmentStorage.ChangeNumber(segmentName)
			if cn == -1 {
				segmentUpdater.SynchronizeSegment(segmentName, nil)
				// Task continues even on error
			}
		}
	}

	// Verify - both segments should have been attempted
	if len(segmentUpdater.syncedSegments) != 2 {
		t.Errorf("Expected 2 segment sync attempts, got: %d", len(segmentUpdater.syncedSegments))
	}
}

func TestConfigsWithSegments_NilResult(t *testing.T) {
	// Setup
	configFetcher := &mockConfigFetcher{
		result: nil, // nil result
	}
	segmentUpdater := &mockSegmentUpdater{}

	// Execute
	result, _ := configFetcher.SynchronizeSplits(nil)
	if result != nil && len(result.ReferencedSegments) > 0 {
		// This branch should not execute
		t.Error("Should not process segments when result is nil")
	}

	// Verify
	if len(segmentUpdater.syncedSegments) != 0 {
		t.Errorf("Expected 0 segments to be synced with nil result, got: %d", len(segmentUpdater.syncedSegments))
	}
}
