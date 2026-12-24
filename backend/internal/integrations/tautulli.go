package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/nimbus/backend/internal/models"
)

// Tautulli reads a Plex server; it has no numbers without one
type tautulli struct{}

func init() { Register(tautulli{}) }

func (tautulli) Kind() string { return "tautulli" }

func (tautulli) Meta() Meta {
	return Meta{
		Name:        "Tautulli",
		Icon:        "tautulli",
		DefaultPort: 8181,
		AuthTypes:   []string{models.IntegrationAuthAPIKey},
		KPIs: []KPI{
			{Key: "streams", Label: "Streams"},
			{Key: "transcodes", Label: "Transcodes"},
			{Key: "movies", Label: "Movies"},
			{Key: "series", Label: "Series"},
		},
	}
}

const tautulliBadKey = "Invalid apikey"

// tautulliCall runs an API command and decodes its data into v. The key goes
// in a form: Tautulli takes a header only since 2.18.
func tautulliCall(ctx context.Context, conn *Conn, cmd string, v any) error {
	var answer struct {
		Response struct {
			Result  string          `json:"result"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		} `json:"response"`
	}
	err := postForm(ctx, conn, "/api/v2", url.Values{"cmd": {cmd}, "apikey": {conn.Creds.APIKey}}, &answer)
	var status *statusError
	switch {
	// Before 2.18 a wrong key is a 400
	case errors.As(err, &status) && bytes.Contains(status.body, []byte(tautulliBadKey)),
		answer.Response.Message == tautulliBadKey:
		return errRejected
	case err != nil:
		return err
	case answer.Response.Result != "success" || json.Unmarshal(answer.Response.Data, v) != nil:
		return errors.New("/api/v2 returned an unexpected response")
	}
	return nil
}

type tautulliActivity struct {
	Streams    *int64 `json:"stream_count,string"` // "2"
	Transcodes int    `json:"stream_count_transcode"`
}

func readTautulliActivity(ctx context.Context, conn *Conn) (*tautulliActivity, error) {
	var activity tautulliActivity
	if err := tautulliCall(ctx, conn, "get_activity", &activity); err != nil {
		return nil, err
	}
	// Still a success, with empty data
	if activity.Streams == nil {
		return nil, errors.New("the Plex server behind Tautulli did not answer")
	}
	return &activity, nil
}

func (tautulli) Test(ctx context.Context, conn *Conn) error {
	_, err := readTautulliActivity(ctx, conn)
	return err
}

func (tautulli) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	activity, err := readTautulliActivity(ctx, conn)
	if err != nil {
		return nil, err
	}
	var libraries []struct {
		Type  string `json:"section_type"`
		Count int64  `json:"count,string"` // "62"
	}
	if err := tautulliCall(ctx, conn, "get_libraries", &libraries); err != nil {
		return nil, err
	}
	kpis := map[string]any{"streams": *activity.Streams, "transcodes": activity.Transcodes}
	// The list is also empty when Plex didn't answer: the tile shows "-" then
	if len(libraries) > 0 {
		var movies, series int64
		for _, library := range libraries {
			switch library.Type {
			case "movie":
				movies += library.Count
			case "show":
				series += library.Count
			}
		}
		kpis["movies"], kpis["series"] = movies, series
	}
	return &Payload{KPIs: kpis}, nil
}
