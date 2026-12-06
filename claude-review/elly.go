package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// annotationSource is this tool's name in elly's annotations.
const annotationSource = "claude-review"

// Elly talks to the local elly: its PR list, and annotations written with
// the bearer token it rotates on every start.
type Elly struct {
	Base      string
	TokenFile string
	HTTP      *http.Client
}

func (e Elly) client() *http.Client {
	if e.HTTP != nil {
		return e.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// PRs is elly's PR list, every row whatever its score.
func (e Elly) PRs() ([]EllyPR, error) {
	resp, err := e.client().Get(e.Base + "/api/v0/prs")
	if err != nil {
		return nil, fmt.Errorf("elly: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("elly: GET /api/v0/prs: %s", resp.Status)
	}
	var prs []EllyPR
	if err := json.NewDecoder(resp.Body).Decode(&prs); err != nil {
		return nil, fmt.Errorf("elly: %w", err)
	}
	return prs, nil
}

// annotationURL names the PR by its URL in standard, padded base64. elly
// decodes that and the URL-safe alphabet both (decodePrId in its
// internal/server/server.go). A ParseTarget URL is GitHub's name characters
// only, whose standard encoding never holds "/" or "+", so it stays one
// path segment.
func (e Elly) annotationURL(prURL, source string) string {
	return e.Base + "/api/v0/prs/" + base64.StdEncoding.EncodeToString([]byte(prURL)) + "/annotations/" + source
}

func (e Elly) send(method, url string, body []byte) error {
	tok, err := os.ReadFile(e.TokenFile) //nolint:gosec // the path is elly's token file, from config
	if err != nil {
		return fmt.Errorf("elly token: %w", err)
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tok)))
	if body != nil {
		// elly takes a write with a body only as JSON, or with a bearer
		// token; this one has both.
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.client().Do(req)
	if err != nil {
		return fmt.Errorf("elly: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		// The body is dropped: an elly that echoes a refused link would put
		// its live Approve token into logs and notifications.
		return ellyRefused{Method: method, URL: url, Status: resp.StatusCode, Text: resp.Status}
	}
	return nil
}

// ellyRefused is elly answering a write with anything but 204: 400 when it
// refuses the row, 5xx when it failed. elly keeps a row for a PR it does
// not list yet and shows it once a poll lists the PR.
type ellyRefused struct {
	Method, URL, Text string
	Status            int
}

func (e ellyRefused) Error() string { return fmt.Sprintf("elly: %s %s: %s", e.Method, e.URL, e.Text) }

// refusedWith is the status elly refused a write with, 0 for any other
// error (one that never reached it).
func refusedWith(err error) int {
	var r ellyRefused
	if errors.As(err, &r) {
		return r.Status
	}
	return 0
}

// Put writes pr's annotation, expiring at expires.
func (e Elly) Put(prURL string, a Annotation, expires time.Time) error {
	return e.PutSource(annotationSource, prURL, a, expires)
}

// PutSource writes pr's annotation under another source than this tool's.
// The note goes out cut to what elly accepts: a longer one is refused with
// a 400 and the row keeps its old state. handover goes out only when set:
// elly reads it left out as false, and refuses it true outside handled and
// running.
func (e Elly) PutSource(source, prURL string, a Annotation, expires time.Time) error {
	links := a.Links
	if links == nil {
		links = []Link{}
	}
	fields := map[string]any{"state": a.State, "note": capRunes(a.Note, ellyMaxNote), "links": links, "expiresAt": expires.UTC().Format(time.RFC3339)}
	if a.Handover {
		fields["handover"] = true
	}
	if a.StateKey != "" && e.graphTaken() {
		fields["stateKey"] = a.StateKey
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return e.send(http.MethodPut, e.annotationURL(prURL, source), body)
}

func (e Elly) Delete(prURL string) error {
	return e.send(http.MethodDelete, e.annotationURL(prURL, annotationSource), nil)
}

// Username is the GitHub login elly polls as, empty when it has no token.
func (e Elly) Username() (string, error) {
	resp, err := e.client().Get(e.Base + "/api/v0/config/status")
	if err != nil {
		return "", fmt.Errorf("elly: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("elly: GET /api/v0/config/status: %s", resp.Status)
	}
	var status struct {
		Username string `json:"username"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return "", fmt.Errorf("elly: %w", err)
	}
	return status.Username, nil
}
