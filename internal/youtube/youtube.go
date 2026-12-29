// Package youtube provides utility functions for YouTube video ID extraction
// and title fetching using official YouTube endpoints (Data API v3 and oEmbed).
package youtube

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var (
	dataAPIBaseURL = "https://www.googleapis.com/youtube/v3/videos"
	oEmbedBaseURL  = "https://www.youtube.com/oembed"
	httpClient     = &http.Client{Timeout: 5 * time.Second}
)

// isValidID reports whether s is a valid 11-character YouTube video ID.
func isValidID(s string) bool {
	if len(s) != 11 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ExtractID extracts an 11-character YouTube video ID from various URL formats
// (watch, short link, embed, shorts) or returns the input unchanged if it is
// already a valid 11-character ID. Returns empty string if no valid ID is found.
func ExtractID(input string) string {
	input = strings.TrimSpace(input)
	if isValidID(input) {
		return input
	}

	for _, marker := range []string{"v=", "youtu.be/", "embed/", "shorts/"} {
		if idx := strings.Index(input, marker); idx != -1 {
			rest := input[idx+len(marker):]
			if len(rest) >= 11 && isValidID(rest[:11]) {
				// Ensure the 12th character (if any) is a URL delimiter, not part of a longer token.
				if len(rest) == 11 || strings.ContainsRune("&?/#", rune(rest[11])) {
					return rest[:11]
				}
			}
		}
	}
	return ""
}

// FetchTitle returns the title of a YouTube video. When YOUTUBE_API_KEY is set
// it uses the YouTube Data API v3; otherwise (or on API failure) it falls back
// to YouTube's official public oEmbed endpoint. Returns empty string if the
// title cannot be fetched.
func FetchTitle(videoID string) string {
	if !isValidID(videoID) {
		return ""
	}
	if apiKey := strings.TrimSpace(os.Getenv("YOUTUBE_API_KEY")); apiKey != "" {
		if title := fetchTitleAPI(apiKey, videoID); title != "" {
			return title
		}
	}
	return fetchTitleOEmbed(videoID)
}

// fetchTitleAPI fetches the video title via the YouTube Data API v3 videos endpoint.
func fetchTitleAPI(apiKey, videoID string) string {
	endpoint := fmt.Sprintf(
		"%s?part=snippet&id=%s&key=%s",
		dataAPIBaseURL,
		url.QueryEscape(videoID),
		url.QueryEscape(apiKey),
	)
	resp, err := httpClient.Get(endpoint)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}

	var payload struct {
		Items []struct {
			Snippet struct {
				Title string `json:"title"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return ""
	}
	if len(payload.Items) == 0 {
		return ""
	}
	return strings.TrimSpace(payload.Items[0].Snippet.Title)
}

// fetchTitleOEmbed fetches the video title via YouTube's official oEmbed JSON endpoint.
func fetchTitleOEmbed(videoID string) string {
	watchURL := fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
	endpoint := fmt.Sprintf("%s?url=%s&format=json", oEmbedBaseURL, url.QueryEscape(watchURL))
	resp, err := httpClient.Get(endpoint)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}

	var payload struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return ""
	}
	return strings.TrimSpace(payload.Title)
}
