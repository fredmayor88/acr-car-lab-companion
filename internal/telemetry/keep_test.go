package telemetry

import "testing"

// The ring keeps 20 minutes at 334 records a second, in pieces of one minute.
func TestKeepIsTwentyMinutes(t *testing.T) {
	if KeepRecords != 20*60*334 {
		t.Fatalf("KeepRecords = %d, want 400800", KeepRecords)
	}
	if pieceRecords != 60*334 {
		t.Fatalf("pieceRecords = %d, want one minute", pieceRecords)
	}
	if KeepSeconds != 1200 {
		t.Fatalf("KeepSeconds = %d", KeepSeconds)
	}
}
