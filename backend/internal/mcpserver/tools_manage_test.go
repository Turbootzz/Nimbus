package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// apiCall is one request a tool made to the REST API
type apiCall struct {
	method string
	// Without the /api/v1 in front, with its query
	path string
	auth string
	body map[string]any
}

// fakeAPI stands in for the REST API: it keeps what it was asked and
// answers what the test set for "<METHOD> <path>", or an empty object
type fakeAPI struct {
	calls   []apiCall
	answers map[string]string
	// Refused with this message, the way the API refuses
	refuse map[string]string
	// Answered with something that is not what the API answers
	broken map[string]bool
}

func (f *fakeAPI) do(req *http.Request) (*http.Response, error) {
	call := apiCall{method: req.Method, path: strings.TrimPrefix(req.URL.Path, "/api/v1"), auth: req.Header.Get("Authorization")}
	if req.URL.RawQuery != "" {
		call.path += "?" + req.URL.RawQuery
	}
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &call.body)
	}
	f.calls = append(f.calls, call)

	key := call.method + " " + call.path
	status, body := http.StatusOK, "{}"
	if message, refused := f.refuse[key]; refused {
		status, body = http.StatusBadRequest, `{"error":"`+message+`"}`
	} else if f.broken[key] {
		status, body = http.StatusInternalServerError, "boom"
	} else if answer, set := f.answers[key]; set {
		body = answer
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// writes are the requests that changed something
func (f *fakeAPI) writes() []apiCall {
	var out []apiCall
	for _, call := range f.calls {
		if call.method != http.MethodGet {
			out = append(out, call)
		}
	}
	return out
}

// The fake dashboard of Alice, organized: Media is a section of Home, the
// default group, which has a free layout
func newManageTools() (*tools, *fakeAPI) {
	api := &fakeAPI{
		answers: map[string]string{
			"GET /groups/parents": `{"grp-media":"grp-home"}`,
			"GET /groups/layouts": `{"grp-home":{"v":1,"cols":8}}`,
			"GET /services/tags":  `{"svc-jellyfin":["tv"]}`,
		},
		refuse: map[string]string{},
		broken: map[string]bool{},
	}
	deps := newFakeData().deps()
	deps.API = api.do
	return &tools{deps}, api
}

const testToken = "nimbus_test"

// manageAs builds a tool request as the transport does: with the token
func manageAs(userID string, scopes ...string) *mcp.CallToolRequest {
	return &mcp.CallToolRequest{Extra: &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{
		UserID: userID,
		Scopes: scopes,
		Extra:  map[string]any{tokenKey: testToken},
	}}}
}

func writeAs(userID string) *mcp.CallToolRequest {
	return manageAs(userID, models.ScopeMCP, models.ScopeWriteServices)
}

func tileNames(tiles []TileInfo) []string {
	out := make([]string, len(tiles))
	for i, tile := range tiles {
		out[i] = tile.Name
	}
	return out
}

