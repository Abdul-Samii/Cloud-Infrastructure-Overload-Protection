package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"overload/internal/baseline"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "loopback IP:port")
	var c baseline.Config
	var settings baseline.Settings
	child := flag.String("child", "", "checked stream (C) or echo (D) executable")
	flag.Int64Var(&settings.PriorUS, "prior-us", 60000, "initial per-class service estimate")
	flag.Int64Var(&settings.MarginUS, "margin-us", 5000, "budget safety margin")
	flag.Int64Var(&settings.TimeoutUS, "ipc-us", 50000, "maximum child round-trip time")
	flag.StringVar(&c.Policy, "policy", "A", "A FIFO, B static, C Rattle, D static with echo")
	flag.IntVar(&c.Capacity, "cap", 128, "waiting slots")
	flag.IntVar(&c.Workers, "workers", 8, "worker count")
	units := flag.Int("cpu-units", 0, "CPU chunks per cheap request, zero selects timer work")
	calibrate := flag.Bool("calibrate-cpu", false, "print chunk count for approximately 20 ms of isolated work and exit")
	flag.Int64Var(&settings.ScalePercent, "scale-percent", 100, "scale predicted wait and service only")
	flag.Parse()
	if *calibrate {
		fmt.Println(baseline.CalibrateCPU())
		return
	}
	if !baseline.Loopback(*addr) || !c.Valid() || c.Live() != (*child != "") {
		log.Fatal("invalid address or baseline configuration")
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	info, err := baseline.BuildInfo()
	if err != nil {
		log.Fatal(err)
	}
	pool, err := baseline.ServeWork(ctx, c, *child, settings, *units)
	if err != nil {
		log.Fatal(err)
	}
	pool.Build = info
	server := &http.Server{Handler: pool, ReadTimeout: 2 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 4096}
	log.Printf("listening on %s policy=%s workers=%d cap=%d", ln.Addr(), c.Policy, c.Workers, c.Capacity)
	go func() { <-ctx.Done(); server.Close() }()
	err = server.Serve(baseline.Limit(ln))
	stop()
	pool.Wait()
	if err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
