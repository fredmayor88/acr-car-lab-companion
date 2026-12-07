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
	running *atomic.Bool // what GameRunning answers
	log     *logLines
}

// start creates the stand-in and runs a recorder on it until the test ends. If running, it
// waits until the recorder has opened the pages.
func start(t *testing.T, keep int, running bool) *rig {
	t.Helper()
	g := newFakeGame(t)
	x := &rig{g: g, running: new(atomic.Bool), log: new(logLines)}
	x.running.Store(running)
	x.r = New(Config{
		GameRunning: func() (bool, error) { return x.running.Load(), nil },
		Log:         x.log.printf,
		Physics:     g.physics,
		Static:      g.static,
		Keep:        keep,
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
		waitFor(t, 5*time.Second, "the recorder opens the pages", x.r.holding)
	}
	return x
}

// waitFor polls cond until it is true, or fails the test after d.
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

// writeIDs writes the ids from first to last, one every 3 ms.
func (x *rig) writeIDs(first, last uint32) {
	for id := first; id <= last; id++ {
		x.g.write(id)
		time.Sleep(3 * time.Millisecond)
	}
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
	waitFor(t, 5*time.Second, fmt.Sprintf("%d records kept (have %d)", n, x.kept()), func() bool { return x.kept() == n })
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
	x.writeIDs(1, 1000)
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
	x.writeIDs(1, 100)
	time.Sleep(1500 * time.Millisecond)
	x.writeIDs(101, 200)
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
	x.writeIDs(500, 600)
	x.writeIDs(1, 100)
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
	time.Sleep(100 * time.Millisecond)
	if _, recording, ss := x.r.Index(); len(ss) != 0 || recording {
		t.Fatalf("all zero: kept %+v, recording %v", ss, recording)
	}
	for id := uint32(1); id <= 50; id++ {
		x.g.writeEmpty(id)
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if _, recording, ss := x.r.Index(); len(ss) != 0 || recording {
		t.Fatalf("empty packets: kept %+v, recording %v", ss, recording)
	}
}

func TestEmptyPacketsAreNotKeptAndCutTheStretch(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(1, 100)
	for id := uint32(101); id <= 400; id++ { // a pause: 0.3 s, under the 1 s rule
		x.g.writeEmpty(id)
		time.Sleep(time.Millisecond)
	}
	x.writeIDs(401, 500)
	x.waitKept(t, 200)

	ss := stretches(t, x.r, 2)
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
	if got := x.all(t, ss[1].ID); got[0].id != 401 {
		t.Fatalf("second stretch starts at id %d, want 401", got[0].id)
	}
	if !bytes.Equal(ss[1].Static, bytes.Repeat([]byte{0x55}, StaticBytes)) {
		t.Fatalf("second stretch's Static = %x", ss[1].Static)
	}
}

func TestOneEmptyPacketCuts(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(1, 50)
	x.g.writeEmpty(51)
	time.Sleep(3 * time.Millisecond)
	x.writeIDs(52, 100)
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
	x.writeIDs(1, 100)
	time.Sleep(1500 * time.Millisecond) // the first stretch: wholly gone by the end
	x.writeIDs(101, 500)
	waitFor(t, 5*time.Second, "the last id is kept", func() bool {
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
	x.writeIDs(1, 10)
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
	x.writeIDs(1, 10)
	x.waitKept(t, 10)
	ss := stretches(t, x.r, 1)
	if !bytes.Equal(ss[0].Static, make([]byte, StaticBytes)) {
		t.Fatalf("Static = %x, want all zero while the game has written nothing", ss[0].Static)
	}
	x.g.setStatic(0x55)
	x.writeIDs(11, 20)
	x.waitKept(t, 20)
	ss = stretches(t, x.r, 1)
	if !bytes.Equal(ss[0].Static, bytes.Repeat([]byte{0x55}, StaticBytes)) {
		t.Fatalf("Static = %x, want the filled page", ss[0].Static)
	}
	// Once filled, it never changes: not to other bytes, not to zero.
	x.g.setStatic(0x66)
	x.writeIDs(21, 30)
	x.g.setStatic(0)
	x.writeIDs(31, 40)
	x.waitKept(t, 40)
	ss = stretches(t, x.r, 1)
	if !bytes.Equal(ss[0].Static, bytes.Repeat([]byte{0x55}, StaticBytes)) {
		t.Fatalf("Static = %x, want the first filled page kept", ss[0].Static)
	}
}

func TestIdleWhenGameNotRunning(t *testing.T) {
	x := start(t, 0, false)
	time.Sleep(100 * time.Millisecond)
	x.writeIDs(1, 100)
	if _, _, ss := x.r.Index(); len(ss) != 0 || x.r.holding() {
		t.Fatalf("game not running: kept %+v, holding %v", ss, x.r.holding())
	}

	x.running.Store(true)
	id := uint32(101)
	end := time.Now().Add(3 * time.Second)
	for x.kept() == 0 {
		if time.Now().After(end) {
			t.Fatal("nothing kept 3 s after the game started")
		}
		x.g.write(id)
		id++
		time.Sleep(3 * time.Millisecond)
	}

	// When the game stops, the recorder holds nothing open: closing the stand-in removes
	// the mappings.
	x.running.Store(false)
	waitFor(t, 5*time.Second, "the recorder lets go", func() bool { return !x.r.holding() })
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
	x.writeIDs(1, 100)
	x.waitKept(t, 100)

	// The game's mappings close while the recorder still holds them; the game comes back.
	x.g.close()
	time.Sleep(50 * time.Millisecond)
	x.g.open()
	x.writeIDs(1, 100)
	x.waitKept(t, 200)
	stretches(t, x.r, 2)

	// The mappings are gone for good while the game is said to run: the recorder fails to
	// open them, logs that once, and opens them when they come back.
	x.running.Store(false)
	waitFor(t, 5*time.Second, "the recorder lets go", func() bool { return !x.r.holding() })
	x.g.close()
	x.running.Store(true)
	time.Sleep(4500 * time.Millisecond) // at least two failed attempts
	if n := x.log.count("could not open"); n != 1 {
		t.Fatalf("%d open failures logged, want 1: %q", n, x.log.lines)
	}
	x.g.open()
	id := uint32(1)
	end := time.Now().Add(5 * time.Second)
	for x.kept() <= 200 {
		if time.Now().After(end) {
			t.Fatal("nothing kept 5 s after the mappings came back")
		}
		x.g.write(id)
		id++
		time.Sleep(3 * time.Millisecond)
	}
	ss := stretches(t, x.r, 3)
	if ss[0].ID == ss[1].ID || ss[1].ID == ss[2].ID || ss[0].ID == ss[2].ID {
		t.Fatalf("stretch IDs %d, %d, %d", ss[0].ID, ss[1].ID, ss[2].ID)
	}
}

func TestRecordsRangeAndEvery(t *testing.T) {
	x := start(t, 0, true)
	x.writeIDs(1, 1000)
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
