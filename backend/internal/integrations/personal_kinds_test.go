package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNetAlertX(t *testing.T) {
	impl := registered(t, "netalertx")
	totals := `[42, 30, 3, 2, 5, 1]`
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /devices/totals": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer token" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			fmt.Fprint(w, totals)
		},
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{Token: "token"})

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"total": 42, "connected": 30, "new": 2, "down": 5}, payload.KPIs)

	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{Token: "wrong"})), errRejected)
	assertUnreachable(t, impl, "/devices/totals")

	// Another shape than the six totals is refused, not guessed at
	totals = `[1, 2]`
	_, err = impl.Fetch(ctx, conn)
	assert.ErrorContains(t, err, "unexpected response")
}

func TestRailway(t *testing.T) {
	impl := registered(t, "railway")
	const project = "11111111-2222-3333-4444-555555555555"
	server := fakeApp(t, map[string]http.HandlerFunc{
		"POST /graphql/v2": func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Query     string            `json:"query"`
				Variables map[string]string `json:"variables"`
			}
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Contains(t, body.Query, "deployments(")
			switch {
			case r.Header.Get("Authorization") != "Bearer token":
				fmt.Fprint(w, `{"errors":[{"message":"Not Authorized"}],"data":null}`)
			case body.Variables["id"] != project:
				fmt.Fprint(w, `{"errors":[{"message":"Project not found"}],"data":null}`)
			default:
				fmt.Fprint(w, `{"data":{
					"project":{"services":{"edges":[{"node":{"id":"n8n"}},{"node":{"id":"wiki"}},{"node":{"id":"idle"}}]}},
					"deployments":{"edges":[
						{"node":{"serviceId":"n8n","status":"SUCCESS","createdAt":"2026-12-05T10:00:00.000Z"}},
						{"node":{"serviceId":"n8n","status":"FAILED","createdAt":"2026-12-01T10:00:00.000Z"}},
						{"node":{"serviceId":"wiki","status":"SUCCESS","createdAt":"2026-11-20T08:00:00.000Z"}},
						{"node":{"serviceId":"wiki","status":"CRASHED","createdAt":"2026-12-03T09:30:00.000Z"}}
					]}
				}}`)
			}
		},
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{Token: "token"})
	conn.Options = json.RawMessage(`{"project":"` + project + `"}`)

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	// n8n failed once but its newest deployment is fine; wiki's newest crashed
	assert.Equal(t, map[string]any{"services": 3, "failed": 1, "deployed": "5 Dec 10:00 UTC"}, payload.KPIs)

	wrong := newTestConn(server.URL, models.IntegrationCredentials{Token: "wrong"})
	wrong.Options = conn.Options
	assert.ErrorIs(t, impl.Test(ctx, wrong), errRejected)

	other := newTestConn(server.URL, models.IntegrationCredentials{Token: "token"})
	other.Options = json.RawMessage(`{"project":"99999999-2222-3333-4444-555555555555"}`)
	assert.EqualError(t, impl.Test(ctx, other), "/graphql/v2 answered: Project not found")

	assertUnreachable(t, impl, "/graphql/v2")
}

func TestFRED(t *testing.T) {
	impl := registered(t, "fred")
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /fred/series/observations": func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			if query.Get("api_key") != "key" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			assert.Equal(t, "json", query.Get("file_type"))
			assert.Equal(t, "desc", query.Get("sort_order"))
			switch query.Get("series_id") {
			case "DGS10":
				fmt.Fprint(w, `{"observations":[{"date":"2026-12-04","value":"."},{"date":"2026-12-03","value":"4.21"},{"date":"2026-12-02","value":"4.18"}]}`)
			case "VIXCLS":
				fmt.Fprint(w, `{"observations":[{"date":"2026-12-03","value":"13.5"}]}`)
			default:
				fmt.Fprint(w, `{"observations":[]}`)
			}
		},
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{APIKey: "key"})

	// The default series, without the holiday that has no value
	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"value": 4.21, "previous": 4.18, "date": "2026-12-03"}, payload.KPIs)
	assert.Equal(t, []KPI{{Key: "value", Label: "DGS10"}}, payload.KPIDefs)

	conn.Options = json.RawMessage(`{"series":"VIXCLS"}`)
	payload, err = impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"value": 13.5, "previous": "-", "date": "2026-12-03"}, payload.KPIs)

	conn.Options = json.RawMessage(`{"series":"EMPTY"}`)
	payload, err = impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"value": "-", "previous": "-", "date": "-"}, payload.KPIs)

	// The key travels in the URL, so no error may show it
	err = impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{APIKey: "SECRETKEY"}))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRETKEY")
	assertUnreachable(t, impl, "/fred/series/observations")
}

