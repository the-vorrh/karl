package sessions

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
)

// documentOpening begins a Gemini file that is one document, as vulture
// tells one from a log of lines.
const documentOpening = "{\n"

// geminiIDs counts the messages of a Gemini file by their ids, wherever
// vulture reads one: a document's list, a log's own rows, and the lists of
// its header and "$set" rows. A row with no id is counted as it is read.
func geminiIDs(path string) (n int64, err error) {
	// #nosec G304 -- the transcript of a session vulture listed
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	from := bufio.NewReader(file)
	ids := map[string]bool{}
	read := logIDs
	start, _ := from.Peek(len(documentOpening))
	if string(start) == documentOpening {
		read = documentIDs
	}
	err = read(from, ids)
	return int64(len(ids)), err
}

// documentIDs takes the ids of a single document's messages.
func documentIDs(from *bufio.Reader, ids map[string]bool) error {
	var document struct {
		Messages []json.RawMessage `json:"messages"`
	}
	err := json.NewDecoder(from).Decode(&document)
	listIDs(ids, document.Messages)
	return err
}

// logIDs takes the ids of a log, a line at a time.
func logIDs(from *bufio.Reader, ids map[string]bool) error {
	for {
		line, err := from.ReadBytes('\n')
		rowIDs(line, ids)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// geminiRow is what of a log's row says which messages it holds.
type geminiRow struct {
	ID      any             `json:"id"`
	Patch   json.RawMessage `json:"$patch"`
	Rewind  json.RawMessage `json:"$rewindTo"`
	Session *string         `json:"sessionId"`
	Project *string         `json:"projectHash"`
	// Messages are a header's, and Set.Messages those of a "$set".
	Messages []json.RawMessage `json:"messages"`
	Set      struct {
		Messages []json.RawMessage `json:"messages"`
	} `json:"$set"`
}

// rowIDs takes the ids of the messages one row holds. A row that changes
// or rewinds others holds none.
func rowIDs(line []byte, ids map[string]bool) {
	var row geminiRow
	// A line that cannot be read holds no message with an id, and a
	// field of the wrong type leaves the rest read.
	_ = json.Unmarshal(line, &row)
	id, _ := row.ID.(string)
	switch {
	case row.Patch != nil || row.Rewind != nil:
	case id != "":
		ids[id] = true
	default:
		listIDs(ids, row.Set.Messages)
		if row.Session != nil && row.Project != nil {
			listIDs(ids, row.Messages)
		}
	}
}

// listIDs takes the ids of listed messages.
func listIDs(ids map[string]bool, listed []json.RawMessage) {
	for _, raw := range listed {
		var one geminiRow
		_ = json.Unmarshal(raw, &one)
		if id, _ := one.ID.(string); id != "" && one.Patch == nil {
			ids[id] = true
		}
	}
}
