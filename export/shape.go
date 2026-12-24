package export

// The export's JSON, as ChatGPT's conversations.json lays it out.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"strconv"
	"time"
)

// conversation is what is said of one conversation. Its nodes are written
// one by one after it, under "mapping".
type conversation struct {
	ID, Also, Title  string
	Created, Updated jsontext.Value
}

// node is one node of the tree.
type node struct {
	ID       string   `json:"id"`
	Parent   *string  `json:"parent"`
	Children []string `json:"children"`
	Message  *message `json:"message"`
}

// message is what a node says.
type message struct {
	ID        string         `json:"id"`
	Author    author         `json:"author"`
	Created   jsontext.Value `json:"create_time"`
	Content   content        `json:"content"`
	Status    string         `json:"status"`
	Recipient string         `json:"recipient"`
	Metadata  metadata       `json:"metadata"`
	// text is where Content.Text points, and one holds Content.Parts when
	// there is one or none, so that neither is made apart.
	text string
	one  [1]string
}

// author is who said a message.
type author struct {
	Role string `json:"role"`
	Name string `json:"name,omitempty"`
}

// content is a message's content, of one type.
type content struct {
	Type     string    `json:"content_type"`
	Parts    []string  `json:"parts,omitzero"`
	Language string    `json:"language,omitempty"`
	Text     *string   `json:"text,omitzero"`
	Name     string    `json:"name,omitempty"`
	Thoughts []thought `json:"thoughts,omitempty"`
}

// thought is one block of thinking.
type thought struct {
	Summary string `json:"summary"`
	Content string `json:"content"`
}

// metadata is what a message says of itself.
type metadata struct {
	Model       string       `json:"model_slug,omitempty"`
	Hidden      bool         `json:"is_visually_hidden_from_conversation,omitzero"`
	Attachments []attachment `json:"attachments,omitempty"`
}

// attachment is a file or image, by what is known of it.
type attachment struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Mime string `json:"mimeType,omitempty"`
	Size int64  `json:"size,omitzero"`
}

// The words the format uses.
const (
	finished = "finished_successfully"
	toAll    = "all"
)

// idOf makes an id of the format's shape from a string, the same each time.
func idOf(of string) string {
	sum := sha256.Sum256([]byte(of))
	return shaped(hex.EncodeToString(sum[:16]))
}

// shaped writes 32 hex digits as a uuid is written.
func shaped(digits string) string {
	return digits[:8] + "-" + digits[8:12] + "-" + digits[12:16] + "-" +
		digits[16:20] + "-" + digits[20:]
}

// MessageID is the id of the message that karl's event of this ref is
// written as.
func MessageID(ref string) string {
	if len(ref) != 32 {
		return idOf(ref)
	}
	return shaped(ref)
}

// ThinkingID is the id of the message holding an event's thinking, when it
// has words as well.
func ThinkingID(ref string) string { return idOf(ref + "/thinking") }

// null is a time that is not known.
var null = jsontext.Value("null")

// seconds is a time as the format gives it, to the microsecond, or null.
func seconds(at time.Time) jsontext.Value {
	if at.IsZero() {
		return null
	}
	micro := at.UnixMicro()
	text := strconv.FormatInt(micro/1e6, 10) + "." +
		strconv.FormatInt(1e6+micro%1e6, 10)[1:]
	return jsontext.Value(text)
}
