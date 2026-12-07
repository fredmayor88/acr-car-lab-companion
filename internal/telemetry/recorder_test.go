package telemetry

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// logLines collects the recorder's log lines.
type logLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *logLines) printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

// count is the number of lines that contain s.
func (l *logLines) count(s string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, line := range l.lines {
		if strings.Contains(line, s) {
			n++
		}
	}
	return n
}

// rig is a recorder running against the stand-in.
type rig struct {
	g       *fakeGame
	r       *Recorder
	running *atomic.Bool  // what GameRunning answers
	asked   *atomic.Int64 // how many times GameRunning answered
	log     *logLines
}

// start creates the stand-in and runs a recorder on it until the test ends. If running, it
// waits until the recorder has opened the pages.
func start(t *testing.T, keep int, running bool) *rig {
	t.Helper()
	g := newFakeGame(t)
	x := &rig{g: g, running: new(atomic.Bool), asked: new(atomic.Int64), log: new(logLines)}
	x.running.Store(running)
	x.r = New(Config{
		GameRunning: func() (bool, error) {
			answer := x.running.Load()
			x.asked.Add(1)
			return answer, nil
		},
		Log:     x.log.printf,
		Physics: g.physics,
		Static:  g.static,
		Keep:    keep,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		x.r.Run(ctx)
		close(done)
	}()
	// Registered after the stand-in's cleanup, so it runs first: the recorder lets go of the
	// pages before the stand-in closes them.
	t.Cleanup(func() {
		cancel()
		<-done
	})
	if running {
		waitFor(t, 30*time.Second, "the recorder opens the pages", x.r.holding)
	}
	return x
}

// waitFor polls cond until it is true, or fails the test after d. The time limit only bounds a
// real failure: pass a generous one.
func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !cond() {
		if time.Now().After(end) {
			t.Fatalf("waited %v: %s did not happen", d, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// settle returns once the recorder has finished a look at the page that began after settle was
// called. The look that is running when settle is called may have read the page before the
// caller's last write, so it does not count; the one after it does. However slowly the
// recorder's goroutine runs, nothing written before settle is lost.
func (x *rig) settle(t *testing.T) {
	t.Helper()
	from := x.r.looks.Load()
	end := time.Now().Add(30 * time.Second)
	for x.r.looks.Load() < from+2 {
		if time.Now().After(end) {
			t.Fatal("waited 30s: the recorder did not look at the page")
		}
		time.Sleep(100 * time.Microsecond)
	}
}

// writeIDs writes the ids from first to last. It writes the next one only when the recorder has
// looked at the one before, so the recorder sees every one however busy the machine is.
func (x *rig) writeIDs(t *testing.T, first, last uint32) {
	t.Helper()
	for id := first; id <= last; id++ {
		x.g.write(id)
		x.settle(t)
	}
}

// writeEmptyIDs is writeIDs for empty packets.
func (x *rig) writeEmptyIDs(t *testing.T, first, last uint32) {
	t.Helper()
	for id := first; id <= last; id++ {
		x.g.writeEmpty(id)
		x.settle(t)
	}
}

// waitStopped waits until the recorder has logged that the data stopped for the n-th time. It
// does that once a look finds the last record more than gap old, so after it a new packet
// starts a new stretch, however long the wait took.
func (x *rig) waitStopped(t *testing.T, n int) {
	t.Helper()
	waitFor(t, 30*time.Second, "the recorder sees the data stop", func() bool { return x.log.count("stopped after") >= n })
}

// kept is the number of records in all stretches of the index.
func (x *rig) kept() int {
	_, _, ss := x.r.Index()
	n := 0
	for _, s := range ss {
		n += s.Records
	}
	return n
}

// waitKept waits until the index holds n records.
func (x *rig) waitKept(t *testing.T, n int) {
	t.Helper()
	waitFor(t, 30*time.Second, fmt.Sprintf("%d records kept (have %d)", n, x.kept()), func() bool { return x.kept() == n })
}

// rec is one record, split up.
type rec struct {
	time int64
	id   uint32
	last byte // byte 799 of the packet
}

func split(t *testing.T, b []byte) []rec {
	t.Helper()
	if len(b)%RecordBytes != 0 {
		t.Fatalf("%d bytes is not whole records", len(b))
	}
	var out []rec
	for ; len(b) > 0; b = b[RecordBytes:] {
		out = append(out, rec{
			time: int64(binary.LittleEndian.Uint64(b)),
			id:   binary.LittleEndian.Uint32(b[8:]),
			last: b[8+799],
		})
	}
	return out
}

// all is every record of stretch id.
func (x *rig) all(t *testing.T, id int) []rec {
	t.Helper()
	b, ok := x.r.Records(nil, id, math.MinInt64, math.MaxInt64, 1)
	if !ok {
		t.Fatalf("stretch %d unknown", id)
	}
	return split(t, b)
}

func stretches(t *testing.T, r *Recorder, n int) []Stretch {
	t.Helper()
	_, _, ss := r.Index()
	if len(ss) != n {
		t.Fatalf("got %d stretches, want %d: %+v", len(ss), n, ss)
	}
	return ss
}

func TestKeepsEveryPacket(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(t, 1, 1000)
	x.waitKept(t, 1000)

	ss := stretches(t, x.r, 1)
	if ss[0].Records != 1000 {
		t.Fatalf("Records = %d, want 1000", ss[0].Records)
	}
	b, ok := x.r.Records(nil, ss[0].ID, math.MinInt64, math.MaxInt64, 1)
	if !ok || len(b) != 1000*RecordBytes {
		t.Fatalf("Records gave %d bytes, ok %v; want %d", len(b), ok, 1000*RecordBytes)
	}
	rs := split(t, b)
	for i, r := range rs {
		if r.id != uint32(i+1) {
			t.Fatalf("record %d has id %d, want %d", i, r.id, i+1)
		}
		if r.last != byte(r.id) {
			t.Fatalf("record %d: byte 799 = %d, want %d", i, r.last, byte(r.id))
		}
		if i > 0 && r.time <= rs[i-1].time {
			t.Fatalf("record %d: time %d after %d", i, r.time, rs[i-1].time)
		}
	}
	if ss[0].FirstTime != rs[0].time || ss[0].LastTime != rs[999].time {
		t.Fatalf("stretch times %d..%d, records %d..%d", ss[0].FirstTime, ss[0].LastTime, rs[0].time, rs[999].time)
	}
	if now, recording, _ := x.r.Index(); !recording || now < ss[0].LastTime {
		t.Fatalf("now %d, recording %v; want recording, now >= %d", now, recording, ss[0].LastTime)
	}
	if ss[0].StartedAt.Location() != time.UTC || time.Since(ss[0].StartedAt) > time.Minute {
		t.Fatalf("StartedAt = %v", ss[0].StartedAt)
	}
	if x.log.count("appeared") != 1 {
		t.Fatalf("log: %q", x.log.lines)
	}
}

func TestNewStretchAfterSilence(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(t, 1, 100)
	x.waitStopped(t, 1) // more than 1 s without a packet; a slower machine only waits longer
	x.writeIDs(t, 101, 200)
	x.waitKept(t, 200)

	ss := stretches(t, x.r, 2)
	if ss[0].ID == ss[1].ID {
		t.Fatalf("both stretches have ID %d", ss[0].ID)
	}
	for _, s := range ss {
		if s.Records != 100 {
			t.Fatalf("stretch %d has %d records, want 100", s.ID, s.Records)
		}
	}
	if got := x.all(t, ss[1].ID); got[0].id != 101 {
		t.Fatalf("second stretch starts at id %d", got[0].id)
	}
	if x.log.count("appeared") != 2 || x.log.count("stopped after 100 records") != 1 {
		t.Fatalf("log: %q", x.log.lines)
	}
}

func TestNewStretchWhenIDGoesBack(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(t, 500, 600)
	x.writeIDs(t, 1, 100)
	x.waitKept(t, 201)

	ss := stretches(t, x.r, 2)
	if ss[0].Records != 101 || ss[1].Records != 100 {
		t.Fatalf("records %d and %d, want 101 and 100", ss[0].Records, ss[1].Records)
	}
	if got := x.all(t, ss[1].ID); got[0].id != 1 {
		t.Fatalf("second stretch starts at id %d", got[0].id)
	}
}

func TestZeroPacketsAreNotKept(t *testing.T) {
	x := start(t, 0, true)
	x.g.clear()
	x.settle(t)
	if _, recording, ss := x.r.Index(); len(ss) != 0 || recording {
		t.Fatalf("all zero: kept %+v, recording %v", ss, recording)
	}
	x.writeEmptyIDs(t, 1, 50)
	if _, recording, ss := x.r.Index(); len(ss) != 0 || recording {
		t.Fatalf("empty packets: kept %+v, recording %v", ss, recording)
	}
}

func TestEmptyPacketsAreNotKeptAndCutTheStretch(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(t, 1, 100)
	x.writeEmptyIDs(t, 101, 130) // a short pause, under the 1 s rule
	x.writeIDs(t, 131, 230)
	x.waitKept(t, 200)

	ss := stretches(t, x.r, 2)
	// Every check below holds whatever cut the stretch. When the pause between the two stretches
	// is under the 1 s rule (the normal run), only the empty packets can have cut it, so the
	// two stretches prove they do. If a stall made the pause longer, the silence rule would
	// have cut it as well: the run then proves less about the cause, but nothing is skipped.
	if pause := ss[1].FirstTime - ss[0].LastTime; pause > gap {
		t.Logf("the pause lasted %d µs, over the 1 s rule: the cut is not proof of the empty packets", pause)
	}
	if ss[0].Records != 100 || ss[1].Records != 100 {
		t.Fatalf("records %d and %d, want 100 and 100", ss[0].Records, ss[1].Records)
	}
	for _, s := range ss {
		b, _ := x.r.Records(nil, s.ID, math.MinInt64, math.MaxInt64, 1)
		for i := 0; i < len(b); i += RecordBytes {
			if bytes.Count(b[i+8+4:i+RecordBytes], []byte{0}) == PacketBytes-4 {
				t.Fatalf("stretch %d keeps an empty packet, id %d", s.ID, binary.LittleEndian.Uint32(b[i+8:]))
			}
		}
	}
	if got := x.all(t, ss[1].ID); got[0].id != 131 {
		t.Fatalf("second stretch starts at id %d, want 131", got[0].id)
	}
	if !bytes.Equal(ss[1].Static, bytes.Repeat([]byte{0x55}, StaticBytes)) {
		t.Fatalf("second stretch's Static = %x", ss[1].Static)
	}
}

func TestOneEmptyPacketCuts(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(t, 1, 50)
	x.g.writeEmpty(51)
	x.settle(t)
	x.writeIDs(t, 52, 100)
	x.waitKept(t, 99)

	ss := stretches(t, x.r, 2)
	if ss[0].Records != 50 || ss[1].Records != 49 {
		t.Fatalf("records %d and %d, want 50 and 49", ss[0].Records, ss[1].Records)
	}
	if got := x.all(t, ss[1].ID); got[0].id != 52 {
		t.Fatalf("second stretch starts at id %d, want 52", got[0].id)
	}
}

func TestRingDropsOldest(t *testing.T) {
	x := start(t, 200, true)
	x.writeIDs(t, 1, 100)
	x.waitStopped(t, 1) // the first stretch: wholly gone by the end
	x.writeIDs(t, 101, 500)
	waitFor(t, 30*time.Second, "the last id is kept", func() bool {
		_, _, ss := x.r.Index()
		return len(ss) > 0 && ss[len(ss)-1].Records > 0 && x.all(t, ss[len(ss)-1].ID)[ss[len(ss)-1].Records-1].id == 500
	})

	ss := stretches(t, x.r, 1)
	if ss[0].Records != 200 {
		t.Fatalf("Records = %d, want 200", ss[0].Records)
	}
	rs := x.all(t, ss[0].ID)
	if len(rs) != 200 || rs[0].id != 301 || rs[199].id != 500 {
		t.Fatalf("%d records, ids %d..%d; want 200, 301..500", len(rs), rs[0].id, rs[len(rs)-1].id)
	}
	if ss[0].FirstTime != rs[0].time || ss[0].LastTime != rs[199].time {
		t.Fatalf("stretch times %d..%d, records %d..%d", ss[0].FirstTime, ss[0].LastTime, rs[0].time, rs[199].time)
	}
}

func TestRingTakesMemoryAsItFills(t *testing.T) {
	pkt := make([]byte, PacketBytes)
	pkt[0] = 1
	r := New(Config{Keep: 2*pieceRecords + 5})
	if len(r.pieces) != 3 {
		t.Fatalf("%d pieces, want 3", len(r.pieces))
	}
	sizes := func() []int {
		var n []int
		for _, p := range r.pieces {
			n = append(n, len(p)/RecordBytes)
		}
		return n
	}
	r.put(1, pkt, &stretch{Stretch: Stretch{ID: 1}})
	if got := sizes(); got[0] != pieceRecords || got[1] != 0 || got[2] != 0 {
		t.Fatalf("after 1 record: piece sizes %v", got)
	}
	for i := 1; i < 2*pieceRecords+1; i++ {
		r.put(int64(i+1), pkt, nil)
	}
	if got := sizes(); got[1] != pieceRecords || got[2] != 5 {
		t.Fatalf("after %d records: piece sizes %v", 2*pieceRecords+1, got)
	}

	small := New(Config{Keep: 200})
	small.put(1, pkt, &stretch{Stretch: Stretch{ID: 1}})
	if len(small.pieces) != 1 || len(small.pieces[0]) != 200*RecordBytes {
		t.Fatalf("Keep 200: %d pieces, first %d bytes", len(small.pieces), len(small.pieces[0]))
	}
}

func TestStaticSnapshotIs200Bytes(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(t, 1, 10)
	x.waitKept(t, 10)
	ss := stretches(t, x.r, 1)
	if len(ss[0].Static) != StaticBytes || StaticBytes != 200 {
		t.Fatalf("Static has %d bytes", len(ss[0].Static))
	}
	if !bytes.Equal(ss[0].Static, bytes.Repeat([]byte{0x55}, 200)) {
		t.Fatalf("Static = %x", ss[0].Static)
	}
}

func TestStaticTakenOnceTheGameWritesIt(t *testing.T) {
	x := start(t, 0, true)
	x.g.setStatic(0) // the game has not written the names yet
	x.writeIDs(t, 1, 10)
	x.waitKept(t, 10)
	ss := stretches(t, x.r, 1)
	if !bytes.Equal(ss[0].Static, make([]byte, StaticBytes)) {
		t.Fatalf("Static = %x, want all zero while the game has written nothing", ss[0].Static)
	}
	x.g.setStatic(0x55)
	x.writeIDs(t, 11, 20)
	x.waitKept(t, 20)
	ss = stretches(t, x.r, 1)
	if !bytes.Equal(ss[0].Static, bytes.Repeat([]byte{0x55}, StaticBytes)) {
		t.Fatalf("Static = %x, want the filled page", ss[0].Static)
	}
	// Once filled, it never changes: not to other bytes, not to zero.
	x.g.setStatic(0x66)
	x.writeIDs(t, 21, 30)
	x.g.setStatic(0)
	x.writeIDs(t, 31, 40)
	x.waitKept(t, 40)
	ss = stretches(t, x.r, 1)
	if !bytes.Equal(ss[0].Static, bytes.Repeat([]byte{0x55}, StaticBytes)) {
		t.Fatalf("Static = %x, want the first filled page kept", ss[0].Static)
	}
}

func TestIdleWhenGameNotRunning(t *testing.T) {
	x := start(t, 0, false)
	for id := uint32(1); id <= 100; id++ { // nobody looks: the recorder is idle
		x.g.write(id)
		time.Sleep(time.Millisecond)
	}
	if _, _, ss := x.r.Index(); len(ss) != 0 || x.r.holding() {
		t.Fatalf("game not running: kept %+v, holding %v", ss, x.r.holding())
	}

	x.running.Store(true)
	id := uint32(101)
	end := time.Now().Add(30 * time.Second)
	for x.kept() == 0 {
		if time.Now().After(end) {
			t.Fatal("nothing kept 30 s after the game started")
		}
		x.g.write(id)
		id++
		time.Sleep(3 * time.Millisecond)
	}

	// When the game stops, the recorder holds nothing open: closing the stand-in removes
	// the mappings.
	x.running.Store(false)
	waitFor(t, 30*time.Second, "the recorder lets go", func() bool { return !x.r.holding() })
	x.g.close()
	for _, name := range []string{x.g.physics, x.g.static} {
		if v, err := openView(name, 4); err == nil {
			v.close()
			t.Fatalf("%s is still open", name)
		}
	}
	if x.kept() == 0 {
		t.Fatal("the records were dropped when the game stopped")
	}
}

func TestSurvivesMappingsVanishing(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(t, 1, 100)
	x.waitKept(t, 100)

	// The game's mappings close while the recorder still holds them; the game comes back.
	x.g.close()
	x.g.open()
	x.writeIDs(t, 1, 100)
	x.waitKept(t, 200)
	stretches(t, x.r, 2)

	// The mappings are gone for good while the game is said to run: the recorder fails to
	// open them, logs that once, and opens them when they come back.
	x.running.Store(false)
	waitFor(t, 30*time.Second, "the recorder lets go", func() bool { return !x.r.holding() })
	x.g.close()
	x.running.Store(true)
	// At least two failed attempts: the first answer after the Store may be one that read the old
	// value, so wait for three.
	asked := x.asked.Load()
	waitFor(t, 30*time.Second, "three more answers of GameRunning", func() bool { return x.asked.Load() >= asked+3 })
	if n := x.log.count("could not open"); n != 1 {
		t.Fatalf("%d open failures logged, want 1: %q", n, x.log.lines)
	}
	x.g.open()
	waitFor(t, 30*time.Second, "the recorder opens the pages again", x.r.holding)
	x.writeIDs(t, 1, 50)
	x.waitKept(t, 250)
	ss := stretches(t, x.r, 3)
	if ss[0].ID == ss[1].ID || ss[1].ID == ss[2].ID || ss[0].ID == ss[2].ID {
		t.Fatalf("stretch IDs %d, %d, %d", ss[0].ID, ss[1].ID, ss[2].ID)
	}
}

func TestRecordsRangeAndEvery(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(t, 1, 1000)
	x.waitKept(t, 1000)
	s := stretches(t, x.r, 1)[0]
	rs := x.all(t, s.ID)

	b, ok := x.r.Records(nil, s.ID, rs[100].time, rs[199].time, 1)
	part := split(t, b)
	if !ok || len(part) != 100 || part[0].id != 101 || part[99].id != 200 {
		t.Fatalf("from/to: ok %v, %d records", ok, len(part))
	}
	b, _ = x.r.Records(nil, s.ID, rs[100].time+1, rs[199].time-1, 1)
	if got := split(t, b); len(got) != 98 || got[0].id != 102 {
		t.Fatalf("inside from/to: %d records", len(got))
	}

	b, _ = x.r.Records(nil, s.ID, math.MinInt64, math.MaxInt64, 10)
	tenth := split(t, b)
	if len(tenth) != 100 {
		t.Fatalf("every 10: %d records, want 100", len(tenth))
	}
	for i, r := range tenth {
		if r.id != uint32(1+10*i) {
			t.Fatalf("every 10: record %d has id %d", i, r.id)
		}
	}

	prefix := []byte("abc")
	b, _ = x.r.Records(prefix, s.ID, rs[0].time, rs[0].time, 1)
	if len(b) != 3+RecordBytes || string(b[:3]) != "abc" {
		t.Fatalf("appended to dst: %d bytes", len(b))
	}
	if b, ok := x.r.Records(nil, s.ID, rs[999].time+1, math.MaxInt64, 1); !ok || len(b) != 0 {
		t.Fatalf("empty range: ok %v, %d bytes", ok, len(b))
	}
	if _, ok := x.r.Records(nil, s.ID+1, math.MinInt64, math.MaxInt64, 1); ok {
		t.Fatal("unknown stretch: ok")
	}
}

func TestRecordsWhileWriting(t *testing.T) {
	x := start(t, 300, true)
	stop := make(chan struct{})
	var writer sync.WaitGroup
	writer.Add(1)
	go func() {
		defer writer.Done()
		for id := uint32(1); ; id++ {
			select {
			case <-stop:
				return
			default:
			}
			x.g.write(id)
		}
	}()
	defer func() {
		close(stop)
		writer.Wait()
	}()
	x.waitKept(t, 300)

	var readers sync.WaitGroup
	for range 8 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for range 25 {
				_, _, ss := x.r.Index()
				s := ss[len(ss)-1]
				b, ok := x.r.Records(nil, s.ID, math.MinInt64, math.MaxInt64, 1)
				if !ok || len(b) == 0 || len(b)%RecordBytes != 0 {
					t.Errorf("ok %v, %d bytes", ok, len(b))
					return
				}
				for i := RecordBytes; i < len(b); i += RecordBytes {
					t0 := int64(binary.LittleEndian.Uint64(b[i-RecordBytes:]))
					t1 := int64(binary.LittleEndian.Uint64(b[i:]))
					id0 := binary.LittleEndian.Uint32(b[i-RecordBytes+8:])
					id1 := binary.LittleEndian.Uint32(b[i+8:])
					if t1 <= t0 || int32(id1-id0) <= 0 {
						t.Errorf("record %d: time %d after %d, id %d after %d", i/RecordBytes, t1, t0, id1, id0)
						return
					}
				}
				time.Sleep(2 * time.Millisecond)
			}
		}()
	}
	readers.Wait()
}
