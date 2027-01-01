package boardid

import (
	"math"
	"strings"
	"testing"

	"github.com/sqids/sqids-go"
)

// Throwaway test alphabets. Never use them in a real environment.
const (
	testAlphabet      = "zyxwvutsrqponmlkjihgfedcbaZYXWVUTSRQPONMLKJIHGFEDCBA9876543210"
	otherTestAlphabet = "0123456789zyxwvutsrqponmlkjihgfedcbaZYXWVUTSRQPONMLKJIHGFEDCBA"
)

func newEncoder(t *testing.T, alphabet string) *Encoder {
	t.Helper()
	e, err := New(alphabet)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestNew_RejectsAlphabet(t *testing.T) {
	for name, tc := range map[string]struct{ alphabet, reason string }{
		"empty":            {"", "empty"},
		"too short":        {"qz", "at least 3"},
		"repeated":         {"qwxzq", "repeat"},
		"space":            {"qwx zv", "ASCII letters and digits"},
		"trailing newline": {"qwxzv\n", "ASCII letters and digits"},
		"slash":            {"qwx/zv", "ASCII letters and digits"},
		"multibyte":        {"qwxézv", "ASCII letters and digits"},
	} {
		t.Run(name, func(t *testing.T) {
			e, err := New(tc.alphabet)
			if err == nil || e != nil {
				t.Fatalf("encoder=%v err=%v, want an error", e, err)
			}
			for _, want := range []string{"data.journey_board.sqids_alphabet", "files/etc/configuration", tc.reason} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
			if tc.alphabet != "" && strings.Contains(err.Error(), tc.alphabet) {
				t.Errorf("error %q contains the alphabet", err)
			}
		})
	}
}

func TestEncode_RoundTrip(t *testing.T) {
	e := newEncoder(t, testAlphabet)
	seen := map[string]int64{}
	check := func(serial int64) {
		id, err := e.Encode(serial)
		if err != nil {
			t.Fatalf("encode %d: %v", serial, err)
		}
		if len(id) < 8 || len(id) > 16 {
			t.Fatalf("serial %d: id %q has %d characters", serial, id, len(id))
		}
		if other, ok := seen[id]; ok {
			t.Fatalf("serials %d and %d share id %q", other, serial, id)
		}
		seen[id] = serial
		if got, err := e.Decode(id); err != nil || got != serial {
			t.Fatalf("decode %q = %d, %v, want %d", id, got, err, serial)
		}
	}
	for serial := int64(1); serial <= 10000; serial++ {
		check(serial)
	}
	check(math.MaxInt64)
}

func TestEncode_AvoidsBlockedWords(t *testing.T) {
	e := newEncoder(t, testAlphabet)
	unfiltered, err := sqids.New(sqids.Options{Alphabet: testAlphabet, MinLength: minIDLength, Blocklist: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	// Serials whose id contains a blocked word when the blocklist is off.
	for serial, word := range map[int64]string{6283: "anus", 24628: "b0ob", 71590: "puta"} {
		raw, err := unfiltered.Encode([]uint64{uint64(serial)})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.ToLower(raw), word) {
			t.Fatalf("serial %d: unfiltered id %q does not contain %q", serial, raw, word)
		}
		id, err := e.Encode(serial)
		if err != nil {
			t.Fatalf("encode %d: %v", serial, err)
		}
		if strings.Contains(strings.ToLower(id), word) {
			t.Errorf("serial %d: id %q contains %q", serial, id, word)
		}
		if got, err := e.Decode(id); err != nil || got != serial {
			t.Errorf("decode %q = %d, %v, want %d", id, got, err, serial)
		}
	}
}

func TestEncode_Errors(t *testing.T) {
	e := newEncoder(t, testAlphabet)
	for _, serial := range []int64{0, -1, math.MinInt64} {
		if id, err := e.Encode(serial); err == nil || id != "" {
			t.Errorf("encode %d = %q, %v, want an error", serial, id, err)
		}
	}
	if id, err := newEncoder(t, "abc").Encode(math.MaxInt64); err == nil || id != "" {
		t.Errorf("id over 16 characters = %q, %v, want an error", id, err)
	}
}

func TestDecode_RejectsOtherIDs(t *testing.T) {
	e := newEncoder(t, testAlphabet)
	id, err := e.Encode(42)
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := newEncoder(t, otherTestAlphabet).Encode(42)
	if err != nil {
		t.Fatal(err)
	}
	multiple, err := e.sqids.Encode([]uint64{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	tooLarge, err := e.sqids.Encode([]uint64{math.MaxUint64})
	if err != nil {
		t.Fatal(err)
	}
	zero, err := e.sqids.Encode([]uint64{0})
	if err != nil {
		t.Fatal(err)
	}
	// Dropping the padding still decodes to 42 in the library.
	unpadded := id[:len(id)-1]
	if got := e.sqids.Decode(unpadded); len(got) == 0 || got[0] != 42 {
		t.Fatalf("library decode of %q = %v, want 42 first", unpadded, got)
	}
	for name, bad := range map[string]string{
		"empty":                "",
		"outside the alphabet": "abc/defg",
		"other alphabet":       otherID,
		"several numbers":      multiple,
		"over int64":           tooLarge,
		"zero":                 zero,
		"not canonical":        unpadded,
	} {
		if serial, err := e.Decode(bad); err == nil {
			t.Errorf("%s: decode %q = %d, want an error", name, bad, serial)
		}
	}
}
