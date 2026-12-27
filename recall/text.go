package recall

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// digest tells texts apart well enough to fold the repeats of one.
type digest [16]byte

// unsearched are the kinds of turn whose words are not searched: the
// harness wrote them, or they say again what is found elsewhere.
var unsearched = []vulturev1.TurnKind{
	vulturev1.TurnKind_TURN_KIND_HARNESS,
	vulturev1.TurnKind_TURN_KIND_META,
	vulturev1.TurnKind_TURN_KIND_TOOL_RESULT,
	vulturev1.TurnKind_TURN_KIND_PRESERVED_COPY,
}

// searched are the kinds of event that are read and indexed: calls, and
// every other kind of turn this vulture knows.
var searched = searchedKinds()

// searchedKinds lists them.
func searchedKinds() []stream.Kind {
	kinds := []stream.Kind{stream.Call}
	for _, n := range slices.Sorted(maps.Keys(vulturev1.TurnKind_name)) {
		kind := vulturev1.TurnKind(n)
		if !slices.Contains(unsearched, kind) {
			kinds = append(kinds, stream.Turn(kind))
		}
	}
	return kinds
}

// written is an event's own words or bytes, as written. A turn's thinking
// is not among them.
func written(e *vulturev1.Event) string {
	switch e.WhichOf() {
	case vulturev1.Event_Turn_case:
		return strings.Join(e.GetTurn().GetTexts(), "\n")
	case vulturev1.Event_Call_case:
		return e.GetCall().GetInput()
	case vulturev1.Event_Result_case:
		return e.GetResult().GetContent()
	case vulturev1.Event_Name_case:
		return e.GetName().GetText()
	}
	return ""
}

// digestOf is the digest of an event's words, and its tool for a call. It
// is fed as they stand, since a copy of a large event is as large.
func digestOf(e *vulturev1.Event) digest {
	h := sha256.New()
	h.Write(bytesOf(e.GetCall().GetTool()))
	h.Write([]byte{0})
	h.Write(bytesOf(written(e)))
	return digest(h.Sum(nil)[:len(digest{})])
}

// bytesOf is a string's bytes without copying them, which are only read:
// hashed, or parsed where they are by jsontext, which reads a bytes.Buffer
// in place and writes nothing to it.
func bytesOf(s string) []byte {
	// #nosec G103 -- read only, as said above
	return unsafe.Slice(unsafe.StringData(s), len(s))
}

// taken is what is read of an event: what of it is searched, or empty for
// none of it, and what a call names. A call's input is decoded once for
// both, since a large one takes as much again each time.
func taken(e *vulturev1.Event) (text string, names spelling) {
	if !slices.Contains(searched, stream.KindOf(e)) {
		return "", spelling{}
	}
	if !e.HasCall() {
		return words(e), spelling{}
	}
	input := written(e)
	tree, large, ok := parsed(input)
	names = spelledOf(input, tree, ok && !large)
	if ok {
		names.reads, names.looks = looking(e.GetCall().GetTool(), tree)
	}
	tool := e.GetCall().GetTool() + " "
	if !ok {
		return strings.TrimSpace(tool + input), names
	}
	return strings.TrimSpace(joined(tool, tree)), names
}

// words is what an event says. A call's input and a result's content are
// JSON, so only their values are kept. What is cut short is not JSON, and
// is taken as it is.
func words(e *vulturev1.Event) string {
	text := written(e)
	if !e.HasCall() && !e.HasResult() {
		return text
	}
	tree, _, ok := parsed(text)
	if !ok {
		return text
	}
	return joined("", tree)
}

// joined writes the strings and numbers of a decoded value after before,
// a line each, taking an object's in the order of their keys.
func joined(before string, tree any) string {
	size, values, only := len(before), 0, ""
	each(tree, func(s string) {
		size, values, only = size+len(s)+1, values+1, s
	})
	// One value after nothing is itself, and is not copied.
	if before == "" && values == 1 {
		return only
	}
	var out strings.Builder
	out.Grow(size)
	out.WriteString(before)
	first := true
	each(tree, func(s string) {
		if !first {
			out.WriteByte('\n')
		}
		first = false
		out.WriteString(s)
	})
	return out.String()
}

// each gives the strings and numbers of a decoded value.
func each(v any, do func(string)) {
	switch v := v.(type) {
	case string:
		do(v)
	case json.Number:
		do(v.String())
	case []any:
		for _, one := range v {
			each(one, do)
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			each(v[key], do)
		}
	}
}

// parsing is a JSON text being read.
type parsing struct {
	d *jsontext.Decoder
	// text is what d reads.
	text string
	// large says a number was met too large to be one of Go's, even one
	// that a name given again has since replaced.
	large bool
}

// parsed is the value of a JSON text as the standard decoder gives it,
// numbers as written, and whether a number was too large for Go. It is
// false for what is not one JSON value. The text is read where it stands,
// not copied first.
func parsed(text string) (tree any, large, ok bool) {
	p := parsing{text: text, d: jsontext.NewDecoder(
		bytes.NewBuffer(bytesOf(text)),
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true))}
	tree, err := p.value()
	if err != nil {
		return nil, false, false
	}
	_, err = p.d.ReadToken()
	return tree, p.large, errors.Is(err, io.EOF)
}

// value reads the next value.
func (p *parsing) value() (any, error) {
	switch p.d.PeekKind() {
	case jsontext.KindBeginObject:
		return p.object()
	case jsontext.KindBeginArray:
		return p.array()
	case jsontext.KindString:
		return p.str()
	case jsontext.KindNumber:
		return p.number()
	}
	// true, false and null say nothing that is read here, and what is
	// no value fails.
	_, err := p.d.ReadToken()
	return nil, err
}

// number reads a number as written.
func (p *parsing) number() (any, error) {
	raw, err := p.d.ReadValue()
	if err != nil {
		return nil, err
	}
	n := json.Number(raw)
	if _, err := strconv.ParseFloat(n.String(), 64); err != nil {
		p.large = true
	}
	return n, nil
}

// str reads a string. One with nothing escaped is given where it stands in
// the text, and another is copied once.
func (p *parsing) str() (string, error) {
	raw, err := p.d.ReadValue()
	if err != nil {
		return "", err
	}
	end := p.d.InputOffset()
	plain := p.text[end-int64(len(raw))+1 : end-1]
	if !strings.Contains(plain, `\`) && utf8.ValidString(plain) {
		return plain, nil
	}
	// What is wrong here is bytes that are no UTF-8, which are replaced
	// as they are read.
	said, _ := jsontext.AppendUnquote(make([]byte, 0, len(raw)), raw)
	return view(said), nil
}

// view is bytes, which are not written to again, as a string.
func view(b []byte) string {
	// #nosec G103 -- b was made for this string and is not written again
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// object reads an object, of whose names given twice the last stands.
func (p *parsing) object() (any, error) {
	all := map[string]any{}
	if _, err := p.d.ReadToken(); err != nil {
		return nil, err
	}
	for p.d.PeekKind() != jsontext.KindEndObject {
		name, err := p.str()
		if err != nil {
			return nil, err
		}
		if all[name], err = p.value(); err != nil {
			return nil, err
		}
	}
	_, err := p.d.ReadToken()
	return all, err
}

// array reads an array.
func (p *parsing) array() (any, error) {
	var all []any
	if _, err := p.d.ReadToken(); err != nil {
		return nil, err
	}
	for p.d.PeekKind() != jsontext.KindEndArray {
		one, err := p.value()
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	_, err := p.d.ReadToken()
	return all, err
}
