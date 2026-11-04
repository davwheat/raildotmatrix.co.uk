package live

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aperturerobotics/protobuf-go-lite/types/known/timestamppb"
	"github.com/coder/websocket"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/live/pb"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/model"
)

const testEpoch = "test-epoch"

var testTimings = timings{
	connect:     2 * time.Second,
	idle:        400 * time.Millisecond,
	resync:      150 * time.Millisecond,
	write:       time.Second,
	baseBackoff: 20 * time.Millisecond,
	maxBackoff:  100 * time.Millisecond,

	platforms:      time.Hour,
	platformsRetry: 50 * time.Millisecond,
}

// fakeService is a CIS service the test drives by hand: it hands each accepted connection to the test and
// relays every command the client sends.
type fakeService struct {
	server   *httptest.Server
	conns    chan *websocket.Conn
	commands chan *pb.ClientMessage
	// platforms is the body of /v1/platforms.
	platforms string
}

func newFakeService(t *testing.T) *fakeService {
	t.Helper()
	s := &fakeService{conns: make(chan *websocket.Conn, 8), commands: make(chan *pb.ClientMessage, 8), platforms: `{"crs":"TST","platforms":["1","2","3"]}`}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/platforms" && r.URL.Query().Get("crs") == "TST" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(s.platforms))
			return
		}
		if r.URL.Path != "/v1/cis/live" || r.URL.Query().Get("crs") != "TST" || r.URL.Query().Get("heartbeat") != "30" {
			t.Errorf("unexpected request %s", r.URL)
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		s.conns <- conn
		for {
			kind, frame, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var command pb.ClientMessage
			if kind == websocket.MessageBinary && command.UnmarshalVT(frame) == nil {
				s.commands <- &command
			}
		}
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *fakeService) send(t *testing.T, conn *websocket.Conn, message *pb.ServerMessage) {
	t.Helper()
	frame, err := message.MarshalVT()
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(context.Background(), websocket.MessageBinary, frame); err != nil {
		t.Fatal(err)
	}
}

func (s *fakeService) accept(t *testing.T) *websocket.Conn {
	t.Helper()
	select {
	case conn := <-s.conns:
		return conn
	case <-time.After(3 * time.Second):
		t.Fatal("client did not connect")
		return nil
	}
}

