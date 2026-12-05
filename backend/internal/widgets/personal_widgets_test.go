package widgets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nimbus/backend/internal/integrations"
	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFREDValidate(t *testing.T) {
	runConfigCases(t, "fred", []configCase{
		{"defaults", `{"series":[{"id":" dgs10 "}]}`, `{"series":[{"id":"DGS10","label":""}],"points":90}`, ""},
		{"full", `{"series":[{"id":"DGS10","label":" 10 years "},{"id":"VIXCLS","label":""}],"points":30,"extra":1}`,
			`{"series":[{"id":"DGS10","label":"10 years"},{"id":"VIXCLS","label":""}],"points":30}`, ""},
		{"no series", `{}`, "", "at least one series"},
		{"too many", `{"series":[{"id":"A"},{"id":"B"},{"id":"C"},{"id":"D"},{"id":"E"}]}`, "", "4 series at most"},
		{"bad id", `{"series":[{"id":"DGS 10"}]}`, "", "FRED series ID"},
		{"path in id", `{"series":[{"id":"../x"}]}`, "", "FRED series ID"},
		{"twice", `{"series":[{"id":"DGS10"},{"id":"dgs10"}]}`, "", "listed twice"},
		{"too few points", `{"series":[{"id":"DGS10"}],"points":5}`, "", "observations"},
		{"too many points", `{"series":[{"id":"DGS10"}],"points":1000}`, "", "observations"},
	})
}

func TestFREDFetch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		assert.Equal(t, "/fred/series/observations", r.URL.Path)
		assert.Equal(t, "key", query.Get("api_key"))
		assert.Equal(t, "30", query.Get("limit"))
		switch query.Get("series_id") {
		case "DGS10":
			fmt.Fprint(w, `{"observations":[{"date":"2026-12-04","value":"4.25"},{"date":"2026-12-03","value":"."},{"date":"2026-12-02","value":"4.18"},{"date":"2026-12-01","value":"4.10"}]}`)
		case "NODATA":
			fmt.Fprint(w, `{"observations":[]}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	conn := &integrations.Conn{BaseURL: server.URL, Creds: models.IntegrationCredentials{APIKey: "key"}, Client: http.DefaultClient, State: &integrations.State{}}
	w, _ := Get("fred")
	fetch := func(config string, conn *integrations.Conn) (any, error) {
		return w.(Fetcher).Fetch(context.Background(), &FetchRequest{Config: json.RawMessage(config), Client: http.DefaultClient, Integration: conn})
	}

	got, err := fetch(`{"series":[{"id":"DGS10","label":"10 years"},{"id":"NODATA","label":""},{"id":"MISSING","label":""}],"points":30}`, conn)
	require.NoError(t, err)
	encoded, err := json.Marshal(got)
	require.NoError(t, err)
	// Newest value first in the numbers, oldest first in the sparkline; a
	// series that fails or is empty does not take the others down
	assert.JSONEq(t, `{"series":[
		{"id":"DGS10","label":"10 years","value":4.25,"previous":4.18,"date":"2026-12-04","points":[4.10,4.18,4.25]},
		{"id":"NODATA","label":"NODATA","value":null,"previous":null,"date":"","points":[],"error":"no data"},
		{"id":"MISSING","label":"MISSING","value":null,"previous":null,"date":"","points":[],"error":"/fred/series/observations returned status 400"}
	]}`, string(encoded))

	// Every series failing is the widget's error
	_, err = fetch(`{"series":[{"id":"MISSING","label":""}],"points":30}`, conn)
	assert.ErrorContains(t, err, "status 400")

	_, err = fetch(`{"series":[{"id":"DGS10","label":""}],"points":30}`, nil)
	assert.ErrorContains(t, err, "no FRED integration")
}

func TestActionValidate(t *testing.T) {
	runConfigCases(t, "action", []configCase{
		{"minimal", `{"action":" run "}`, `{"action":"run","label":""}`, ""},
		{"with a label", `{"action":"use_b","label":" Gaming ","extra":true}`, `{"action":"use_b","label":"Gaming"}`, ""},
		{"no action", `{}`, "", "pick an action"},
		{"not a key", `{"action":"Run It"}`, "", "pick an action"},
		{"long label", `{"action":"run","label":"` + "0123456789012345678901234567890123456789x" + `"}`, "", "40 characters"},
	})
}

// The button's kinds are a literal list; it must match the kinds that have actions
func TestActionKindsMatchTheActors(t *testing.T) {
	assert.ElementsMatch(t, integrations.ActorKinds(), actionIntegrationKinds)
	w, _ := Get("action")
	assert.True(t, w.Meta().Static)
}
