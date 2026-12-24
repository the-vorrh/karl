// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// claimLines are lines and the types they claim.
var claimLines = map[string]string{
	// Strings ending in backslashes, one, two and before a quote.
	`{"a":"x\\","b":"\\\\","c":"\\\"","type":"user"}`: "user",
	`{"type":"user"}`: "user",
	`{"message":{"type":"inner","content":["a}\"]"]},"type":"user"}`: "user",
	`{ "type" : "system" , "subtype" : "made" }`:                     "system/made",
	`{"payload":{"a":[{"type":"no"}],"type":"b"},"type":"a"}`:        "a/b",
	`{"type":"a","payload":[{"type":"no"}],"x":{"payload":0}}`:       "a",
	`{"type":"first","type":"last"}`:                                 "last",
	`{"ty\u0070e":"a\/b","n":-1.5e3,"b":true,"z":null}`:              "a/b",
	`{"type":"back\\slash \" quote"}`:                                "(odd)",
	`{"type":"` + strings.Repeat("t", 99) + `"}`:                     "(odd)",
	`{"type":7,"subtype":{"type":"no"}}`:                             "",
}

// claimless are lines that claim no type.
var claimless = []string{
	`{"type":"user"`, `{"type":"user","x":"}`, `"type"`, `[{"type":"a"}]`,
	`x {"type":"a"}`, `}{"type":"a"}`, `{"type":"a"}}`,
}

// claims feeds a claimer the text in pieces of a size.
func claims(text string, size int) (made []claim) {
	reading := &claimer{take: func(c claim) { made = append(made, c) }}
	for len(text) > 0 {
		n := min(size, len(text))
		_, _ = reading.Write([]byte(text[:n]))
		text = text[n:]
	}
	return made
}

// TestALineClaimsItsTypeHoweverItArrives reads each line's type, whole and
// a few bytes at a time, wherever in the line it stands.
//
//	tests: claimOf, claimer.Write
//	behaviour: takes a line's claimed type, whole or in any pieces
//	ft:id=karl.sessions.claim.a_line_claims_its_type
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestALineClaimsItsTypeHoweverItArrives(t *testing.T) {
	t.Parallel()
	for line, kind := range claimLines {
		if got := claimOf([]byte(line + "\n")); got != (claim{kind: kind}) {
			t.Errorf("%s: %+v", line, got)
		}
		for _, size := range []int{1, 2, 3, 7} {
			got := claims(line+"\n \t\n"+line+"\nunended", size)
			want := []claim{{kind: kind}, {blank: true}, {kind: kind}}
			if !slices.Equal(got, want) {
				t.Errorf("%s by %d: %+v", line, size, got)
			}
		}
	}
}

// TestALineThatIsNoObjectClaimsNothing gives torn and other lines, which
// are not blank and have no type.
//
//	tests: claimOf
//	behaviour: claims no type for a line that is no whole object
//	anti-test of: TestALineClaimsItsTypeHoweverItArrives
//	ft:id=karl.sessions.claim.no_object_claims_nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestALineThatIsNoObjectClaimsNothing(t *testing.T) {
	t.Parallel()
	for _, line := range claimless {
		if got := claimOf([]byte(line)); got != (claim{}) {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

// TestALongLineIsNotHeld reads a line of a long value and a long name, and
// keeps no more of either than a type needs.
//
//	tests: claimer.Write
//	behaviour: holds a few bytes of a line however long it is
//	ft:id=karl.sessions.claim.a_long_line_is_not_held
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestALineClaimsItsTypeHoweverItArrives
//	added: 2026-12-23
func TestALongLineIsNotHeld(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a\\n", 1<<18)
	var got claim
	reading := &claimer{take: func(c claim) { got = c }}
	_, _ = reading.Write([]byte(`{"` + long + `":1,"message":"` + long +
		`","type":"user"`))
	if cap(reading.held) > 2*longestWord {
		t.Errorf("holds %d bytes", cap(reading.held))
	}
	_, _ = reading.Write([]byte("}\n"))
	if got != (claim{kind: "user"}) {
		t.Errorf("%+v", got)
	}
}

// decodedClaim is a line's claim as a decoder holding all of it reads it.
func decodedClaim(line []byte) claim {
	if len(bytes.TrimSpace(line)) == 0 {
		return claim{blank: true}
	}
	var read struct {
		Type, Subtype string
		Payload       struct{ Type string }
	}
	_ = json.Unmarshal(line, &read)
	return claim{kind: typed(read.Type,
		cmp.Or(read.Payload.Type, read.Subtype))}
}

// TestClaimsOfMadeTranscriptsAreAsDecoded reads every line of every made
// transcript both ways.
//
//	tests: claimOf
//	behaviour: claims of made transcripts what a whole decoding claims
//	ft:id=karl.sessions.claim.made_transcripts_as_decoded
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestALineThatIsNoObjectClaimsNothing
//	added: 2026-12-23
func TestClaimsOfMadeTranscriptsAreAsDecoded(t *testing.T) {
	t.Parallel()
	claiming := 0
	for _, form := range forms {
		for line := range bytes.Lines(built(t, form, sessionID)) {
			got, want := claimOf(line), decodedClaim(line)
			if json.Valid(line) && got != want {
				t.Fatalf("%+v: %+v, not %+v", form, got, want)
			}
			if got.kind != "" {
				claiming++
			}
		}
	}
	if claiming == 0 {
		t.Error("no line claimed a type")
	}
}
