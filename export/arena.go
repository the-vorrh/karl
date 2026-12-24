package export

// What making a conversation takes is kept and used for the next: the
// messages, the text worked out for them and the decoder that reads a
// result. None of it outlives the writing of its conversation.

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

// How much is made room for at once: messages, and bytes of text.
const (
	madeAtOnce = 256
	textAtOnce = 64 << 10
)

// writing is what sessions are made conversations with.
type writing struct {
	counts *Counts
	// tools names the tool of each call, by the call's id.
	tools map[string]string
	// made holds the messages, of which used are in use, and said those
	// of the event in hand.
	made []*[madeAtOnce]message
	used int
	said [2]*message
	// text holds what has been unquoted or worked out, in pieces that are
	// never moved, the one being filled at at.
	text [][]byte
	at   int
	// dec reads a result's content, from read.
	dec  jsontext.Decoder
	read strings.Reader
}

// renew takes back what the last conversation used, and lets go of all
// it pointed to. A piece made larger for something long is dropped.
func (w *writing) renew() {
	for i := range w.used {
		w.made[i/madeAtOnce][i%madeAtOnce] = message{}
	}
	w.text = slices.DeleteFunc(w.text, func(b []byte) bool {
		return cap(b) > textAtOnce
	})
	for i := range w.text {
		w.text[i] = w.text[i][:0]
	}
	w.used, w.at = 0, 0
	clear(w.tools)
}

// message gives an empty message.
func (w *writing) message() *message {
	if w.used == len(w.made)*madeAtOnce {
		w.made = append(w.made, new([madeAtOnce]message))
	}
	m := &w.made[w.used/madeAtOnce][w.used%madeAtOnce]
	w.used++
	return m
}

// room is a piece of text with space for n bytes more.
func (w *writing) room(n int) []byte {
	for ; w.at < len(w.text); w.at++ {
		if b := w.text[w.at]; cap(b)-len(b) >= n {
			return b
		}
	}
	w.text = append(w.text, make([]byte, 0, max(n, textAtOnce)))
	return w.text[w.at]
}

// kept holds on to more, the piece room gave with something added, and
// gives what was added.
func (w *writing) kept(more []byte) []byte {
	from := len(w.text[w.at])
	w.text[w.at] = more
	return more[from:len(more):len(more)]
}

// view is bytes of text as a string, without copying them. What has been
// kept is not written over until renew.
func view(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	// #nosec G103 -- only read, and not written over until renew
	return unsafe.String(&b[0], len(b))
}

// unquoted is what a JSON string says, if raw is one.
func (w *writing) unquoted(raw string) (string, bool) {
	if raw == "" || raw[0] != '"' {
		return "", false
	}
	// What a string says is never longer than the string.
	more, err := jsontext.AppendUnquote(w.room(len(raw)), raw)
	if err != nil {
		return "", false
	}
	return view(w.kept(more)), true
}

// stampLength is as long as a time can be written.
const stampLength = 48

// stamp is a time as seconds gives it.
func (w *writing) stamp(at time.Time) jsontext.Value {
	if at.IsZero() {
		return null
	}
	micro := at.UnixMicro()
	text := strconv.AppendInt(w.room(stampLength), micro/1e6, 10)
	point := len(text)
	// The one before the places keeps their leading noughts.
	text = strconv.AppendInt(text, 1e6+micro%1e6, 10)
	text[point] = '.'
	return jsontext.Value(w.kept(text))
}

// messageID is MessageID, written where the next conversation can write.
func (w *writing) messageID(ref string) string {
	if len(ref) != 32 {
		return MessageID(ref)
	}
	b := w.room(len(ref) + 4)
	b = append(append(b, ref[:8]...), '-')
	b = append(append(b, ref[8:12]...), '-')
	b = append(append(b, ref[12:16]...), '-')
	b = append(append(b, ref[16:20]...), '-')
	return view(w.kept(append(b, ref[20:]...)))
}

// rest lets the decoder start on raw.
func (w *writing) rest(raw string) {
	w.read.Reset(raw)
	w.dec.Reset(&w.read)
}
