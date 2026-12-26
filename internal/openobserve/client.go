package openobserve

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Client sends JSON log records to a local OpenObserve instance.
type Client struct {
	BaseURL    string
	Org        string
	User       string
	Password   string
	HTTPClient *http.Client
}

// NewClientFromEnv loads OpenObserve settings from environment variables,
// falling back to ~/.config/kids-theater/ingest.env for any unset values.
func NewClientFromEnv() *Client {
	fileEnv := readIngestEnvFile()
	get := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		if v := fileEnv[key]; v != "" {
			return v
		}
		return fallback
	}

	return &Client{
		BaseURL:  strings.TrimRight(get("OO_URL", "http://127.0.0.1:5080"), "/"),
		Org:      get("OO_ORG", "default"),
		User:     get("OO_USER", ""),
		Password: get("OO_PASSWORD", ""),
		HTTPClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

// EnvOr reads key from environment, then ingest.env, then fallback.
func EnvOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	if v := readIngestEnvFile()[key]; v != "" {
		return v
	}
	return fallback
}

// Enabled reports whether credentials are configured.
func (c *Client) Enabled() bool {
	return c != nil && c.BaseURL != "" && c.User != "" && c.Password != ""
}

// Push posts a batch of records to the given OpenObserve stream.
func (c *Client) Push(ctx context.Context, stream string, records []map[string]any) error {
	if !c.Enabled() || len(records) == 0 {
		return nil
	}
	buf, err := json.Marshal(records)
	if err != nil {
		return err
	}

	url := fmt.Sprintf("%s/api/%s/%s/_json", c.BaseURL, c.Org, stream)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(c.User, c.Password)

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("posting to OpenObserve at %s: %w", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OpenObserve returned %s: %s", resp.Status, string(body))
	}
	return nil
}

func readIngestEnvFile() map[string]string {
	out := make(map[string]string)
	dir, err := os.UserConfigDir()
	if err != nil {
		return out
	}
	path := filepath.Join(dir, "kids-theater", "ingest.env")
	buf, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range bytes.Split(buf, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		key, val, ok := bytes.Cut(line, []byte("="))
		if !ok {
			continue
		}
		out[string(bytes.TrimSpace(key))] = string(bytes.Trim(bytes.TrimSpace(val), `"`))
	}
	return out
}
