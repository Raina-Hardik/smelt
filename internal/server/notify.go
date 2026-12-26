package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Raina-Hardik/smelt/internal/db"
	"github.com/rs/zerolog/log"
)

// NotifyEnv names the environment variable holding the webhook address. Such
// addresses usually contain a secret, so there is no flag for it.
const NotifyEnv = "SMELT_NOTIFY_URL"

const (
	notifyTimeout  = 10 * time.Second
	notifyAttempts = 3
)

// notifyRetryDelay is a variable so tests need not wait.
var notifyRetryDelay = 5 * time.Second

// Notifier posts a message to a webhook when a program run ends.
type Notifier struct {
	url    string
	format string // ntfy | discord | json
	always bool   // every finished run, not only failures
}

// NewNotifier returns nil when rawURL is empty. Its errors never include the
// address.
func NewNotifier(rawURL, format, on string) (*Notifier, error) {
	n := &Notifier{url: rawURL, format: strings.ToLower(format)}
	switch strings.ToLower(on) {
	case "failure":
	case "always":
		n.always = true
	default:
		return nil, fmt.Errorf("unknown --notify-on %q; valid: failure, always", on)
	}
	switch n.format {
	case "auto", "ntfy", "discord", "json":
	default:
		return nil, fmt.Errorf("unknown --notify-format %q; valid: auto, ntfy, discord, json", format)
	}
	if rawURL == "" {
		return nil, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New(NotifyEnv + " must be an http or https address")
	}
	if n.format == "auto" {
		host := strings.ToLower(u.Hostname())
		switch {
		case host == "discord.com" || host == "discordapp.com":
			n.format = "discord"
		case strings.HasPrefix(host, "ntfy"):
			n.format = "ntfy"
		default:
			n.format = "json"
		}
	}
	return n, nil
}

// wants reports whether r's outcome should be sent. Cancelled runs never are:
// somebody asked for that.
func (n *Notifier) wants(r *db.RunRecord) bool {
	switch r.Status {
	case "failed":
		return true
	case "done":
		return n.always || r.Failed > 0
	}
	return false
}

func (n *Notifier) request(ctx context.Context, r *db.RunRecord) (*http.Request, error) {
	failed := r.Status == "failed" || r.Failed > 0
	name := r.Name
	if name == "" {
		name = "run"
	}
	title := "smelt: " + name + " finished"
	if failed {
		title = "smelt: " + name + " failed"
	}
	text := fmt.Sprintf("%d done, %d failed, %d skipped", r.OK, r.Failed, r.Skipped)
	if r.Message != "" {
		text += "\n" + r.Message
	}

	var body []byte
	contentType := "application/json"
	var err error
	switch n.format {
	case "ntfy":
		body, contentType = []byte(title+"\n"+text), "text/plain; charset=utf-8"
	case "discord":
		body, err = json.Marshal(map[string]any{
			"content":          "**" + title + "**\n" + text,
			"allowed_mentions": map[string]any{"parse": []string{}},
		})
	default:
		body, err = json.Marshal(map[string]any{
			"title": title, "message": text, "run_id": r.RunID, "program_id": r.ProgramID, "program": r.Name,
			"status": r.Status, "ok": r.OK, "failed": r.Failed, "skipped": r.Skipped,
		})
	}
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.url, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid webhook address")
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "smelt")
	if n.format == "ntfy" && failed {
		req.Header.Set("Priority", "high")
		req.Header.Set("Tags", "warning")
	}
	return req, nil
}

func (n *Notifier) send(ctx context.Context, r *db.RunRecord) error {
	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()
	req, err := n.request(ctx, r)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err // the wrapper prints the address
		}
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook answered %s", resp.Status)
	}
	return nil
}

// notifyRun reports a finished run in the background, if its outcome is wanted.
func (s *Server) notifyRun(runID string) {
	if s.Notifier == nil {
		return
	}
	rec, err := s.db.GetRun(runID)
	if err != nil || rec == nil || !s.Notifier.wants(rec) {
		return
	}
	go func() {
		for attempt := 1; ; attempt++ {
			err := s.Notifier.send(context.Background(), rec)
			if err == nil {
				return
			}
			if attempt == notifyAttempts {
				log.Warn().Err(err).Str("run_id", runID).Msg("could not send the run notification")
				return
			}
			time.Sleep(notifyRetryDelay)
		}
	}()
}
