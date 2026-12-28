package session

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/go-gl/mathgl/mgl64"
)

const (
	// arrivalRadius is how far, in chunks, the ground around a player who just arrived somewhere is hurried: the 37
	// chunks they stand in the middle of. Beyond it the usual pace holds.
	arrivalRadius = 3
	// arrivalTimeout ends the watch on an arrival the client never finished asking for.
	arrivalTimeout = 15 * time.Second

	// chunksPerTick and maxChunkTransactions are the usual pace: chunks sent a tick, and answers awaited from the
	// client before more are sent.
	chunksPerTick, maxChunkTransactions = 4, 8
)

// arrivalChunksPerTick is how many of the chunks within arrivalRadius go out a tick, without waiting for the client's
// answers to the ones before. At most those 37 are ever sent this way for one arrival, so a slow connection is not
// flooded: it gets the same ground it had to wait for anyway. 0 keeps the usual pace.
var arrivalChunksPerTick atomic.Int32

func init() { arrivalChunksPerTick.Store(16) }

// SetArrivalChunksPerTick changes how many nearby chunks an arriving player is sent a tick. 0 is the usual pace.
func SetArrivalChunksPerTick(n int) { arrivalChunksPerTick.Store(int32(n)) }

// Arrival is how the ground around a player who arrived somewhere reached them.
type Arrival struct {
	// World is whether they came from another world (or just joined).
	World bool
	// Near is the number of chunks watched, Left how many of them the client had not taken in when the watch ended.
	Near, Left int
	// First and Sent are when the first and the last of them went out, Taken when the client had answered for all.
	First, Sent, Taken time.Duration
	// The ticks spent waiting before Taken, by what they waited for: the pace of sending (Pace), answers of the
	// client to earlier chunks (Answers), chunks being read or generated (Loading), and, once all were sent, the
	// client asking for and taking in their contents (Client).
	Pace, Answers, Loading, Client int
}

const (
	arrivalWaiting = iota
	arrivalSent
	arrivalShown
)

// arrivalWatch follows one arrival. The zero value watches nothing.
type arrivalWatch struct {
	mu      sync.Mutex
	active  bool
	known   bool
	column  world.ChunkPos
	start   time.Time
	near    map[world.ChunkPos]uint8
	open    []map[uint64]struct{}
	report  Arrival
	unsent  int
	unshown int
}

func columnOf(pos mgl64.Vec3) world.ChunkPos {
	return world.ChunkPos{int32(math.Floor(pos[0])) >> 4, int32(math.Floor(pos[2])) >> 4}
}

// move tells the watch where the player is. Changing worlds, or a jump past the ground that was already near, starts a
// new arrival, which move then reports.
func (a *arrivalWatch) move(column world.ChunkPos, switched bool, now time.Time) (started bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	jumped := !a.known || max(column[0]-a.column[0], a.column[0]-column[0]) > arrivalRadius || max(column[1]-a.column[1], a.column[1]-column[1]) > arrivalRadius
	a.known, a.column = true, column
	if !switched && !jumped {
		return false
	}
	a.active, a.start, a.open = true, now, nil
	a.near = make(map[world.ChunkPos]uint8, 37)
	for x := int32(-arrivalRadius); x <= arrivalRadius; x++ {
		for z := int32(-arrivalRadius); z <= arrivalRadius; z++ {
			if pos := (world.ChunkPos{column[0] + x, column[1] + z}); world.ChunkDistance(pos, column) <= arrivalRadius {
				a.near[pos] = arrivalWaiting
			}
		}
	}
	a.unsent, a.unshown = len(a.near), len(a.near)
	a.report = Arrival{World: switched, Near: len(a.near)}
	return true
}

// watching reports whether an arrival is under way.
func (a *arrivalWatch) watching() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.active
}

// have marks a chunk the client already has: a jump may land within sight of where it started.
func (a *arrivalWatch) have(loaded func(world.ChunkPos) bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for pos, state := range a.near {
		if state == arrivalWaiting && loaded(pos) {
			a.near[pos] = arrivalShown
			a.unsent--
			a.unshown--
		}
	}
}

// sent notes that the chunk at pos went out. A chunk of nothing but air has no contents to ask for.
func (a *arrivalWatch) sent(pos world.ChunkPos, c *chunk.Chunk, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if state, ok := a.near[pos]; !a.active || !ok || state != arrivalWaiting {
		return
	}
	if a.near[pos] = arrivalSent; c.HighestFilledSubChunk() == 0 {
		a.near[pos] = arrivalShown
		a.unshown--
	}
	if a.report.First == 0 {
		a.report.First = now.Sub(a.start)
	}
	if a.unsent--; a.unsent == 0 {
		a.report.Sent = now.Sub(a.start)
	}
}

// shown notes that the contents of the chunk at pos were sent, and reports whether it is one of the nearby ones.
func (a *arrivalWatch) shown(pos world.ChunkPos) (near bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	state, ok := a.near[pos]
	if !a.active || !ok {
		return false
	}
	if state == arrivalSent {
		a.near[pos] = arrivalShown
		a.unshown--
	}
	return true
}

// await adds blobs of nearby chunks that the client has to answer for.
func (a *arrivalWatch) await(transaction map[uint64]struct{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active {
		a.open = append(a.open, transaction)
	}
}

// tick decides how many chunks to load this tick, given how many nearby ones are still queued or being loaded and how
// many answers the client owes. It returns the finished report once, when there is one. blobMu must be held, as it
// guards the transactions.
func (a *arrivalWatch) tick(queued, loading, answers int, now time.Time) (load int, done *Arrival) {
	load = min(maxChunkTransactions-answers, chunksPerTick)
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.active {
		return load, nil
	}
	open := 0
	for _, m := range a.open {
		if len(m) > 0 {
			open++
		}
	}
	if (a.unshown == 0 && open == 0) || now.Sub(a.start) > arrivalTimeout {
		a.active = false
		a.report.Left = a.unshown
		if a.unshown == 0 {
			a.report.Taken = now.Sub(a.start)
		}
		report := a.report
		a.near, a.open = nil, nil
		return load, &report
	}
	if burst := int(arrivalChunksPerTick.Load()); burst > 0 && queued > 0 {
		load = max(load, min(queued, burst))
	}
	switch {
	case queued > 0 && load <= 0:
		a.report.Answers++
	case queued > max(load, 0):
		a.report.Pace++
	case queued == 0 && loading > 0:
		a.report.Loading++
	case queued == 0:
		a.report.Client++
	}
	return load, nil
}
