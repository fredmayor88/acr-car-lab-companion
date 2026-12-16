package jsengine

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
)

// Bytes is a []byte that the JavaScript code receives as a Uint8Array over its own ArrayBuffer, as an argument of
// Call or as the result of a host function. A plain []byte is taken the same way.
//
// Bytes cross as base64 text in pieces: Go encodes a piece, the engine's own Uint8Array.prototype.setFromBase64 (C
// code) writes it into the array. 45 MB take about 0.15 s that way. Text of one character per byte, read with
// charCodeAt in a JavaScript loop, took 2.5 to 6 s; the engine's context, where a copy into an ArrayBuffer could be
// made directly, is a private field of the wrapper.
type Bytes []byte

// pieceBytes is how many bytes cross in one piece: a multiple of 3, so no piece but the last has base64 padding.
// Smaller pieces keep the text the engine holds at once small; 3 MB is as fast as one piece for 45 MB.
var pieceBytes = 3 << 20

// slot is a value on its way from Go to JavaScript: an argument of Call or a host function's result. The
// JavaScript side takes it with take(id) in bridge.js.
type slot struct {
	head  string // what slotHead gives: 'j' + JSON, 't' + text, or 'b' + the length of bytes
	bytes Bytes  // for 'b'
}

// newSlot makes v into a slot: Bytes and []byte as bytes, a string as text, json.RawMessage as it is, nil as null, anything else
// as encoding/json makes it.
func newSlot(v any) (slot, error) {
	switch x := v.(type) {
	case Bytes:
		return slot{head: "b" + strconv.Itoa(len(x)), bytes: x}, nil
	case []byte:
		return slot{head: "b" + strconv.Itoa(len(x)), bytes: x}, nil
	case string:
		return slot{head: "t" + x}, nil
	case json.RawMessage:
		if !json.Valid(x) {
			return slot{}, fmt.Errorf("jsengine: not JSON: %.40q", x)
		}
		return slot{head: "j" + string(x)}, nil
	case nil:
		return slot{head: "jnull"}, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return slot{}, fmt.Errorf("jsengine: %w", err)
	}
	return slot{head: "j" + string(b)}, nil
}

// piece is the base64 text of the piece of s.bytes that starts at byte at.
func (s slot) piece(at int) (string, error) {
	if at < 0 || at >= len(s.bytes) {
		return "", fmt.Errorf("jsengine: no bytes at %d of %d", at, len(s.bytes))
	}
	return base64.StdEncoding.EncodeToString(s.bytes[at:min(len(s.bytes), at+pieceBytes)]), nil
}
