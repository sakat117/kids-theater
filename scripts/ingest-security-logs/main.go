// Command ingest-security-logs pulls device-lock security events from Google
// Cloud Logging (where the web-app's structured stdout lines land) into a
// local OpenObserve stream.
//
// The home PC is switched off regularly, so Cloud Logging is the durable
// source of truth and this command is a best-effort viewer feed: run it
// whenever the machine is up and it back-fills everything since the last
// successful pull. Progress is kept in a state file, so repeated runs only
// fetch new entries; Cloud Logging's nanosecond timestamps make the strict
// watermark boundary safe in practice.
//
// Usage:
//
//	go run ./scripts/ingest-security-logs [--dry-run] [--reset] [--limit N]
//
// Environment:
//
//	OO_URL          OpenObserve base URL           (default http://127.0.0.1:5080)
//	OO_ORG          organisation name              (default "default")
//	OO_STREAM       security stream to write into  (default "kids_security")
//	OO_AUDIT_STREAM audit stream to write into     (default "kids_audit")
//	OO_USER         OpenObserve user email         (required, no default)
//	OO_PASSWORD     OpenObserve password           (required, no default)
//	GCP_PROJECT     GCP project to read logs from  (optional; defaults to the
//	                                                active gcloud project)
//	GCLOUD_BIN      path to the gcloud CLI         (optional)
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const lookbackWhenNoState = 7 * 24 * time.Hour

type config struct {
	url         string
	org         string
	stream      string
	auditStream string
	user        string
	password    string
	project     string
}

func loadConfig() (config, error) {
	applyEnvFile()
	c := config{
		url:         envOr("OO_URL", "http://127.0.0.1:5080"),
		org:         envOr("OO_ORG", "default"),
		stream:      envOr("OO_STREAM", "kids_security"),
		auditStream: envOr("OO_AUDIT_STREAM", "kids_audit"),
		user:        os.Getenv("OO_USER"),
		password:    os.Getenv("OO_PASSWORD"),
		project:     os.Getenv("GCP_PROJECT"),
	}
	return c, nil
}

type state struct {
	LastTimestamp string `json:"last_timestamp"`
}

func statePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kids-theater", "security-ingest-state.json"), nil
}

func readState() (state, error) {
	var s state
	path, err := statePath()
	if err != nil {
		return s, err
	}
	buf, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(buf, &s)
	return s, err
}

func writeState(s state) error {
	path, err := statePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	buf, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0o600)
}

// logEntry mirrors the JSON objects printed by `gcloud logging read --format json`.
type logEntry struct {
	Timestamp   string         `json:"timestamp"`
	InsertID    string         `json:"insertId"`
	Severity    string         `json:"severity"`
	JSONPayload map[string]any `json:"jsonPayload"`
}

func run() error {
	var (
		dryRun = flag.Bool("dry-run", false, "print the records that would be sent without touching OpenObserve")
		reset  = flag.Bool("reset", false, "forget the stored watermark and pull again")
		limit  = flag.Int("limit", 1000, "maximum log entries to read per run")
		since  = flag.String("since", "", "RFC3339 lower bound; overrides the stored watermark")
	)
	flag.Parse()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	if *reset {
		if err := os.Remove(mustStatePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fmt.Println("state cleared")
	}

	start, err := pullStart(*since)
	if err != nil {
		return err
	}

	entries, err := readCloudLogging(cfg, start, *limit)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Printf("no security events since %s\n", start.UTC().Format(time.RFC3339))
		return nil
	}

	records, newest, err := toRecords(entries)
	if err != nil {
		return err
	}

	if *dryRun {
		buf, _ := json.MarshalIndent(records, "", "  ")
		fmt.Printf("%d record(s) since %s:\n%s\n", len(records), start.UTC().Format(time.RFC3339), buf)
		return nil
	}

	if cfg.user == "" || cfg.password == "" {
		return errors.New("OO_USER and OO_PASSWORD must be set (see ~/.config/kids-theater/ingest.env)")
	}

	var securityRecords, auditRecords []map[string]any
	for _, r := range records {
		if r["event"] == "audit" {
			auditRecords = append(auditRecords, r)
		} else {
			securityRecords = append(securityRecords, r)
		}
	}

	if len(securityRecords) > 0 {
		if err := pushToOpenObserve(cfg, cfg.stream, securityRecords); err != nil {
			return err
		}
	}
	if len(auditRecords) > 0 {
		if err := pushToOpenObserve(cfg, cfg.auditStream, auditRecords); err != nil {
			return err
		}
	}

	if err := writeState(state{LastTimestamp: newest.Format(time.RFC3339Nano)}); err != nil {
		return err
	}
	fmt.Printf("ingested %d security record(s) into %s and %d audit record(s) into %s (watermark %s)\n",
		len(securityRecords), cfg.stream, len(auditRecords), cfg.auditStream, newest.UTC().Format(time.RFC3339))
	return nil
}