func (s *fakeService) expectResync(t *testing.T) {
	t.Helper()
	select {
	case command := <-s.commands:
		if command.GetResync() == nil {
			t.Fatalf("unexpected command %v", command)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("client did not ask for a resync")
	}
}

func (s *fakeService) expectNoResync(t *testing.T, within time.Duration) {
	t.Helper()
	select {
	case command := <-s.commands:
		t.Fatalf("unexpected command %v", command)
	case <-time.After(within):
	}
}

func movementFrame(id, platform string, departs time.Time) *pb.Movement {
	return &pb.Movement{
		Id:        id,
		Rid:       "R1",
		Station:   &pb.Location{Tpl: "TEST", Crs: ptr("TST")},
		Kind:      pb.MovementKind_MOVEMENT_KIND_STOP,
		Mode:      pb.TransportMode_TRANSPORT_MODE_TRAIN,
		Passenger: true,
		Departure: &pb.Times{Planned: timestamppb.New(departs)},
		Platform:  &pb.Platform{Number: ptr(platform)},
		Destinations: []*pb.Endpoint{{
			Location: &pb.Location{Tpl: "DEST", Crs: ptr("DST"), Name: ptr("Destination")},
		}},
	}
}

func snapshotFrame(revision uint64, movements []*pb.Movement, overrides []*pb.PlatformOverride) *pb.ServerMessage {
	ordering := make([]string, len(movements))
	for i, movement := range movements {
		ordering[i] = movement.GetId()
	}
	return &pb.ServerMessage{Version: 2, Payload: &pb.ServerMessage_Snapshot{Snapshot: &pb.CisSnapshot{
		Station:   &pb.Location{Tpl: "TEST", Crs: ptr("TST")},
		Window:    &pb.Window{From: timestamppb.Now(), To: timestamppb.Now()},
		Epoch:     testEpoch,
		Revision:  revision,
		Movements: movements,
		Ordering:  ordering,
		Overrides: overrides,
	}}}
}

func updateFrame(previous, revision uint64, ordering []string) *pb.ServerMessage {
	return &pb.ServerMessage{Version: 2, Payload: &pb.ServerMessage_Update{Update: &pb.CisUpdate{
		Epoch:            testEpoch,
		PreviousRevision: previous,
		Revision:         revision,
		Window:           &pb.Window{From: timestamppb.Now(), To: timestamppb.Now()},
		Ordering:         ordering,
	}}}
}

func heartbeatFrame(revision uint64, digest string) *pb.ServerMessage {
	return &pb.ServerMessage{Version: 2, Payload: &pb.ServerMessage_Heartbeat{Heartbeat: &pb.Heartbeat{
		Epoch: ptr(testEpoch), Revision: ptr(revision), Digest: ptr(digest), SentAt: timestamppb.Now(),
	}}}
}

func expectView(t *testing.T, views <-chan model.View, connected bool, services int) model.View {
	t.Helper()
	select {
	case view := <-views:
		if view.Connected != connected || len(view.Services) != services {
			t.Fatalf("view connected=%v services=%d, want connected=%v services=%d", view.Connected, len(view.Services), connected, services)
		}
		return view
	case <-time.After(3 * time.Second):
		t.Fatal("no view emitted")
		return model.View{}
	}
}

func expectNoView(t *testing.T, views <-chan model.View, within time.Duration) {
	t.Helper()
	select {
	case view := <-views:
		t.Fatalf("unexpected view %+v", view)
	case <-time.After(within):
	}
}

func startClient(t *testing.T, service *fakeService, platforms []string) <-chan model.View {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	views := make(chan model.View, 32)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = run(ctx, Config{BaseURL: service.server.URL, CRS: "tst", Platforms: platforms}, testTimings, func(view model.View) { views <- view })
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return views
}

func TestCoachCountUpdatesReachTheBoard(t *testing.T) {
	s := newFakeService(t)
	views := startClient(t, s, nil)
	conn := s.accept(t)
	movement := movementFrame("formation", "2", time.Now().Add(10*time.Minute))
	movement.CoachCount = ptr(int32(8))
	s.send(t, conn, snapshotFrame(1, []*pb.Movement{movement}, nil))
	if got := expectView(t, views, true, 1).Services[0].Length; got != 8 {
		t.Fatalf("snapshot coach count = %d, want 8", got)
	}
	for i, count := range []*int32{ptr(int32(4)), nil, ptr(int32(12)), ptr(int32(0))} {
		movement.CoachCount = count
		update := updateFrame(uint64(i+1), uint64(i+2), []string{movement.Id})
		update.GetUpdate().Upserts = []*pb.Movement{movement}
		s.send(t, conn, update)
		want := 0
		if count != nil {
			want = int(*count)
		}
		if got := expectView(t, views, true, 1).Services[0].Length; got != want {
			t.Errorf("updated coach count = %d, want %d", got, want)
		}
	}
}

func TestHiddenUpdatesAdvanceTheStreamWithoutWakingLimitedBoard(t *testing.T) {
	service := newFakeService(t)
	ctx, cancel := context.WithCancel(context.Background())
	views := make(chan model.View, 32)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = run(ctx, Config{BaseURL: service.server.URL, CRS: "TST", MaxServices: 3}, testTimings, func(v model.View) { views <- v })
	}()
	t.Cleanup(func() { cancel(); <-done })
	conn := service.accept(t)
	var movements []*pb.Movement
	var order []string
	for i := range 50 {
		m := movementFrame(fmt.Sprint("train-", i), "2", time.Now().Add(time.Hour))
		movements = append(movements, m)
		order = append(order, m.Id)
	}
	service.send(t, conn, snapshotFrame(1, movements, nil))
	expectView(t, views, true, 3)
	for revision := uint64(2); revision <= 10; revision++ {
		update := updateFrame(revision-1, revision, order)
		movements[49].CoachCount = ptr(int32(revision))
		update.GetUpdate().Upserts = []*pb.Movement{movements[49]}
		service.send(t, conn, update)
	}
	expectNoView(t, views, 40*time.Millisecond)
	update := updateFrame(10, 11, order)
	movements[0].CoachCount = ptr(int32(12))
	update.GetUpdate().Upserts = []*pb.Movement{movements[0]}
	service.send(t, conn, update)
	if got := expectView(t, views, true, 3).Services[0].Length; got != 12 {
		t.Fatalf("visible update lost: %d", got)
	}
	service.expectNoResync(t, 20*time.Millisecond)
}

