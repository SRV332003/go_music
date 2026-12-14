package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// suggestURL is the query-completion endpoint behind YouTube's search box
// (ds=yt). client=firefox makes it answer plain JSON:
//
//	["query", ["suggestion 1", "suggestion 2", ...], ...]
//
// It is not a documented API, so a change on Google's side shows up as an
// error here and the player just shows no suggestions.
var suggestURL = "https://suggestqueries.google.com/complete/search?client=firefox&ds=yt&oe=utf-8&q="

var suggestClient = &http.Client{Timeout: 4 * time.Second}

// Suggest returns YouTube's search suggestions for what is typed (at most
// n). Unlike FetchSearch it needs no yt-dlp: it is one small HTTP request,
// fast enough to run while the user types.
func Suggest(ctx context.Context, q string, n int) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, suggestURL+url.QueryEscape(q), nil)
	if err != nil {
		return nil, err
	}
	resp, err := suggestClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ErrCanceled
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("suggestions: HTTP %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	return parseSuggest(body, q, n)
}

// parseSuggest reads the endpoint's answer, dropping empty suggestions,
// repeats and the query itself.
func parseSuggest(body []byte, q string, n int) ([]string, error) {
	var parts []json.RawMessage
	if err := json.Unmarshal(body, &parts); err != nil || len(parts) < 2 {
		return nil, errors.New("suggestions: unexpected answer")
	}
	var all []string
	if err := json.Unmarshal(parts[1], &all); err != nil {
		return nil, errors.New("suggestions: unexpected answer")
	}
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(q)): true}
	var out []string
	for _, s := range all {
		s = strings.TrimSpace(s)
		k := strings.ToLower(s)
		if s == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
		if len(out) == n {
			break
		}
	}
	return out, nil
}
