// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/store"
	"go.uber.org/mock/gomock"
)

// rawIdentify posts one body to the identify operation and gives its status
// and refusal.
func rawIdentify(t *testing.T, dir, body string) (int, string) {
	t.Helper()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", filepath.Join(dir, "karl.sock"))
	}
	transport := &http.Transport{DialContext: dial,
		DisableKeepAlives: true}
	client := &http.Client{Transport: transport}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		"http://karl/identify", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var reply struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, reply.Reason
}

// TestIdentifyReturnsKarlIdentities returns every session an id can mean.
//
//	tests: Client.Identify, Server.identify
//	behaviour: the typed socket operation returns Karl's identities
//	added: 2026-12-29
func TestIdentifyReturnsKarlIdentities(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	one := store.Identity{Key: "opencode:key",
		Platform: "opencode", Native: "ses_123"}
	two := store.Identity{Key: "codex:key",
		Platform: "codex", Native: "native"}
	r.karl.EXPECT().Identify(gomock.Any(), "ses_123").
		Return([]store.Identity{one}, nil)
	r.karl.EXPECT().Identify(gomock.Any(), "missing").Return(nil, nil)
	r.karl.EXPECT().Identify(gomock.Any(), "twice").
		Return([]store.Identity{one, two}, nil)
	r.start()
	r.rest()
	got, err := r.client.Identify(t.Context(), "ses_123")
	if err != nil || !slices.Equal(got, []store.Identity{one}) {
		t.Errorf("one: %#v, %v", got, err)
	}
	got, err = r.client.Identify(t.Context(), "missing")
	if err != nil || len(got) != 0 {
		t.Errorf("missing: %#v, %v", got, err)
	}
	got, err = r.client.Identify(t.Context(), "twice")
	if err != nil || !slices.Equal(got, []store.Identity{one, two}) {
		t.Errorf("twice: %#v, %v", got, err)
	}
}

// TestIdentifyRefusals reports socket and request failures.
//
//	tests: Client.Identify, Server.identify
//	behaviour: the operation reports loading, database, lookup and input errors
//	anti-test of: TestIdentifyReturnsKarlIdentities
//	added: 2026-12-29
func TestIdentifyRefusals(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start()
	r.rest()
	r.down = errMade
	if _, err := r.client.Identify(t.Context(), "ses_123"); err == nil ||
		!strings.Contains(err.Error(), "start Postgres") {
		t.Errorf("database down: %v", err)
	}
	r.down = nil
	r.karl.EXPECT().Identify(gomock.Any(), "bad").Return(nil, errMade)
	if _, err := r.client.Identify(t.Context(), "bad"); err == nil ||
		!strings.Contains(err.Error(), "made up failure") {
		t.Errorf("lookup failed: %v", err)
	}
	if code, reason := rawIdentify(t, r.dir, `{`); code !=
		http.StatusBadRequest || !strings.Contains(reason, "not JSON") {
		t.Errorf("bad JSON: %d %q", code, reason)
	}
	if code, reason := rawIdentify(t, r.dir, `[]`); code !=
		http.StatusBadRequest || !strings.Contains(reason, "identify") {
		t.Errorf("wrong shape: %d %q", code, reason)
	}
	big := `"` + strings.Repeat("a", serve.MaxRequest) + `"`
	if code, reason := rawIdentify(t, r.dir, big); code !=
		http.StatusRequestEntityTooLarge ||
		!strings.Contains(reason, "65536") {
		t.Errorf("too large: %d %q", code, reason)
	}
	absent := serve.NewClient(folder(t))
	if _, err := absent.Identify(t.Context(), "x"); !errors.Is(err, serve.ErrNotRunning) {
		t.Errorf("not running: %v", err)
	}
	dir := folder(t)
	config, _ := configured(t, dir)
	making := make(chan struct{})
	s := serve.NewForTest(config, func(ctx context.Context) (
		serve.Parts, error) {
		close(making)
		<-ctx.Done()
		return serve.Parts{}, ctx.Err()
	})
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-making
	if _, err := serve.NewClient(dir).Identify(t.Context(), "x"); err == nil || !strings.Contains(err.Error(), "loading") {
		t.Errorf("loading: %v", err)
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}
