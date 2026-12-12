package telemetry

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"sync"
	"testing"
	"time"
)

// A minute is 334 records a second; the length is 15 to 60 minutes, 25 when nothing is set.
func TestKeepLimits(t *testing.T) {
	if pieceRecords != 60*334 {
		t.Fatalf("pieceRecords = %d, want one minute", pieceRecords)
	}
	if MinKeepMinutes != 15 || MaxKeepMinutes != 60 || DefaultKeepMinutes != 25 {
		t.Fatalf("limits %d..%d, default %d; want 15..60, 25", MinKeepMinutes, MaxKeepMinutes, DefaultKeepMinutes)
	}
}

func TestKeepSecondsFromConfig(t *testing.T) {
	cases := []struct {
		cfg  Config
		want int
	}{
		{Config{}, 1500},
		{Config{KeepMinutes: 40}, 2400},
		{Config{KeepMinutes: 15}, 900},
		{Config{KeepMinutes: 60}, 3600},
		{Config{KeepMinutes: 5}, 900},
		{Config{KeepMinutes: 99}, 3600},
		{Config{Keep: 1000}, 2}, // records: rounded down
		{Config{Keep: 1000, KeepMinutes: 40}, 2},
	}
	for _, c := range cases {
		if got := New(c.cfg).KeepSeconds(); got != c.want {
			t.Errorf("%+v: KeepSeconds = %d, want %d", c.cfg, got, c.want)
		}
	}
}

func TestSetKeepMinutesHeldToLimits(t *testing.T) {
	r := New(Config{})
	for _, c := range []struct{ set, want int }{
		{40, 2400}, {15, 900}, {60, 3600}, {14, 900}, {61, 3600}, {0, 900}, {-3, 900}, {1000, 3600}, {25, 1500},
	} {
		r.SetKeepMinutes(c.set)
		if got := r.KeepSeconds(); got != c.want {
			t.Errorf("SetKeepMinutes(%d): KeepSeconds = %d, want %d", c.set, got, c.want)
		}
	}
	r = New(Config{Keep: 200})
	r.SetKeepMinutes(30)
	if got := r.KeepSeconds(); got != 1800 {
		t.Fatalf("a ring made in records, set to 30 minutes: KeepSeconds = %d", got)
	}
}

// ring is a recorder for tests that put records directly, with pieces of piece records.
func ring(keep, piece int) *Recorder {
	r := New(Config{Keep: keep})
	r.piece = piece
	return r
}

// add puts the record of id at time 10*id, in a new stretch if fresh.
func add(r *Recorder, id int, fresh bool) {
	pkt := make([]byte, PacketBytes)
	binary.LittleEndian.PutUint32(pkt, uint32(id))
	pkt[799] = byte(id)
	var s *stretch
	if fresh {
		s = &stretch{Stretch: Stretch{ID: r.nextID}}
		r.nextID++
	}
	r.put(int64(10*id), pkt, s)
}

// kept checks that every stretch of the index matches what Records gives for it, and returns
// the ids of all kept records, oldest first, one list per stretch.
func keptIDs(t *testing.T, r *Recorder) [][]int {
	t.Helper()
	_, _, ss := r.Index()
	var out [][]int
	for _, s := range ss {
		b, ok := r.Records(nil, s.ID, math.MinInt64, math.MaxInt64, 1, false)
		if !ok {
			t.Fatalf("stretch %d unknown", s.ID)
		}
		rs := split(t, b)
		if len(rs) != s.Records {
			t.Fatalf("stretch %d: Records gives %d records, the index says %d", s.ID, len(rs), s.Records)
		}
		var ids []int
		for i, x := range rs {
			if x.time != 10*int64(x.id) || x.last != byte(x.id) {
				t.Fatalf("stretch %d record %d: time %d, byte 799 %d for id %d", s.ID, i, x.time, x.last, x.id)
			}
			ids = append(ids, int(x.id))
		}
		if len(rs) > 0 && (s.FirstTime != rs[0].time || s.LastTime != rs[len(rs)-1].time) {
			t.Fatalf("stretch %d: times %d..%d, records %d..%d", s.ID, s.FirstTime, s.LastTime, rs[0].time, rs[len(rs)-1].time)
		}
		out = append(out, ids)
	}
	return out
}

// span is the ids from first to last.
func span(first, last int) []int {
	var ids []int
	for id := first; id <= last; id++ {
		ids = append(ids, id)
	}
	return ids
}

func sameIDs(a, b [][]int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				return false
			}
		}
	}
	return true
}

// checkPieces checks that the ring holds exactly the pieces from the oldest kept record's to the
// newest record's, none of them nil.
func checkPieces(t *testing.T, r *Recorder) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.total == 0 {
		return
	}
	piece := int64(r.piece)
	if r.firstPiece != r.oldest/piece {
		t.Fatalf("first piece %d, the oldest record %d is in piece %d", r.firstPiece, r.oldest, r.oldest/piece)
	}
	if want := int((r.total-1)/piece - r.firstPiece + 1); len(r.pieces) != want {
		t.Fatalf("%d pieces, want %d (oldest %d, total %d, piece %d)", len(r.pieces), want, r.oldest, r.total, piece)
	}
	for i, p := range r.pieces {
		if len(p) != r.piece*slotBytes {
			t.Fatalf("piece %d has %d bytes", i, len(p))
		}
	}
}

