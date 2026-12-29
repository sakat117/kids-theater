package youtube

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExtractID(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"raw valid ID", "jNQXAC9IVRw", "jNQXAC9IVRw"},
		{"watch URL", "https://www.youtube.com/watch?v=jNQXAC9IVRw", "jNQXAC9IVRw"},
		{"watch URL with params", "https://www.youtube.com/watch?v=jNQXAC9IVRw&t=10s", "jNQXAC9IVRw"},
		{"short URL", "https://youtu.be/jNQXAC9IVRw?si=abc", "jNQXAC9IVRw"},
		{"embed URL", "https://www.youtube-nocookie.com/embed/jNQXAC9IVRw?rel=0", "jNQXAC9IVRw"},
		{"shorts URL", "https://www.youtube.com/shorts/jNQXAC9IVRw", "jNQXAC9IVRw"},
		{"invalid 11 chars with spaces", "hello world", ""},
		{"too short", "abc", ""},
		{"longer token after v=", "https://www.youtube.com/watch?v=jNQXAC9IVRwEXTRA", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractID(tc.input); got != tc.want {
				t.Errorf("ExtractID(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestFetchTitle_OEmbedFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"title":"Me at the zoo","author_name":"jawed"}`))
	}))
	defer srv.Close()

	origOEmbed := oEmbedBaseURL
	oEmbedBaseURL = srv.URL
	t.Cleanup(func() { oEmbedBaseURL = origOEmbed })

	t.Setenv("YOUTUBE_API_KEY", "")

	got := FetchTitle("jNQXAC9IVRw")
	if got != "Me at the zoo" {
		t.Fatalf("FetchTitle() = %q, want %q", got, "Me at the zoo")
	}
}

func TestFetchTitle_DataAPIPreferredAndFallsBack(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") == "bad-key" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"snippet":{"title":"From Data API"}}]}`))
	}))
	defer apiSrv.Close()

	oembedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"title":"From oEmbed"}`))
	}))
	defer oembedSrv.Close()

	origAPI, origOEmbed := dataAPIBaseURL, oEmbedBaseURL
	dataAPIBaseURL, oEmbedBaseURL = apiSrv.URL, oembedSrv.URL
	t.Cleanup(func() {
		dataAPIBaseURL = origAPI
		oEmbedBaseURL = origOEmbed
	})

	t.Setenv("YOUTUBE_API_KEY", "good-key")
	if got := FetchTitle("jNQXAC9IVRw"); got != "From Data API" {
		t.Fatalf("with valid key: got %q, want %q", got, "From Data API")
	}

	t.Setenv("YOUTUBE_API_KEY", "bad-key")
	if got := FetchTitle("jNQXAC9IVRw"); got != "From oEmbed" {
		t.Fatalf("on Data API failure: got %q, want %q", got, "From oEmbed")
	}
}
