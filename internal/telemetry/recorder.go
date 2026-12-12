// Package telemetry keeps the game's physics packets of the last minutes (15 to 60, 25 unless set
// otherwise) in memory, each with the first bytes of the game's graphics page as they were when
// the packet was kept. It knows nothing about what the bytes mean: a packet is kept when its
// first four bytes (the packet number) change and the bytes after them are not all zero. The graphics page never makes a
// record and is optional: without it the recording goes on and the graphics bytes are zero.
package telemetry

import (
	"context"
	"encoding/binary"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const (
	PacketBytes = 800             // the part of the physics page that is kept
	RecordBytes = 8 + PacketBytes // a record: the time in µs (int64, little-endian), then the packet
	StaticBytes = 200             // the part of the static page that is kept; the player's name comes after it
	// The part of the graphics page that is kept with each record: its first 42 bytes. In memory,
	// a record is followed by them (slotBytes in all); Records hands them out when asked.
	GraphicsBytes = 42
	// The length of driving the ring keeps, in whole minutes.
	MinKeepMinutes     = 15
	MaxKeepMinutes     = 60
	DefaultKeepMinutes = 25
)

const (
	physicsName  = `Local\acpmf_physics`
	staticName   = `Local\acpmf_static`
	graphicsName = `Local\acpmf_graphics`
	slotBytes    = RecordBytes + GraphicsBytes // a slot of the ring: the time, the packet, the graphics bytes
	checkEvery   = 2 * time.Second             // how often to ask whether the game runs
	lookEvery    = time.Millisecond            // how often to look at the physics page while it is open
	gap          = 1_000_000                   // µs without a packet that ends a stretch
	perSecond    = 334                         // records a second: the game writes about 333 packets a second
	pieceRecords = 60 * perSecond              // one minute of records: the ring takes memory in pieces of this size
	copyTries    = 3                           // copies of a packet whose number changes while it is copied
)

// Config is what a Recorder needs.
type Config struct {
	GameRunning func() (bool, error) // reports whether the game runs; required for Run
	Log         func(format string, args ...any)
	// Mapping names; "" = `Local\acpmf_physics`, `Local\acpmf_static`, `Local\acpmf_graphics`.
	Physics, Static, Graphics string
	// The length to keep, in minutes; 0 = DefaultKeepMinutes, held to MinKeepMinutes..MaxKeepMinutes.
	KeepMinutes int
	Keep        int              // the length in records, for tests; wins over KeepMinutes when set
	Now         func() time.Time // wall clock for StartedAt; nil = time.Now
}

// Stretch is a run of records without a gap.
type Stretch struct {
	ID        int
	FirstTime int64 // µs on the recorder's clock
	LastTime  int64
	Records   int
	StartedAt time.Time // wall clock of its first kept record, UTC
	Static    []byte    // StaticBytes of the static page: copied at each record until the copy is not all zero (the game may not have written it yet), then never changed
}

// stretch is a Stretch and the number of its first record in the ring.
type stretch struct {
	Stretch
	first int64
	named bool // Static is not all zero: it is final
}

// Recorder keeps the game's physics packets in a ring in memory. Index, Records, KeepSeconds and
// SetKeepMinutes are safe to call from any goroutine while Run runs.
//
// The ring is a queue of pieces of piece records each. Record n is in piece n / piece, counted
// from the piece of the oldest kept record (firstPiece), at slot n % piece. A piece is made when
// the first record reaches it and released when its last record is dropped, so the ring takes
// memory only as it fills, holds at most one piece more than its length needs, and a change of
// length only moves the limit and, when shorter, drops records from the front: nothing kept is
// copied.
type Recorder struct {
	cfg   Config
	start time.Time // the recorder's clock counts µs from here, on the monotonic clock
	piece int       // records per piece of ring memory; never changes after New (tests set it before the first record)

	// Used by Run's goroutine only.
	phys, static *view
	gfx          *view               // the graphics page: nil while it cannot be opened
	gfxFailed    bool                // a failure to open the graphics page was logged
	gfxCopy      [GraphicsBytes]byte // the graphics bytes of the record being kept
	reopened     bool                // the pages were opened since the last kept record
	looked       bool                // a packet was looked at since the pages were opened
	lookedID     uint32              // number of the packet looked at last, kept or not
	emptySeen    bool                // an empty packet was seen since the last kept record
	openFailed   bool                // an open failure was logged
	checkFailed  bool                // a GameRunning failure was logged
	sending      bool                // the game's data appeared and has not stopped
	sent         int                 // records kept since the data appeared
	packet       [PacketBytes]byte
	nextID       int

	open  atomic.Bool   // the pages are open
	looks atomic.Uint64 // looks at the physics page Run has finished; only tests read it

	mu sync.Mutex
	// Guarded by mu. Written by Run's goroutine only, which reads them without the lock.
	total    int64  // records ever kept: the next record is record total
	lastID   uint32 // packet number of the last kept record
	lastTime int64  // time of the last kept record
	// Guarded by mu, also for Run's goroutine: a change of length writes them too.
	length     int      // records kept at most
	oldest     int64    // number of the oldest kept record; total - oldest records are kept
	firstPiece int64    // piece number of pieces[0]
	pieces     [][]byte // the ring: the pieces from the oldest kept record's to the newest's
	stretches  []stretch
}

// New makes a Recorder. Its clock starts now.
func New(cfg Config) *Recorder {
	if cfg.Physics == "" {
		cfg.Physics = physicsName
	}
	if cfg.Static == "" {
		cfg.Static = staticName
	}
	if cfg.Graphics == "" {
		cfg.Graphics = graphicsName
	}
	keep := cfg.Keep
	if keep <= 0 {
		m := cfg.KeepMinutes
		if m == 0 {
			m = DefaultKeepMinutes
		}
		keep = minuteRecords(m)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	return &Recorder{
		cfg:    cfg,
		start:  time.Now(),
		piece:  min(pieceRecords, keep),
		length: keep,
		nextID: 1,
	}
}

// minuteRecords is the length in records of m minutes, m held to MinKeepMinutes..MaxKeepMinutes.
func minuteRecords(m int) int {
	return min(max(m, MinKeepMinutes), MaxKeepMinutes) * pieceRecords
}

// KeepSeconds is the length the ring keeps, in seconds: 60 * minutes (for a ring made with
// Config.Keep in records, Keep / 334 rounded down).
func (r *Recorder) KeepSeconds() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.length / perSecond
}

// SetKeepMinutes sets the length to m minutes, held to MinKeepMinutes..MaxKeepMinutes. It applies
// at once: a longer length drops nothing and keeps more from now on; a shorter one drops the
// oldest records beyond it now and releases the memory they held.
func (r *Recorder) SetKeepMinutes(m int) { r.setKeep(minuteRecords(m)) }

// setKeep sets the length to n records (n >= 1). Under the lock it only moves the limit and drops
// from the front: its time grows with the number of stretches and pieces dropped, not with the
// records kept.
func (r *Recorder) setKeep(n int) {
	n = max(n, 1)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.length = n
	if over := r.total - r.oldest - int64(n); over > 0 {
		r.drop(over)
	}
}

// Run records until ctx is done. Every 2 s it asks whether the game runs; while it does, it
// holds the game's pages open and looks at the physics page every 1 ms.
func (r *Recorder) Run(ctx context.Context) {
	defer r.shut()
	wait := time.NewTimer(0)
	defer wait.Stop()
	var next time.Time // the next GameRunning check
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
		if now := time.Now(); !now.Before(next) {
			r.check()
			next = now.Add(checkEvery)
		}
		if r.phys != nil {
			r.look()
			r.looks.Add(1)
			wait.Reset(lookEvery)
		} else {
			wait.Reset(time.Until(next))
		}
	}
}