func TestGetStructure(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()

	// The mcp scope alone does not reach the API
	_, _, err := tools.getStructure(ctx, manageAs(alice, models.ScopeMCP), structureInput{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read:services")
	assert.Empty(t, api.calls)

	_, out, err := tools.getStructure(ctx, manageAs(alice, models.ScopeMCP, models.ScopeReadServices), structureInput{})
	require.NoError(t, err)
	for _, call := range api.calls {
		assert.Equal(t, "Bearer "+testToken, call.auth, "every request goes as the caller")
		assert.Equal(t, http.MethodGet, call.method)
	}
	// Media is inside Home, so two tabs are left, in the order of the groups
	require.Len(t, out.Tabs, 2)
	infra, home := out.Tabs[0], out.Tabs[1]
	assert.Equal(t, "Infrastructure", infra.Name)
	assert.False(t, infra.FreeLayout)
	assert.Equal(t, []string{"Router"}, tileNames(infra.Tiles))
	assert.Empty(t, infra.Sections)

	assert.Equal(t, "Home", home.Name)
	assert.True(t, home.IsDefault)
	assert.True(t, home.FreeLayout)
	// The tiles without a group are those of the default one; widgets too
	assert.Equal(t, []string{"Pi-hole", "pi-hole", "Printer", "Home", "clock"}, tileNames(home.Tiles))
	require.Len(t, home.Sections, 1)
	media := home.Sections[0]
	assert.Equal(t, "Media", media.Name)
	assert.Equal(t, []string{"Jellyfin", "Sonarr"}, tileNames(media.Tiles))
	assert.Equal(t, 2, media.TileCount)
	assert.Equal(t, 7, home.TileCount, "its own and those of its sections")
	assert.Equal(t, 3, out.Groups)
	assert.Equal(t, 8, out.Tiles)

	jellyfin := media.Tiles[0]
	assert.Equal(t, "service:svc-jellyfin", jellyfin.Key)
	assert.Equal(t, "service", jellyfin.Kind)
	assert.Equal(t, []string{"tv"}, jellyfin.Tags)
	weather := home.Tiles[3]
	assert.Equal(t, "widget:wid-weather", weather.Key)
	assert.Equal(t, "widget", weather.Kind)
	assert.Empty(t, weather.URL)

	// One tab, named by one of its sections, and only counted
	_, out, err = tools.getStructure(ctx, writeAs(alice), structureInput{Tab: "media", NoTiles: true})
	require.NoError(t, err)
	require.Len(t, out.Tabs, 1)
	assert.Equal(t, "Home", out.Tabs[0].Name)
	assert.Nil(t, out.Tabs[0].Tiles)
	assert.Nil(t, out.Tabs[0].Sections[0].Tiles)
	assert.Equal(t, 7, out.Tabs[0].TileCount)
	assert.Equal(t, 7, out.Tiles)

	_, _, err = tools.getStructure(ctx, writeAs(alice), structureInput{Tab: "Nope"})
	assert.Error(t, err)

	// Bob sees his own dashboard, not Alice's
	_, out, err = tools.getStructure(ctx, writeAs(bob), structureInput{})
	require.NoError(t, err)
	assert.Empty(t, out.Tabs)
	assert.Zero(t, out.Tiles)
}

func TestGetStructure_NoURLSecrets(t *testing.T) {
	tools, _ := newManageTools()
	data := newFakeData()
	data.services[alice] = []*models.Service{
		{ID: "svc-cam", UserID: alice, Name: "Camera", URL: "https://admin:hunter2@cam.lan/live?token=abc123", GroupID: ptr("grp-media")},
	}
	api := tools.deps.API
	tools.deps = data.deps()
	tools.deps.API = api
	_, out, err := tools.getStructure(context.Background(), writeAs(alice), structureInput{})
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "hunter2")
	assert.NotContains(t, string(raw), "abc123")
	assert.Contains(t, string(raw), "cam.lan")
}

func TestManage_APIErrors(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()

	// What the API refuses is said in its own words
	api.refuse["GET /groups/parents"] = "Board not found"
	_, _, err := tools.getStructure(ctx, writeAs(alice), structureInput{})
	require.Error(t, err)
	assert.Equal(t, "Board not found", err.Error())

	// What is not an answer of the API is not passed on
	delete(api.refuse, "GET /groups/parents")
	api.broken["GET /groups/layouts"] = true
	_, _, err = tools.getStructure(ctx, writeAs(alice), structureInput{})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "boom")
	assert.Contains(t, err.Error(), "500")
}

