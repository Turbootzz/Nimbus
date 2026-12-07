package mcpserver

import (
	"context"
	"testing"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const aliceAccounts = `{"v":1,"accounts":[` +
	`{"id":"a1","name":"Games","email":"games@example.com","color":"#22c55e"},` +
	`{"id":"a2","name":"Dev","email":"dev@example.com","color":"#0ea5e9"}],` +
	`"services":{"svc-jellyfin":"a1","svc-gone":"a1","svc-router":"a9"}}`

func TestGetLoginAccounts(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()

	// A token that can't read the dashboard through the API gets nothing
	_, _, err := tools.getLoginAccounts(ctx, manageAs(alice, models.ScopeMCP), noInput{})
	require.Error(t, err)

	// Nothing saved yet
	_, out, err := tools.getLoginAccounts(ctx, manageAs(alice, models.ScopeMCP, models.ScopeReadServices), noInput{})
	require.NoError(t, err)
	assert.Equal(t, []AccountInfo{}, out.Accounts)
	assert.Equal(t, 6, out.Unassigned)

	// Each account with the names of its services; what points at an
	// account or a service that no longer exists is not counted
	api.answers["GET /login-accounts"] = aliceAccounts
	_, out, err = tools.getLoginAccounts(ctx, manageAs(alice, models.ScopeMCP, models.ScopeReadServices), noInput{})
	require.NoError(t, err)
	assert.Equal(t, []AccountInfo{
		{ID: "a1", Name: "Games", Email: "games@example.com", Color: "#22c55e", Services: []string{"Jellyfin"}},
		{ID: "a2", Name: "Dev", Email: "dev@example.com", Color: "#0ea5e9", Services: []string{}},
	}, out.Accounts)
	assert.Equal(t, 5, out.Unassigned)
	assert.Empty(t, api.writes())
	assert.Equal(t, "Bearer "+testToken, api.calls[0].auth)

	// A document of a version this server does not know reads as none
	api.answers["GET /login-accounts"] = `{"v":2,"accounts":[{"id":"x"}]}`
	_, out, err = tools.getLoginAccounts(ctx, manageAs(alice, models.ScopeMCP, models.ScopeReadServices), noInput{})
	require.NoError(t, err)
	assert.Empty(t, out.Accounts)
}

func TestSetLoginAccounts(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()
	api.answers["GET /login-accounts"] = aliceAccounts

	_, _, err := tools.setLoginAccounts(ctx, manageAs(alice, models.ScopeMCP, models.ScopeReadServices), setAccountsInput{})
	require.Error(t, err, "a read-only token changes nothing")

	// What is wrong is said, and nothing is written
	for name, accounts := range map[string][]accountInput{
		"no name":      {{Email: "a@example.com"}},
		"no email":     {{Name: "Games"}},
		"not an email": {{Name: "Games", Email: "games at example"}},
		"not a color":  {{Name: "Games", Email: "a@example.com", Color: "green"}},
		"unknown id":   {{ID: "a7", Name: "Games", Email: "a@example.com"}},
		"id twice":     {{ID: "a1", Name: "Games", Email: "a@example.com"}, {ID: "a1", Name: "Dev", Email: "b@example.com"}},
	} {
		_, _, err := tools.setLoginAccounts(ctx, writeAs(alice), setAccountsInput{Accounts: accounts})
		assert.Error(t, err, name)
	}
	assert.Empty(t, api.writes())

	// a1 stays with a new name and keeps its service, a2 goes, and the new
	// one gets an id nobody has and a color
	_, out, err := tools.setLoginAccounts(ctx, writeAs(alice), setAccountsInput{Accounts: []accountInput{
		{ID: "a1", Name: " Gaming ", Email: "games@example.com", Color: "#22C55E"},
		{Name: "Personal", Email: "me@example.com"},
	}})
	require.NoError(t, err)
	require.Len(t, api.writes(), 1)
	assert.Equal(t, "/login-accounts", api.writes()[0].path)
	assert.Equal(t, map[string]any{
		"v": float64(1),
		"accounts": []any{
			map[string]any{"id": "a1", "name": "Gaming", "email": "games@example.com", "color": "#22c55e"},
			map[string]any{"id": "a3", "name": "Personal", "email": "me@example.com", "color": "#22c55e"},
		},
		"services": map[string]any{"svc-jellyfin": "a1", "svc-gone": "a1"},
	}, api.writes()[0].body)
	assert.Equal(t, []string{"Jellyfin"}, out.Accounts[0].Services)
	assert.Equal(t, "a3", out.Accounts[1].ID)

	// An empty list removes them all, and their services are left with none
	_, out, err = tools.setLoginAccounts(ctx, writeAs(alice), setAccountsInput{})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"v": float64(1), "accounts": []any{}, "services": map[string]any{}}, api.writes()[1].body)
	assert.Equal(t, 6, out.Unassigned)
}

