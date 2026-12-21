package baseline

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func submit(t *testing.T, p *Pool, id uint64, ctx context.Context) *job {
	t.Helper()
	j := &job{ctx: ctx, event: Event{ID: id, Class: "cheap", Admitted: -1, Start: -1, Finish: -1}, reply: make(chan string, 1)}
	select {
	case p.submit <- j:
	case <-time.After(time.Second):
		t.Fatal("submit blocked")
	}
	return j
}

func result(t *testing.T, j *job, want string) {
	t.Helper()
	select {
	case got := <-j.reply:
		if got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	case <-time.After(time.Second):
		t.Fatal("response timeout")
	}
}

func TestCancellationReleasesOneAndFIFO(t *testing.T) {
	root, stop := context.WithCancel(context.Background())
	defer stop()
	release := make(chan struct{})
	p := start(root, Config{"B", 1, 4}, func(ctx context.Context, _ string) {
		select {
		case <-release:
		case <-ctx.Done():
		}
	})
	first := submit(t, p, 1, root)
	second := submit(t, p, 2, root)
	ctx, cancel := context.WithCancel(root)
	third := submit(t, p, 3, ctx)
	fourth := submit(t, p, 4, root)
	fifth := submit(t, p, 5, root)
	result(t, submit(t, p, 6, root), "FULL")
	cancel()
	p.cancel <- third
	result(t, third, "CANCELED")
	p.cancel <- third
	next := submit(t, p, 7, root)
	result(t, submit(t, p, 8, root), "FULL")
	duplicate := submit(t, p, 7, root)
	result(t, duplicate, "INVALID")
	p.cancel <- duplicate
	result(t, submit(t, p, 9, root), "FULL")
	close(release)
	for _, j := range []*job{first, second, fourth, fifth, next} {
		result(t, j, "OK")
	}
	ch := make(chan Report, 1)
	p.reports <- ch
	r := <-ch
	if r.PeakRunning != 1 || r.PeakWaiting != 4 || len(r.Events) != 9 {
		t.Fatal(r)
	}
	i := 0
	for _, e := range r.Events {
		if e.Reason == "OK" {
			if e.ID != []uint64{1, 2, 4, 5, 7}[i] {
				t.Fatalf("FIFO: %v", r.Events)
			}
			i++
		}
	}
	if i != 5 || third.event.Start != -1 {
		t.Fatal("canceled job executed")
	}
	stop()
	p.Wait()
}

func TestCancelAtDequeue(t *testing.T) {
	root, stop := context.WithCancel(context.Background())
	defer stop()
	gate := make(chan struct{})
	p := start(root, Config{"B", 1, 1}, func(ctx context.Context, _ string) {
		select {
		case <-ctx.Done():
		case <-gate:
		}
	})
	for i := uint64(1); i <= 399; i += 2 {
		first := submit(t, p, i, root)
		ctx, cancel := context.WithCancel(root)
		second := submit(t, p, i+1, ctx)
		sent := make(chan struct{})
		go func() { cancel(); p.cancel <- second; close(sent) }()
		gate <- struct{}{}
		result(t, first, "OK")
		result(t, second, "CANCELED")
		<-sent
	}
	ch := make(chan Report, 1)
	p.reports <- ch
	r := <-ch
	if len(r.Events) != 400 || r.PeakWaiting != 1 {
		t.Fatal("jobs lost or duplicated")
	}
	stop()
	p.Wait()
}

func TestShutdown(t *testing.T) {
	root, stop := context.WithCancel(context.Background())
	p := start(root, Config{"A", 2, 128}, func(ctx context.Context, _ string) { <-ctx.Done() })
	var jobs []*job
	for i := 0; i < 130; i++ {
		jobs = append(jobs, submit(t, p, uint64(i), context.Background()))
	}
	result(t, submit(t, p, 131, root), "FULL")
	stop()
	for _, j := range jobs {
		result(t, j, "CANCELED")
	}
	p.Wait()
}

func TestHTTP(t *testing.T) {
	root, stop := context.WithCancel(context.Background())
	defer stop()
	p := New(root, Config{"B", 1, 1})
	for _, tc := range []struct {
		class, budget string
		status        int
	}{
		{"bad", "100", 400}, {"cheap", "0", 400}, {"expensive", "2000", 408}, {"cheap", "1000000", 204},
	} {
		r := httptest.NewRequest(http.MethodPost, "/work", nil)
		r.Header.Set("X-ID", tc.budget)
		r.Header.Set("X-Class", tc.class)
		r.Header.Set("X-Budget-Us", tc.budget)
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%v: %d", tc, w.Code)
		}
	}
}

func TestLimits(t *testing.T) {
	for _, addr := range []string{"localhost:80", "0.0.0.0:80", "[::]:80", "192.0.2.1:8080", "127.0.0.1:0", "127.0.0.1:80@host"} {
		if Loopback(addr) {
			t.Fatal(addr)
		}
	}
	if !Loopback("[::1]:8080") || !Loopback("127.0.0.1:8080") {
		t.Fatal("loopback")
	}
	for _, c := range []Config{{"A", 1, 1}, {"B", 0, 1}, {"B", 1, 3}, {"C", 8, 4}, {"D", 8, 3}, {"unknown", 8, 128}} {
		if c.Valid() {
			t.Fatal(c)
		}
	}
}
