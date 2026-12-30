package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestJoinsAboveCapacityWait checks that joins above the number that is negotiated with at once get their turn
// instead of an error, and that each of them still brings its own offer.
func TestJoinsAboveCapacityWait(t *testing.T) {
	var busy atomic.Int32
	h := queueJoins(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if busy.Add(1) > 4 {
			busy.Add(-1)
			http.Error(w, "Service unavailable", http.StatusServiceUnavailable)
			return
		}
		time.Sleep(20 * time.Millisecond)
		busy.Add(-1)
		_, _ = w.Write(b)
	}))
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			offer := strings.Repeat("o", i+1)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/join/1", strings.NewReader(offer)))
			if w.Code != http.StatusOK || w.Body.String() != offer {
				t.Errorf("join %d: code %d, body %q", i, w.Code, w.Body)
			}
		})
	}
	wg.Wait()
}