func TestWebhookAction(t *testing.T) {
	impl, ok := Get("webhook")
	require.True(t, ok)
	actor := impl.(Actor)
	assert.Equal(t, "run", actor.Actions()[0].Key)

	var received []string
	answer := `{"ok":true}`
	server := fakeApp(t, map[string]http.HandlerFunc{
		"POST /webhook/abc": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
			body, _ := io.ReadAll(r.Body)
			received = append(received, string(body))
			fmt.Fprint(w, answer)
		},
	})
	ctx := context.Background()
	conn := newTestConn(server.URL+"/webhook/abc", models.IntegrationCredentials{Token: "token"})

	// Testing and fetching never call the webhook
	require.NoError(t, impl.Test(ctx, conn))
	_, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Empty(t, received)

	message, err := actor.Run(ctx, conn, "run")
	require.NoError(t, err)
	assert.Equal(t, `Sent. Answer: {"ok":true}`, message)
	assert.Equal(t, []string{"{}"}, received)

	conn.Options = json.RawMessage(`{"body":"{\"url\":\"https://example.com\"}"}`)
	answer = strings.Repeat("x", 1000)
	message, err = actor.Run(ctx, conn, "run")
	require.NoError(t, err)
	assert.Equal(t, "Sent. Answer: "+strings.Repeat("x", 200), message, "a long answer is cut")
	assert.Equal(t, `{"url":"https://example.com"}`, received[1])

	// A body that is not JSON is refused before anything is sent
	conn.Options = json.RawMessage(`{"body":"not json"}`)
	assert.Error(t, impl.Test(ctx, conn))
	_, err = actor.Run(ctx, conn, "run")
	assert.ErrorContains(t, err, "not valid JSON")
	assert.Len(t, received, 2)

	_, err = actor.Run(ctx, conn, "other")
	assert.Error(t, err)
	_, err = actor.Run(ctx, newTestConn(server.URL+"/webhook/abc", models.IntegrationCredentials{Token: "wrong"}), "run")
	assert.ErrorIs(t, err, errRejected)
}

// fakeProxmoxVMs serves the status and power endpoints of two VMs
type fakeProxmoxVMs struct {
	mu     sync.Mutex
	status map[string]string
	calls  []string
	// stuck VMs ignore a shutdown
	stuck map[string]bool
}

func (f *fakeProxmoxVMs) server(t *testing.T) string {
	routes := map[string]http.HandlerFunc{}
	for _, id := range []string{"100", "101"} {
		base := "/api2/json/nodes/pve/qemu/" + id + "/status/"
		routes["GET "+base+"current"] = func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "PVEAPIToken=switch@pve!nimbus=secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			fmt.Fprintf(w, `{"data":{"name":"vm-%s","status":%q}}`, id, f.status[id])
		}
		for _, verb := range []string{"start", "shutdown"} {
			routes["POST "+base+verb] = func(w http.ResponseWriter, r *http.Request) {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.calls = append(f.calls, verb+" "+id)
				switch {
				case verb == "start":
					f.status[id] = "running"
				case !f.stuck[id]:
					assert.Equal(t, "120", r.PostFormValue("timeout"))
					f.status[id] = "stopped"
				}
				fmt.Fprint(w, `{"data":"UPID:pve:task"}`)
			}
		}
	}
	return fakeApp(t, routes).URL
}

