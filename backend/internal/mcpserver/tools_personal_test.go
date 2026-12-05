package mcpserver

import (
	"context"
	"testing"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeWriter stores what the write tools create and change in the fake data
type fakeWriter struct {
	data    *fakeData
	created []*models.Service
	updated []*models.Service
}

func (f *fakeWriter) Create(_ context.Context, service *models.Service) error {
	service.ID = "svc-new"
	service.Status = models.StatusUnknown
	// A copy of what was asked for: the fake data hands out the same
	// pointer on every read, and reads fill in dashboard defaults
	asked := *service
	f.created = append(f.created, &asked)
	f.data.services[service.UserID] = append(f.data.services[service.UserID], service)
	return nil
}

func (f *fakeWriter) Update(_ context.Context, service *models.Service) error {
	copied := *service
	f.updated = append(f.updated, &copied)
	return nil
}

func newWriteTools() (*tools, *fakeWriter) {
	data := newFakeData()
	writer := &fakeWriter{data: data}
	deps := data.deps()
	deps.Writer = writer
	return &tools{deps}, writer
}

func TestAddService(t *testing.T) {
	tools, writer := newWriteTools()
	ctx := context.Background()

	// The mcp scope alone is read-only
	_, _, err := tools.addService(ctx, requestAs(alice, models.ScopeMCP, models.ScopeReadServices), addServiceInput{Name: "Code", URL: "https://code.home.arpa"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write:services")
	assert.Empty(t, writer.created)

	write := requestAs(alice, models.ScopeMCP, models.ScopeWriteServices)
	_, status, err := tools.addService(ctx, write, addServiceInput{Name: " Code ", URL: "https://code.home.arpa", Group: "infrastructure", Description: "VS Code"})
	require.NoError(t, err)
	require.Len(t, writer.created, 1)
	created := writer.created[0]
	assert.Equal(t, alice, created.UserID, "always the token's owner")
	assert.Equal(t, "Code", created.Name)
	assert.Equal(t, "https://code.home.arpa", created.URL)
	require.NotNil(t, created.GroupID)
	assert.Equal(t, "grp-infra", *created.GroupID)
	assert.True(t, created.MonitoringEnabled)
	assert.Equal(t, "Code", status.Service.Name, "returns the new service")

	// A plain link, without a group
	_, _, err = tools.addService(ctx, write, addServiceInput{Name: "Docs", URL: "https://docs.example.com", Monitored: ptr(false)})
	require.NoError(t, err)
	require.Len(t, writer.created, 2)
	assert.False(t, writer.created[1].MonitoringEnabled)
	assert.Nil(t, writer.created[1].GroupID)

	// What can't be a service is refused with the reason
	for name, bad := range map[string]addServiceInput{
		"no name":       {URL: "https://x.example.com"},
		"not http":      {Name: "Shell", URL: "ssh://host"},
		"unknown group": {Name: "X", URL: "https://x.example.com", Group: "Nope"},
	} {
		_, _, err = tools.addService(ctx, write, bad)
		assert.Error(t, err, name)
	}
	assert.Len(t, writer.created, 2)
}

func TestMoveService(t *testing.T) {
	tools, writer := newWriteTools()
	ctx := context.Background()

	_, _, err := tools.moveService(ctx, requestAs(alice, models.ScopeMCP), moveServiceInput{Service: "Sonarr", Group: "Home"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write:services")

	write := requestAs(alice, models.ScopeMCP, models.ScopeWriteServices)
	_, _, err = tools.moveService(ctx, write, moveServiceInput{Service: "Sonarr", Group: "home"})
	require.NoError(t, err)
	require.Len(t, writer.updated, 1)
	assert.Equal(t, "svc-sonarr", writer.updated[0].ID)
	assert.Equal(t, "grp-home", *writer.updated[0].GroupID)

	// Another user's service, an unknown group and an ambiguous name
	for name, bad := range map[string]moveServiceInput{
		"bob's service": {Service: "svc-bob", Group: "Home"},
		"unknown group": {Service: "Sonarr", Group: "Nope"},
		"ambiguous":     {Service: "Pi-hole", Group: "Home"},
		"no group":      {Service: "Sonarr"},
	} {
		_, _, err = tools.moveService(ctx, write, bad)
		assert.Error(t, err, name)
	}
	assert.Len(t, writer.updated, 1)
}

// Without a writer the tools are not offered at all
func TestWriteToolsNeedAWriter(t *testing.T) {
	server := newMCPTestServer(t)
	session := server.connect(t, server.token(t, alice, nil, models.ScopeMCP, models.ScopeWriteServices))
	list, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	for _, tool := range list.Tools {
		assert.NotContains(t, []string{"add_service", "move_service"}, tool.Name)
	}
}
