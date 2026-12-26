package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nimbus/backend/internal/middleware"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	svc "github.com/nimbus/backend/internal/services"
	"github.com/nimbus/backend/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newEditServer is an MCP server that edits a real dashboard
func newEditServer(t *testing.T, locked *bool) *mcpTestServer {
	t.Helper()
	return newMCPTestServer(t, func(s *mcpTestServer, deps *Deps) {
		cipher, err := utils.NewCipher(bytes.Repeat([]byte{7}, 32))
		require.NoError(t, err)
		integrations := repository.NewIntegrationRepository(s.db)
		lock := func(string) bool { return locked != nil && *locked }
		deps.IconsBase = "https://icons.example.com/svg"
		deps.Editor = svc.NewDashboardEditor(svc.NewDashboardTransferService(svc.DashboardTransferDeps{
			Dashboard:          repository.NewDashboardRepository(s.db),
			Boards:             repository.NewBoardRepository(s.db),
			Groups:             repository.NewGroupRepository(s.db),
			Services:           repository.NewServiceRepository(s.db),
			Widgets:            repository.NewWidgetRepository(s.db),
			Integrations:       integrations,
			Preferences:        repository.NewPreferencesRepository(s.db),
			Users:              repository.NewUserRepository(s.db),
			IntegrationService: svc.NewIntegrationService(integrations, cipher, ""),
		}), svc.NewSSEHub(), lock, lock)
	})
}

var exampleEdit = map[string]any{
	"note":   "Media board",
	"boards": []any{map[string]any{"ref": "media", "name": "Media"}},
	"groups": []any{map[string]any{"ref": "tv", "board": "media", "name": "TV", "color": "#112233"}},
	"integrations": []any{map[string]any{"ref": "sonarr", "kind": "sonarr", "name": "Sonarr", "base_url": "http://192.168.1.10:8989",
		"credentials": map[string]any{"api_key": "very-secret"}}},
	"services": []any{map[string]any{"ref": "tile", "group": "tv", "integration": "sonarr", "name": "Sonarr", "url": "http://192.168.1.10:8989/?apikey=url-secret",
		"icon": "📺", "icon_url": "https://icons.example.com/svg/sonarr.svg"}},
	"widgets": []any{
		map[string]any{"group": "tv", "type": "calendar", "title": "Soon", "config": map[string]any{"integrations": []any{"sonarr"}, "ical_urls": []any{"https://192.168.1.20/private-1/basic.ics"}}},
		map[string]any{"type": "clock"},
	},
	"preferences": map[string]any{"theme_preset": "nord", "layout_mode": "canvas",
		"status_strip": map[string]any{"enabled": true, "chips": []any{map[string]any{"source": "integration", "ref": "sonarr", "kpi": "queued"}}}},
}

func TestEditTools(t *testing.T) {
	server := newEditServer(t, nil)
	session := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeWriteDashboard))

	assert.Contains(t, session.InitializeResult().Instructions, "update_dashboard")
	assert.Contains(t, session.InitializeResult().Instructions, "https://icons.example.com/svg/<name>.svg")
	listed, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	assert.Len(t, listed.Tools, 14)
	for _, tool := range listed.Tools {
		destructive := tool.Name == "update_dashboard" || tool.Name == "undo_change"
		hint := tool.Annotations == nil || (!tool.Annotations.ReadOnlyHint && (tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint))
		assert.Equal(t, destructive, hint, "%s: clients ask before a destructive tool", tool.Name)
	}

	var result svc.EditResult
	call(t, session, "update_dashboard", exampleEdit, &result)
	require.NotEmpty(t, result.ChangeID)
	assert.Empty(t, result.NeedsCredentials)

	// Shown without secrets, and sending all of it back changes nothing
	view := call(t, session, "get_dashboard", nil, &dashboardView{})
	raw, err := json.Marshal(view.StructuredContent)
	require.NoError(t, err)
	for _, secret := range []string{"very-secret", "url-secret", "private-1"} {
		assert.NotContains(t, string(raw), secret)
	}
	var back map[string]any
	require.NoError(t, json.Unmarshal(raw, &back))
	for list, fields := range map[string][]string{"boards": {"default", "shared"}, "groups": {"default"}, "integrations": {"has_credentials", "status"}} {
		for _, item := range back[list].([]any) {
			for _, field := range fields {
				delete(item.(map[string]any), field)
			}
		}
	}
	var same svc.EditResult
	call(t, session, "update_dashboard", back, &same)
	assert.Empty(t, same.Changes)

	var changes ChangeList
	call(t, session, "list_changes", nil, &changes)
	require.Len(t, changes.Changes, 1)
	assert.Equal(t, "MCP", changes.Changes[0].Client, "the name of the token")
	assert.Equal(t, "Media board", changes.Changes[0].Note)

	// An edit made since is in the way of an undo
	_, err = server.db.Exec(`UPDATE services SET name = 'Shows' WHERE id = $1`, result.Created["tile"])
	require.NoError(t, err)
	undo := map[string]any{"id": result.ChangeID}
	assert.Contains(t, errorText(t, call(t, session, "undo_change", undo, nil)), `service "Shows" was edited again since`)
	_, err = server.db.Exec(`UPDATE services SET name = 'Sonarr' WHERE id = $1`, result.Created["tile"])
	require.NoError(t, err)
	call(t, session, "undo_change", undo, &svc.DashboardChange{})
	assert.Contains(t, errorText(t, call(t, session, "undo_change", undo, nil)), "undone already")
	var count int
	require.NoError(t, server.db.QueryRow(`SELECT (SELECT COUNT(*) FROM boards WHERE NOT is_default) + (SELECT COUNT(*) FROM services) + (SELECT COUNT(*) FROM integrations)`).Scan(&count))
	assert.Zero(t, count)
}

