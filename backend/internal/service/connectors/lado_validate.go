package connectors

// LADO fork: the connector checks of the repository harness split (issue
// #119). A split moves a server of a project's .mcp.json into an AO
// connector of that project. Before the developer approves it, and again
// before LADO creates the connector, the server is checked with the same
// rules Create applies, so a server Create would refuse is never offered.

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ErrLadoConnectorUnsupported means the connector rules refuse the server:
// its transport (such as sse), a remote http:// URL, a key or name they do
// not allow, or a definition the import cannot read.
var ErrLadoConnectorUnsupported = errors.New("the connector rules refuse the server")

// ErrLadoConnectorKeyTaken means another connector, global or of any
// project, holds the server's key.
var ErrLadoConnectorKeyTaken = errors.New("another connector holds the key")

// ErrLadoConnectorNeedsValues means the server names ${VAR} values without a
// default, which only the Connectors screen's import asks for.
var ErrLadoConnectorNeedsValues = errors.New("the server needs values the import asks for")

// LadoServerInput is the connector input of the .mcp.json server name with
// its JSON definition, for projectID, built as the import builds it: the key
// is the server's name made a key, ${VAR:-default} takes its default. A
// server with ${VAR} values without a default returns the input with
// ErrLadoConnectorNeedsValues and the names; one the import cannot read
// returns ErrLadoConnectorUnsupported.
func LadoServerInput(name string, definition json.RawMessage, projectID string) (Input, []string, error) {
	var def sourceDef
	if err := json.Unmarshal(definition, &def); err != nil {
		return Input{}, nil, errors.Errorf("%w: %v", ErrLadoConnectorUnsupported, err)
	}
	in, needs, ok := sourceServer{agent: agentClaude, name: name, projectID: projectID, def: def}.input(nil)
	if !ok {
		return Input{}, nil, errors.Errorf("%w: server %q is neither a stdio command nor an http URL with a valid key", ErrLadoConnectorUnsupported, name)
	}
	if len(needs) > 0 {
		return in, needs, errors.Errorf("%w: %v", ErrLadoConnectorNeedsValues, needs)
	}
	return in, nil, nil
}

// LadoValidate checks in as Create would, under the service's lock, and
// writes nothing. It returns the key the connector would have. A definition
// the rules refuse is ErrLadoConnectorUnsupported, a key another connector
// holds ErrLadoConnectorKeyTaken.
func (s *Service) LadoValidate(_ context.Context, in Input) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return "", err
	}
	rec, err := normalize(in, record{})
	if err != nil {
		return "", errors.Errorf("%w: %v", ErrLadoConnectorUnsupported, err)
	}
	// Create's key check, which no project scopes.
	if slices.ContainsFunc(s.records, func(r record) bool { return r.Key == rec.Key }) {
		return rec.Key, errors.Errorf("%w: %s", ErrLadoConnectorKeyTaken, rec.Key)
	}
	return rec.Key, nil
}
