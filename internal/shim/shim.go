// Package shim is what a harness starts to reach karl: an MCP server on its
// standard input and output, with the one tool.
//
// It holds nothing. Each call passes the request's bytes to the karl serving
// and gives back its text. So it starts at once, whether or not karl runs,
// and says in one line when it does not.
package shim

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/tool"
)

//go:generate -command mock go tool mockgen -package shimmock
//go:generate mock -destination shimmock/shim.go . Asker

// Asker puts a request to karl, as serve.Client does.
type Asker interface {
	Ask(ctx context.Context, request []byte) (serve.Reply, error)
	Received(ctx context.Context, receipt string) error
}

// Dial makes an Asker that says which harness asks.
type Dial func(harness string) Asker

// Absent is what is said when no karl answers.
const Absent = "karl is not running, so nothing can be recalled. " +
	"run `karl start`, then ask again"

// Run serves MCP on in and out until in ends. Nothing else is written to
// out. The tool is declared as it is, one that only reads and stays on this
// machine: a harness told nothing has to suppose the worst of each call.
// What it moves is only a reader's place in its own mail.
func Run(
	ctx context.Context, in io.Reader, out io.Writer,
	version string, dial Dial,
) error {
	server := mcp.NewServer(
		&mcp.Implementation{Name: "karl", Version: version}, nil)
	closed, way := false, &handing{out: out}
	server.AddTool(&mcp.Tool{Name: "karl", Description: tool.Description,
		Annotations: &mcp.ToolAnnotations{Title: "karl",
			ReadOnlyHint: true, OpenWorldHint: &closed},
		InputSchema: json.RawMessage(tool.Schema)},
		func(ctx context.Context, asked *mcp.CallToolRequest) (
			*mcp.CallToolResult, error) {
			return dial.call(ctx, asked, way)
		})
	return server.Run(ctx, &mcp.IOTransport{
		Reader: io.NopCloser(in), Writer: way})
}

// call passes one call of the tool to karl.
func (d Dial) call(
	ctx context.Context, asked *mcp.CallToolRequest, way *handing,
) (*mcp.CallToolResult, error) {
	request := []byte(asked.Params.Arguments)
	if len(request) == 0 {
		request = []byte("{}")
	}
	karl := d(client(asked.Session))
	reply, err := karl.Ask(ctx, request)
	switch {
	case errors.Is(err, serve.ErrNotRunning):
		return said(Absent, true), nil
	case err != nil:
		return said("karl could not be asked: "+err.Error(), true), nil
	case reply.Reason != "":
		return said(reply.Reason, true), nil
	}
	if reply.Receipt != "" {
		way.expect(reply.Answer, func(ctx context.Context) {
			// What karl is not told of, it gives again.
			_ = karl.Received(ctx, reply.Receipt)
		})
	}
	return said(reply.Answer, false), nil
}

// client is the name the harness gave when it began.
func client(session *mcp.ServerSession) string {
	if began := session.InitializeParams(); began != nil &&
		began.ClientInfo != nil {
		return began.ClientInfo.Name
	}
	return ""
}

// said is a result of one text, which failed or not.
func said(text string, failed bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: failed,
		Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}
