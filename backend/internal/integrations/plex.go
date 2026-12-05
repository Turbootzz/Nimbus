package integrations

import (
	"context"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

// plex shows who is watching: streams, how many of them make the server
// transcode video, and the number of libraries
type plex struct{}

func init() { Register(plex{}) }

func (plex) Kind() string { return "plex" }

func (plex) Meta() Meta {
	return Meta{
		Name:        "Plex",
		Icon:        "plex",
		DefaultPort: 32400,
		// The X-Plex-Token of the account that owns the server
		AuthTypes: []string{models.IntegrationAuthToken},
		KPIs: []KPI{
			{Key: "streams", Label: "Streams"},
			{Key: "transcoding", Label: "Transcoding"},
			{Key: "libraries", Label: "Libraries"},
		},
		Hint:     "The token is the X-Plex-Token of your account.",
		ReadOnly: true,
	}
}

// plexAuth puts the token in a header, never in the URL
func plexAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("X-Plex-Token", conn.Creds.Token) }
}

// plexLibraries are the sections of the server. The call needs a valid
// token, so it doubles as the connection test.
type plexLibraries struct {
	MediaContainer struct {
		Directory []struct {
			Key string `json:"key"`
		} `json:"Directory"`
	} `json:"MediaContainer"`
}

func (plex) Test(ctx context.Context, conn *Conn) error {
	var libraries plexLibraries
	return getJSON(ctx, conn, "/library/sections", plexAuth(conn), &libraries)
}

func (plex) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	var sessions struct {
		MediaContainer struct {
			Metadata []struct {
				// Set when the server converts the stream. A "copy" only
				// repackages it; "transcode" is what loads the CPU.
				TranscodeSession *struct {
					VideoDecision string `json:"videoDecision"`
				} `json:"TranscodeSession"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := getJSON(ctx, conn, "/status/sessions", plexAuth(conn), &sessions); err != nil {
		return nil, err
	}
	transcoding := 0
	for _, session := range sessions.MediaContainer.Metadata {
		if session.TranscodeSession != nil && session.TranscodeSession.VideoDecision == "transcode" {
			transcoding++
		}
	}

	var libraries plexLibraries
	if err := getJSON(ctx, conn, "/library/sections", plexAuth(conn), &libraries); err != nil {
		return nil, err
	}
	return &Payload{KPIs: map[string]any{
		"streams":     len(sessions.MediaContainer.Metadata),
		"transcoding": transcoding,
		"libraries":   len(libraries.MediaContainer.Directory),
	}}, nil
}
