package mcpserver

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// restDouble is a Fiber app that answers like the REST API does for the
// fake dashboard of Alice, and keeps the requests that change something.
// The tools reach it through AppAPI, as they reach the real one.
type restDouble struct {
	app *fiber.App
	// Written while a request is served, read by the test afterwards
	mu   sync.Mutex
	seen []string
}

// changes are the requests that changed something, as "<METHOD> <url> <body>"
func (r *restDouble) changes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.seen)
}

func newRESTDouble() *restDouble {
	rest := &restDouble{app: fiber.New()}
	api := rest.app.Group("/api/v1", func(c *fiber.Ctx) error {
		// The token of the caller, not a session: as the API checks it
		if !strings.HasPrefix(c.Get("Authorization"), "Bearer nimbus_") {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
		}
		if c.Method() != fiber.MethodGet {
			rest.mu.Lock()
			rest.seen = append(rest.seen, c.Method()+" "+c.OriginalURL()+" "+string(c.Body()))
			rest.mu.Unlock()
		}
		return c.Next()
	})
	api.Get("/groups/parents", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"grp-media": "grp-home"})
	})
	api.Get("/groups/layouts", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"grp-home": fiber.Map{"v": 1, "cols": 8}})
	})
	api.Get("/services/tags", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"svc-jellyfin": []string{"tv"}})
	})
	api.Put("/services/:id", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"id": c.Params("id")})
	})
	api.Post("/groups", func(c *fiber.Ctx) error {
		var body struct {
			Name string `json:"name"`
		}
		if err := c.BodyParser(&body); err != nil || body.Name == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Group name is required"})
		}
		return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": "grp-new", "name": body.Name, "color": "#0ea5e9", "tile_style": "cards"})
	})
	api.Put("/groups/:id/parent", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"group_id": c.Params("id")})
	})
	api.Put("/groups/:id/layout", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"group_id": c.Params("id")})
	})
	api.Delete("/services/:id", func(c *fiber.Ctx) error {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Access denied"})
	})
	api.Get("/login-accounts", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"v": 1, "services": fiber.Map{}, "accounts": []fiber.Map{
			{"id": "a1", "name": "Games", "email": "games@example.com", "color": "#22c55e"},
		}})
	})
	api.Put("/login-accounts", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"saved": true})
	})
	return rest
}

