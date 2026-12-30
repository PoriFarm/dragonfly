package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const (
	// joinWait is how long a join may wait for its turn. The game itself gives up a little later.
	joinWait = 8 * time.Second
	// joinRetry is the time between two tries of the join that is first in line.
	joinRetry = 25 * time.Millisecond
	// maxJoinOffer matches the largest offer that the signaling handler reads.
	maxJoinOffer = 1 << 20
)

// queueJoins makes joins wait for their turn when more players join at once than the NetherNet listener
// negotiates with at the same time (64). The listener refuses the ones above that, which the player sees as
// a server that cannot be reached, though a place is free again a moment later.
func queueJoins(next http.Handler) http.Handler {
	line := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/v1/join/") {
			next.ServeHTTP(w, r)
			return
		}
		offer, err := io.ReadAll(io.LimitReader(r.Body, maxJoinOffer))
		if err != nil {
			http.Error(w, "Missing SDP offer in request body", http.StatusBadRequest)
			return
		}
		body := io.MultiReader(bytes.NewReader(offer), r.Body)
		// try reports false if there was no place, in which case nothing was written to w.
		try := func(last bool) bool {
			req := r.Clone(r.Context())
			req.Body = io.NopCloser(body)
			body = bytes.NewReader(offer)
			res := &joinResponse{ResponseWriter: w, last: last}
			next.ServeHTTP(res, req)
			return !res.refused
		}
		if try(false) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), joinWait)
		defer cancel()
		// Only the first in line keeps trying, so that a rush does not cost more the longer the line is.
		select {
		case line <- struct{}{}:
			defer func() { <-line }()
		case <-ctx.Done():
			try(true)
			return
		}
		for !try(false) {
			select {
			case <-time.After(joinRetry):
			case <-ctx.Done():
				try(true)
				return
			}
		}
	})
}

// joinResponse holds back the answer that says there was no place, unless it is the last try.
type joinResponse struct {
	http.ResponseWriter
	last, refused bool
}

func (r *joinResponse) WriteHeader(code int) {
	if code == http.StatusServiceUnavailable && !r.last {
		r.refused = true
		return
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *joinResponse) Write(b []byte) (int, error) {
	if r.refused {
		return len(b), nil
	}
	return r.ResponseWriter.Write(b)
}

// joinQueueLog keeps a join that waits for its turn from filling the log with one error for every try.
type joinQueueLog struct{ slog.Handler }

func (h joinQueueLog) Handle(ctx context.Context, rec slog.Record) error {
	waits := rec.Message == "error allocating negotiation"
	if rec.Message == "error negotiating" {
		rec.Attrs(func(a slog.Attr) bool {
			waits = a.Key == "error" && strings.Contains(a.Value.String(), "offer not admitted")
			return !waits
		})
	}
	if waits {
		return nil
	}
	return h.Handler.Handle(ctx, rec)
}

func (h joinQueueLog) WithAttrs(attrs []slog.Attr) slog.Handler {
	return joinQueueLog{h.Handler.WithAttrs(attrs)}
}

func (h joinQueueLog) WithGroup(name string) slog.Handler {
	return joinQueueLog{h.Handler.WithGroup(name)}
}
