package integrations

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strconv"

	"github.com/nimbus/backend/internal/models"
)

type sabnzbd struct{}

func init() { Register(sabnzbd{}) }

func (sabnzbd) Kind() string { return "sabnzbd" }

func (sabnzbd) Meta() Meta {
	return Meta{
		Name:        "SABnzbd",
		Icon:        "sabnzbd",
		DefaultPort: 8080,
		AuthTypes:   []string{models.IntegrationAuthAPIKey},
		KPIs: []KPI{
			{Key: "queued", Label: "Queued"},
			{Key: "download", Label: "Down"},
			{Key: "remaining", Label: "Left"},
			{Key: "time_left", Label: "Time left"},
		},
	}
}

type sabnzbdQueue struct {
	// Not noofslots_total, which leaves out jobs that are paused by hand
	Jobs      int    `json:"noofslots"`
	KBPerSec  string `json:"kbpersec"`
	Remaining string `json:"sizeleft"`
	TimeLeft  string `json:"timeleft"`
}

// readSabnzbdQueue asks for the queue. SABnzbd takes its key only as a
// parameter, so it goes in a form.
func readSabnzbdQueue(ctx context.Context, conn *Conn) (*sabnzbdQueue, error) {
	var answer struct {
		Queue *sabnzbdQueue `json:"queue"`
	}
	err := postForm(ctx, conn, "/api", url.Values{
		"mode":   {"queue"},
		"limit":  {"1"}, // the totals cover the whole queue
		"output": {"json"},
		"apikey": {conn.Creds.APIKey},
	}, &answer)
	var status *statusError
	switch {
	case errors.As(err, &status) && bytes.Contains(status.body, []byte("Hostname verification failed")):
		return nil, errors.New("the host name in the URL was refused: add it to host_whitelist in SABnzbd (Config, Special)")
	case errors.As(err, &status) && bytes.Contains(status.body, []byte("External internet access denied")):
		return nil, errors.New("the address of the Nimbus server was refused: add its network to local_ranges in SABnzbd (Config, Special)")
	case err != nil:
		return nil, err
	case answer.Queue == nil:
		return nil, errors.New("/api returned an unexpected response")
	}
	return answer.Queue, nil
}

func (sabnzbd) Test(ctx context.Context, conn *Conn) error {
	_, err := readSabnzbdQueue(ctx, conn)
	return err
}

func (sabnzbd) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	queue, err := readSabnzbdQueue(ctx, conn)
	if err != nil {
		return nil, err
	}
	speed, err := strconv.ParseFloat(queue.KBPerSec, 64)
	if err != nil {
		return nil, errors.New("/api returned an unexpected response")
	}
	kpis := map[string]any{
		"queued":    queue.Jobs,
		"download":  formatRate(int64(speed * 1024)),
		"remaining": clip(queue.Remaining, 12),
	}
	// Without speed SABnzbd says 0:00:00, also for a full queue
	if speed > 0 {
		kpis["time_left"] = clip(queue.TimeLeft, 12)
	}
	return &Payload{KPIs: kpis}, nil
}
