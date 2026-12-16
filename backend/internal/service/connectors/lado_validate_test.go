package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLadoServerInput(t *testing.T) {
	cases := []struct {
		name, def string
		want      error
		key       string
		transport Transport
	}{
		{"Docs Server", `{"command":"npx","args":["-y","docs-mcp"]}`, nil, "docs-server", TransportStdio},
		{"remote", `{"type":"http","url":"https://mcp.example.com/mcp"}`, nil, "remote", TransportHTTP},
		{"defaulted", `{"command":"run","env":{"MODE":"${MODE:-dev}"}}`, nil, "defaulted", TransportStdio},
		{"sse", `{"type":"sse","url":"https://mcp.example.com/sse"}`, ErrLadoConnectorUnsupported, "", ""},
		{"empty", `{}`, ErrLadoConnectorUnsupported, "", ""},
		{"ao", `{"command":"x"}`, ErrLadoConnectorUnsupported, "", ""},
		{"broken", `[1]`, ErrLadoConnectorUnsupported, "", ""},
		{"needs", `{"command":"run","env":{"TOKEN":"${TOKEN}"}}`, ErrLadoConnectorNeedsValues, "needs", TransportStdio},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in, needs, err := LadoServerInput(c.name, json.RawMessage(c.def), "proj")
			if !errors.Is(err, c.want) || (c.want == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if c.key != "" && (in.Key != c.key || in.Transport != c.transport || in.ProjectID != "proj") {
				t.Fatalf("input = %+v", in)
			}
			if errors.Is(c.want, ErrLadoConnectorNeedsValues) && (len(needs) != 1 || needs[0] != "TOKEN") {
				t.Fatalf("needs = %v", needs)
			}
		})
	}
	in, _, err := LadoServerInput("defaulted", json.RawMessage(`{"command":"run","env":{"MODE":"${MODE:-dev}"}}`), "")
	if err != nil || in.Env["MODE"] != "dev" {
		t.Fatalf("default value: %+v %v", in, err)
	}
}

func TestLadoValidateChecksWithoutWriting(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := New(dir, "")
	if _, err := s.Create(ctx, Input{Key: "taken", Name: "taken", Transport: TransportStdio, Command: "x"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}

	key, err := s.LadoValidate(ctx, Input{Name: "Free One", Transport: TransportStdio, Command: "x", ProjectID: "p"})
	if err != nil || key != "free-one" {
		t.Fatalf("free: %q %v", key, err)
	}
	// The key is taken whatever project holds it.
	if _, err := s.LadoValidate(ctx, Input{Name: "taken", Transport: TransportStdio, Command: "x", ProjectID: "other"}); !errors.Is(err, ErrLadoConnectorKeyTaken) {
		t.Fatalf("taken: %v", err)
	}
	if _, err := s.LadoValidate(ctx, Input{Name: "remote", Transport: TransportHTTP, URL: "http://example.com/mcp"}); !errors.Is(err, ErrLadoConnectorUnsupported) {
		t.Fatalf("remote http: %v", err)
	}
	if _, err := s.LadoValidate(ctx, Input{Name: "local", Transport: TransportHTTP, URL: "http://127.0.0.1:9000/mcp"}); err != nil {
		t.Fatalf("loopback http: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil || string(after) != string(before) {
		t.Fatalf("LadoValidate wrote the file: %v", err)
	}
}