func TestLongerKeepsEverythingThenMore(t *testing.T) {
	r := ring(10, 4)
	add(r, 1, true)
	for id := 2; id <= 15; id++ {
		add(r, id, false)
	}
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(6, 15)}) {
		t.Fatalf("before: %v", got)
	}
	r.setKeep(20)
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(6, 15)}) {
		t.Fatalf("right after the change: %v", got)
	}
	checkPieces(t, r)
	for id := 16; id <= 25; id++ {
		add(r, id, false)
	}
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(6, 25)}) {
		t.Fatalf("20 kept: %v", got)
	}
	add(r, 26, false)
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(7, 26)}) {
		t.Fatalf("full at 20: %v", got)
	}
	checkPieces(t, r)
}

// three stretches: 1..5, 6..12, 13..25.
func threeStretches(keep, piece int) *Recorder {
	r := ring(keep, piece)
	for id := 1; id <= 25; id++ {
		add(r, id, id == 1 || id == 6 || id == 13)
	}
	return r
}

func TestShorterDropsTheOldest(t *testing.T) {
	r := threeStretches(30, 4)
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(1, 5), span(6, 12), span(13, 25)}) {
		t.Fatalf("before: %v", got)
	}
	_, _, before := r.Index()

	// Cuts the first stretch in the middle.
	r.setKeep(23)
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(3, 5), span(6, 12), span(13, 25)}) {
		t.Fatalf("23: %v", got)
	}
	checkPieces(t, r)

	// Drops the first stretch whole and cuts the second.
	r.setKeep(15)
	got := keptIDs(t, r)
	if !sameIDs(got, [][]int{span(11, 12), span(13, 25)}) {
		t.Fatalf("15: %v", got)
	}
	_, _, ss := r.Index()
	if ss[0].ID != before[1].ID || ss[1].ID != before[2].ID {
		t.Fatalf("stretch IDs %d, %d; want %d, %d", ss[0].ID, ss[1].ID, before[1].ID, before[2].ID)
	}
	if ss[0].FirstTime != 110 || ss[0].LastTime != 120 {
		t.Fatalf("cut stretch times %d..%d, want 110..120", ss[0].FirstTime, ss[0].LastTime)
	}
	checkPieces(t, r)

	// Drops the second whole, exactly at its end.
	r.setKeep(13)
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(13, 25)}) {
		t.Fatalf("13: %v", got)
	}
	checkPieces(t, r)

	// Cuts the last stretch, which goes on.
	r.setKeep(4)
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(22, 25)}) {
		t.Fatalf("4: %v", got)
	}
	checkPieces(t, r)
	r.mu.Lock()
	n := len(r.pieces)
	r.mu.Unlock()
	if n > 2 {
		t.Fatalf("%d pieces of 4 hold 4 records", n)
	}
	add(r, 26, false)
	add(r, 27, true)
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(24, 26), {27}}) {
		t.Fatalf("after more records: %v", got)
	}
	checkPieces(t, r)
}

func TestShorterReleasesThePieces(t *testing.T) {
	r := ring(100, 10)
	add(r, 1, true)
	for id := 2; id <= 100; id++ {
		add(r, id, false)
	}
	r.mu.Lock()
	n := len(r.pieces)
	r.mu.Unlock()
	if n != 10 {
		t.Fatalf("%d pieces for 100 records, want 10", n)
	}
	held := r.pieces[:n:n] // the same array: what the ring let go of is nil in it
	r.setKeep(25)
	checkPieces(t, r)
	r.mu.Lock()
	n = len(r.pieces)
	r.mu.Unlock()
	if n != 3 {
		t.Fatalf("%d pieces for records 76..100, want 3", n)
	}
	for i := range 7 {
		if held[i] != nil {
			t.Fatalf("piece %d of the old list is still held", i)
		}
	}
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(76, 100)}) {
		t.Fatalf("after: %v", got)
	}
}

func TestChangeInTheMiddleOfAStretch(t *testing.T) {
	r := ring(50, 8)
	add(r, 1, true)
	for id := 2; id <= 40; id++ {
		add(r, id, false)
	}
	r.setKeep(12)
	for id := 41; id <= 45; id++ {
		add(r, id, false)
	}
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(34, 45)}) {
		t.Fatalf("shorter while recording: %v", got)
	}
	r.setKeep(30)
	for id := 46; id <= 60; id++ {
		add(r, id, false)
	}
	if got := keptIDs(t, r); !sameIDs(got, [][]int{span(34, 60)}) {
		t.Fatalf("longer while recording: %v", got)
	}
	checkPieces(t, r)
}

