package baseline

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// Require literal loopback IPs for both listeners and clients. No DNS.
func Loopback(address string) bool {
	a, err := netip.ParseAddrPort(address)
	return err == nil && a.Addr().IsLoopback() && a.Addr().Zone() == "" && a.Port() != 0
}

func (p *Pool) Wait() { <-p.stopped }

func (p *Pool) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.Path == "/report" {
		// Encoding a large snapshot is bounded to one reader.
		select {
		case p.reporting <- struct{}{}:
			defer func() { <-p.reporting }()
		default:
			w.WriteHeader(http.StatusConflict)
			return
		}
		reply := make(chan Report, 1)
		select {
		case p.reports <- reply:
			snapshot, ok := <-reply
			snapshot.Build = p.Build
			snapshot.CPUUnits = p.CPUUnits
			if !ok {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(snapshot)
		case <-p.stopped:
			w.WriteHeader(http.StatusServiceUnavailable)
		case <-r.Context().Done():
		}
		return
	}
	ingress := time.Now()
	id, e1 := strconv.ParseUint(r.Header.Get("X-ID"), 10, 64)
	us, e2 := strconv.ParseUint(r.Header.Get("X-Budget-Us"), 10, 64)
	class := r.Header.Get("X-Class")
	if r.Method != "POST" || r.URL.Path != "/work" || r.ContentLength != 0 ||
		e1 != nil || e2 != nil || us == 0 || us > 5000000 || (class != "cheap" && class != "expensive") {
		http.Error(w, "INVALID", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithDeadline(r.Context(), ingress.Add(time.Duration(us)*time.Microsecond))
	defer cancel()
	if r.Header.Get("X-Slow") == "1" {
		ctx = context.WithValue(ctx, slowWork{}, true)
	}
	j := &job{ctx: ctx, event: Event{ID: id, Class: class, Admitted: -1, Start: -1, Finish: -1}, reply: make(chan string, 1)}
	select {
	case p.submit <- j:
	case <-p.stopped:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	case <-ctx.Done():
		w.WriteHeader(http.StatusRequestTimeout)
		return
	}
	var reason string
	select {
	case reason = <-j.reply:
	case <-ctx.Done():
		select {
		case p.cancel <- j:
		case <-p.stopped:
		}
		reason = "CANCELED"
	}
	w.Header().Set("X-Reason", reason)
	switch reason {
	case "OK":
		w.WriteHeader(http.StatusNoContent)
	case "FULL", "LATE", "EXPIRED":
		w.WriteHeader(http.StatusTooManyRequests)
	case "BRIDGE_ERROR":
		w.WriteHeader(http.StatusBadGateway)
	case "CANCELED":
		w.WriteHeader(http.StatusRequestTimeout)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

// Limit accepted connections before net/http creates handler goroutines.
type listener struct {
	net.Listener
	slots  chan struct{}
	closed chan struct{}
	stop   func()
}
type conn struct {
	net.Conn
	release func()
}

func (c *conn) Close() error     { defer c.release(); return c.Conn.Close() }
func (l *listener) Close() error { l.stop(); return l.Listener.Close() }
func (l *listener) Accept() (net.Conn, error) {
	select {
	case l.slots <- struct{}{}:
	case <-l.closed:
		return nil, net.ErrClosed
	}
	release := func() { <-l.slots }
	c, err := l.Listener.Accept()
	if err != nil {
		release()
		return nil, err
	}
	return &conn{c, sync.OnceFunc(release)}, nil
}
func Limit(l net.Listener) net.Listener {
	b := &listener{Listener: l, slots: make(chan struct{}, 512), closed: make(chan struct{})}
	b.stop = sync.OnceFunc(func() { close(b.closed) })
	return b
}
