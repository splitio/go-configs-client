package e2e

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/splitio/go-configs-client/client"
	localDtos "github.com/splitio/go-configs-client/dtos"
	"github.com/splitio/go-configs-client/settings"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-toolkit/v5/datautils"
)

// pushEnabledAuthToken is a JWT granting streaming capability on synthetic channels. The fake SSE
// server below ignores channel names entirely (it forwards every frame to every connection), so
// only the shape - not the exact channel names - needs to match what dtos.Token.ChannelList()
// expects: a JSON capability map decoded from the token's second (base64, unpadded) segment.
func pushEnabledAuthToken() string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	capabilities := `{"control_pri":["subscribe","channel-metadata:publishers"],"control_sec":["subscribe","channel-metadata:publishers"],"mock_configs":["subscribe"]}`
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"x-ably-capability":%q,"exp":9999999999,"iat":1734564290}`, capabilities)))
	return header + "." + payload + ".mock-signature"
}

// sseOuterFrame mirrors commons' unexported push.genericData wire shape (push/parser.go).
type sseOuterFrame struct {
	ID        string `json:"id"`
	Timestamp int64  `json:"timestamp"`
	Encoding  string `json:"encoding"`
	Channel   string `json:"channel"`
	Data      string `json:"data"`
	Name      string `json:"name,omitempty"`
}

// sseNestedFrame mirrors commons' unexported push.genericMessageData wire shape.
type sseNestedFrame struct {
	Type                 string      `json:"type"`
	ChangeNumber         int64       `json:"changeNumber,omitempty"`
	PreviousChangeNumber int64       `json:"pcn,omitempty"`
	CompressType         *int        `json:"c,omitempty"`
	Definition           *string     `json:"d,omitempty"`
	Metrics              *sseMetrics `json:"metrics,omitempty"`
}

type sseMetrics struct {
	Publishers int64 `json:"publishers"`
}

// sseConn is a single live SSE connection accepted by sseStream. Test code sends frames down it
// directly from the test goroutine while the request-handling goroutine blocks waiting for either
// the client to disconnect or Drop() to be called.
type sseConn struct {
	w       http.ResponseWriter
	flusher http.Flusher
	closeCh chan struct{}

	// mu serializes writes from the test goroutine with the handler returning: net/http finishes
	// the response on the handler's return, and the ResponseWriter must not be used after that.
	mu     sync.Mutex
	closed bool
}

func (c *sseConn) send(t *testing.T, event string, payload interface{}) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("failed to marshal SSE payload: %v", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		t.Logf("SSE connection already closed, dropping %q frame", event)
		return
	}
	fmt.Fprintf(c.w, "event: %s\ndata: %s\n\n", event, raw)
	c.flusher.Flush()
}

func (c *sseConn) sendUpdate(t *testing.T, nested sseNestedFrame) {
	t.Helper()
	nestedJSON, err := json.Marshal(nested)
	if err != nil {
		t.Fatalf("failed to marshal nested SSE update: %v", err)
	}
	outer := sseOuterFrame{
		ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
		Timestamp: time.Now().UnixMilli(),
		Encoding:  "json",
		Channel:   "mock_configs",
		Data:      string(nestedJSON),
	}
	c.send(t, dtos.SSEEventTypeMessage, outer)
}

// SendOccupancy sends an occupancy notification announcing a publisher on control_pri, like the
// first frame a real streaming server sends. Commons considers streaming up as soon as the
// connection is established, so tests no longer need it as a handshake.
func (c *sseConn) SendOccupancy(t *testing.T) {
	t.Helper()
	nestedJSON, err := json.Marshal(sseNestedFrame{Metrics: &sseMetrics{Publishers: 1}})
	if err != nil {
		t.Fatalf("failed to marshal occupancy metrics: %v", err)
	}
	outer := sseOuterFrame{
		ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
		Timestamp: time.Now().UnixMilli(),
		Encoding:  "json",
		Channel:   "[?occupancy=metrics.publishers]control_pri",
		Data:      string(nestedJSON),
		Name:      "[meta]occupancy",
	}
	c.send(t, dtos.SSEEventTypeMessage, outer)
}

// SendConfigUpdate sends a CONFIG_UPDATE notification carrying config inline, encoded exactly as
// commons' push parser expects (base64, uncompressed).
func (c *sseConn) SendConfigUpdate(t *testing.T, changeNumber, previousChangeNumber int64, config localDtos.ConfigDTO) {
	t.Helper()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("failed to marshal config definition: %v", err)
	}
	encoded, err := datautils.Encode(raw, datautils.Base64)
	if err != nil {
		t.Fatalf("failed to base64-encode config definition: %v", err)
	}
	none := datautils.None
	c.sendUpdate(t, sseNestedFrame{
		Type:                 dtos.UpdateTypeConfigChange,
		ChangeNumber:         changeNumber,
		PreviousChangeNumber: previousChangeNumber,
		CompressType:         &none,
		Definition:           &encoded,
	})
}

// SendConfigUpdateNoPayload sends a CONFIG_UPDATE notification with no inline definition, forcing
// the configs SDK's fallback-to-fetch path (client/configupdate.go's Handle: "raw == nil").
func (c *sseConn) SendConfigUpdateNoPayload(t *testing.T, changeNumber, previousChangeNumber int64) {
	t.Helper()
	c.sendUpdate(t, sseNestedFrame{
		Type:                 dtos.UpdateTypeConfigChange,
		ChangeNumber:         changeNumber,
		PreviousChangeNumber: previousChangeNumber,
	})
}

// SendRBSegmentUpdate sends a RB_SEGMENT_UPDATE notification carrying a rule-based segment
// encoded in Harness's wire format (localDtos.RuleBasedSegmentAPIDTO), exactly as the real Configs
// streaming channel does.
func (c *sseConn) SendRBSegmentUpdate(t *testing.T, changeNumber, previousChangeNumber int64, rbs localDtos.RuleBasedSegmentAPIDTO) {
	t.Helper()
	raw, err := json.Marshal(rbs)
	if err != nil {
		t.Fatalf("failed to marshal rule-based segment definition: %v", err)
	}
	encoded, err := datautils.Encode(raw, datautils.Base64)
	if err != nil {
		t.Fatalf("failed to base64-encode rule-based segment definition: %v", err)
	}
	none := datautils.None
	c.sendUpdate(t, sseNestedFrame{
		Type:                 dtos.UpdateTypeRuleBasedChange,
		ChangeNumber:         changeNumber,
		PreviousChangeNumber: previousChangeNumber,
		CompressType:         &none,
		Definition:           &encoded,
	})
}

// Drop ends the connection from the server side, simulating an SSE failure. The real SSE client
// (go-toolkit's sse.Client) sees this as the stream ending, which commons surfaces as a
// disconnection and reacts to by falling back to polling.
func (c *sseConn) Drop() {
	close(c.closeCh)
}

// sseStream is a fake streaming server. Tests use it in place of the real Ably-backed streaming
// service: it accepts SSE connections, lets the test send hand-built frames down them on demand,
// and lets the test simulate a connection failure via Drop.
type sseStream struct {
	t *testing.T

	mu    sync.Mutex
	conns []*sseConn

	// connected is signaled (non-blocking) once per accepted connection, so WaitForConnect can
	// block for a (re)connection instead of polling.
	connected chan struct{}

	Server *httptest.Server
}

func newSSEStream(t *testing.T) *sseStream {
	s := &sseStream{t: t, connected: make(chan struct{}, 16)}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

func (s *sseStream) handle(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		panic("sseStream: ResponseWriter does not support flushing")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	conn := &sseConn{w: w, flusher: flusher, closeCh: make(chan struct{})}
	s.mu.Lock()
	s.conns = append(s.conns, conn)
	s.mu.Unlock()

	select {
	case s.connected <- struct{}{}:
	default:
	}

	defer func() {
		conn.mu.Lock()
		conn.closed = true
		conn.mu.Unlock()
	}()

	select {
	case <-r.Context().Done():
	case <-conn.closeCh:
	}
}

// ConnectionCount returns how many SSE connections have been accepted so far.
func (s *sseStream) ConnectionCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

// WaitForConnect blocks until a new SSE connection has been accepted (the initial connection, or
// a reconnection after Drop) and returns a handle to it.
func (s *sseStream) WaitForConnect(t *testing.T, timeout time.Duration) *sseConn {
	t.Helper()
	select {
	case <-s.connected:
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for an SSE connection")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[len(s.conns)-1]
}

// connectAndSettle waits for the SSE connection and for the full resync that commons'
// pushStatusWatcher triggers exactly once as soon as the connection is up (synchronizer/manager.go:
// StatusUp -> stopPolling -> enableStreaming -> SyncAll) to reach the backend. Tests must call this
// before sending the update under test, otherwise that resync could race with - and overwrite - it.
func connectAndSettle(t *testing.T, backend *mockBackend, stream *sseStream) *sseConn {
	t.Helper()
	conn := stream.WaitForConnect(t, 5*time.Second)
	// Commons resyncs as soon as the streaming connection is up, before any event is received
	backend.waitForConfigsRequest(t, 5*time.Second)
	backend.drainConfigsRequests()
	return conn
}

// assertEventually polls check every 10ms until it returns true or timeout elapses, then fails
// the test. Config updates delivered over SSE are applied asynchronously (SSE event -> commons'
// push processor queue -> config worker goroutine -> storage write) with no exported completion
// signal, so this bounded poll - not a fixed sleep - is the only way to observe completion.
func assertEventually(t *testing.T, timeout time.Duration, check func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if check() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s (timed out after %s)", msg, timeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// newStreamingTestClient wires a client to backend (configs/auth/events) and stream (SSE), with
// streaming enabled and polling parked far in the future so it can't mask a streaming bug.
func newStreamingTestClient(t *testing.T, backend *mockBackend, stream *sseStream) *client.ConfigsClient {
	t.Helper()
	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = backend.Server.URL
	cfg.Advanced.AuthServiceURL = backend.Server.URL
	cfg.Advanced.EventsURL = backend.Server.URL
	cfg.Advanced.QueueSize = 250000
	cfg.Advanced.SyncMode = settings.SyncModeStreaming
	cfg.Advanced.StreamingURL = stream.Server.URL
	cfg.TaskPeriods.PollingRate = 3600
	cfg.BlockUntilReady = 15
	cfg.LoggerConfig.LogLevel = 2

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}
	if err := cli.BlockUntilReady(); err != nil {
		cli.Destroy()
		t.Fatalf("client failed to become ready: %v", err)
	}
	backend.drainConfigsRequests() // initial sync
	return cli
}

func TestStreamingConfigUpdateAppliedWithoutPolling(t *testing.T) {
	backend := newMockBackend(t, "testdata/evaluations.configs.json")
	defer backend.Server.Close()
	backend.EnablePush(pushEnabledAuthToken())

	stream := newSSEStream(t)
	defer stream.Server.Close()

	cli := newStreamingTestClient(t, backend, stream)
	defer cli.Destroy()

	conn := connectAndSettle(t, backend, stream)

	backend.drainConfigsRequests()
	conn.SendConfigUpdate(t, 5000, 0, localDtos.ConfigDTO{
		Identifier:   "streaming_iff_test",
		Variants:     map[string]interface{}{"on": map[string]interface{}{}, "off": map[string]interface{}{}},
		Default:      "on",
		ChangeNumber: 5000,
	})

	assertEventually(t, 5*time.Second, func() bool {
		return cli.GetConfig("streaming_iff_test", nil, nil).Variant() == "on"
	}, "expected the CONFIG_UPDATE to be applied without waiting for polling")

	select {
	case <-backend.configsRequests:
		t.Error("expected the inline CONFIG_UPDATE to apply via IFF without any additional /configs fetch")
	default:
	}
}

func TestStreamingConfigUpdateFallsBackToFetchWithoutPayload(t *testing.T) {
	backend := newMockBackend(t, "testdata/evaluations.configs.json")
	defer backend.Server.Close()
	backend.EnablePush(pushEnabledAuthToken())

	stream := newSSEStream(t)
	defer stream.Server.Close()

	cli := newStreamingTestClient(t, backend, stream)
	defer cli.Destroy()

	conn := connectAndSettle(t, backend, stream)

	backend.drainConfigsRequests()
	conn.SendConfigUpdateNoPayload(t, 1457552620999, 0)

	backend.waitForConfigsRequest(t, 5*time.Second)
}

func TestStreamingConfigUpdateResolvesReferencedSegment(t *testing.T) {
	backend := newMockBackend(t, "testdata/evaluations.configs.json")
	defer backend.Server.Close()
	backend.EnablePush(pushEnabledAuthToken())

	stream := newSSEStream(t)
	defer stream.Server.Close()

	cli := newStreamingTestClient(t, backend, stream)
	defer cli.Destroy()

	conn := connectAndSettle(t, backend, stream)

	backend.drainConfigsRequests()
	conn.SendConfigUpdate(t, 5002, 0, localDtos.ConfigDTO{
		Identifier: "streaming_segment_test",
		Variants:   map[string]interface{}{"in_segment": map[string]interface{}{}, "out_of_segment": map[string]interface{}{}},
		Default:    "out_of_segment",
		Targeting: &localDtos.TargetingDTO{
			Default: "out_of_segment",
			Seed:    1,
			Conditions: []localDtos.ConfigConditionDTO{
				{
					Combiner:   "AND",
					Partitions: []localDtos.PartitionDTO{{Variant: "in_segment", Size: 100}},
					Matchers: []localDtos.ConfigMatcherDTO{
						{Type: "IN_SEGMENT", Data: map[string]interface{}{"value": "employees"}},
					},
				},
			},
		},
		ChangeNumber: 5002,
	})

	target := &client.Target{Key: client.Key{MatchingKey: "nadia@split.io"}}
	assertEventually(t, 5*time.Second, func() bool {
		return cli.GetConfig("streaming_segment_test", target, nil).Variant() == "in_segment"
	}, "expected the segment referenced by the streamed config to resolve a member to 'in_segment'")

	other := &client.Target{Key: client.Key{MatchingKey: "not-a-member@split.io"}}
	if v := cli.GetConfig("streaming_segment_test", other, nil).Variant(); v != "out_of_segment" {
		t.Errorf("expected a non-member to resolve 'out_of_segment', got %q", v)
	}
}

func TestStreamingRBSegmentUpdateAppliedWithoutPolling(t *testing.T) {
	backend := newMockBackend(t, "testdata/evaluations.configs.json")
	defer backend.Server.Close()
	backend.EnablePush(pushEnabledAuthToken())

	stream := newSSEStream(t)
	defer stream.Server.Close()

	cli := newStreamingTestClient(t, backend, stream)
	defer cli.Destroy()

	conn := connectAndSettle(t, backend, stream)

	backend.drainConfigsRequests()
	// The previous change number (0) chains onto the stored rule-based segments change number
	conn.SendRBSegmentUpdate(t, 5003, 0, localDtos.RuleBasedSegmentAPIDTO{
		Identifier:      "streaming_rbs_test",
		TrafficTypeName: "user",
		ChangeNumber:    5003,
		Targeting: &localDtos.RBSTargetingDTO{
			Conditions: []localDtos.ConfigConditionDTO{},
			Excluded:   localDtos.ExcludedDTO{},
		},
	})

	select {
	case <-backend.configsRequests:
		t.Error("expected the inline RB_SEGMENT_UPDATE to apply instantly without a /configs fetch")
	case <-time.After(time.Second):
	}
}

func TestStreamingRBSegmentUpdateFallsBackToFetchWhenPreviousChangeNumberDoesNotChain(t *testing.T) {
	backend := newMockBackend(t, "testdata/evaluations.configs.json")
	defer backend.Server.Close()
	backend.EnablePush(pushEnabledAuthToken())

	stream := newSSEStream(t)
	defer stream.Server.Close()

	cli := newStreamingTestClient(t, backend, stream)
	defer cli.Destroy()

	conn := connectAndSettle(t, backend, stream)

	backend.drainConfigsRequests()
	conn.SendRBSegmentUpdate(t, 5003, 4000, localDtos.RuleBasedSegmentAPIDTO{
		Identifier:      "streaming_rbs_test",
		TrafficTypeName: "user",
		ChangeNumber:    5003,
		Targeting: &localDtos.RBSTargetingDTO{
			Conditions: []localDtos.ConfigConditionDTO{},
			Excluded:   localDtos.ExcludedDTO{},
		},
	})

	backend.waitForConfigsRequest(t, 5*time.Second)
}

func TestStreamingFailureFallsBackToPolling(t *testing.T) {
	till := int64(9000)
	initial := buildSingleConfigSnapshot(t, "streaming_fallback_test", "off", till)
	backend := newMockBackendFromData(t, initial)
	backend.EnablePush(pushEnabledAuthToken())

	stream := newSSEStream(t)

	cfg := settings.Default()
	cfg.Advanced.ConfigsURL = backend.Server.URL
	cfg.Advanced.AuthServiceURL = backend.Server.URL
	cfg.Advanced.EventsURL = backend.Server.URL
	cfg.Advanced.QueueSize = 250000
	cfg.Advanced.SyncMode = settings.SyncModeStreaming
	cfg.Advanced.StreamingURL = stream.Server.URL
	cfg.TaskPeriods.PollingRate = 5 // minimum allowed; irrelevant to this test since the disconnect
	// triggers an immediate synchronous resync (synchronizer/manager.go's pushStatusWatcher:
	// StatusDown -> SyncAll() + startPolling()) rather than waiting for the next poll tick.
	cfg.BlockUntilReady = 15
	cfg.LoggerConfig.LogLevel = 2

	cli, err := client.NewClient("test-api-key", cfg)
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}
	// Registered in this order (not creation order) so t.Cleanup's LIFO execution closes the fake
	// streaming server, then destroys the client, then closes the backend — regardless of which
	// t.Fatalf below fires. Closing the stream before Destroy matters: after Drop, the SDK
	// reconnects and holds a new SSE connection open (as a real streaming service would between
	// events), so closing the server first makes that reconnect attempt fail fast instead of
	// sitting idle until the SSE client's own idle timeout fires.
	t.Cleanup(func() { backend.Server.Close() })
	t.Cleanup(func() { cli.Destroy() })
	t.Cleanup(func() { stream.Server.Close() })

	if err := cli.BlockUntilReady(); err != nil {
		t.Fatalf("client failed to become ready: %v", err)
	}

	if v := cli.GetConfig("streaming_fallback_test", nil, nil).Variant(); v != "off" {
		t.Fatalf("expected initial variant 'off', got %q", v)
	}

	conn := connectAndSettle(t, backend, stream)

	backend.SetConfigs(buildSingleConfigSnapshot(t, "streaming_fallback_test", "on", till+1))
	conn.Drop()

	assertEventually(t, 10*time.Second, func() bool {
		return cli.GetConfig("streaming_fallback_test", nil, nil).Variant() == "on"
	}, "expected the polling fallback to pick up the updated config after the SSE connection dropped")
}

// buildSingleConfigSnapshot builds a full /configs response body carrying a single config with
// no targeting rules, so it always resolves to variant for every key.
func buildSingleConfigSnapshot(t *testing.T, identifier, variant string, till int64) []byte {
	t.Helper()
	snapshot := localDtos.ConfigsResponseDTO{
		Configs: localDtos.ConfigsDTO{
			Since: -1,
			Till:  till,
			Updated: []localDtos.ConfigDTO{
				{
					Identifier:   identifier,
					Variants:     map[string]interface{}{"on": map[string]interface{}{}, "off": map[string]interface{}{}},
					Default:      variant,
					ChangeNumber: till,
				},
			},
		},
		RBS: localDtos.RuleBasedSegmentsDTO{Since: -1, Till: 0},
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("failed to marshal configs snapshot: %v", err)
	}
	return raw
}