func TestAssignLoginAccount(t *testing.T) {
	tools, api := newManageTools()
	ctx := context.Background()
	api.answers["GET /login-accounts"] = aliceAccounts
	servicesSent := func(call int) map[string]any {
		return api.writes()[call].body["services"].(map[string]any)
	}

	_, _, err := tools.assignLoginAccount(ctx, manageAs(alice, models.ScopeMCP, models.ScopeReadServices), assignAccountInput{Account: "Games", Services: []string{"Sonarr"}})
	require.Error(t, err, "a read-only token changes nothing")

	// Nothing is written unless everything is found
	for name, in := range map[string]assignAccountInput{
		"nothing to assign":   {Account: "Games"},
		"unknown account":     {Account: "Work", Services: []string{"Sonarr"}},
		"unknown service":     {Account: "Games", Services: []string{"Sonarr", "Nope"}},
		"two with that name":  {Account: "Games", Services: []string{"Pi-hole"}},
		"service of another":  {Account: "Games", Services: []string{"svc-bob"}},
		"unknown group":       {Account: "Games", Group: "Nope"},
		"too many at a time":  {Account: "Games", Services: make([]string, maxBatch+1)},
		"account of the list": {Account: "a9", Services: []string{"Sonarr"}},
	} {
		_, _, err := tools.assignLoginAccount(ctx, writeAs(alice), in)
		assert.Error(t, err, name)
	}
	assert.Empty(t, api.writes())

	// By name or ID of the service, and by name, email or ID of the account
	_, out, err := tools.assignLoginAccount(ctx, writeAs(alice), assignAccountInput{Account: "dev@EXAMPLE.com", Services: []string{"sonarr", "svc-dup-1"}})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"svc-jellyfin": "a1", "svc-gone": "a1", "svc-sonarr": "a2", "svc-dup-1": "a2"}, servicesSent(0))
	assert.Equal(t, []string{"Pi-hole", "Sonarr"}, out.Accounts[1].Services)
	assert.Equal(t, 3, out.Unassigned)

	// A whole group: Home is the default group, with what has no group and,
	// as a tab, the services of Media, its section
	_, out, err = tools.assignLoginAccount(ctx, writeAs(alice), assignAccountInput{Account: "a1", Group: "Home"})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"svc-gone": "a1", "svc-jellyfin": "a1", "svc-sonarr": "a1",
		"svc-dup-1": "a1", "svc-dup-2": "a1", "svc-printer": "a1",
	}, servicesSent(1))
	assert.Equal(t, 1, out.Unassigned, "the router is in another tab")

	// A section alone
	_, _, err = tools.assignLoginAccount(ctx, writeAs(alice), assignAccountInput{Account: "Dev", Group: "grp-infra"})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"svc-jellyfin": "a1", "svc-gone": "a1", "svc-router": "a2"}, servicesSent(2))

	// No account takes it off
	_, out, err = tools.assignLoginAccount(ctx, writeAs(alice), assignAccountInput{Services: []string{"Jellyfin"}})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"svc-gone": "a1"}, servicesSent(3))
	assert.Equal(t, 6, out.Unassigned)
}