// Index reports the recorder's clock, whether a packet was kept in the last second, and the
// stretches, oldest first. The stretches are a copy the caller may keep.
func (r *Recorder) Index() (now int64, recording bool, stretches []Stretch) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now = r.clock()
	recording = r.total > 0 && now-r.lastTime <= gap
	stretches = make([]Stretch, len(r.stretches))
	for i, s := range r.stretches {
		stretches[i] = s.Stretch
	}
	return now, recording, stretches
}

// Records appends to dst the records of stretch id with from <= time <= to, every n-th (n >= 1),
// in time order, as whole RecordBytes records, or with graphics as RecordBytes + GraphicsBytes
// records: each followed by the graphics bytes kept with it. ok is false for an unknown stretch.
func (r *Recorder) Records(dst []byte, id int, from, to int64, every int, graphics bool) (out []byte, ok bool) {
	every = max(every, 1)
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.stretches, func(s stretch) bool { return s.ID == id })
	if i < 0 {
		return dst, false
	}
	s := r.stretches[i]
	// Times rise within a stretch.
	lo := sort.Search(s.Records, func(k int) bool { return r.timeAt(s.first+int64(k)) >= from })
	hi := sort.Search(s.Records, func(k int) bool { return r.timeAt(s.first+int64(k)) > to })
	if lo >= hi {
		return dst, true
	}
	size := RecordBytes
	if graphics {
		size = slotBytes
	}
	dst = slices.Grow(dst, (hi-lo+every-1)/every*size)
	for k := lo; k < hi; k += every {
		dst = append(dst, r.record(s.first + int64(k))[:size]...)
	}
	return dst, true
}