func TestUpdateService(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()

	_, _, err := tools.updateService(ctx, manageAs(alice, models.ScopeMCP, models.ScopeReadServices), updateServiceInput{Service: "Sonarr", Name: ptr("X")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write:services")
	assert.Empty(t, api.calls)

	// Only what is given is sent; the default group is no group
	_, status, err := tools.updateService(ctx, writeAs(alice), updateServiceInput{Service: "Sonarr", Name: ptr(" Sonarr 4K "), Group: ptr("home"), Monitored: ptr(false)})
	require.NoError(t, err)
	require.Len(t, api.writes(), 1)
	sent := api.writes()[0]
	assert.Equal(t, http.MethodPut, sent.method)
	assert.Equal(t, "/services/svc-sonarr", sent.path)
	assert.Equal(t, "Bearer "+testToken, sent.auth)
	assert.Equal(t, map[string]any{"name": "Sonarr 4K", "group_id": "", "monitoring_enabled": false}, sent.body)
	assert.Equal(t, "svc-sonarr", status.Service.ID, "returns the service")

	// An icon is an emoji or an image, and says which
	_, _, err = tools.updateService(ctx, writeAs(alice), updateServiceInput{Service: "svc-router", IconURL: ptr("https://cdn.example.com/router.png"), CardSize: "1x1", Group: ptr("Media")})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"icon_image_path": "https://cdn.example.com/router.png",
		"icon_type":       "image_url",
		"card_size":       "1x1",
		"group_id":        "grp-media",
	}, api.writes()[1].body)
	_, _, err = tools.updateService(ctx, writeAs(alice), updateServiceInput{Service: "svc-router", Icon: ptr("📡")})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"icon": "📡", "icon_type": "emoji"}, api.writes()[2].body)

	// What can't be done is refused before anything is sent
	api.refuse["PUT /services/svc-jellyfin"] = "Invalid URL: only http and https"
	for name, bad := range map[string]updateServiceInput{
		"nothing given":   {Service: "Sonarr"},
		"two icons":       {Service: "Sonarr", Icon: ptr("📺"), IconURL: ptr("https://x.example.com/i.png")},
		"unknown service": {Service: "Nope", Name: ptr("X")},
		"bob's service":   {Service: "svc-bob", Name: ptr("X")},
		"ambiguous":       {Service: "Pi-hole", Name: ptr("X")},
		"unknown group":   {Service: "Sonarr", Group: ptr("Nope")},
	} {
		_, _, err = tools.updateService(ctx, writeAs(alice), bad)
		assert.Error(t, err, name)
	}
	assert.Len(t, api.writes(), 3)

	// And what the API refuses comes back with its reason
	_, _, err = tools.updateService(ctx, writeAs(alice), updateServiceInput{Service: "Jellyfin", URL: ptr("ftp://jellyfin.lan")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "only http and https")
}

