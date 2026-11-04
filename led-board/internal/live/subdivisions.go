package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// PlatformsURL is Darwin Browser's platform list for a station. It lives on the stream's host, over HTTP.
func PlatformsURL(base, crs string) (*url.URL, error) {
	target, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	switch target.Scheme {
	case "https", "wss":
		target.Scheme = "https"
	case "http", "ws":
		target.Scheme = "http"
	default:
		return nil, errors.New("live: use an HTTP or WebSocket service URL")
	}
	target.Path = strings.TrimSuffix(target.Path, "/") + "/v1/platforms"
	target.RawPath = ""
	target.Fragment = ""
	target.RawQuery = url.Values{"crs": {strings.ToUpper(crs)}}.Encode()
	return target, nil
}

// FetchSubdivisions reads which of a station's platforms are used whole on some days and in parts on others, as
// platform → parts (Birmingham New Street's 4 → 4A, 4B).
func FetchSubdivisions(ctx context.Context, client *http.Client, base, crs string) (map[string][]string, error) {
	target, err := PlatformsURL(base, crs)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// 404 is a station SMART doesn't describe, which has no subdivided platforms to know of either.
	if resp.StatusCode == http.StatusNotFound {
		return map[string][]string{}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("live: platform list: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Subdivisions map[string][]string `json:"subdivisions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("live: platform list: %w", err)
	}
	if body.Subdivisions == nil {
		return map[string][]string{}, nil
	}
	return body.Subdivisions, nil
}

// ExpandPlatforms widens the platforms a board watches as Darwin Browser's stream filter does: a board for 4A also
// shows trains for the whole of 4, which stand at 4A too, and a board for 4 shows 4A and 4B. A board for 4A never
// shows 4B. An empty list, the whole station, stays empty.
func ExpandPlatforms(platforms []string, subdivisions map[string][]string) []string {
	if len(platforms) == 0 || len(subdivisions) == 0 {
		return platforms
	}
	selected := selectedPlatforms(platforms)
	out := make(map[string]bool, len(selected))
	for platform := range selected {
		out[platform] = true
	}
	for whole, parts := range subdivisions {
		whole = strings.ToUpper(whole)
		for _, part := range parts {
			part = strings.ToUpper(part)
			if selected[whole] {
				out[part] = true
			}
			if selected[part] {
				out[whole] = true
			}
		}
	}
	expanded := make([]string, 0, len(out))
	for platform := range out {
		expanded = append(expanded, platform)
	}
	slices.Sort(expanded)
	return expanded
}