func (f *fakeProxmoxVMs) snapshot() (map[string]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	status := map[string]string{}
	for id, s := range f.status {
		status[id] = s
	}
	return status, append([]string(nil), f.calls...)
}

func proxmoxSwitchConn(url string) *Conn {
	conn := newTestConn(url, models.IntegrationCredentials{Token: "switch@pve!nimbus=secret"})
	conn.Options = json.RawMessage(`{"node":"pve","vm_a":"100","vm_b":"101"}`)
	return conn
}

// waitForSwitch waits until the background switch of a conn has finished
func waitForSwitch(t *testing.T, conn *Conn) string {
	t.Helper()
	require.Eventually(t, func() bool {
		_, running := conn.State.Get(switchStateRunning)
		_, done := conn.State.Get(switchStateLast)
		return !running && done
	}, 5*time.Second, 5*time.Millisecond)
	last, _ := conn.State.Get(switchStateLast)
	return last
}

func fastProxmoxSwitch(t *testing.T, wait time.Duration) {
	t.Helper()
	oldPoll, oldWait := proxmoxSwitchPoll, proxmoxSwitchWait
	proxmoxSwitchPoll, proxmoxSwitchWait = 2*time.Millisecond, wait
	t.Cleanup(func() { proxmoxSwitchPoll, proxmoxSwitchWait = oldPoll, oldWait })
}

func TestProxmoxSwitch(t *testing.T) {
	fastProxmoxSwitch(t, 2*time.Second)
	impl := registered(t, "proxmox_switch")
	actor := impl.(Actor)
	ctx := context.Background()

	// VM A (100) runs with the device; switch to B (101)
	vms := &fakeProxmoxVMs{status: map[string]string{"100": "running", "101": "stopped"}}
	conn := proxmoxSwitchConn(vms.server(t))
	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"active": "vm-100", "a": "running", "b": "stopped", "last": "-"}, payload.KPIs)
	assert.Equal(t, []KPI{{Key: "a", Label: "vm-100"}, {Key: "b", Label: "vm-101"}}, payload.KPIDefs)

	message, err := actor.Run(ctx, conn, "use_b")
	require.NoError(t, err)
	assert.Contains(t, message, "Switching to vm-101")
	assert.Contains(t, waitForSwitch(t, conn), "vm-101 started")
	status, calls := vms.snapshot()
	assert.Equal(t, []string{"shutdown 100", "start 101"}, calls)
	assert.Equal(t, map[string]string{"100": "stopped", "101": "running"}, status)

	// Already there: nothing is touched
	message, err = actor.Run(ctx, conn, "use_b")
	require.NoError(t, err)
	assert.Equal(t, "vm-101 is already the active one.", message)
	_, calls = vms.snapshot()
	assert.Len(t, calls, 2)

	// Both run, so A came up without the device: B goes down and A restarts
	vms = &fakeProxmoxVMs{status: map[string]string{"100": "running", "101": "running"}}
	conn = proxmoxSwitchConn(vms.server(t))
	_, err = actor.Run(ctx, conn, "use_a")
	require.NoError(t, err)
	assert.Contains(t, waitForSwitch(t, conn), "vm-100 started")
	status, calls = vms.snapshot()
	assert.Equal(t, []string{"shutdown 101", "shutdown 100", "start 100"}, calls)
	assert.Equal(t, map[string]string{"100": "running", "101": "stopped"}, status)

	// Neither runs: only a start
	vms = &fakeProxmoxVMs{status: map[string]string{"100": "stopped", "101": "stopped"}}
	conn = proxmoxSwitchConn(vms.server(t))
	_, err = actor.Run(ctx, conn, "use_a")
	require.NoError(t, err)
	waitForSwitch(t, conn)
	_, calls = vms.snapshot()
	assert.Equal(t, []string{"start 100"}, calls)

	_, err = actor.Run(ctx, conn, "reboot")
	assert.Error(t, err)

	same := proxmoxSwitchConn("http://unused.invalid")
	same.Options = json.RawMessage(`{"node":"pve","vm_a":"100","vm_b":"100"}`)
	assert.ErrorContains(t, impl.Test(ctx, same), "two different VMs")
	_, err = actor.Run(ctx, same, "use_a")
	assert.ErrorContains(t, err, "two different VMs")

	wrong := proxmoxSwitchConn(vms.server(t))
	wrong.Creds.Token = "other@pve!x=y"
	assert.ErrorIs(t, impl.Test(ctx, wrong), errRejected)
}

