// Package bridge owns a single persistent checked executable. Only the
// admission owner may initiate exchanges, and a failure ends the session.
package bridge

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Snapshot struct {
	ID, Queued, Capacity, Remaining, Wait, Service, Margin uint64
}

func (s Snapshot) Line() string {
	return fmt.Sprintf("%d %d %d %d %d %d %d\n", s.ID, s.Queued, s.Capacity, s.Remaining, s.Wait, s.Service, s.Margin)
}

type Child struct {
	cmd     *exec.Cmd
	in, out *os.File
	reader  *bufio.Reader
	timeout time.Duration
	echo    bool
	once    sync.Once
	exited  chan struct{}
	digest  string
}

func Start(ctx context.Context, path string, echo bool, timeout time.Duration) (*Child, error) {
	if path == "" || timeout <= 0 || timeout > time.Second {
		return nil, errors.New("missing executable or invalid IPC timeout")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path)
	cmd.Env = []string{"LANG=C"}
	input, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer input.Close()
	r, output, err := os.Pipe()
	if err != nil {
		w.Close()
		return nil, err
	}
	defer output.Close()
	cmd.Stdin, cmd.Stdout = input, output
	if err = cmd.Start(); err != nil {
		w.Close()
		r.Close()
		return nil, err
	}
	b := &Child{cmd: cmd, in: w, out: r, reader: bufio.NewReaderSize(r, 160), echo: echo, timeout: timeout, exited: make(chan struct{}), digest: fmt.Sprintf("%x", h.Sum(nil))}
	go func() { cmd.Wait(); close(b.exited) }()
	return b, nil
}

func (b *Child) SHA256() string        { return b.digest }
func (b *Child) Done() <-chan struct{} { return b.exited }

// Close also interrupts a blocked read or write. The child has no descendants.
func (b *Child) Close() {
	b.once.Do(func() {
		b.in.Close()
		b.out.Close()
		b.cmd.Process.Kill()
		<-b.exited
	})
}

func parse(line string, id uint64, echo bool) (string, error) {
	prefix := strconv.FormatUint(id, 10) + " "
	if len(line) > 160 || !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, "\n") {
		return "", errors.New("invalid or stale response ID or framing")
	}
	reason := line[len(prefix) : len(line)-1]
	if echo && reason == "ECHO" {
		return reason, nil
	}
	if !echo {
		switch reason {
		case "ACCEPT", "FULL", "EXPIRED", "LATE":
			return reason, nil
		}
	}
	return "", errors.New("invalid response reason or wrong executable")
}

// Exchange may be called only once at a time. Both pipe operations share
// one deadline. No response can be reused after a protocol failure.
func (b *Child) Exchange(s Snapshot) (reason string, err error) {
	defer func() {
		if err != nil {
			b.Close()
		}
	}()
	deadline := time.Now().Add(b.timeout)
	if err = b.in.SetWriteDeadline(deadline); err != nil {
		return "", err
	}
	if err = b.out.SetReadDeadline(deadline); err != nil {
		return "", err
	}
	if _, err = io.WriteString(b.in, s.Line()); err != nil {
		return "", fmt.Errorf("policy write: %w", err)
	}
	line, err := b.reader.ReadSlice('\n')
	if err != nil {
		return "", fmt.Errorf("policy read: %w", err)
	}
	if b.reader.Buffered() != 0 {
		return "", errors.New("unsolicited policy output")
	}
	if !time.Now().Before(deadline) {
		return "", context.DeadlineExceeded
	}
	return parse(string(line), s.ID, b.echo)
}