// holding reports whether the recorder holds the game's pages open.
func (r *Recorder) holding() bool { return r.open.Load() }

// clock is the time in µs on the recorder's clock.
func (r *Recorder) clock() int64 { return time.Since(r.start).Microseconds() }

// check asks whether the game runs, and opens or closes the pages to match.
func (r *Recorder) check() {
	running, err := r.cfg.GameRunning()
	if err != nil {
		if !r.checkFailed {
			r.cfg.Log("telemetry: could not tell whether the game is running: %v", err)
			r.checkFailed = true
		}
		return // as it was
	}
	r.checkFailed = false
	if !running {
		r.shut()
		r.openFailed = false
		return
	}
	if r.phys != nil {
		r.openGraphics() // the page is optional: tried again at every check until it opens
		return
	}
	phys, err := openView(r.cfg.Physics, PacketBytes)
	if err == nil {
		var static *view
		static, err = openView(r.cfg.Static, StaticBytes)
		if err == nil {
			r.phys, r.static = phys, static
		} else {
			phys.close()
		}
	}
	if err != nil {
		if !r.openFailed {
			r.cfg.Log("telemetry: could not open the game's data, trying again every 2 s: %v", err)
			r.openFailed = true
		}
		return
	}
	if r.openFailed {
		r.cfg.Log("telemetry: opened the game's data")
		r.openFailed = false
	}
	r.reopened, r.looked = true, false
	r.gfxFailed = false
	r.openGraphics()
	r.open.Store(true)
}

// openGraphics opens the graphics page if it is not open. It never stops the recording: when the
// page cannot be opened it logs that once, until the page opens.
func (r *Recorder) openGraphics() {
	if r.gfx != nil {
		return
	}
	gfx, err := openView(r.cfg.Graphics, GraphicsBytes)
	if err != nil {
		if !r.gfxFailed {
			r.cfg.Log("telemetry: could not open the game's graphics page, recording without it, trying again every 2 s: %v", err)
			r.gfxFailed = true
		}
		return
	}
	r.gfx = gfx
	if r.gfxFailed {
		r.cfg.Log("telemetry: opened the game's graphics page")
		r.gfxFailed = false
	}
}

// shut closes the pages, if open.
func (r *Recorder) shut() {
	if r.sending {
		r.stopped()
	}
	if r.phys != nil {
		r.phys.close()
		r.static.close()
		r.phys, r.static = nil, nil
		if r.gfx != nil {
			r.gfx.close()
			r.gfx = nil
		}
		r.open.Store(false)
	}
}

// look copies the physics page's packet if its number differs from the packet looked at last.
// An empty packet (bytes 4 and up all zero: the menus, a pause, the result screen, the game's
// own replay) is not kept; any other packet is kept if its number differs from the last kept
// record's.
func (r *Recorder) look() {
	now := r.clock()
	if id := pageID(r.phys.data); !r.looked || id != r.lookedID {
		r.copyPacket(id)
		id = binary.LittleEndian.Uint32(r.packet[:])
		r.looked, r.lookedID = true, id
		switch {
		case allZero(r.packet[4:]):
			r.emptySeen = true
		case r.total == 0 || id != r.lastID:
			r.keep(now, id)
			return
		}
	}
	if r.sending && now-r.lastTime > gap {
		r.stopped()
	}
}

// copyPacket copies the physics page into r.packet, again if its number changed meanwhile.
func (r *Recorder) copyPacket(id uint32) {
	for try := 1; ; try++ {
		copy(r.packet[:], r.phys.data)
		again := pageID(r.phys.data)
		if again == id || try == copyTries {
			return
		}
		id = again
	}
}

// copyGraphics copies the graphics page's first bytes into r.gfxCopy, again if the page's packet
// number changed meanwhile. Without the page the bytes are zero.
func (r *Recorder) copyGraphics() {
	if r.gfx == nil {
		r.gfxCopy = [GraphicsBytes]byte{}
		return
	}
	for try := 1; ; try++ {
		before := pageID(r.gfx.data)
		copy(r.gfxCopy[:], r.gfx.data)
		if pageID(r.gfx.data) == before || try == copyTries {
			return
		}
	}
}

