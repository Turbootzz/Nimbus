package widgets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/nimbus/backend/internal/integrations"
)

// Personal fork (docs/PERSONAL.md): economic series from FRED with a
// sparkline, read through a FRED integration, which keeps the API key.

const (
	fredMaxSeries     = 4
	fredDefaultPoints = 90
	fredMinPoints     = 10
	fredMaxPoints     = 365
	// FRED updates daily at most
	fredMinRefreshSeconds = 900
)

var fredSeriesID = regexp.MustCompile(`^[A-Z0-9_]{1,40}$`)

type fredSeriesConfig struct {
	ID string `json:"id"`
	// Label is shown instead of the ID
	Label string `json:"label"`
}

type fredConfig struct {
	Series []fredSeriesConfig `json:"series"`
	// Points is how many observations the sparkline covers
	Points int `json:"points"`
}

// fredSeriesPayload is one series as the browser gets it. Points run from
// old to new.
type fredSeriesPayload struct {
	ID       string    `json:"id"`
	Label    string    `json:"label"`
	Value    *float64  `json:"value"`
	Previous *float64  `json:"previous"`
	Date     string    `json:"date"`
	Points   []float64 `json:"points"`
	Error    string    `json:"error,omitempty"`
}

type fredPayload struct {
	Series []fredSeriesPayload `json:"series"`
}

type fredWidget struct{}

func init() { Register(fredWidget{}) }

func (fredWidget) Type() string { return "fred" }

func (fredWidget) Meta() Meta {
	return Meta{
		Name:                  "FRED series",
		Category:              CategoryInfo,
		DefaultSize:           "2x1",
		AllowedSizes:          allSizes,
		IntegrationKinds:      []string{"fred"},
		MinRefreshSeconds:     fredMinRefreshSeconds,
		DefaultRefreshSeconds: 3600,
	}
}

func (fredWidget) Validate(config json.RawMessage) (json.RawMessage, error) {
	cfg, err := decodeConfig[fredConfig](config)
	if err != nil {
		return nil, err
	}
	if len(cfg.Series) == 0 {
		return nil, errors.New("add at least one series")
	}
	if len(cfg.Series) > fredMaxSeries {
		return nil, fmt.Errorf("a widget shows %d series at most", fredMaxSeries)
	}
	seen := map[string]bool{}
	for i := range cfg.Series {
		series := &cfg.Series[i]
		series.ID = strings.ToUpper(strings.TrimSpace(series.ID))
		series.Label = strings.TrimSpace(series.Label)
		if !fredSeriesID.MatchString(series.ID) {
			return nil, fmt.Errorf("series %d needs a FRED series ID such as DGS10", i+1)
		}
		if seen[series.ID] {
			return nil, fmt.Errorf("series %s is listed twice", series.ID)
		}
		seen[series.ID] = true
		if utf8.RuneCountInString(series.Label) > 30 {
			return nil, errors.New("a label must be 30 characters or less")
		}
	}
	if cfg.Points == 0 {
		cfg.Points = fredDefaultPoints
	}
	if cfg.Points < fredMinPoints || cfg.Points > fredMaxPoints {
		return nil, fmt.Errorf("the sparkline covers %d to %d observations", fredMinPoints, fredMaxPoints)
	}
	return encodeConfig(cfg)
}

func (fredWidget) Fetch(ctx context.Context, req *FetchRequest) (any, error) {
	if req.Integration == nil {
		return nil, errors.New("this widget has no FRED integration")
	}
	cfg, err := decodeConfig[fredConfig](req.Config)
	if err != nil {
		return nil, err
	}

	payload := fredPayload{Series: make([]fredSeriesPayload, 0, len(cfg.Series))}
	failed := 0
	var firstErr error
	for _, series := range cfg.Series {
		item := fredSeriesPayload{ID: series.ID, Label: series.Label, Points: []float64{}}
		if item.Label == "" {
			item.Label = series.ID
		}
		observations, err := integrations.FREDObservations(ctx, req.Integration, series.ID, cfg.Points)
		switch {
		case err != nil:
			item.Error = err.Error()
			failed++
			if firstErr == nil {
				firstErr = err
			}
		case len(observations) == 0:
			item.Error = "no data"
		default:
			item.Value, item.Date = &observations[0].Value, observations[0].Date
			if len(observations) > 1 {
				item.Previous = &observations[1].Value
			}
			// The API gives the newest first; a chart reads left to right
			for i := len(observations) - 1; i >= 0; i-- {
				item.Points = append(item.Points, observations[i].Value)
			}
		}
		payload.Series = append(payload.Series, item)
	}
	// One series failing leaves the others; all failing is the widget's error
	if failed == len(cfg.Series) {
		return nil, firstErr
	}
	return payload, nil
}
