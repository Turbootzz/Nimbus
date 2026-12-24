package integrations

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tautulliConn is a connection to a Tautulli that answers these commands
func tautulliConn(t *testing.T, status int, answers map[string]string) *Conn {
	t.Helper()
	server := fakeApp(t, map[string]http.HandlerFunc{
		"POST /api/v2": func(w http.ResponseWriter, r *http.Request) {
			assert.Empty(t, r.URL.RawQuery, "the key must not be in the URL")
			assert.Equal(t, "key", r.PostFormValue("apikey"))
			body, ok := answers[r.PostFormValue("cmd")]
			assert.True(t, ok, "unexpected command %q", r.PostFormValue("cmd"))
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		},
	})
	return newTestConn(server.URL, models.IntegrationCredentials{APIKey: "key"})
}

// Shortened answers of Tautulli 2.19.2 with a Plex server behind it
const (
	tautulliPlaying = `{"response":{"result":"success","message":null,"data":{"stream_count":"2","sessions":[{"session_key":"1"},{"session_key":"2"}],
		"stream_count_direct_play":1,"stream_count_direct_stream":0,"stream_count_transcode":1,"total_bandwidth":199}}}`
	tautulliIdle = `{"response":{"result":"success","message":null,"data":{"stream_count":"0","sessions":[],"stream_count_direct_play":0,
		"stream_count_direct_stream":0,"stream_count_transcode":0,"total_bandwidth":0}}}`
	tautulliLibraries = `{"response":{"result":"success","message":null,"data":[
		{"section_id":"1","section_name":"Movies","section_type":"movie","count":"3","is_active":1},
		{"section_id":"4","section_name":"4K","section_type":"movie","count":"2","is_active":1},
		{"section_id":"2","section_name":"Shows","section_type":"show","count":"1","parent_count":"1","child_count":"2","is_active":1},
		{"section_id":"3","section_name":"Music","section_type":"artist","count":"9","is_active":1}]}}`
	// Plex can't be reached
	tautulliNoActivity  = `{"response":{"result":"success","message":null,"data":{}}}`
	tautulliNoLibraries = `{"response":{"result":"success","message":null,"data":[]}}`
	tautulliWrongKey    = `{"response":{"result":"error","message":"Invalid apikey","data":{}}}`
)

func TestTautulli(t *testing.T) {
	impl := registered(t, "tautulli")
	ctx := context.Background()

	conn := tautulliConn(t, http.StatusOK, map[string]string{"get_activity": tautulliPlaying, "get_libraries": tautulliLibraries})
	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"streams": int64(2), "transcodes": 1, "movies": int64(5), "series": int64(1)}, payload.KPIs)

	// Without libraries there are no counts: the tile shows "-", not 0
	payload, err = impl.Fetch(ctx, tautulliConn(t, http.StatusOK, map[string]string{"get_activity": tautulliIdle, "get_libraries": tautulliNoLibraries}))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"streams": int64(0), "transcodes": 0}, payload.KPIs)

	assertUnreachable(t, impl, "/api/v2")
}

func TestTautulliErrors(t *testing.T) {
	impl := registered(t, "tautulli")
	ctx := context.Background()
	const unexpected = "/api/v2 returned an unexpected response"
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"wrong key", http.StatusUnauthorized, tautulliWrongKey, errRejected.Error()},
		{"wrong key before 2.18", http.StatusBadRequest, tautulliWrongKey, errRejected.Error()},
		{"wrong key in a 200", http.StatusOK, tautulliWrongKey, errRejected.Error()},
		{"another 400", http.StatusBadRequest, `{"response":{"result":"error","message":null,"data":{}}}`, "/api/v2 returned status 400"},
		{"another error in a 200", http.StatusOK, `{"response":{"result":"error","message":"Unable to do that","data":{}}}`, unexpected},
		{"no Plex server", http.StatusOK, tautulliNoActivity, "the Plex server behind Tautulli did not answer"},
		{"another app", http.StatusOK, `{"version":"1.0"}`, unexpected},
		{"HTML", http.StatusOK, "<html>", unexpected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn := tautulliConn(t, tc.status, map[string]string{"get_activity": tc.body})
			testErr := impl.Test(ctx, conn)
			assert.EqualError(t, testErr, tc.want)
			assert.Equal(t, tc.want == errRejected.Error(), errors.Is(testErr, errRejected))
			_, err := impl.Fetch(ctx, conn)
			assert.EqualError(t, err, tc.want)
		})
	}
}
