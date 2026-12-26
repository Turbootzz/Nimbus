package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
	"github.com/nimbus/backend/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDashboardChanges(t *testing.T) {
	const owner, other = "cccccccc-cccc-cccc-cccc-ccccccccccc1", "cccccccc-cccc-cccc-cccc-ccccccccccc2"
	db := setupTestDB(t)
	cipher, err := utils.NewCipher(bytes.Repeat([]byte{7}, 32))
	require.NoError(t, err)
	integrations, preferences := repository.NewIntegrationRepository(db), repository.NewPreferencesRepository(db)
	locked := false
	lock := func(string) bool { return locked }
	editor := services.NewDashboardEditor(services.NewDashboardTransferService(services.DashboardTransferDeps{
		Dashboard:          repository.NewDashboardRepository(db),
		Boards:             repository.NewBoardRepository(db),
		Groups:             repository.NewGroupRepository(db),
		Services:           repository.NewServiceRepository(db),
		Widgets:            repository.NewWidgetRepository(db),
		Integrations:       integrations,
		Preferences:        preferences,
		Users:              repository.NewUserRepository(db),
		IntegrationService: services.NewIntegrationService(integrations, cipher, ""),
		Images:             NewUploadStore(preferences),
	}), services.NewSSEHub(), lock, lock)

	handler, userID := NewDashboardChangesHandler(editor), owner
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error { c.Locals("user_id", userID); return c.Next() })
	app.Get("/changes", handler.List)
	app.Post("/changes/:id/undo", handler.Undo)
	app.Post("/changes/:id/redo", handler.Redo)
	send := func(method, path, contentType, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		resp, err := app.Test(req, -1)
		require.NoError(t, err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp.StatusCode, string(raw)
	}
	post := func(path, body string) (int, string) { t.Helper(); return send("POST", path, "application/json", body) }

	result, err := editor.Edit(context.Background(), owner, "Claude", &services.DashboardEdit{
		Note: "Adds Plex", Services: []services.ServiceEdit{{ItemEdit: services.ItemEdit{Ref: "plex"}, Name: new("Plex"), URL: new("http://plex.lan/?token=s3cret")}},
	})
	require.NoError(t, err)
	base := "/changes/" + result.ChangeID

	status, body := send("GET", "/changes", "", "")
	assert.Equal(t, 200, status)
	assert.NotContains(t, body, "s3cret")
	var list []services.DashboardChange
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	require.Len(t, list, 1)
	assert.Equal(t, "Adds Plex", list[0].Note)
	assert.Equal(t, []services.ItemChange{{Kind: "service", ID: result.Created["services"]["plex"], Name: "Plex", Action: "created"}}, list[0].Items)

	status, _ = send("POST", base+"/undo", "application/x-www-form-urlencoded", "force=true")
	assert.Equal(t, 400, status, "a form from another site can't undo")
	status, _ = post("/changes/nope/undo", "{}")
	assert.Equal(t, 404, status)
	userID = other
	status, _ = post(base+"/undo", "{}")
	assert.Equal(t, 404, status)
	_, body = send("GET", "/changes", "", "")
	assert.Equal(t, "[]", body)
	userID = owner

	locked = true
	status, body = post(base+"/undo", "{}")
	assert.Equal(t, 409, status)
	assert.Contains(t, body, "config_read_only")
	locked = false

	_, err = db.Exec(`UPDATE services SET name = 'Films'`)
	require.NoError(t, err)
	status, body = post(base+"/undo", "{}")
	assert.Equal(t, 409, status)
	var conflict struct {
		Code    string
		Details []models.ActionConflict
	}
	require.NoError(t, json.Unmarshal([]byte(body), &conflict))
	assert.Equal(t, "conflicts", conflict.Code)
	assert.Equal(t, []models.ActionConflict{{Kind: "service", Name: "Films", Reason: models.ConflictChanged}}, conflict.Details)

	status, body = post(base+"/undo", `{"force":true}`)
	assert.Equal(t, 200, status)
	assert.NotContains(t, body, `"undone_at":null`)
	status, body = post(base+"/undo", "{}")
	assert.Equal(t, 409, status)
	assert.Contains(t, body, "already_done")
	status, body = post(base+"/redo", "{}")
	assert.Equal(t, 200, status)
	assert.Contains(t, body, `"undone_at":null`)
	var name string
	require.NoError(t, db.QueryRow(`SELECT name FROM services`).Scan(&name))
	assert.Equal(t, "Plex", name)
}