func TestClientResyncsOnGapAndDigestThenReplacesAnUnansweredConnection(t *testing.T) {
	service := newFakeService(t)
	views := startClient(t, service, nil)
	departs := time.Now().Add(time.Hour)
	conn := service.accept(t)

	service.send(t, conn, snapshotFrame(1, []*pb.Movement{movementFrame("R1/a", "2", departs)}, nil))
	expectView(t, views, true, 1)

	service.send(t, conn, updateFrame(99, 100, []string{"R1/a"}))
	expectView(t, views, false, 0)
	service.expectResync(t)
	service.send(t, conn, updateFrame(99, 100, []string{"R1/a"}))
	service.expectNoResync(t, 50*time.Millisecond)
	expectNoView(t, views, 10*time.Millisecond)

	service.send(t, conn, snapshotFrame(5, []*pb.Movement{movementFrame("R1/a", "2", departs)}, nil))
	expectView(t, views, true, 1)
	state := Reduce(nil, &Snapshot{Epoch: testEpoch, Revision: 5, Movements: []Movement{{ID: "R1/a"}}, Ordering: []string{"R1/a"}})
	service.send(t, conn, heartbeatFrame(5, state.Digest()))
	service.expectNoResync(t, 50*time.Millisecond)
	expectNoView(t, views, 10*time.Millisecond)

	service.send(t, conn, heartbeatFrame(5, "ffffffffffffffff"))
	service.expectResync(t)
	expectNoView(t, views, 10*time.Millisecond)
	service.expectResync(t)
	expectView(t, views, false, 0)

	next := service.accept(t)
	service.send(t, next, snapshotFrame(1, nil, nil))
	expectView(t, views, true, 0)
	expectNoView(t, views, 10*time.Millisecond)
}

func TestClientReplacesASilentConnectionAndOneSpeakingVersionOne(t *testing.T) {
	service := newFakeService(t)
	views := startClient(t, service, nil)

	conn := service.accept(t)
	service.send(t, conn, snapshotFrame(1, nil, nil))
	expectView(t, views, true, 0)
	expectView(t, views, false, 0)

	next := service.accept(t)
	if err := next.Write(context.Background(), websocket.MessageText, []byte(`{"version":1}`)); err != nil {
		t.Fatal(err)
	}
	expectNoView(t, views, 50*time.Millisecond)
	service.accept(t)
}

func TestClientReevaluatesOverrideWindowsAndReportsAlterations(t *testing.T) {
	service := newFakeService(t)
	views := startClient(t, service, []string{"2"})
	departs := time.Now().Add(time.Hour)
	conn := service.accept(t)

	warning := &pb.PlatformOverride{
		Id: "warn", Kind: pb.OverrideKind_OVERRIDE_KIND_STAND_CLEAR, Platform: "2",
		ActivatesAt: timestamppb.New(time.Now().Add(150 * time.Millisecond)),
		ExpiresAt:   timestamppb.New(time.Now().Add(300 * time.Millisecond)),
	}
	movement := movementFrame("R1/a", "2", departs)
	service.send(t, conn, snapshotFrame(1, []*pb.Movement{movement}, []*pb.PlatformOverride{warning}))
	if view := expectView(t, views, true, 1); view.Notice != model.NoNotice {
		t.Errorf("notice before activation = %v", view.Notice)
	}
	if view := expectView(t, views, true, 0); view.Notice != model.StandClear {
		t.Errorf("notice while active = %v", view.Notice)
	}
	if view := expectView(t, views, true, 1); view.Notice != model.NoNotice {
		t.Errorf("notice after expiry = %v", view.Notice)
	}
	expectNoView(t, views, 50*time.Millisecond)

	moved := movementFrame("R1/a", "5", departs)
	service.send(t, conn, &pb.ServerMessage{Version: 2, Payload: &pb.ServerMessage_Update{Update: &pb.CisUpdate{
		Epoch: testEpoch, PreviousRevision: 1, Revision: 2, Window: &pb.Window{From: timestamppb.Now(), To: timestamppb.Now()},
		Upserts: []*pb.Movement{moved}, Ordering: []string{"R1/a"},
	}}})
	if view := expectView(t, views, true, 0); len(view.Alterations) != 1 || view.Alterations[0] != "R1/a" {
		t.Errorf("alterations = %v", view.Alterations)
	}
	service.send(t, conn, updateFrame(2, 3, []string{"R1/a"}))
	if view := expectView(t, views, true, 0); len(view.Alterations) != 0 {
		t.Errorf("alterations must not persist: %v", view.Alterations)
	}
}