// keep adds r.packet to the ring as a record at time now, with the graphics page's first bytes.
func (r *Recorder) keep(now int64, id uint32) {
	var fresh *stretch
	// The packet number did not go up from the last kept record's (with wrap-around), the game
	// was silent, an empty packet came between (a pause, however short), or the pages were
	// opened again: a new stretch.
	if r.total == 0 || r.reopened || r.emptySeen || now-r.lastTime > gap || int32(id-r.lastID) <= 0 {
		fresh = &stretch{Stretch: Stretch{
			ID:        r.nextID,
			StartedAt: r.cfg.Now().UTC(),
			Static:    make([]byte, StaticBytes),
		}}
		copy(fresh.Static, r.static.data[:StaticBytes])
		fresh.named = !allZero(fresh.Static)
		r.nextID++
		r.reopened, r.emptySeen = false, false
	}
	r.copyGraphics()
	r.put(now, r.packet[:], fresh)
	r.nameStretch()
	if !r.sending {
		r.cfg.Log("telemetry: the game's data appeared")
		r.sending, r.sent = true, 0
	}
	r.sent++
}

// nameStretch gives the last stretch the static page's copy if it has none yet and the game has
// written the page by now. Index hands out Static without copying it, so the slice is replaced
// by a new one under mu, never changed in place. The stretches are read under mu too: a change
// of length may drop some meanwhile (never the last).
func (r *Recorder) nameStretch() {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := &r.stretches[len(r.stretches)-1]
	if s.named || allZero(r.static.data[:StaticBytes]) {
		return
	}
	static := make([]byte, StaticBytes)
	copy(static, r.static.data[:StaticBytes])
	s.Static, s.named = static, true
}

// stopped logs that the game's data stopped.
func (r *Recorder) stopped() {
	r.cfg.Log("telemetry: the game's data stopped after %d records", r.sent)
	r.sending = false
}

// put writes a record at time now with packet pkt and the graphics bytes in r.gfxCopy, dropping the oldest if the ring is full. It
// starts the stretch fresh with it, or adds it to the last stretch if fresh is nil.
func (r *Recorder) put(now int64, pkt []byte, fresh *stretch) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.total-r.oldest >= int64(r.length) {
		r.drop(1)
	}

	if p := int(r.total/int64(r.piece) - r.firstPiece); p == len(r.pieces) {
		r.pieces = append(r.pieces, make([]byte, r.piece*slotBytes))
	}
	rec := r.record(r.total)
	binary.LittleEndian.PutUint64(rec, uint64(now))
	copy(rec[8:RecordBytes], pkt)
	copy(rec[RecordBytes:], r.gfxCopy[:])

	n := len(r.stretches)
	if fresh != nil {
		if n > 0 && r.stretches[n-1].Records == 0 {
			r.stretches = r.stretches[:n-1]
		}
		fresh.first, fresh.FirstTime, fresh.LastTime, fresh.Records = r.total, now, now, 1
		r.stretches = append(r.stretches, *fresh)
	} else {
		s := &r.stretches[n-1]
		if s.Records == 0 {
			s.first, s.FirstTime = r.total, now
		}
		s.LastTime = now
		s.Records++
	}
	r.total++
	r.lastID = binary.LittleEndian.Uint32(pkt)
	r.lastTime = now
}

// drop takes the d oldest records out of the ring (d <= the records kept), from the front of the
// stretches: the first stretch is cut, its first record and first time follow; a stretch left
// without records is dropped, except the last: the next record may continue it. The pieces that
// hold no kept record any more are released. Called with mu held.
func (r *Recorder) drop(d int64) {
	r.oldest += d
	for d > 0 && len(r.stretches) > 0 {
		s := &r.stretches[0]
		n := int64(s.Records)
		if n > d {
			s.first += d
			s.Records -= int(d)
			s.FirstTime = r.timeAt(s.first)
			break
		}
		d -= n
		s.first += n
		s.Records = 0
		if len(r.stretches) == 1 {
			break
		}
		r.stretches[0] = stretch{} // let go of its Static
		r.stretches = r.stretches[1:]
	}
	for len(r.pieces) > 0 && (r.firstPiece+1)*int64(r.piece) <= r.oldest {
		r.pieces[0] = nil // the memory goes back to the garbage collector
		r.pieces = r.pieces[1:]
		r.firstPiece++
	}
}

// record is the slot of record n of the ring (the record, then its graphics bytes); it must
// still be in the ring, or be the next record with its piece made.
func (r *Recorder) record(n int64) []byte {
	p := n/int64(r.piece) - r.firstPiece
	return r.pieces[p][int(n%int64(r.piece))*slotBytes:][:slotBytes]
}

func (r *Recorder) timeAt(n int64) int64 {
	return int64(binary.LittleEndian.Uint64(r.record(n)))
}

// pageID reads the packet number at the start of a page another program writes to.
func pageID(page []byte) uint32 {
	return atomic.LoadUint32((*uint32)(unsafe.Pointer(&page[0])))
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}