// A VM that will not shut down stops the switch: nothing is started
func TestProxmoxSwitch_StuckVM(t *testing.T) {
	fastProxmoxSwitch(t, 30*time.Millisecond)
	impl := registered(t, "proxmox_switch")
	actor := impl.(Actor)
	ctx := context.Background()

	vms := &fakeProxmoxVMs{status: map[string]string{"100": "running", "101": "stopped"}, stuck: map[string]bool{"100": true}}
	conn := proxmoxSwitchConn(vms.server(t))
	_, err := actor.Run(ctx, conn, "use_b")
	require.NoError(t, err)

	last := waitForSwitch(t, conn)
	assert.Contains(t, last, "failed: vm-100 did not shut down in time")
	status, calls := vms.snapshot()
	assert.Equal(t, []string{"shutdown 100"}, calls)
	assert.Equal(t, "stopped", status["101"])

	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, last, payload.KPIs["last"])
}

func TestRaindrop(t *testing.T) {
	impl := registered(t, "raindrop")
	assert.Len(t, impl.(Actor).Actions(), 2)
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	// 120 bookmarks: two full pages and a short one
	page := func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var perPage, pageNo int
		fmt.Sscan(query.Get("perpage"), &perPage)
		fmt.Sscan(query.Get("page"), &pageNo)
		items := []string{}
		for i := pageNo * perPage; i < 120 && i < (pageNo+1)*perPage; i++ {
			items = append(items, fmt.Sprintf(`{"_id":%d,"title":"Bookmark %d","link":"https://example.com/%d","collection":{"$id":7}}`, i+1, i+1, i+1))
		}
		fmt.Fprintf(w, `{"items":[%s],"count":120}`, strings.Join(items, ","))
	}
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /rest/v1/raindrops/0": auth(page),
		"GET /rest/v1/raindrops/7": auth(page),
		"GET /rest/v1/collections": auth(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"items":[{"_id":7,"title":"Security"}]}`)
		}),
		"GET /rest/v1/collections/childrens": auth(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"items":[{"_id":8,"title":"OSINT"}]}`) }),
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{Token: "token"})

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"bookmarks": 120, "collections": 2}, payload.KPIs)

	bookmarks, err := RaindropBookmarks(ctx, conn, RaindropAllCollections)
	require.NoError(t, err)
	require.Len(t, bookmarks, 120)
	assert.Equal(t, RaindropBookmark{ID: 120, Title: "Bookmark 120", Link: "https://example.com/120", Collection: struct {
		ID int64 `json:"$id"`
	}{ID: 7}}, bookmarks[119])

	collections, err := RaindropCollections(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[int64]string{7: "Security", 8: "OSINT"}, collections)

	assert.Equal(t, int64(0), RaindropCollection(conn))
	conn.Options = json.RawMessage(`{"collection":"7"}`)
	assert.Equal(t, int64(7), RaindropCollection(conn))
	require.NoError(t, impl.Test(ctx, conn))

	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{Token: "wrong"})), errRejected)
	assertUnreachable(t, impl, "/rest/v1/raindrops/0")
}

func TestActions(t *testing.T) {
	sonarr, _ := Get("sonarr")
	assert.Empty(t, ActionsOf(sonarr))
	assert.False(t, HasAction(sonarr, "run"))

	webhook, _ := Get("webhook")
	assert.True(t, HasAction(webhook, "run"))
	assert.False(t, HasAction(webhook, "sync"))

	assert.ElementsMatch(t, []string{"proxmox_switch", "raindrop", "webhook"}, ActorKinds())
	for _, meta := range Kinds() {
		if meta.Kind == "raindrop" {
			assert.Len(t, meta.Actions, 2, "the registry fills in the actions")
		}
	}
}
