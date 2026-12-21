package bridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Only canned records. These fixtures never decide whether to admit.
func fixture(t *testing.T, body string, timeout time.Duration) *Child {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nread -r request\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	b, err := Start(context.Background(), path, false, timeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b
}

func TestSession(t *testing.T) {
	b := fixture(t, `printf '7 ACCEPT\n'
 read -r request
 printf '8 LATE\n'
 read -r request`, time.Second)
	for i, want := range []string{"ACCEPT", "LATE"} {
		got, err := b.Exchange(Snapshot{ID: uint64(i + 7), Capacity: 1})
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}

func TestBadReplyStopsChild(t *testing.T) {
	for name, body := range map[string]string{
		"timeout":    "exec /bin/sleep 5",
		"exit":       "exit 1",
		"truncated":  "printf '7 ACCEPT'",
		"stale":      "echo '6 ACCEPT'",
		"overflow":   "echo '18446744073709551616 ACCEPT'",
		"unknown":    "echo '7 INVALID'",
		"wrong mode": "echo '7 ECHO'",
		"spaces":     "echo '7  ACCEPT'",
		"too long":   "echo '" + strings.Repeat("7", 161) + "'",
	} {
		t.Run(name, func(t *testing.T) {
			timeout := time.Second
			if name == "timeout" {
				timeout = 50 * time.Millisecond
			}
			b := fixture(t, body, timeout)
			start := time.Now()
			got, err := b.Exchange(Snapshot{ID: 7, Capacity: 2})
			if got != "" || err == nil || time.Since(start) > 2*time.Second {
				t.Fatal(got, err)
			}
			select {
			case <-b.Done():
			default:
				t.Fatal("child still running")
			}
			if _, err = b.Exchange(Snapshot{ID: 8}); err == nil {
				t.Fatal("session reused")
			}
		})
	}
}

func TestTerminateAndClose(t *testing.T) {
	for _, kill := range []bool{false, true} {
		b := fixture(t, "exec /bin/sleep 5", time.Second)
		result := make(chan error, 1)
		go func() { _, err := b.Exchange(Snapshot{ID: 1}); result <- err }()
		if kill {
			if err := b.cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
		} else {
			b.Close()
		}
		select {
		case err := <-result:
			if err == nil {
				t.Fatal("accepted after shutdown")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("child not reaped")
		}
	}
}

func TestEchoMode(t *testing.T) {
	if _, err := parse("42 ECHO\n", 42, true); err != nil {
		t.Fatal(err)
	}
	if _, err := parse("42 ACCEPT\n", 42, true); err == nil {
		t.Fatal("accepted policy response in D")
	}
}