// The ring against a plain list, through many puts, new stretches and changes of length.
func TestSeveralChangesInARow(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, piece := range []int{1, 3, 7, 64} {
		r := ring(40, piece)
		var model [][]int // the kept ids, one list per stretch
		keep := 40
		trim := func() {
			n := 0
			for _, s := range model {
				n += len(s)
			}
			for ; n > keep; n-- {
				model[0] = model[0][1:]
				if len(model[0]) == 0 && len(model) > 1 {
					model = model[1:]
				}
			}
		}
		id := 0
		for step := range 3000 {
			switch k := rng.IntN(100); {
			case k < 3:
				keep = 1 + rng.IntN(80)
				r.setKeep(keep)
				trim()
			default:
				id++
				fresh := id == 1 || k < 10
				// put: drop one when full, then add.
				n := 0
				for _, s := range model {
					n += len(s)
				}
				if n >= keep {
					model[0] = model[0][1:]
					if len(model[0]) == 0 && len(model) > 1 {
						model = model[1:]
					}
				}
				if fresh {
					if len(model) > 0 && len(model[len(model)-1]) == 0 {
						model = model[:len(model)-1]
					}
					model = append(model, []int{id})
				} else {
					model[len(model)-1] = append(model[len(model)-1], id)
				}
				add(r, id, fresh)
			}
			if got := keptIDs(t, r); !sameIDs(got, model) {
				t.Fatalf("piece %d, step %d (keep %d): got %v, want %v", piece, step, keep, got, model)
			}
			checkPieces(t, r)
		}
	}
}

// A change of length while the game's data comes in and pages read the records. Run under the
// race detector (CI does), it also proves that every field shared by the goroutines is guarded.
func TestChangeWhileRecordingAndReading(t *testing.T) {
	x := start(t, 300, true)
	stop := make(chan struct{})
	var bg sync.WaitGroup
	bg.Add(1)
	go func() { // the game
		defer bg.Done()
		for id := uint32(1); ; id++ {
			select {
			case <-stop:
				return
			default:
			}
			x.g.write(id)
			if id%500 == 0 {
				x.g.writeEmpty(id) // a new stretch now and then
			}
		}
	}()
	defer func() {
		close(stop)
		bg.Wait()
	}()
	x.waitKept(t, 300)

	done := make(chan struct{})
	var changer sync.WaitGroup
	changer.Add(1)
	go func() {
		defer changer.Done()
		for i := 0; ; i++ {
			select {
			case <-done:
				return
			default:
			}
			x.r.setKeep([]int{40, 300, 7, 150}[i%4])
			_ = x.r.KeepSeconds()
			time.Sleep(time.Millisecond)
		}
	}()

	var readers sync.WaitGroup
	for range 6 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for range 40 {
				_, _, ss := x.r.Index()
				n := 0
				for _, s := range ss {
					n += s.Records
				}
				if n > 300 {
					t.Errorf("the index holds %d records, more than the longest length", n)
					return
				}
				for _, s := range ss {
					b, ok := x.r.Records(nil, s.ID, math.MinInt64, math.MaxInt64, 1, true)
					if !ok {
						continue // dropped since Index
					}
					if len(b)%slotBytes != 0 || len(b)/slotBytes > s.Records+300 {
						t.Errorf("stretch %d: %d bytes", s.ID, len(b))
						return
					}
					for i := slotBytes; i < len(b); i += slotBytes {
						t0 := int64(binary.LittleEndian.Uint64(b[i-slotBytes:]))
						t1 := int64(binary.LittleEndian.Uint64(b[i:]))
						id0 := binary.LittleEndian.Uint32(b[i-slotBytes+8:])
						id1 := binary.LittleEndian.Uint32(b[i+8:])
						if t1 <= t0 || int32(id1-id0) <= 0 {
							t.Errorf("stretch %d record %d: time %d after %d, id %d after %d", s.ID, i/slotBytes, t1, t0, id1, id0)
							return
						}
					}
					if len(b) > 0 {
						if first := int64(binary.LittleEndian.Uint64(b)); first < s.FirstTime {
							t.Errorf("stretch %d: a record at %d, before the stretch's first time %d", s.ID, first, s.FirstTime)
							return
						}
					}
				}
				time.Sleep(time.Millisecond)
			}
		}()
	}
	readers.Wait()
	close(done)
	changer.Wait()

	// Settled: every stretch matches its records.
	x.r.setKeep(100)
	_, _, ss := x.r.Index()
	n := 0
	for _, s := range ss {
		n += s.Records
		b, ok := x.r.Records(nil, s.ID, math.MinInt64, math.MaxInt64, 1, false)
		if !ok || len(b) != s.Records*RecordBytes {
			// The recorder goes on recording: the stretch may have grown or been cut meanwhile,
			// so this only checks that it answers whole records.
			if !ok || len(b)%RecordBytes != 0 {
				t.Fatalf("stretch %d: ok %v, %d bytes", s.ID, ok, len(b))
			}
		}
	}
	if n > 100 {
		t.Fatalf("%d records kept, length 100", n)
	}
	checkPieces(t, x.r)
}
