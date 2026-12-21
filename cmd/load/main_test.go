package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"overload/internal/baseline"
)

func TestSeedAndIndependentSchedule(t *testing.T) {
	c := config{addr: "127.0.0.1:8080", out: "test", rate: 3, seconds: 2, warmup: 1, concurrency: 1, budget: 250, seed: 42}
	a := schedule(c)
	if !c.valid() || len(a) != 9 || !reflect.DeepEqual(a, schedule(c)) {
		t.Fatal("unpaired schedule")
	}
	c.seed++
	b := schedule(c)
	if reflect.DeepEqual(a, b) {
		t.Fatal("ignored seed")
	}
	for i, r := range a {
		if r.scheduled != time.Duration(i)*time.Second/3 || r.scheduled != b[i].scheduled ||
			r.deadline-r.scheduled != 250*time.Millisecond || (r.phase == "measure") != (i >= 3) {
			t.Fatal(r)
		}
	}
	c.addr = "example.com:80"
	if c.valid() {
		t.Fatal("DNS host allowed")
	}
	c.addr = "127.0.0.1:8080"
	c.rate = 2001
	if c.valid() {
		t.Fatal("excess rate allowed")
	}
}

func TestNoProxyOrRedirect(t *testing.T) {
	c := client(1)
	if c.Transport.(*http.Transport).Proxy != nil || c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("unsafe routing")
	}
}

func TestMissBeforeSending(t *testing.T) {
	r := row{scheduled: 0, deadline: time.Second, sent: -1, received: -1}
	r.send(nil, "http://127.0.0.1:8080", time.Now().Add(-time.Second))
	if r.outcome != "generator_miss" || r.fields()[4] != "" || r.fields()[6] != "" {
		t.Fatal(r)
	}
}

func TestReconciliation(t *testing.T) {
	rows := []row{
		{id: 1, class: "cheap", outcome: "on_time"},
		{id: 2, class: "cheap", outcome: "timeout"},
		{id: 3, class: "cheap", outcome: "rejected"},
	}
	report := baseline.Report{Events: []baseline.Event{
		{ID: 3, Class: "cheap", Reason: "FULL", Admitted: -1, Start: -1, Finish: -1},
		{ID: 1, Class: "cheap", Reason: "OK"},
		{ID: 2, Class: "cheap", Reason: "CANCELED"},
	}}
	counts, reasons := reconcile(rows, report)
	if len(reasons) != 0 || counts["on_time"] != 1 || counts["timeout"] != 1 || counts["rejected"] != 1 {
		t.Fatal(counts, reasons)
	}
	if len(rows[0].fields()) != len(strings.Split(columns, ",")) || rows[1].fields()[17] != "true" || rows[2].fields()[7] != "" {
		t.Fatal("CSV shape")
	}
	rows[0].event = baseline.Event{}
	report.Events[1] = report.Events[0]
	if _, invalid := reconcile(rows, report); len(invalid) < 2 {
		t.Fatal("missing or duplicate not flagged", invalid)
	}
}

func TestMissThreshold(t *testing.T) {
	rows := make([]row, 100)
	for i := range rows {
		rows[i] = row{id: uint64(i + 1), sent: 0, outcome: "on_time", event: baseline.Event{ID: uint64(i + 1), Reason: "OK"}}
	}
	for i := 0; i < 2; i++ {
		rows[i] = row{id: uint64(i + 1), sent: -1, outcome: "generator_miss"}
		_, reasons := reconcile(rows, baseline.Report{})
		if len(reasons) != i {
			t.Fatal(reasons)
		}
	}
}

func TestLiveTrace(t *testing.T) {
	rows := []row{{id: 1, class: "cheap", outcome: "on_time"}}
	e := baseline.Event{ID: 1, Class: "cheap", Reason: "OK", Decision: "ACCEPT", ServiceEstimate: 20, WaitEstimate: 5, IPC: 2, Admitted: 7, Start: 10}
	r := baseline.Report{Config: baseline.Config{Policy: "C", Capacity: 128, Workers: 1}, Events: []baseline.Event{e}}
	if _, why := reconcile(rows, r); len(why) != 0 {
		t.Fatal(why)
	}
	f := rows[0].fields()
	if f[19] != "ACCEPT" || f[23] != "-2" || f[14] != "2" {
		t.Fatal(f)
	}
	rows[0].event = baseline.Event{}
	r.Events[0].Decision = "ECHO"
	if _, why := reconcile(rows, r); len(why) == 0 {
		t.Fatal("C accepted echo")
	}
	r.BridgeError = "child stopped"
	_, why := reconcile(nil, baseline.Report{BridgeError: r.BridgeError})
	if len(why) == 0 {
		t.Fatal("unreported bridge failure")
	}
}

func TestWorkloadBoundaries(t *testing.T) {
	c := config{rate: 3, seconds: 60, warmup: 15, burst: 9, seed: 101, budget: 250}
	a := schedule(c)
	if len(a) != 345 || a[105].scheduled != 35*time.Second || a[285].scheduled != 55*time.Second || a[104].phase != "measure" {
		t.Fatal("burst boundaries")
	}
	c.burst = 0
	c.slowdown = true
	b := schedule(c)
	c.slowdown = false
	normal := schedule(c)
	for i, r := range b {
		if r.slow != (i >= 105 && i < 165) || r.class != normal[i].class || r.scheduled != normal[i].scheduled {
			t.Fatal(i)
		}
	}
}
