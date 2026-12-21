// Package baseline owns the shared queue and workers for all four controls.
package baseline

import (
	"context"
	"sync"
	"time"

	"overload/internal/queue"
)

const MaxRequests = 100000

type Config struct {
	Policy            string
	Workers, Capacity int
}

func (c Config) Valid() bool {
	if c.Workers < 1 || c.Workers > 64 {
		return false
	}
	switch c.Policy {
	case "A", "C":
		return c.Capacity == 128
	case "B", "D":
		switch c.Capacity {
		case 1, 4, 8, 16, 32, 64, 128:
			return true
		}
	}
	return false
}

// Negative offsets denote absent events. All times use the server's origin.
type Event struct {
	ID                                                  uint64
	Class, Reason                                       string
	Decision                                            string
	SnapshotDepth                                       int
	Sent, Remaining, WaitEstimate, ServiceEstimate, IPC int64
	Depth                                               int
	Admitted, Start, Finish, Busy                       int64
}

type Report struct {
	CPUUnits                  int
	Build                     Info
	Config                    Config
	PeakWaiting, PeakRunning  int
	Events                    []Event
	Settings                  Settings
	PolicyDigest, BridgeError string
}

type job struct {
	ctx   context.Context
	event Event
	reply chan string
}

type Pool struct {
	CPUUnits                   int
	Build                      Info
	submit, cancel, work, done chan *job
	reports                    chan chan Report
	reporting                  chan struct{}
	stopped                    chan struct{}
	origin                     time.Time
	execute                    func(context.Context, string)
}

func New(ctx context.Context, c Config) *Pool {
	return start(ctx, c, simulate)
}

func start(ctx context.Context, c Config, execute func(context.Context, string)) *Pool {
	return makePool(ctx, c, execute, nil)
}

func makePool(ctx context.Context, c Config, execute func(context.Context, string), l *live) *Pool {
	if !c.Valid() || c.Live() != (l != nil) {
		panic("invalid baseline configuration")
	}
	p := &Pool{
		reporting: make(chan struct{}, 1),
		submit:    make(chan *job),
		cancel:    make(chan *job),
		work:      make(chan *job, c.Workers),
		done:      make(chan *job, c.Workers),
		reports:   make(chan chan Report),
		stopped:   make(chan struct{}),
		origin:    time.Now(),
		execute:   execute,
	}
	go p.own(ctx, c, l)
	return p
}

