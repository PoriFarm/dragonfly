package server

import (
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/df-mc/go-nethernet"
)

const (
	// joinFailureEvery is how often one address gets a line of its own for joins that failed. Those in between
	// are counted in the next one, so that a client that tries over and over does not fill the log.
	joinFailureEvery = time.Minute
	// joinFailureAddrs is how many addresses are remembered. Past it, the oldest minute is not told apart.
	joinFailureAddrs = 1024
)

// joinFailures logs the joins that failed.
type joinFailures struct {
	log *slog.Logger

	mu   sync.Mutex
	seen map[string]*joinFailure
}

type joinFailure struct {
	at time.Time // when it was last logged
	n  int       // how many were not logged since
}

// report is minecraft.ListenConfig.JoinFailed. What the client says of itself may not have been verified.
func (j *joinFailures) report(addr net.Addr, name string, cause error) {
	if n, ok := j.count(addr, time.Now()); ok {
		from := ""
		if addr != nil {
			from = addr.String()
		}
		args := []any{"raddr", logSafe(from, 200), "name", logSafe(name, 32), "cause", logSafe(fmt.Sprint(cause), 200)}
		if n > 0 {
			args = append(args, "more", n)
		}
		j.log.Info("join failed", args...)
	}
}

// count reports whether a join from addr that failed at now has a line of its own, and how many did not since
// the last one that had.
func (j *joinFailures) count(addr net.Addr, now time.Time) (more int, ok bool) {
	key := addrHost(addr)
	j.mu.Lock()
	defer j.mu.Unlock()
	if f := j.seen[key]; f != nil {
		if now.Sub(f.at) < joinFailureEvery {
			f.n++
			return 0, false
		}
		more, f.at, f.n = f.n, now, 0
		return more, true
	}
	if len(j.seen) >= joinFailureAddrs {
		for k, f := range j.seen {
			if now.Sub(f.at) >= joinFailureEvery {
				delete(j.seen, k)
			}
		}
		if len(j.seen) >= joinFailureAddrs {
			clear(j.seen)
		}
	}
	if j.seen == nil {
		j.seen = map[string]*joinFailure{}
	}
	j.seen[key] = &joinFailure{at: now}
	return 0, true
}

// addrHost is what stays the same of addr when the client tries again: neither its port nor the numbers a
// NetherNet connection is given. It is "" if that is not known, which goes for connections that ended early.
func addrHost(addr net.Addr) string {
	switch a := addr.(type) {
	case nil:
		return ""
	case *nethernet.Addr:
		if a.SelectedCandidate == nil {
			return ""
		}
		return a.SelectedCandidate.Address
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return host
}

// logSafe is s on one line, without anything that is not printed, and at most limit letters long. It has no
// "=" either: a client could otherwise have its line taken for one with level=ERROR by what searches the log.
func logSafe(s string, limit int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n++; n > limit {
			return b.String() + "…"
		}
		if r == '=' {
			r = ':'
		} else if !unicode.IsPrint(r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}
