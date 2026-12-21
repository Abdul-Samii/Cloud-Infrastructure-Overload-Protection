package baseline

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"time"
)

type slowWork struct{}

func factor(ctx context.Context) int {
	if ctx.Value(slowWork{}) == true {
		return 3
	}
	return 1
}

// CPU units are fixed chunks of dependent operations. Wall time is used
// only to choose the chunk count once, never to end a measured job.
func burn(ctx context.Context, units int) {
	x := uint64(1)
	for n := 0; n < units; n++ {
		if ctx.Err() != nil {
			return
		}
		for i := 0; i < 16384; i++ {
			x = x*6364136223846793005 + 1442695040888963407
		}
	}
	runtime.KeepAlive(x)
}

func CalibrateCPU() int {
	samples := make([]time.Duration, 7)
	for i := range samples {
		start := time.Now()
		burn(context.Background(), 1024)
		samples[i] = time.Since(start)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return max(1, int(1024*20*time.Millisecond/samples[3]))
}

func workload(units int) func(context.Context, string) {
	if units == 0 {
		return simulate
	}
	return func(ctx context.Context, class string) {
		n := units
		if class == "expensive" {
			n *= 5
		}
		burn(ctx, n*factor(ctx))
	}
}

// ServeWork uses identical work generation under all four policies.
func ServeWork(ctx context.Context, c Config, path string, s Settings, units int) (*Pool, error) {
	if units < 0 || units > 100000 || !c.Valid() || c.Live() != (path != "") {
		return nil, fmt.Errorf("invalid workload")
	}
	var p *Pool
	var err error
	if c.Live() {
		p, err = startLive(ctx, c, path, s, workload(units))
		if err != nil {
			return nil, err
		}
	} else {
		p = start(ctx, c, workload(units))
	}
	p.CPUUnits = units
	return p, nil
}
