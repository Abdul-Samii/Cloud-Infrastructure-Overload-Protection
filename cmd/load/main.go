package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"overload/internal/baseline"
)

type config struct {
	burst                                      int
	mixed, slowdown                            bool
	addr, out                                  string
	rate, seconds, warmup, concurrency, budget int
	seed                                       int64
}

func (c config) valid() bool {
	return c.burst >= 0 && c.burst <= 2000 && (c.burst == 0 && !c.slowdown || c.seconds == 60) &&
		c.rate*(c.seconds+c.warmup)+max(0, c.burst-c.rate)*20 <= baseline.MaxRequests && baseline.Loopback(c.addr) && c.out != "" && c.rate >= 1 && c.rate <= 2000 &&
		c.seconds >= 1 && c.seconds <= 120 && c.warmup >= 0 && c.warmup <= 30 &&
		c.rate*(c.seconds+c.warmup) <= baseline.MaxRequests &&
		c.concurrency >= 1 && c.concurrency <= 256 && c.budget >= 10 && c.budget <= 5000
}

type row struct {
	slow                                bool
	id                                  uint64
	phase, class, outcome               string
	scheduled, deadline, sent, received time.Duration
	status                              int
	event                               baseline.Event
}

func schedule(c config) []row {
	rng := rand.New(rand.NewSource(c.seed))
	count := c.rate * (c.warmup + c.seconds)
	if c.burst > 0 {
		count += (c.burst - c.rate) * 20
	}
	rows := make([]row, count)
	first := c.rate * (c.warmup + 20)
	end := first + c.burst*20
	for i := range rows {
		at := time.Duration(i) * time.Second / time.Duration(c.rate)
		if c.burst > 0 && i >= first {
			at = time.Duration(c.warmup+20)*time.Second + time.Duration(i-first)*time.Second/time.Duration(c.burst)
			if i >= end {
				at = time.Duration(c.warmup+40)*time.Second + time.Duration(i-end)*time.Second/time.Duration(c.rate)
			}
		}
		phase, class := "measure", "cheap"
		if i < c.rate*c.warmup {
			phase = "warmup"
		}
		choices := 2
		if c.mixed {
			choices = 5
		}
		if rng.Intn(choices) == 1 {
			class = "expensive"
		}
		rows[i] = row{slow: c.slowdown && i >= first && i < first+20*c.rate, id: uint64(i + 1), phase: phase, class: class, scheduled: at,
			deadline: at + time.Duration(c.budget)*time.Millisecond, sent: -1, received: -1}
	}
	return rows
}

func client(limit int) *http.Client {
	return &http.Client{Transport: &http.Transport{MaxConnsPerHost: limit, MaxIdleConnsPerHost: limit,
		MaxIdleConns: limit, IdleConnTimeout: 5 * time.Second, MaxResponseHeaderBytes: 8192},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func report(cl *http.Client, base string) (baseline.Report, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, "GET", base+"/report", nil)
		if err != nil {
			return baseline.Report{}, err
		}
		resp, err := cl.Do(req)
		if err != nil {
			return baseline.Report{}, err
		}
		if resp.StatusCode == http.StatusConflict {
			resp.Body.Close()
			time.Sleep(10 * time.Millisecond)
			continue
		}
		defer resp.Body.Close()
		var r baseline.Report
		if resp.StatusCode != 200 {
			return r, fmt.Errorf("report HTTP %d", resp.StatusCode)
		}
		if err = json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&r); err != nil {
			return r, err
		}
		if !r.Config.Valid() || r.Build.SHA256 == "" {
			return r, fmt.Errorf("invalid baseline report")
		}
		return r, nil
	}
}

const lagLimit = 5 * time.Millisecond