func simulate(ctx context.Context, class string) {
	cost := 20 * time.Millisecond
	if class == "expensive" {
		cost = 100 * time.Millisecond
	}
	timer := time.NewTimer(cost * time.Duration(factor(ctx)))
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func (p *Pool) now() int64 { return time.Since(p.origin).Microseconds() }

func (p *Pool) worker(root context.Context) {
	for j := range p.work {
		ctx, cancel := context.WithCancel(j.ctx)
		stop := context.AfterFunc(root, cancel)
		if !expired(ctx) && root.Err() == nil {
			j.event.Start = p.now()
			p.execute(ctx, j.event.Class)
			j.event.Finish = p.now()
			j.event.Busy = j.event.Finish - j.event.Start
		}
		stop()
		cancel()
		p.done <- j
	}
}

func expired(ctx context.Context) bool {
	d, ok := ctx.Deadline()
	return ctx.Err() != nil || (ok && !time.Now().Before(d))
}

// Only own changes waiting slots, assigns workers and publishes completed
// events. An assigned job belongs to a worker until it sends on done.
func (p *Pool) own(root context.Context, c Config, l *live) {
	defer close(p.stopped)
	var wg sync.WaitGroup
	for i := 0; i < c.Workers; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); p.worker(root) }()
	}
	defer wg.Wait()
	defer close(p.work)
	q := queue.New(c.Capacity)
	waiting := make(map[uint64]*job)
	seen := make(map[uint64]bool)
	report := Report{Config: c}
	var pending *job
	var replies <-chan answer
	var exited <-chan struct{}
	if l != nil {
		report.Settings = l.settings
		report.PolicyDigest = l.child.SHA256()
		exited = l.child.Done()
		defer l.child.Close()
	}
	running := 0
	finish := func(j *job, reason string) {
		j.event.Reason = reason
		report.Events = append(report.Events, j.event)
		j.reply <- reason
	}
	dispatch := func(j *job) {
		if l != nil {
			l.active[j.event.ID] = assignment{p.now(), l.estimate[j.event.Class]}
		}
		running++
		report.PeakRunning = max(report.PeakRunning, running)
		p.work <- j
	}
	reserve := func(j *job) {
		if expired(j.ctx) || root.Err() != nil {
			finish(j, "CANCELED")
			return
		}
		j.event.Depth = q.Len()
		if running < c.Workers {
			j.event.Admitted = p.now()
			dispatch(j)
		} else if q.Offer(j.event.ID) {
			waiting[j.event.ID] = j
			j.event.Admitted = p.now()
			j.event.Depth = q.Len()
			report.PeakWaiting = max(report.PeakWaiting, q.Len())
		} else {
			finish(j, "FULL")
		}
	}
	fail := func(message string) {
		if report.BridgeError == "" {
			report.BridgeError = message
		}
		exited = nil
		l.child.Close()
	}
	checkExit := func() {
		select {
		case <-exited:
			fail("policy process exited")
		default:
		}
	}
	for {
		submissions := p.submit
		if pending != nil {
			submissions = nil
		}
		select {
		case <-root.Done():
			if pending != nil {
				l.child.Close()
				<-replies
				finish(pending, "CANCELED")
			}
			for _, j := range waiting {
				finish(j, "CANCELED")
			}
			for running > 0 {
				finish(<-p.done, "CANCELED")
				running--
			}
			return
		case <-exited:
			fail("policy process exited")
		case ch := <-p.reports:
			checkExit()
			if running+q.Len() == 0 && pending == nil {
				ch <- report
			} else {
				close(ch)
			}
		case j := <-submissions:
			id := j.event.ID
			if seen[id] || len(seen) >= MaxRequests {
				j.reply <- "INVALID"
				continue
			}
			seen[id] = true
			j.event.Depth = q.Len()
			if report.BridgeError != "" {
				finish(j, "BRIDGE_ERROR")
				continue
			}
			if expired(j.ctx) {
				finish(j, "CANCELED")
				continue
			}
			if l == nil {
				reserve(j)
				continue
			}
			pending = j
			replies = l.ask(p, c, j, waiting)
		case a := <-replies:
			j := pending
			pending, replies = nil, nil
			j.event.IPC = a.elapsed
			j.event.Decision = a.reason
			if a.err != nil {
				// A failed exchange closes the child. Prefer the actual
				// framing or timeout diagnostic over its exit notification.
				fail(a.err.Error())
				report.BridgeError = a.err.Error()
			}
			checkExit()
			if report.BridgeError != "" {
				finish(j, "BRIDGE_ERROR")
				continue
			}
			switch a.reason {
			case "ECHO":
				// D applies B's static cap at the instant of the snapshot.
				if c.Policy != "D" {
					fail("unexpected echo")
					finish(j, "BRIDGE_ERROR")
				} else if j.event.SnapshotDepth == c.Capacity {
					finish(j, "FULL")
				} else {
					reserve(j)
				}
			case "ACCEPT":
				if c.Policy != "C" || j.event.SnapshotDepth >= c.Capacity {
					fail("impossible acceptance")
					finish(j, "BRIDGE_ERROR")
				} else {
					reserve(j)
				}
			case "FULL", "EXPIRED", "LATE":
				finish(j, a.reason)
			default:
				fail("invalid response")
				finish(j, "BRIDGE_ERROR")
			}
		case j := <-p.cancel:
			if waiting[j.event.ID] == j && q.Cancel(j.event.ID) {
				delete(waiting, j.event.ID)
				finish(j, "CANCELED")
			}
		case j := <-p.done:
			running--
			canceled := expired(j.ctx) || j.event.Start < 0
			if l != nil {
				l.complete(j.event, canceled)
			}
			if canceled {
				finish(j, "CANCELED")
			} else {
				finish(j, "OK")
			}
			for q.Len() > 0 {
				id, _ := q.Pop()
				next := waiting[id]
				delete(waiting, id)
				if expired(next.ctx) {
					finish(next, "CANCELED")
					continue
				}
				dispatch(next)
				break
			}
		}
	}
}
