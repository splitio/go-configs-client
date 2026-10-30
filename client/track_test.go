package client

import (
	"errors"
	"testing"

	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine/evaluator"
	"github.com/splitio/go-toolkit/v5/logging"
)

// Mock event storage for testing
type mockEventStorage struct {
	events []dtos.EventDTO
	err    error
}

func (m *mockEventStorage) Push(event dtos.EventDTO, size int) error {
	if m.err != nil {
		return m.err
	}
	m.events = append(m.events, event)
	return nil
}

func TestTrack(t *testing.T) {
	logger := logging.NewLogger(nil)

	t.Run("successfully tracks event with all parameters", func(t *testing.T) {
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		value := 99.9
		properties := map[string]interface{}{
			"item":     "shoes",
			"quantity": 2,
		}

		result := client.Track("user-1", "user", "purchase", &value, properties)

		if !result {
			t.Error("Track should return true for successful tracking")
		}

		if len(mockEvents.events) != 1 {
			t.Fatalf("expected 1 event, got %d", len(mockEvents.events))
		}

		event := mockEvents.events[0]
		if event.Key != "user-1" {
			t.Errorf("expected key 'user-1', got '%s'", event.Key)
		}
		if event.TrafficTypeName != "user" {
			t.Errorf("expected trafficType 'user', got '%s'", event.TrafficTypeName)
		}
		if event.EventTypeID != "purchase" {
			t.Errorf("expected eventType 'purchase', got '%s'", event.EventTypeID)
		}
		if event.Value == nil {
			t.Error("expected value to be set")
		} else {
			floatValue, ok := event.Value.(*float64)
			if !ok {
				t.Errorf("expected value to be *float64")
			} else if *floatValue != 99.9 {
				t.Errorf("expected value 99.9, got %v", *floatValue)
			}
		}
		if event.Properties == nil {
			t.Error("expected properties to be set")
		} else {
			if event.Properties["item"] != "shoes" {
				t.Errorf("expected item 'shoes', got '%v'", event.Properties["item"])
			}
			if event.Properties["quantity"] != 2 {
				t.Errorf("expected quantity 2, got '%v'", event.Properties["quantity"])
			}
		}
		if event.Timestamp == 0 {
			t.Error("expected timestamp to be set")
		}
	})

	t.Run("successfully tracks event without value", func(t *testing.T) {
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		result := client.Track("user-2", "user", "page_view", nil, nil)

		if !result {
			t.Error("Track should return true for successful tracking")
		}

		if len(mockEvents.events) != 1 {
			t.Fatalf("expected 1 event, got %d", len(mockEvents.events))
		}

		event := mockEvents.events[0]
		if event.Key != "user-2" {
			t.Errorf("expected key 'user-2', got '%s'", event.Key)
		}
		if event.EventTypeID != "page_view" {
			t.Errorf("expected eventType 'page_view', got '%s'", event.EventTypeID)
		}
		if event.Value != nil {
			t.Errorf("expected value to be nil, got %v", event.Value)
		}
		if event.Properties != nil {
			t.Errorf("expected properties to be nil, got %v", event.Properties)
		}
	})

	t.Run("successfully tracks event with properties but no value", func(t *testing.T) {
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		properties := map[string]interface{}{
			"plan": "premium",
		}

		result := client.Track("user-3", "account", "upgrade", nil, properties)

		if !result {
			t.Error("Track should return true for successful tracking")
		}

		if len(mockEvents.events) != 1 {
			t.Fatalf("expected 1 event, got %d", len(mockEvents.events))
		}

		event := mockEvents.events[0]
		if event.Value != nil {
			t.Errorf("expected value to be nil, got %v", event.Value)
		}
		if event.Properties == nil {
			t.Error("expected properties to be set")
		} else if event.Properties["plan"] != "premium" {
			t.Errorf("expected plan 'premium', got '%v'", event.Properties["plan"])
		}
	})

	t.Run("queues the event and returns true when SDK is not ready", func(t *testing.T) {
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(false, nil, logger, mockEval)
		client.storages.events = mockEvents

		result := client.Track("user-1", "user", "purchase", nil, nil)

		if !result {
			t.Error("Track should return true when SDK is not ready")
		}

		if len(mockEvents.events) != 1 {
			t.Errorf("expected 1 event to be queued, got %d", len(mockEvents.events))
		}
	})

	t.Run("returns false when key is empty", func(t *testing.T) {
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		result := client.Track("", "user", "purchase", nil, nil)

		if result {
			t.Error("Track should return false when key is empty")
		}

		if len(mockEvents.events) != 0 {
			t.Errorf("expected no events to be queued, got %d", len(mockEvents.events))
		}
	})

	t.Run("returns false when trafficType is empty", func(t *testing.T) {
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		result := client.Track("user-1", "", "purchase", nil, nil)

		if result {
			t.Error("Track should return false when trafficType is empty")
		}

		if len(mockEvents.events) != 0 {
			t.Errorf("expected no events to be queued, got %d", len(mockEvents.events))
		}
	})

	t.Run("returns false when eventType is empty", func(t *testing.T) {
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		result := client.Track("user-1", "user", "", nil, nil)

		if result {
			t.Error("Track should return false when eventType is empty")
		}

		if len(mockEvents.events) != 0 {
			t.Errorf("expected no events to be queued, got %d", len(mockEvents.events))
		}
	})

	t.Run("tracks multiple events", func(t *testing.T) {
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		value1 := 10.0
		value2 := 20.0

		result1 := client.Track("user-1", "user", "event1", &value1, nil)
		result2 := client.Track("user-2", "user", "event2", &value2, nil)
		result3 := client.Track("user-3", "account", "event3", nil, nil)

		if !result1 || !result2 || !result3 {
			t.Error("All Track calls should return true")
		}

		if len(mockEvents.events) != 3 {
			t.Fatalf("expected 3 events, got %d", len(mockEvents.events))
		}

		// Verify each event
		if mockEvents.events[0].Key != "user-1" || mockEvents.events[0].EventTypeID != "event1" {
			t.Error("first event has incorrect data")
		}
		if mockEvents.events[1].Key != "user-2" || mockEvents.events[1].EventTypeID != "event2" {
			t.Error("second event has incorrect data")
		}
		if mockEvents.events[2].Key != "user-3" || mockEvents.events[2].EventTypeID != "event3" {
			t.Error("third event has incorrect data")
		}
	})

	t.Run("returns false when storage push fails", func(t *testing.T) {
		mockEvents := &mockEventStorage{
			err: errors.New("queue full"),
		}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		result := client.Track("user-1", "user", "purchase", nil, nil)

		if result {
			t.Error("Track should return false when storage push fails")
		}
	})

	t.Run("does not validate traffic type against configs", func(t *testing.T) {
		// This test verifies that unlike flags SDK, configs SDK
		// does not check if traffic type matches any config's traffic type
		mockEvents := &mockEventStorage{}
		mockEval := &mockEvaluator{result: &evaluator.Result{Treatment: "on"}}
		client := createTestClient(true, nil, logger, mockEval)
		client.storages.events = mockEvents

		// Use a traffic type that doesn't exist - should still succeed
		result := client.Track("user-1", "nonexistent_traffic_type", "event", nil, nil)

		if !result {
			t.Error("Track should succeed even with unknown traffic type")
		}

		if len(mockEvents.events) != 1 {
			t.Fatalf("expected 1 event, got %d", len(mockEvents.events))
		}
	})
}
