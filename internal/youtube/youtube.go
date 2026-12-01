// Package youtube provides utility functions for YouTube video ID extraction
// and title fetching. This is the single source of truth for YouTube-related
// operations in the codebase.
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

// ExtractID extracts an 11-character YouTube video ID from various URL formats
// (watch, short link, embed) or returns the input unchanged if it's already a
// valid 11-character ID. Returns empty string if no valid ID can be found.
func ExtractID(input string) string {
	input = strings.TrimSpace(input)
	if len(input) == 11 {
		return input
	}
	// Normal watch URLs
	if idx := strings.Index(input, "v="); idx != -1 {
		id := input[idx+2:]
		if len(id) >= 11 {
			return id[:11]
		}
	}
	// Short URLs (youtu.be/xxx)
	if idx := strings.Index(input, "youtu.be/"); idx != -1 {
		id := input[idx+9:]
		if len(id) >= 11 {
			return id[:11]
		}
	}
	// Embed URLs (youtube.com/embed/xxx)
	if idx := strings.Index(input, "embed/"); idx != -1 {
		id := input[idx+6:]
		if len(id) >= 11 {
			return id[:11]
		}
	}
	return ""
}

// FetchTitle returns the title of a YouTube video. When YOUTUBE_API_KEY is set
// it uses the YouTube Data API v3; otherwise (or on API failure) it falls back
// to scraping the watch page. Returns empty string if the title cannot be fetched.
func FetchTitle(videoID string) string {
	if apiKey := strings.TrimSpace(os.Getenv("YOUTUBE_API_KEY")); apiKey != "" {
		if title := fetchTitleAPI(apiKey, videoID); title != "" {
			return title
		}
	}
	return fetchTitleScrape(videoID)
}

// fetchTitleAPI fetches the video title via the YouTube Data API v3 videos endpoint.
func fetchTitleAPI(apiKey, videoID string) string {
	client := &http.Client{Timeout: 5 * time.Second}
	endpoint := fmt.Sprintf(
		"https://www.googleapis.com/youtube/v3/videos?part=snippet&id=%s&key=%s",
		url.QueryEscape(videoID), url.QueryEscape(apiKey),
	)
	resp, err := client.Get(endpoint)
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

// fetchTitleScrape scrapes the video title from YouTube's watch page by parsing
// the <title> tag. Returns empty string if the page cannot be fetched or parsed.
func fetchTitleScrape(videoID string) string {
	client := &http.Client{Timeout: 5 * time.Second}
	watchURL := fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
	req, err := http.NewRequest("GET", watchURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024)) // Read first 128KB
	if err != nil {
		return ""
	}
	body := string(bodyBytes)

	titleStart := strings.Index(body, "<title>")
	if titleStart == -1 {
		return ""
	}
	titleEnd := strings.Index(body, "</title>")
	if titleEnd == -1 || titleEnd <= titleStart {
		return ""
	}
	rawTitle := body[titleStart+7 : titleEnd]
	rawTitle = strings.TrimSuffix(rawTitle, " - YouTube")
	return strings.TrimSpace(rawTitle)
}
