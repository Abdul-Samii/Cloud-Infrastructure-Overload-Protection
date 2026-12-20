package main

import (
	"context"
	"flag"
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
	flag.StringVar(&c.Policy, "policy", "A", "A (128) or B (fixed cap)")
	flag.IntVar(&c.Capacity, "cap", 128, "waiting slots")
	flag.IntVar(&c.Workers, "workers", 8, "worker count")
	flag.Parse()
	if !baseline.Loopback(*addr) || !c.Valid() {
		log.Fatal("invalid address or baseline configuration")
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool := baseline.New(ctx, c)
	pool.Build, err = baseline.BuildInfo()
	if err != nil {
		log.Fatal(err)
	}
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
