package baseline

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"overload/internal/bridge"
)

type scripted struct {
	input  chan bridge.Snapshot
	output chan string
	stop   chan struct{}
	once   sync.Once
}

func (s *scripted) Exchange(x bridge.Snapshot) (string, error) {
	select {
	case s.input <- x:
	case <-s.stop:
		return "", errors.New("stopped")
	}
	select {
	case r := <-s.output:
		return r, nil
	case <-s.stop:
		return "", errors.New("stopped")
	}
}
func (s *scripted) Done() <-chan struct{} { return s.stop }
func (s *scripted) Close()                { s.once.Do(func() { close(s.stop) }) }
func (s *scripted) SHA256() string        { return "test" }

func stub() *scripted {
	return &scripted{input: make(chan bridge.Snapshot), output: make(chan string), stop: make(chan struct{})}
}

func TestEstimates(t *testing.T) {
	l := newLive(stub(), Settings{PriorUS: 50})
	l.active[1] = assignment{10, 50}
	if l.wait(20, 2, nil) != 0 {
		t.Fatal("idle")
	}
	l.active[2] = assignment{0, 10}
	waiting := map[uint64]*job{3: {event: Event{Class: "expensive"}}}
	if got := l.wait(20, 2, waiting); got != 45 {
		t.Fatal(got)
	}
	l.complete(Event{ID: 1, Class: "cheap", Busy: 20}, false)
	l.complete(Event{ID: 2, Class: "expensive", Busy: 1}, true)
	if l.estimate["cheap"] != 44 || l.estimate["expensive"] != 50 || len(l.active) != 0 {
		t.Fatal(l)
	}
}

func TestStallAndRevalidation(t *testing.T) {
	root, stop := context.WithCancel(context.Background())
	defer stop()
	child := stub()
	gate := make(chan struct{})
	p := makePool(root, Config{"C", 1, 128}, func(ctx context.Context, _ string) {
		select {
		case <-gate:
		case <-ctx.Done():
		}
	}, newLive(child, Settings{PriorUS: 50000}))
	var active []*job
	for _, id := range []uint64{1, 2} {
		active = append(active, submit(t, p, id, root))
		x := <-child.input
		if x.ID != id {
			t.Fatal(x)
		}
		child.output <- "ACCEPT"
	}
	deadline, cancel := context.WithTimeout(root, 30*time.Millisecond)
	defer cancel()
	j := submit(t, p, 3, deadline)
	x := <-child.input
	if x.Queued != 1 || x.Wait < 50000 {
		t.Fatal(x)
	}
	close(gate)
	for _, w := range active {
		result(t, w, "OK")
	}
	<-deadline.Done()
	// No further submission while the first reply is outstanding.
	select {
	case p.submit <- j:
		t.Fatal("concurrent admission")
	default:
	}
	child.output <- "ACCEPT"
	result(t, j, "CANCELED")
	if j.event.Admitted >= 0 {
		t.Fatal("expired job reserved a slot")
	}
	ch := make(chan Report, 1)
	p.reports <- ch
	report := <-ch
	if len(report.Events) != 3 || report.Events[0].ID != 1 || report.Events[1].ID != 2 || report.Events[2].Start >= 0 {
		t.Fatal(report)
	}
	stop()
	p.Wait()
}

func TestFailClosed(t *testing.T) {
	root, stop := context.WithCancel(context.Background())
	defer stop()
	child := stub()
	p := makePool(root, Config{"C", 1, 128}, simulate, newLive(child, Settings{PriorUS: 1}))
	j := submit(t, p, 1, root)
	<-child.input
	child.Close()
	result(t, j, "BRIDGE_ERROR")
	result(t, submit(t, p, 2, root), "BRIDGE_ERROR")
	ch := make(chan Report, 1)
	p.reports <- ch
	r := <-ch
	if r.BridgeError == "" || r.PeakRunning != 0 || len(r.Events) != 2 {
		t.Fatal(r)
	}
	stop()
	p.Wait()
}

func TestShutdownPending(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	child := stub()
	p := makePool(ctx, Config{"D", 1, 1}, simulate, newLive(child, Settings{PriorUS: 1}))
	j := submit(t, p, 1, ctx)
	<-child.input
	stop()
	p.Wait()
	result(t, j, "CANCELED")
}

func TestMissingChild(t *testing.T) {
	if _, err := NewLive(context.Background(), Config{"C", 8, 128}, "", Settings{PriorUS: 1, TimeoutUS: 1000}); err == nil {
		t.Fatal("no child")
	}
}

func TestScaledSnapshotsKeepActualWorkIndependent(t *testing.T) {
	for _, scale := range []int64{50, 100, 200} {
		child := stub()
		l := newLive(child, Settings{PriorUS: 60000, MarginUS: 300, ScalePercent: scale})
		p := &Pool{origin: time.Now()}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		ctx = context.WithValue(ctx, slowWork{}, true)
		j := &job{event: Event{ID: 1, Class: "cheap"}, ctx: ctx}
		a := l.ask(p, Config{"C", 1, 128}, j, map[uint64]*job{2: {event: Event{Class: "expensive"}}})
		snap := <-child.input
		child.output <- "ACCEPT"
		<-a
		cancel()
		if snap.Service != uint64(600*scale) || snap.Wait != snap.Service || snap.Margin != 300 || l.estimate["cheap"] != 60000 || factor(ctx) != 3 || factor(context.Background()) != 1 {
			t.Fatal(snap)
		}
	}
}
