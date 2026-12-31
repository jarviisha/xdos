package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Cube runs queries against the semantic layer on a person's behalf, with
// that person's own token. Scope is enforced there and nowhere here: the
// assistant holds nothing a query could be widened with.
type Cube struct {
	BaseURL string
	HTTP    *http.Client
}

// Query is the shape the semantic layer takes. It is passed through as the
// model wrote it, with the row limit checked, so that a query the assistant
// ran can be shown to the person and run again by the interface unchanged.
type Query map[string]json.RawMessage

// Result is what one query answered.
type Result struct {
	Rows []map[string]any `json:"rows"`
}

// QueryError is a query the semantic layer refused — an unknown member, a
// snapshot cube summed across snapshots, a join that does not exist. It is
// the model's to fix, so it is reported as a value rather than a failure.
type QueryError struct {
	Message string
}

func (e *QueryError) Error() string { return "query refused: " + e.Message }

const (
	// continueWait is how the semantic layer says a query is still running:
	// it answers at once, and the client asks again.
	continueWait = "Continue wait"
	waitInterval = 500 * time.Millisecond
	maxWaits     = 40

	// maxQueryResponse bounds one answer. Rows are capped by the query's
	// limit, so a legitimate answer is well under this.
	maxQueryResponse = 8 << 20
)

// Load runs one query and waits for its rows.
func (c *Cube) Load(ctx context.Context, token string, q Query) (*Result, error) {
	body, err := json.Marshal(map[string]any{"query": q})
	if err != nil {
		return nil, err
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	url := strings.TrimSuffix(c.BaseURL, "/") + "/cubejs-api/v1/load"

	for attempt := 0; attempt < maxWaits; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", token)
		res, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("query api: %w", err)
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, maxQueryResponse))
		res.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("query api: read: %w", err)
		}

		var answer struct {
			Error string           `json:"error"`
			Data  []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(raw, &answer); err != nil {
			return nil, fmt.Errorf("query api: %d: %s", res.StatusCode, excerpt(raw))
		}
		switch {
		case answer.Error == continueWait:
			select {
			case <-time.After(waitInterval):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			continue
		case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
			// The token was minted a moment ago by the same service; a
			// refusal is a configuration fault, not something the model
			// can rephrase around.
			return nil, fmt.Errorf("query api refused the token: %d %s", res.StatusCode, answer.Error)
		case answer.Error != "":
			return nil, &QueryError{Message: answer.Error}
		case res.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("query api: %d: %s", res.StatusCode, excerpt(raw))
		}
		if answer.Data == nil {
			answer.Data = []map[string]any{}
		}
		return &Result{Rows: answer.Data}, nil
	}
	return nil, errors.New("query api: the query did not finish")
}

// Meta is the semantic layer's description of itself, in the part the
// assistant is told about.
type Meta struct {
	Cubes []MetaCube `json:"cubes"`
}

// MetaCube is one cube with its members.
type MetaCube struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Measures    []MetaMember `json:"measures"`
	Dimensions  []MetaMember `json:"dimensions"`
	Joins       []MetaJoin   `json:"joins"`
}

// MetaJoin names a cube this one joins. Only the extended form of the meta
// carries joins, which is why it is the one asked for.
type MetaJoin struct {
	Name string `json:"name"`
}

// MetaMember is one measure or dimension.
type MetaMember struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Public      *bool  `json:"public"`
}

// LoadMeta reads the model the semantic layer serves.
func (c *Cube) LoadMeta(ctx context.Context, token string) (*Meta, error) {
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(c.BaseURL, "/")+"/cubejs-api/v1/meta?extended=true", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", token)
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("query api: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxQueryResponse))
	if err != nil {
		return nil, fmt.Errorf("query api: read: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("query api: meta: %d: %s", res.StatusCode, excerpt(raw))
	}
	var meta Meta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("query api: meta: decode: %w", err)
	}
	if len(meta.Cubes) == 0 {
		return nil, errors.New("query api: meta lists no cubes")
	}
	return &meta, nil
}
