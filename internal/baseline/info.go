package baseline

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
)

type Info struct {
	SHA256, Go, OS, Arch, Revision string
	CPUs, Procs                    int
}

func BuildInfo() (Info, error) {
	path, err := os.Executable()
	if err != nil {
		return Info{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return Info{}, err
	}
	rev := "unknown"
	dirty := false
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, s := range b.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
	}
	if dirty {
		rev += "-modified"
	}
	return Info{fmt.Sprintf("%x", h.Sum(nil)), runtime.Version(), runtime.GOOS, runtime.GOARCH, rev, runtime.NumCPU(), runtime.GOMAXPROCS(0)}, nil
}