func mustStatePath() string {
	path, err := statePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "state path:", err)
		os.Exit(1)
	}
	return path
}

// pullStart resolves the lower bound for the log query.
func pullStart(sinceFlag string) (time.Time, error) {
	if sinceFlag != "" {
		return time.Parse(time.RFC3339, sinceFlag)
	}
	s, err := readState()
	if err != nil {
		return time.Time{}, err
	}
	if s.LastTimestamp != "" {
		t, err := time.Parse(time.RFC3339Nano, s.LastTimestamp)
		if err == nil {
			return t, nil
		}
	}
	return time.Now().Add(-lookbackWhenNoState), nil
}

func readCloudLogging(cfg config, start time.Time, limit int) ([]logEntry, error) {
	gcloud := envOr("GCLOUD_BIN", "gcloud")
	if _, err := exec.LookPath(gcloud); err != nil {
		return nil, fmt.Errorf("gcloud CLI not found (%w); set GCLOUD_BIN", err)
	}

	filter := fmt.Sprintf(
		`resource.type="cloud_run_revision" AND (jsonPayload.event="security" OR jsonPayload.event="audit") AND timestamp>"%s"`,
		start.UTC().Format(time.RFC3339Nano))
	args := []string{"logging", "read", filter,
		"--limit", fmt.Sprint(limit), "--format", "json", "--order", "asc"}
	if cfg.project != "" {
		args = append(args, "--project", cfg.project)
	}

	cmd := exec.Command(gcloud, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	buf, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("gcloud logging read failed: %v: %s", err, stderr.String())
	}

	var entries []logEntry
	if err := json.Unmarshal(buf, &entries); err != nil {
		return nil, fmt.Errorf("parsing gcloud output: %w", err)
	}
	return entries, nil
}

// toRecords converts log entries into OpenObserve documents, flattening the
// jsonPayload so the security fields are directly queryable.
func toRecords(entries []logEntry) ([]map[string]any, time.Time, error) {
	records := make([]map[string]any, 0, len(entries))
	var newest time.Time
	for _, e := range entries {
		ts, err := time.Parse(time.RFC3339Nano, e.Timestamp)
		if err != nil {
			fmt.Fprintf(os.Stderr, "skipping entry with unparsable timestamp %q\n", e.Timestamp)
			continue
		}
		rec := map[string]any{
			"@timestamp": ts.UnixMilli(),
			"_id":        e.InsertID,
			"severity":   e.Severity,
		}
		for k, v := range e.JSONPayload {
			rec[k] = v
		}
		records = append(records, rec)
		if ts.After(newest) {
			newest = ts
		}
	}
	return records, newest, nil
}

func pushToOpenObserve(cfg config, stream string, records []map[string]any) error {
	buf, err := json.Marshal(records)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/api/%s/%s/_json", cfg.url, cfg.org, stream)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(cfg.user, cfg.password)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("posting to OpenObserve at %s: %w (is the container running?)", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OpenObserve returned %s: %s", resp.Status, string(body))
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// applyEnvFile loads KEY=VALUE lines from ~/.config/kids-theater/ingest.env
// so the credentials live outside the repository and the command works from
// a bare cron/onlogin shell. Real environment variables win.
func applyEnvFile() {
	path, err := statePath()
	if err != nil {
		return
	}
	path = filepath.Join(filepath.Dir(path), "ingest.env")
	buf, err := os.ReadFile(path)
	if err != nil {
		return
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
		k := string(key)
		if os.Getenv(k) == "" {
			os.Setenv(k, string(bytes.Trim(val, `"`)))
		}
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