func (r *row) send(cl *http.Client, base string, origin time.Time) {
	ctx, cancel := context.WithDeadline(context.Background(), origin.Add(r.deadline))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/work", nil)
	if err != nil {
		r.outcome = "transport_error"
		return
	}
	req.Header.Set("X-ID", strconv.FormatUint(r.id, 10))
	req.Header.Set("X-Class", r.class)
	if r.slow {
		req.Header.Set("X-Slow", "1")
	}
	now := time.Since(origin)
	budget := (r.deadline - now).Microseconds()
	if budget <= 0 || now-r.scheduled > lagLimit {
		r.outcome = "generator_miss"
		return
	}
	req.Header.Set("X-Budget-Us", strconv.FormatInt(budget, 10))
	r.sent = now
	resp, err := cl.Do(req)
	elapsed := time.Since(origin)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded || elapsed >= r.deadline {
			r.outcome = "timeout"
		} else {
			r.outcome = "transport_error"
		}
		return
	}
	r.received = elapsed
	r.status = resp.StatusCode
	resp.Body.Close()
	switch {
	case r.status == 204 && elapsed <= r.deadline:
		r.outcome = "on_time"
	case r.status == 204:
		r.outcome = "late"
	case r.status == 429:
		r.outcome = "rejected"
	case r.status == 408:
		r.outcome = "canceled"
	case r.status == http.StatusBadGateway:
		r.outcome = "bridge_error"
	case r.status == 400:
		r.outcome = "invalid"
	default:
		r.outcome = "transport_error"
	}
}

// Arrival times never depend on response times. A full client loses the
// arrival explicitly instead of queuing it behind earlier work.
func run(c config, rows []row, cl *http.Client, base string) time.Duration {
	slots := make(chan struct{}, c.concurrency)
	var wg sync.WaitGroup
	origin := time.Now()
	for i := range rows {
		r := &rows[i]
		time.Sleep(r.scheduled - time.Since(origin))
		select {
		case slots <- struct{}{}:
			wg.Add(1)
			go func() { defer wg.Done(); defer func() { <-slots }(); r.send(cl, base, origin) }()
		default:
			r.outcome = "generator_miss"
		}
	}
	time.Sleep(time.Duration(c.seconds+c.warmup)*time.Second - time.Since(origin))
	wg.Wait()
	return time.Since(origin)
}

func main() {
	var c config
	flag.StringVar(&c.addr, "addr", "127.0.0.1:8080", "loopback IP:port")
	flag.StringVar(&c.out, "out", "", "fresh output directory")
	flag.IntVar(&c.rate, "rate", 100, "scheduled arrivals/s")
	flag.IntVar(&c.seconds, "seconds", 2, "measurement seconds")
	flag.IntVar(&c.warmup, "warmup", 0, "warm-up seconds")
	flag.IntVar(&c.concurrency, "clients", 128, "maximum in flight")
	flag.IntVar(&c.budget, "budget-ms", 250, "deadline from scheduled arrival")
	flag.Int64Var(&c.seed, "seed", 1, "workload seed")
	flag.IntVar(&c.burst, "burst-rate", 0, "rate for measured seconds 20 through 39")
	flag.BoolVar(&c.slowdown, "slowdown", false, "triple work scheduled in measured seconds 20 through 39")
	flag.BoolVar(&c.mixed, "mixed", false, "80 percent cheap arrivals in expectation")
	flag.Parse()
	if !c.valid() {
		log.Fatal("invalid configuration, see docs/baselines.md")
	}
	cl := client(c.concurrency)
	defer cl.CloseIdleConnections()
	base := "http://" + c.addr
	initial, err := report(cl, base)
	if err != nil {
		log.Fatal(err)
	}
	if len(initial.Events) != 0 {
		log.Fatal("restart server for a fresh run")
	}
	info, err := baseline.BuildInfo()
	if err != nil {
		log.Fatal(err)
	}
	if err = os.Mkdir(c.out, 0700); err != nil {
		log.Fatal(err)
	}
	rows := schedule(c)
	elapsed := run(c, rows, cl, base)
	final, err := report(cl, base)
	failure := ""
	if err != nil || final.CPUUnits != initial.CPUUnits || final.Config != initial.Config || final.Build != initial.Build || final.PolicyDigest != initial.PolicyDigest || final.Settings != initial.Settings {
		failure = "server report unavailable or changed"
		final = initial
	}
	if err = save(c, info, rows, final, elapsed, failure); err != nil {
		log.Fatal(err)
	}
}
