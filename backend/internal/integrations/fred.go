package integrations

import (
	"context"
	"net/url"
	"strconv"

	"github.com/nimbus/backend/internal/models"
)

// fred reads economic series from the FRED API of the St. Louis Fed. On a
// tile it shows one series; the FRED widget charts several.
type fred struct{}

func init() { Register(fred{}) }

func (fred) Kind() string { return "fred" }

const fredDefaultSeries = "DGS10"

func (fred) Meta() Meta {
	return Meta{
		Name:        "FRED",
		DefaultPort: 443,
		AuthTypes:   []string{models.IntegrationAuthAPIKey},
		KPIs: []KPI{
			{Key: "value", Label: "Latest"},
			{Key: "previous", Label: "Previous"},
			{Key: "date", Label: "Date"},
		},
		Options: []Option{{
			Key:         "series",
			Label:       "Series",
			Help:        "The series a tile shows. The FRED widget has its own list.",
			Placeholder: fredDefaultSeries,
			MaxLength:   40,
			Pattern:     `[A-Za-z0-9_]+`,
		}},
		URLHint:  "https://api.stlouisfed.org",
		Hint:     "A free API key from fredaccount.stlouisfed.org. It only reads.",
		ReadOnly: true,
	}
}

// FREDObservation is one dated value of a series
type FREDObservation struct {
	Date  string  `json:"date"`
	Value float64 `json:"value"`
}

// FREDObservations returns up to limit observations of a series, newest
// first, without the days that have no value. The API only takes its key as
// a parameter; errors never carry the URL.
func FREDObservations(ctx context.Context, conn *Conn, series string, limit int) ([]FREDObservation, error) {
	query := url.Values{
		"series_id":  {series},
		"api_key":    {conn.Creds.APIKey},
		"file_type":  {"json"},
		"sort_order": {"desc"},
		"limit":      {strconv.Itoa(limit)},
	}
	var reply struct {
		Observations []struct {
			Date  string `json:"date"`
			Value string `json:"value"`
		} `json:"observations"`
	}
	if err := getJSON(ctx, conn, "/fred/series/observations?"+query.Encode(), nil, &reply); err != nil {
		return nil, err
	}
	observations := make([]FREDObservation, 0, len(reply.Observations))
	for _, o := range reply.Observations {
		// Holidays come as "."
		value, err := strconv.ParseFloat(o.Value, 64)
		if err != nil {
			continue
		}
		observations = append(observations, FREDObservation{Date: o.Date, Value: value})
	}
	return observations, nil
}

func fredSeriesOf(conn *Conn) string {
	if series := conn.Option("series"); series != "" {
		return series
	}
	return fredDefaultSeries
}

func (fred) Test(ctx context.Context, conn *Conn) error {
	_, err := FREDObservations(ctx, conn, fredSeriesOf(conn), 1)
	return err
}

func (fred) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	// A few more than two: the newest days may have no value yet
	observations, err := FREDObservations(ctx, conn, fredSeriesOf(conn), 10)
	if err != nil {
		return nil, err
	}
	kpis := map[string]any{"value": "-", "previous": "-", "date": "-"}
	if len(observations) > 0 {
		kpis["value"], kpis["date"] = observations[0].Value, observations[0].Date
	}
	if len(observations) > 1 {
		kpis["previous"] = observations[1].Value
	}
	return &Payload{
		KPIs:    kpis,
		KPIDefs: []KPI{{Key: "value", Label: fredSeriesOf(conn)}},
	}, nil
}