func TestEditTools_ExplainMistakes(t *testing.T) {
	locked := false
	server := newEditServer(t, &locked)
	session := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeWriteDashboard))
	fails := func(tool string, args map[string]any, want string) {
		t.Helper()
		assert.Contains(t, errorText(t, call(t, session, tool, args, nil)), want)
	}
	service := func(fields map[string]any) map[string]any { return map[string]any{"services": []any{fields}} }

	fails("update_dashboard", service(map[string]any{"name": "x", "url": "http://x.lan", "group": "nope"}), `- services[0].group: no group has the ID or ref "nope"`)
	fails("update_dashboard", service(map[string]any{"name": "x", "colour": "red"}), "colour")
	fails("undo_change", map[string]any{"id": "x"}, "list_changes")
	fails("undo_change", map[string]any{"id": "00000000-0000-0000-0000-000000000000"}, "list_changes")
	fails("test_integration", map[string]any{"id": "00000000-0000-0000-0000-000000000000"}, "no integration with this ID")
	locked = true
	fails("update_dashboard", service(map[string]any{"name": "x", "url": "http://x.lan"}), middleware.ConfigReadOnlyMessage)
}

// A token without the scope learns nothing it could not read before
func TestEditTools_NeedTheScope(t *testing.T) {
	server := newEditServer(t, nil)
	session := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeWriteServices))
	for tool, args := range map[string]map[string]any{
		"get_dashboard": nil, "list_changes": nil, "update_dashboard": exampleEdit,
		"undo_change": {"id": "x"}, "test_integration": {"id": "x"},
	} {
		assert.Contains(t, errorText(t, call(t, session, tool, args, nil)), "can only read", tool)
	}
}

func TestEditTools_StayWithTheUser(t *testing.T) {
	server := newEditServer(t, nil)
	mine := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeWriteDashboard))
	theirs := server.connect(t, server.token(t, bob, nil, models.ScopeMCP, models.ScopeWriteDashboard))
	var result svc.EditResult
	call(t, mine, "update_dashboard", exampleEdit, &result)

	assert.Contains(t, errorText(t, call(t, theirs, "undo_change", map[string]any{"id": result.ChangeID}, nil)), "no change with this ID")
	assert.Contains(t, errorText(t, call(t, theirs, "test_integration", map[string]any{"id": result.Created["sonarr"]}, nil)), "no integration")
	rename := map[string]any{"services": []any{map[string]any{"id": result.Created["tile"], "name": "Mine"}}}
	assert.Contains(t, errorText(t, call(t, theirs, "update_dashboard", rename, nil)), "no service with this ID")
	view := call(t, theirs, "get_dashboard", nil, &dashboardView{})
	raw, err := json.Marshal(view.StructuredContent)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "Sonarr")
}

func TestListTypesAndKinds(t *testing.T) {
	server := newEditServer(t, nil)
	session := server.connect(t, server.token(t, alice, nil, models.ScopeMCP))
	text := func(tool string, args map[string]any) string {
		result := call(t, session, tool, args, nil)
		require.False(t, result.IsError)
		return result.Content[0].(*mcp.TextContent).Text
	}
	assert.Contains(t, text("list_widget_types", nil), `\"latitude\":52.37`)
	kinds := text("list_integration_kinds", nil)
	assert.Contains(t, kinds, `"sonarr":"Sonarr"`)
	assert.NotContains(t, kinds, "auth_types")
	details := text("list_integration_kinds", map[string]any{"kinds": []any{"Sonarr"}})
	assert.Contains(t, details, `"key":"queued"`)
	assert.Equal(t, 1, strings.Count(details, "auth_types"))
}