// newManageTestServer is newMCPTestServer with the tools that organize the
// dashboard turned on, over the REST double
func newManageTestServer(t *testing.T, allowDelete bool) (*mcpTestServer, *restDouble) {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY, email TEXT UNIQUE NOT NULL, name TEXT NOT NULL, password TEXT,
			role TEXT NOT NULL DEFAULT 'user', provider TEXT NOT NULL DEFAULT 'local', provider_id TEXT,
			avatar_url TEXT, email_verified INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMP NOT NULL, updated_at TIMESTAMP NOT NULL, last_activity_at TIMESTAMP
		);
		CREATE TABLE api_tokens (
			id TEXT PRIMARY KEY, user_id TEXT NOT NULL, name TEXT NOT NULL,
			token_hash TEXT NOT NULL UNIQUE, token_prefix TEXT NOT NULL,
			read_only INTEGER NOT NULL DEFAULT 1, scopes TEXT NOT NULL DEFAULT '',
			expires_at TIMESTAMP, last_used_at TIMESTAMP,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO users (id, email, name, created_at, updated_at) VALUES
			('user-alice', 'alice@example.com', 'Alice', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
	`)
	require.NoError(t, err)

	rest := newRESTDouble()
	data := newFakeData()
	deps := data.deps()
	deps.Users = repository.NewUserRepository(db)
	deps.Tokens = repository.NewAPITokenRepository(db)
	deps.API = AppAPI(rest.app)
	deps.AllowDelete = allowDelete

	app := fiber.New()
	app.All("/mcp", NewHandler(deps))
	server := httptest.NewServer(adaptor.FiberApp(app))
	t.Cleanup(server.Close)
	return &mcpTestServer{url: server.URL + "/mcp", db: db, data: data}, rest
}

// The whole way: an MCP client with a token, the tools, and the REST API
// they call as that token. It also proves the SDK accepts what the tools
// take and return.
func TestMCP_ManageWithSDKClient(t *testing.T) {
	server, rest := newManageTestServer(t, false)
	session := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeWriteServices))
	ctx := context.Background()

	assert.Contains(t, session.InitializeResult().Instructions, "get_structure")
	assert.NotContains(t, session.InitializeResult().Instructions, "delete_service")

	listed, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	offered := map[string]bool{}
	for _, tool := range listed.Tools {
		offered[tool.Name] = true
		require.NotNil(t, tool.Annotations, tool.Name)
		switch tool.Name {
		case "get_structure", "get_layout", "get_login_accounts":
			assert.True(t, tool.Annotations.ReadOnlyHint, tool.Name)
		case "set_layout", "remove_layout":
			require.NotNil(t, tool.Annotations.DestructiveHint, tool.Name)
			assert.True(t, *tool.Annotations.DestructiveHint, tool.Name)
		}
	}
	for _, name := range []string{
		"get_structure", "get_layout", "update_service", "move_services", "set_service_tags",
		"set_maintenance", "create_group", "update_group", "move_group", "set_layout", "remove_layout",
		"get_login_accounts", "set_login_accounts", "assign_login_account",
	} {
		assert.True(t, offered[name], name)
	}
	assert.False(t, offered["delete_service"])
	assert.False(t, offered["delete_group"])

	var structure Structure
	call(t, session, "get_structure", nil, &structure)
	require.Len(t, structure.Tabs, 2)
	assert.Equal(t, "Home", structure.Tabs[1].Name)
	assert.True(t, structure.Tabs[1].FreeLayout)
	require.Len(t, structure.Tabs[1].Sections, 1)
	assert.Equal(t, []string{"tv"}, structure.Tabs[1].Sections[0].Tiles[0].Tags)
	assert.Empty(t, rest.changes(), "reading changes nothing")

	var layout LayoutInfo
	call(t, session, "get_layout", map[string]any{"tab": "Home"}, &layout)
	assert.Equal(t, map[string]any{"v": float64(1), "cols": float64(8)}, layout.Layout)
	// A tab without one answers without a layout
	var none LayoutInfo
	call(t, session, "get_layout", map[string]any{"tab": "Infrastructure"}, &none)
	assert.Equal(t, "grp-infra", none.TabID)
	assert.Nil(t, none.Layout)

	call(t, session, "set_layout", map[string]any{
		"tab":    "Infrastructure",
		"layout": map[string]any{"v": 1, "cols": 6, "row": "normal", "order": []any{}, "sections": map[string]any{}, "tiles": map[string]any{}, "notes": []any{}},
	}, &layout)
	require.Len(t, rest.changes(), 1)
	assert.Equal(t, `PUT /api/v1/groups/grp-infra/layout {"cols":6,"notes":[],"order":[],"row":"normal","sections":{},"tiles":{},"v":1}`, rest.changes()[0])

	// Optional fields: only those given are sent, an empty text included
	var status ServiceStatus
	call(t, session, "update_service", map[string]any{"service": "Sonarr", "description": "", "monitored": false}, &status)
	assert.Equal(t, "svc-sonarr", status.Service.ID)
	assert.Equal(t, `PUT /api/v1/services/svc-sonarr {"description":"","monitoring_enabled":false}`, rest.changes()[1])

	var moved MoveResult
	call(t, session, "move_services", map[string]any{"services": []any{"Jellyfin", "Nope"}, "group": "Infrastructure"}, &moved)
	assert.Equal(t, []string{"Jellyfin"}, moved.Moved)
	require.Len(t, moved.Failed, 1)
	assert.Equal(t, `PUT /api/v1/services/svc-jellyfin {"group_id":"grp-infra"}`, rest.changes()[2])

	var group GroupInfo
	call(t, session, "create_group", map[string]any{"name": "OSINT", "inside": "Home"}, &group)
	assert.Equal(t, GroupInfo{ID: "grp-new", Name: "OSINT", Color: "#0ea5e9", TileStyle: "cards", Inside: "Home"}, group)
	assert.Equal(t, `POST /api/v1/groups {"name":"OSINT"}`, rest.changes()[3])
	assert.Equal(t, `PUT /api/v1/groups/grp-new/parent {"parent_id":"grp-home"}`, rest.changes()[4])

	// What the API refuses is a tool error with its reason
	result := call(t, session, "create_group", map[string]any{"name": "  "}, nil)
	assert.Contains(t, errorText(t, result), "Group name is required")

	// A token that reads can look, and no more
	reader := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeReadServices))
	call(t, reader, "get_structure", map[string]any{"tab": "Media", "no_tiles": true}, &structure)
	require.Len(t, structure.Tabs, 1)
	assert.Equal(t, 7, structure.Tabs[0].TileCount)
	before := len(rest.changes())
	result = call(t, reader, "update_service", map[string]any{"service": "Sonarr", "name": "X"}, nil)
	assert.Contains(t, errorText(t, result), "write:services")
	assert.Len(t, rest.changes(), before)

	// And one with the mcp scope alone keeps the tools it always had
	plain := server.connect(t, server.token(t, alice, nil, models.ScopeMCP))
	result = call(t, plain, "get_structure", nil, nil)
	assert.Contains(t, errorText(t, result), "read:services")
	var services ServiceList
	call(t, plain, "list_services", nil, &services)
	assert.Equal(t, 6, services.Total)

	// The accounts the user signs in with, and which service uses which
	var accounts AccountsInfo
	call(t, session, "get_login_accounts", nil, &accounts)
	require.Len(t, accounts.Accounts, 1)
	assert.Equal(t, "games@example.com", accounts.Accounts[0].Email)
	assert.Empty(t, accounts.Accounts[0].Services)
	before = len(rest.changes())
	call(t, session, "assign_login_account", map[string]any{"account": "Games", "services": []any{"Jellyfin"}}, &accounts)
	require.Len(t, rest.changes(), before+1)
	assert.Equal(t, `PUT /api/v1/login-accounts {"v":1,"accounts":[{"id":"a1","name":"Games","email":"games@example.com","color":"#22c55e"}],"services":{"svc-jellyfin":"a1"}}`, rest.changes()[before])
	assert.Equal(t, []string{"Jellyfin"}, accounts.Accounts[0].Services)
}

// The two tools that delete are only there when the server was told so
func TestMCP_DeleteToolsAreOptIn(t *testing.T) {
	server, rest := newManageTestServer(t, true)
	session := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeWriteServices))

	assert.Contains(t, session.InitializeResult().Instructions, "delete_service")
	listed, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	offered := map[string]bool{}
	for _, tool := range listed.Tools {
		offered[tool.Name] = true
		if tool.Name == "delete_service" || tool.Name == "delete_group" {
			require.NotNil(t, tool.Annotations.DestructiveHint, tool.Name)
			assert.True(t, *tool.Annotations.DestructiveHint, tool.Name)
		}
	}
	assert.True(t, offered["delete_service"])
	assert.True(t, offered["delete_group"])

	// Without the name repeated nothing is asked of the API
	result := call(t, session, "delete_service", map[string]any{"service": "Sonarr", "confirm": "yes"}, nil)
	assert.Contains(t, errorText(t, result), "exact name")
	assert.Empty(t, rest.changes())
	result = call(t, session, "delete_service", map[string]any{"service": "Sonarr", "confirm": "Sonarr"}, nil)
	assert.Contains(t, errorText(t, result), "Access denied", "the API has the last word")
	assert.Equal(t, []string{"DELETE /api/v1/services/svc-sonarr "}, rest.changes())
}

// Without the API the tools are not offered at all
func TestManageToolsNeedTheAPI(t *testing.T) {
	server := newMCPTestServer(t)
	session := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeWriteServices))
	assert.NotContains(t, session.InitializeResult().Instructions, "get_structure")
	list, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	for _, tool := range list.Tools {
		assert.NotContains(t, []string{"get_structure", "update_service", "set_layout", "delete_service"}, tool.Name)
	}
}

// AppAPI passes a request through the app as it is: method, path, query,
// token and body, and the answer back
func TestAppAPI(t *testing.T) {
	rest := newRESTDouble()
	rest.app.Get("/api/v1/echo", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"board": c.Query("board")})
	})
	tools := &tools{Deps{API: AppAPI(rest.app)}}
	who := caller{userID: alice, token: testToken}
	ctx := context.Background()

	var saved struct {
		GroupID string `json:"group_id"`
	}
	require.NoError(t, tools.api(ctx, who, http.MethodPut, "/groups/grp-1/layout", map[string]any{"v": 1}, &saved))
	assert.Equal(t, "grp-1", saved.GroupID)
	assert.Equal(t, []string{`PUT /api/v1/groups/grp-1/layout {"v":1}`}, rest.changes())

	var echoed struct {
		Board string `json:"board"`
	}
	require.NoError(t, tools.api(ctx, who, http.MethodGet, "/echo"+onBoard("b 1&x"), nil, &echoed))
	assert.Equal(t, "b 1&x", echoed.Board, "a board ID is one value of the query, whatever is in it")

	// A request without a token of Nimbus is the API's to refuse
	err := tools.api(ctx, caller{userID: alice}, http.MethodGet, "/groups/parents", nil, nil)
	require.Error(t, err)
	assert.Equal(t, "Unauthorized", err.Error())
	// And a path that is not there is not an answer of the API
	err = tools.api(ctx, who, http.MethodGet, "/nope", nil, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "404")
}
