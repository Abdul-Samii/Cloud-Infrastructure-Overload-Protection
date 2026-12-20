// Package baseline serves one bounded, in-memory experiment per process.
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
	case "A":
		return c.Capacity == 128
	case "B":
		switch c.Capacity {
		case 1, 4, 8, 16, 32, 64, 128:
			return true
		}
	}
	return false
}

// Negative offsets denote absent events. All times use the server's origin.
type Event struct {
	ID                            uint64
	Class, Reason                 string
	Depth                         int
	Admitted, Start, Finish, Busy int64
}

type Report struct {
	Build                    Info
	Config                   Config
	PeakWaiting, PeakRunning int
	Events                   []Event
}

type job struct {
	ctx   context.Context
	event Event
	reply chan string
}

type Pool struct {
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
	if !c.Valid() {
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
	go p.own(ctx, c)
	return p
}

func simulate(ctx context.Context, class string) {
	cost := 20 * time.Millisecond
	if class == "expensive" {
		cost = 100 * time.Millisecond
	}
	timer := time.NewTimer(cost)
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
func (p *Pool) own(root context.Context, c Config) {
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
	running := 0
	finish := func(j *job, reason string) {
		j.event.Reason = reason
		report.Events = append(report.Events, j.event)
		j.reply <- reason
	}
	dispatch := func(j *job) {
		running++
		report.PeakRunning = max(report.PeakRunning, running)
		p.work <- j
	}
	for {
		select {
		case <-root.Done():
			for _, j := range waiting {
				finish(j, "CANCELED")
			}
			for running > 0 {
				finish(<-p.done, "CANCELED")
				running--
			}
			return
		case ch := <-p.reports:
			if running+q.Len() == 0 {
				ch <- report
			} else {
				close(ch)
			}
		case j := <-p.submit:
			id := j.event.ID
			if seen[id] || len(seen) >= MaxRequests {
				j.reply <- "INVALID"
				continue
			}
			seen[id] = true
			j.event.Depth = q.Len()
			if expired(j.ctx) {
				finish(j, "CANCELED")
				continue
			}
			if running < c.Workers {
				j.event.Admitted = p.now()
				dispatch(j)
			} else if q.Offer(id) {
				waiting[id] = j
				j.event.Admitted = p.now()
				j.event.Depth = q.Len()
				report.PeakWaiting = max(report.PeakWaiting, q.Len())
			} else {
				finish(j, "FULL")
			}
		case j := <-p.cancel:
			if waiting[j.event.ID] == j && q.Cancel(j.event.ID) {
				delete(waiting, j.event.ID)
				finish(j, "CANCELED")
			}
		case j := <-p.done:
			running--
			if expired(j.ctx) || j.event.Start < 0 {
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