func TestMoveServices(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()

	_, _, err := tools.moveServices(ctx, manageAs(alice, models.ScopeMCP), moveServicesInput{Services: []string{"Sonarr"}, Group: "Home"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write:services")

	// Those that can move do; the rest are named with the reason
	_, out, err := tools.moveServices(ctx, writeAs(alice), moveServicesInput{
		Services: []string{"Jellyfin", "svc-router", "Nope", "Pi-hole"},
		Group:    "infrastructure",
	})
	require.NoError(t, err)
	assert.Equal(t, "Infrastructure", out.Group)
	assert.Equal(t, []string{"Jellyfin", "Router"}, out.Moved)
	require.Len(t, out.Failed, 2)
	assert.Equal(t, "Nope", out.Failed[0].Service)
	assert.Equal(t, "Pi-hole", out.Failed[1].Service)
	assert.Contains(t, out.Failed[1].Error, "svc-dup-1")
	require.Len(t, api.writes(), 2)
	assert.Equal(t, "/services/svc-jellyfin", api.writes()[0].path)
	assert.Equal(t, "/services/svc-router", api.writes()[1].path)
	assert.Equal(t, map[string]any{"group_id": "grp-infra"}, api.writes()[1].body)

	// One the API refuses does not stop the others
	api.refuse["PUT /services/svc-sonarr"] = "Access denied"
	_, out, err = tools.moveServices(ctx, writeAs(alice), moveServicesInput{Services: []string{"Sonarr", "Printer"}, Group: "Home"})
	require.NoError(t, err)
	assert.Equal(t, []string{"Printer"}, out.Moved)
	require.Len(t, out.Failed, 1)
	assert.Equal(t, "Access denied", out.Failed[0].Error)
	assert.Equal(t, map[string]any{"group_id": ""}, api.writes()[3].body, "the default group is no group")

	many := make([]string, maxBatch+1)
	for name, bad := range map[string]moveServicesInput{
		"none":          {Group: "Home"},
		"too many":      {Services: many, Group: "Home"},
		"unknown group": {Services: []string{"Sonarr"}, Group: "Nope"},
	} {
		before := len(api.calls)
		_, _, err = tools.moveServices(ctx, writeAs(alice), bad)
		assert.Error(t, err, name)
		assert.Len(t, api.calls, before, name)
	}
}

func TestSetServiceTags(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()
	api.answers["PUT /services/svc-jellyfin/tags"] = `{"service_id":"svc-jellyfin","tags":["media","tv"]}`

	_, _, err := tools.setServiceTags(ctx, manageAs(alice, models.ScopeMCP), tagsInput{Service: "Jellyfin", Tags: []string{"tv"}})
	require.Error(t, err)

	_, out, err := tools.setServiceTags(ctx, writeAs(alice), tagsInput{Service: "Jellyfin", Tags: []string{"TV", "media"}})
	require.NoError(t, err)
	assert.Equal(t, "Jellyfin", out.Service)
	assert.Equal(t, []string{"media", "tv"}, out.Tags, "as the API saved them")
	assert.Equal(t, map[string]any{"tags": []any{"TV", "media"}}, api.writes()[0].body)

	// No tags removes them: an empty list is sent, not nothing
	_, out, err = tools.setServiceTags(ctx, writeAs(alice), tagsInput{Service: "Sonarr"})
	require.NoError(t, err)
	assert.Equal(t, []string{}, out.Tags)
	assert.Equal(t, map[string]any{"tags": []any{}}, api.writes()[1].body)
}

func TestSetMaintenance(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()
	api.answers["PUT /services/maintenance"] = `{"services":6,"maintenance_until":"2026-12-06T20:00:00Z"}`

	_, out, err := tools.setMaintenance(ctx, writeAs(alice), maintenanceInput{Minutes: 30})
	require.NoError(t, err)
	assert.Empty(t, out.Service)
	assert.Equal(t, 30, out.Minutes)
	assert.Equal(t, map[string]any{"services": float64(6), "maintenance_until": "2026-12-06T20:00:00Z"}, out.Result)
	assert.Equal(t, "/services/maintenance", api.writes()[0].path)
	assert.Equal(t, map[string]any{"minutes": float64(30)}, api.writes()[0].body)

	_, out, err = tools.setMaintenance(ctx, writeAs(alice), maintenanceInput{Service: "Jellyfin", Minutes: 0})
	require.NoError(t, err)
	assert.Equal(t, "Jellyfin", out.Service)
	assert.Equal(t, "/services/svc-jellyfin/maintenance", api.writes()[1].path)
	assert.Equal(t, map[string]any{"minutes": float64(0)}, api.writes()[1].body)

	_, _, err = tools.setMaintenance(ctx, writeAs(alice), maintenanceInput{Minutes: -5})
	assert.Error(t, err)
	_, _, err = tools.setMaintenance(ctx, manageAs(alice, models.ScopeMCP), maintenanceInput{Minutes: 5})
	assert.Error(t, err)
	assert.Len(t, api.writes(), 2)
}

func TestCreateGroup(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()
	api.answers["POST /groups"] = `{"id":"grp-new","name":"OSINT","color":"#ef4444","tile_style":"chips"}`

	_, _, err := tools.createGroup(ctx, manageAs(alice, models.ScopeMCP), createGroupInput{Name: "OSINT"})
	require.Error(t, err)
	assert.Empty(t, api.calls)

	// A tab of its own
	_, out, err := tools.createGroup(ctx, writeAs(alice), createGroupInput{Name: " OSINT "})
	require.NoError(t, err)
	assert.Equal(t, GroupInfo{ID: "grp-new", Name: "OSINT", Color: "#ef4444", TileStyle: "chips"}, out)
	require.Len(t, api.writes(), 1)
	assert.Equal(t, "POST", api.writes()[0].method)
	assert.Equal(t, map[string]any{"name": "OSINT"}, api.writes()[0].body)

	// A section: created, then put inside its tab
	_, out, err = tools.createGroup(ctx, writeAs(alice), createGroupInput{Name: "OSINT", Inside: "infrastructure", Color: "#ef4444", TileStyle: "chips"})
	require.NoError(t, err)
	assert.Equal(t, "Infrastructure", out.Inside)
	require.Len(t, api.writes(), 3)
	assert.Equal(t, map[string]any{"name": "OSINT", "color": "#ef4444", "tile_style": "chips"}, api.writes()[1].body)
	assert.Equal(t, "/groups/grp-new/parent", api.writes()[2].path)
	assert.Equal(t, map[string]any{"parent_id": "grp-infra"}, api.writes()[2].body)

	// Nothing is created for a section with nowhere to go
	_, _, err = tools.createGroup(ctx, writeAs(alice), createGroupInput{Name: "X", Inside: "Nope"})
	assert.Error(t, err)
	assert.Len(t, api.writes(), 3)

	// A tab that takes no sections: the group exists, and the error says so
	api.refuse["PUT /groups/grp-new/parent"] = "A group inside another can't hold groups"
	_, _, err = tools.createGroup(ctx, writeAs(alice), createGroupInput{Name: "OSINT", Inside: "Media"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "created as a tab")
	assert.Contains(t, err.Error(), "can't hold groups")
}

func TestUpdateGroup(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()
	api.answers["PUT /groups/grp-media"] = `{"id":"grp-media","name":"Films","color":"#f59e0b","tile_style":"list"}`

	_, out, err := tools.updateGroup(ctx, writeAs(alice), updateGroupInput{Group: "media", Name: "Films", TileStyle: "list", Monitored: ptr(false)})
	require.NoError(t, err)
	assert.Equal(t, GroupInfo{ID: "grp-media", Name: "Films", Color: "#f59e0b", TileStyle: "list", Inside: "Home"}, out)
	require.Len(t, api.writes(), 1)
	assert.Equal(t, map[string]any{"name": "Films", "tile_style": "list", "monitoring_enabled": false}, api.writes()[0].body)

	for name, bad := range map[string]updateGroupInput{
		"nothing given": {Group: "Media"},
		"unknown group": {Group: "Nope", Name: "X"},
	} {
		_, _, err = tools.updateGroup(ctx, writeAs(alice), bad)
		assert.Error(t, err, name)
	}
	_, _, err = tools.updateGroup(ctx, manageAs(alice, models.ScopeMCP), updateGroupInput{Group: "Media", Name: "X"})
	assert.Error(t, err)
	assert.Len(t, api.writes(), 1)
}

func TestMoveGroup(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()

	// Into a tab, as a section
	_, out, err := tools.moveGroup(ctx, writeAs(alice), moveGroupInput{Group: "Infrastructure", Inside: ptr("home")})
	require.NoError(t, err)
	assert.Equal(t, "grp-infra", out.ID)
	require.Len(t, api.writes(), 1)
	assert.Equal(t, "/groups/grp-infra/parent", api.writes()[0].path)
	assert.Equal(t, map[string]any{"parent_id": "grp-home"}, api.writes()[0].body)

	// Out of its tab: a tab of its own. What the answer says of it is what
	// the API says afterwards.
	_, out, err = tools.moveGroup(ctx, writeAs(alice), moveGroupInput{Group: "Media", Inside: ptr("")})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"parent_id": ""}, api.writes()[1].body)
	assert.Equal(t, "Home", out.Inside, "the fake API still has it inside Home")

	// In front of another group: every position is sent, in the new order
	_, _, err = tools.moveGroup(ctx, writeAs(alice), moveGroupInput{Group: "Home", Before: "media"})
	require.NoError(t, err)
	require.Len(t, api.writes(), 3)
	assert.Equal(t, "/groups/reorder", api.writes()[2].path)
	assert.Equal(t, map[string]any{"groups": []any{
		map[string]any{"id": "grp-home", "position": float64(0)},
		map[string]any{"id": "grp-media", "position": float64(1)},
		map[string]any{"id": "grp-infra", "position": float64(2)},
	}}, api.writes()[2].body)

	// Both at once: the place first, then the order
	_, _, err = tools.moveGroup(ctx, writeAs(alice), moveGroupInput{Group: "Infrastructure", Inside: ptr("Home"), Before: "Media"})
	require.NoError(t, err)
	require.Len(t, api.writes(), 5)
	assert.Equal(t, "/groups/grp-infra/parent", api.writes()[3].path)
	assert.Equal(t, "/groups/reorder", api.writes()[4].path)

	// Everything is looked up before anything is changed
	for name, bad := range map[string]moveGroupInput{
		"nothing given":   {Group: "Media"},
		"before itself":   {Group: "Media", Before: "media"},
		"unknown group":   {Group: "Nope", Inside: ptr("Home")},
		"unknown tab":     {Group: "Media", Inside: ptr("Nope")},
		"unknown sibling": {Group: "Media", Inside: ptr("Home"), Before: "Nope"},
	} {
		_, _, err = tools.moveGroup(ctx, writeAs(alice), bad)
		assert.Error(t, err, name)
	}
	_, _, err = tools.moveGroup(ctx, manageAs(alice, models.ScopeMCP), moveGroupInput{Group: "Media", Inside: ptr("")})
	assert.Error(t, err)
	assert.Len(t, api.writes(), 5)

	// The rule of one level is the API's, and so is the message
	api.refuse["PUT /groups/grp-home/parent"] = "The default group can't go inside another"
	_, _, err = tools.moveGroup(ctx, writeAs(alice), moveGroupInput{Group: "Home", Inside: ptr("Infrastructure")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "default group")
}

func TestLayouts(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()
	read := manageAs(alice, models.ScopeMCP, models.ScopeReadServices)

	_, out, err := tools.getLayout(ctx, read, layoutInput{Tab: "home"})
	require.NoError(t, err)
	assert.Equal(t, "Home", out.Tab)
	assert.Equal(t, "grp-home", out.TabID)
	assert.Equal(t, map[string]any{"v": float64(1), "cols": float64(8)}, out.Layout)
	assert.Contains(t, out.Format, "widgetSections")

	// A tab on the standard grid has none
	_, out, err = tools.getLayout(ctx, read, layoutInput{Tab: "Infrastructure"})
	require.NoError(t, err)
	assert.Nil(t, out.Layout)

	// The layout is the tab's: a section has none of its own
	_, _, err = tools.getLayout(ctx, read, layoutInput{Tab: "Media"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "section")

	// Saving needs the write scope and a document the page will read
	doc := map[string]any{"v": float64(1), "cols": float64(12), "row": "compact", "order": []any{"grp-home"}}
	_, _, err = tools.setLayout(ctx, read, setLayoutInput{Tab: "Home", Layout: doc})
	require.Error(t, err)
	for name, bad := range map[string]map[string]any{
		"no version":    {"cols": float64(6)},
		"other version": {"v": float64(2)},
		"odd columns":   {"v": float64(1), "cols": float64(7)},
		"nothing":       nil,
	} {
		_, _, err = tools.setLayout(ctx, writeAs(alice), setLayoutInput{Tab: "Home", Layout: bad})
		assert.Error(t, err, name)
	}
	_, _, err = tools.setLayout(ctx, writeAs(alice), setLayoutInput{Tab: "Media", Layout: doc})
	assert.Error(t, err, "a section")
	assert.Empty(t, api.writes())

	_, out, err = tools.setLayout(ctx, writeAs(alice), setLayoutInput{Tab: "Infrastructure", Layout: doc})
	require.NoError(t, err)
	assert.Equal(t, "grp-infra", out.TabID)
	require.Len(t, api.writes(), 1)
	assert.Equal(t, http.MethodPut, api.writes()[0].method)
	assert.Equal(t, "/groups/grp-infra/layout", api.writes()[0].path)
	assert.Equal(t, doc, api.writes()[0].body, "the document goes as it is")

	_, out, err = tools.removeLayout(ctx, writeAs(alice), layoutInput{Tab: "Home"})
	require.NoError(t, err)
	assert.Nil(t, out.Layout)
	require.Len(t, api.writes(), 2)
	assert.Equal(t, http.MethodDelete, api.writes()[1].method)
	assert.Equal(t, "/groups/grp-home/layout", api.writes()[1].path)
	_, _, err = tools.removeLayout(ctx, read, layoutInput{Tab: "Home"})
	assert.Error(t, err)
	assert.Len(t, api.writes(), 2)
}

func TestDeleteTools(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()

	// The name has to be repeated, exactly
	for name, bad := range map[string]deleteServiceInput{
		"no confirmation": {Service: "Sonarr"},
		"another name":    {Service: "Sonarr", Confirm: "sonarr"},
		"unknown":         {Service: "Nope", Confirm: "Nope"},
		"bob's":           {Service: "svc-bob", Confirm: "Vaultwarden"},
	} {
		_, _, err := tools.deleteService(ctx, writeAs(alice), bad)
		assert.Error(t, err, name)
	}
	_, _, err := tools.deleteService(ctx, manageAs(alice, models.ScopeMCP), deleteServiceInput{Service: "Sonarr", Confirm: "Sonarr"})
	assert.Error(t, err)
	assert.Empty(t, api.writes())

	_, out, err := tools.deleteService(ctx, writeAs(alice), deleteServiceInput{Service: "svc-sonarr", Confirm: "Sonarr"})
	require.NoError(t, err)
	assert.Equal(t, Deleted{Deleted: "Sonarr", ID: "svc-sonarr"}, out)
	require.Len(t, api.writes(), 1)
	assert.Equal(t, http.MethodDelete, api.writes()[0].method)
	assert.Equal(t, "/services/svc-sonarr", api.writes()[0].path)

	// A group keeps its services unless told otherwise
	_, _, err = tools.deleteGroup(ctx, writeAs(alice), deleteGroupInput{Group: "Media", Confirm: "media"})
	assert.Error(t, err)
	_, _, err = tools.deleteGroup(ctx, writeAs(alice), deleteGroupInput{Group: "media", Confirm: "Media"})
	require.NoError(t, err)
	assert.Equal(t, "/groups/grp-media", api.writes()[1].path)
	_, _, err = tools.deleteGroup(ctx, writeAs(alice), deleteGroupInput{Group: "Infrastructure", Confirm: "Infrastructure", DeleteServices: true})
	require.NoError(t, err)
	assert.Equal(t, "/groups/grp-infra?delete_services=true", api.writes()[2].path)

	// The default group is the API's to refuse
	api.refuse["DELETE /groups/grp-home"] = "Cannot delete default group"
	_, _, err = tools.deleteGroup(ctx, writeAs(alice), deleteGroupInput{Group: "Home", Confirm: "Home"})
	require.Error(t, err)
	assert.Equal(t, "Cannot delete default group", err.Error())
}

// The tools are offered when the API is there, and the two that delete only
// when asked for. Building the server also proves every tool has a schema.
func TestManageTools_Offered(t *testing.T) {
	deps := newFakeData().deps()
	assert.Empty(t, personalInstructions(deps))
	require.NotPanics(t, func() { NewServer(deps) })

	deps.API = (&fakeAPI{}).do
	assert.Contains(t, personalInstructions(deps), "get_structure")
	assert.NotContains(t, personalInstructions(deps), "delete_service")
	require.NotPanics(t, func() { NewServer(deps) })

	deps.AllowDelete = true
	assert.Contains(t, personalInstructions(deps), "delete_service")
	require.NotPanics(t, func() { NewServer(deps) })
}

func TestDeleteAllowed(t *testing.T) {
	t.Setenv("MCP_ALLOW_DELETE", "")
	assert.False(t, DeleteAllowed())
	t.Setenv("MCP_ALLOW_DELETE", "1")
	assert.False(t, DeleteAllowed(), "only the word true")
	t.Setenv("MCP_ALLOW_DELETE", "true")
	assert.True(t, DeleteAllowed())
}
