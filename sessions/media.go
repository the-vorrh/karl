package sessions

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// inPlace is what stands where base64 media was: its type and size.
const inPlace = "[attached %s, %d bytes]"

// withoutMedia returns a result with any base64 media in its content
// replaced, on a copy, or else the event itself.
func withoutMedia(of *vulturev1.Event) *vulturev1.Event {
	content := of.GetResult().GetContent()
	found := blobs(json.RawMessage(content))
	if len(found) == 0 {
		return of
	}
	for _, each := range found {
		note, _ := json.Marshal(fmt.Sprintf(inPlace, each.media,
			each.size))
		content = strings.Replace(content, each.raw, string(note), 1)
	}
	made, _ := proto.Clone(of).(*vulturev1.Event)
	made.GetResult().SetContent(content)
	return made
}

// blob is base64 media inside a result: its JSON string as written, its
// media type and its size once decoded.
type blob struct {
	raw, media string
	size       int
}

// blobs returns the media anywhere inside a JSON value.
func blobs(raw json.RawMessage) []blob {
	var text string
	var list []json.RawMessage
	var object fields
	switch {
	case json.Unmarshal(raw, &text) == nil:
		return dataURL(string(raw), text)
	case json.Unmarshal(raw, &object) == nil:
		if found, ok := source(object); ok {
			return []blob{found}
		}
		for _, key := range slices.Sorted(maps.Keys(object)) {
			list = append(list, object[key])
		}
	default:
		_ = json.Unmarshal(raw, &list)
	}
	var all []blob
	for _, each := range list {
		all = append(all, blobs(each)...)
	}
	return all
}

// fields is a JSON object, its values as written.
type fields map[string]json.RawMessage

// text returns a field that is a string, or nothing.
func (object fields) text(key string) string {
	var said string
	_ = json.Unmarshal(object[key], &said)
	return said
}

// source reads an object holding base64 data beside its media type, as
// image blocks do.
func source(object fields) (blob, bool) {
	media := cmp.Or(object.text("media_type"), object.text("mimeType"),
		object.text("mime_type"))
	binary := object.text("type") == "base64" ||
		strings.HasPrefix(media, "image/") ||
		strings.HasPrefix(media, "audio/")
	data := object.text("data")
	if media == "" || data == "" || !binary {
		return blob{}, false
	}
	return blob{string(object["data"]), media, decoded(data)}, true
}

// dataURL reads a string that is a url holding its own base64 content.
func dataURL(raw, text string) []blob {
	rest, ok := strings.CutPrefix(text, "data:")
	if !ok {
		return nil
	}
	media, data, ok := strings.Cut(rest, ";base64,")
	if !ok || strings.ContainsAny(media, " \n") {
		return nil
	}
	return []blob{{raw, media, decoded(data)}}
}

// decoded is how many bytes base64 text stands for.
func decoded(data string) int {
	trimmed := strings.TrimRight(data, "=")
	return base64.RawStdEncoding.DecodedLen(len(trimmed))
}
