package baseline

import (
	"context"
	"testing"
	"time"
)

func TestCPUWorkCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() { workload(100000)(ctx, "expensive"); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("CPU work ignored cancellation")
	}
}

func TestWorkBounds(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	cfg := Config{Policy: "A", Workers: 1, Capacity: 128}
	for _, n := range []int{-1, 100001} {
		if _, err := ServeWork(ctx, cfg, "", Settings{}, n); err == nil {
			t.Fatal("accepted out-of-range work")
		}
	}
	pool, err := ServeWork(ctx, cfg, "", Settings{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	j := submit(t, pool, 1, ctx)
	result(t, j, "OK")
	if j.event.Start < 0 || pool.CPUUnits != 1 {
		t.Fatal("CPU job missing")
	}
	stop()
	pool.Wait()
}
