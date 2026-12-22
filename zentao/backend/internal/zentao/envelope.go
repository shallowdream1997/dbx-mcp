package zentao

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Error kinds surfaced to callers. The app package maps them to `kind:` strings.
var (
	ErrLoginRequired = errors.New("login required")
	ErrForbidden     = errors.New("forbidden")
	ErrNotFound      = errors.New("not found")
	ErrConfig        = errors.New("invalid config")
	ErrUpstream      = errors.New("upstream error")
	ErrTimeout       = errors.New("timeout")
)

// Envelope is ZenTao's JSON view wrapper: {status, data, md5}. Data is usually a
// second JSON document encoded as a string.
type Envelope struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
	MD5    string          `json:"md5"`
}

// DecodeEnvelope unwraps the outer envelope and, when `data` is a string,
// decodes the inner document too. Bodies that are not JSON (login redirects,
// error pages) become ErrLoginRequired so callers never parse HTML.
func DecodeEnvelope(body []byte) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%w: empty response", ErrUpstream)
	}
	if trimmed[0] == '<' {
		return nil, ErrLoginRequired
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &probe); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	raw, hasData := probe["data"]
	if !hasData {
		// Endpoints such as user-login.json answer with a flat object.
		return json.RawMessage(trimmed), nil
	}
	var env Envelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	if env.Status != "" && env.Status != "success" {
		return nil, fmt.Errorf("%w: status %s", ErrUpstream, env.Status)
	}
	data := bytes.TrimSpace(raw)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil, fmt.Errorf("%w: empty data", ErrUpstream)
	}
	if data[0] == '"' {
		var encoded string
		if err := json.Unmarshal(data, &encoded); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
		}
		data = []byte(encoded)
	}
	return json.RawMessage(data), nil
}
