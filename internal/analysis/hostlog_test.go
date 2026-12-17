package analysis

import "testing"

// Which lines the site logs count as the engine running out of memory.
func TestRanOutInLog(t *testing.T) {
	for _, c := range []struct {
		text string
		want bool
	}{
		{"measure failed: null\n", true},
		{"measure failed: null", true},
		{"events failed: out of memory\nInternalError: out of memory\n    at f", true},
		{"a line about out of memory, beside an answer", true},
		{"measure failed: undefined\n", false},
		{"measure failed: cannot read property 'x' of null\n    at f", false},
		{"measure failed: TypeError\n    at g (failed: null)", false},
		{"measure failed: something\nother failed: null", false},
		{"failed: null", false},
		{"measure failed: nullish\n", false},
		{"", false},
	} {
		if got := ranOutInLog(c.text); got != c.want {
			t.Errorf("%q: %v", c.text, got)
		}
	}
}
