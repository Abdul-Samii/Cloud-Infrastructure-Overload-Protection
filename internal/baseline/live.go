package baseline

import (
	"context"
	"fmt"
	"time"

	"overload/internal/bridge"
)

type Settings struct {
	ScalePercent                 int64
	PriorUS, MarginUS, TimeoutUS int64
}

func (c Config) Live() bool { return c.Policy == "C" || c.Policy == "D" }

type policyProcess interface {
	Exchange(bridge.Snapshot) (string, error)
	Done() <-chan struct{}
	Close()
	SHA256() string
}

type live struct {
	child    policyProcess
	settings Settings
	estimate map[string]int64
	active   map[uint64]assignment
}

type assignment struct {
	at, cost int64
}

func NewLive(ctx context.Context, c Config, path string, s Settings) (*Pool, error) {
	return startLive(ctx, c, path, s, simulate)
}

func startLive(ctx context.Context, c Config, path string, s Settings, execute func(context.Context, string)) (*Pool, error) {
	if (s.ScalePercent != 0 && s.ScalePercent != 50 && s.ScalePercent != 100 && s.ScalePercent != 200) || !c.Valid() || !c.Live() || s.PriorUS < 1 || s.PriorUS > 5000000 || s.MarginUS < 0 || s.MarginUS > 5000000 || s.TimeoutUS < 1 || s.TimeoutUS > 1000000 {
		return nil, fmt.Errorf("invalid live configuration")
	}
	b, err := bridge.Start(ctx, path, c.Policy == "D", time.Duration(s.TimeoutUS)*time.Microsecond)
	if err != nil {
		return nil, err
	}
	return makePool(ctx, c, execute, newLive(b, s)), nil
}

func newLive(child policyProcess, s Settings) *live {
	return &live{child: child, settings: s, estimate: map[string]int64{"cheap": s.PriorUS, "expensive": s.PriorUS}, active: make(map[uint64]assignment)}
}

// Only completed, uncensored samples update their own class. Integer
// rounding is to the nearest microsecond, with EWMA alpha 1/5.
func (l *live) complete(e Event, canceled bool) {
	delete(l.active, e.ID)
	if !canceled {
		l.estimate[e.Class] = max(1, (4*l.estimate[e.Class]+e.Busy+2)/5)
	}
}

// Active time is measured from dispatch. The owner never reads fields
// being written by a worker. No simulated service duration is visible here.
func (l *live) wait(now int64, workers int, waiting map[uint64]*job) int64 {
	if len(l.active) < workers && len(waiting) == 0 {
		return 0
	}
	var work int64
	for _, a := range l.active {
		work += max(0, a.cost-(now-a.at))
	}
	for _, j := range waiting {
		work += l.estimate[j.event.Class]
	}
	return work / int64(workers)
}

type answer struct {
	reason  string
	elapsed int64
	err     error
}

// Admission is serialized. While this call is outstanding the owner can
// drain completions and cancellations but cannot admit another job.
func (l *live) ask(p *Pool, c Config, j *job, waiting map[uint64]*job) <-chan answer {
	e := &j.event
	deadline, _ := j.ctx.Deadline()
	e.WaitEstimate = l.wait(p.now(), c.Workers, waiting)
	e.ServiceEstimate = l.estimate[e.Class]
	if scale := l.settings.ScalePercent; scale != 0 {
		e.ServiceEstimate = max(1, e.ServiceEstimate*scale/100)
		e.WaitEstimate = e.WaitEstimate * scale / 100
	}
	e.SnapshotDepth = len(waiting)
	e.Sent = p.now()
	e.Remaining = max(0, time.Until(deadline).Microseconds())
	snap := bridge.Snapshot{ID: e.ID, Queued: uint64(e.SnapshotDepth), Capacity: uint64(c.Capacity),
		Remaining: uint64(e.Remaining), Wait: uint64(e.WaitEstimate), Service: uint64(e.ServiceEstimate), Margin: uint64(l.settings.MarginUS)}
	ch := make(chan answer, 1)
	go func() {
		reason, err := l.child.Exchange(snap)
		ch <- answer{reason, p.now() - e.Sent, err}
	}()
	return ch
}