func TestFormationDetailsUpdateThroughWebsocket(t *testing.T) {
	s := newFakeService(t)
	views := startClient(t, s, nil)
	conn := s.accept(t)
	movement := movementFrame("formation-details", "2", time.Now().Add(10*time.Minute))
	movement.Coaches = &pb.CoachList{Coaches: []*pb.Coach{
		{Number: "A", Class: ptr("Mixed"), ToiletType: ptr("Accessible"), LoadingPercent: ptr(int32(42)), CycleSpaces: ptr(true), Food: ptr(true)},
		{Number: "B", Class: ptr("Standard"), ToiletType: ptr("Standard"), Accessible: ptr(true)},
	}}
	s.send(t, conn, snapshotFrame(1, []*pb.Movement{movement}, nil))
	got := expectView(t, views, true, 1).Services[0]
	if got.Length != 2 || len(got.Coaches) != 2 || got.Coaches[0].Label != "A" || !got.Coaches[0].FirstClass || !got.Coaches[0].Accessible || got.Coaches[0].Loading != 42 || got.Coaches[1].Loading != -1 || got.Coaches[1].FirstClass {
		t.Fatalf("formation mapping: %+v", got)
	}
	if !got.Coaches[0].Cycles || !got.Coaches[0].Food || !got.Coaches[1].Accessible || got.Coaches[1].Cycles || got.Coaches[1].Food {
		t.Fatalf("enriched coach facilities: %+v", got.Coaches)
	}
	if !got.Coaches[0].Toilet || !got.Coaches[1].Toilet {
		t.Fatalf("accessible/standard toilets missing: %+v", got.Coaches)
	}
	movement.Coaches.Coaches[0].LoadingPercent = ptr(int32(0))
	movement.Coaches.Coaches[0].CycleSpaces = nil
	movement.Coaches.Coaches[0].Food = nil
	movement.Coaches.Coaches[1].Accessible = nil
	movement.Coaches.Coaches[1].ToiletType = ptr("None")
	update := updateFrame(1, 2, []string{movement.Id})
	update.GetUpdate().Upserts = []*pb.Movement{movement}
	s.send(t, conn, update)
	if got := expectView(t, views, true, 1).Services[0].Coaches; got[0].Loading != 0 || got[0].Cycles || got[0].Food || !got[0].Toilet || got[1].Accessible || got[1].Toilet {
		t.Fatalf("live loading/facilities update: %+v", got)
	}
	movement.Coaches = nil
	update = updateFrame(2, 3, []string{movement.Id})
	update.GetUpdate().Upserts = []*pb.Movement{movement}
	s.send(t, conn, update)
	if got := expectView(t, views, true, 1).Services[0]; len(got.Coaches) != 0 || got.Length != 0 {
		t.Fatalf("stale formation: %+v", got)
	}
}

func TestBoardForPartOfASubdividedPlatformShowsTrainsForTheWholePlatform(t *testing.T) {
	s := newFakeService(t)
	s.platforms = `{"crs":"TST","platforms":["4","4A","4B","4C"],"subdivisions":{"4":["4A","4B"]}}`
	views := startClient(t, s, []string{"4a"})
	conn := s.accept(t)
	departs := time.Now().Add(10 * time.Minute)
	var movements []*pb.Movement
	for i, platform := range []string{"4", "4A", "4B", "4C"} {
		movements = append(movements, movementFrame("on-"+platform, platform, departs.Add(time.Duration(i)*time.Minute)))
	}
	s.send(t, conn, snapshotFrame(1, movements, nil))

	deadline := time.After(3 * time.Second)
	for {
		select {
		case view := <-views:
			var platforms []string
			for _, service := range view.Services {
				platforms = append(platforms, service.Platform)
			}
			if fmt.Sprint(platforms) == "[4 4A]" {
				return
			}
			if fmt.Sprint(platforms) != "[4A]" {
				t.Fatalf("a board for 4A shows %v, want [4 4A]", platforms)
			}
		case <-deadline:
			t.Fatal("the board never showed the train for the whole of platform 4")
		}
	}
}

func TestExpandPlatformsMirrorsTheStreamFilter(t *testing.T) {
	subdivisions := map[string][]string{"4": {"4A", "4B"}}
	for _, c := range []struct {
		platforms []string
		want      string
	}{
		{[]string{"4a"}, "[4 4A]"},
		{[]string{"4"}, "[4 4A 4B]"},
		{[]string{"4C"}, "[4C]"},
		{[]string{"4A", "4B"}, "[4 4A 4B]"},
		{nil, "[]"},
	} {
		if got := fmt.Sprint(ExpandPlatforms(c.platforms, subdivisions)); got != c.want {
			t.Errorf("ExpandPlatforms(%v) = %s, want %s", c.platforms, got, c.want)
		}
	}
}
