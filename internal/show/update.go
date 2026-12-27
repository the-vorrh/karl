package show

import (
	"fmt"
	"io"
	"strings"

	"github.com/the-vorrh/karl/serve"
)

// Came writes what a look brought in, and what is wrong.
func Came(w io.Writer, came serve.Came) error {
	var b strings.Builder
	switch {
	case came.Sessions == 0:
		line(&b, "came", "nothing new")
	default:
		line(&b, "came", fmt.Sprintf("%d sources, %d new events",
			came.Sessions, came.Events))
	}
	for _, t := range came.Trouble {
		line(&b, "trouble", t)
	}
	failures(&b, came.Failed)
	_, err := io.WriteString(w, b.String())
	return err
}
