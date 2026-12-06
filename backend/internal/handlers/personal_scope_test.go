package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newScopeFixture is the board fixture (an admin with a shared and a
// private board) with the personal tables, something in each of them for
// both boards, and the list routes of the personal handlers
func newScopeFixture(t *testing.T) *boardFixture {
	t.Helper()
	f := newBoardFixture(t, time.Hour)
	const sharedChild, privateChild = "c0000000-0000-0000-0000-0000000000a1", "c0000000-0000-0000-0000-0000000000a2"
	_, err := f.db.Exec(`
		CREATE TABLE service_checks (
			service_id TEXT PRIMARY KEY, check_type TEXT NOT NULL DEFAULT 'http', check_target TEXT NOT NULL DEFAULT '',
			interval_seconds INTEGER NOT NULL DEFAULT 0, accepted_codes TEXT NOT NULL DEFAULT '',
			maintenance_until TIMESTAMP, cert_expires_at TIMESTAMP, last_checked_at TIMESTAMP
		);
		CREATE TABLE service_tags (service_id TEXT NOT NULL, tag TEXT NOT NULL, PRIMARY KEY (service_id, tag));
		CREATE TABLE group_parents (group_id TEXT PRIMARY KEY, parent_id TEXT NOT NULL);
		CREATE TABLE group_layouts (group_id TEXT PRIMARY KEY, layout TEXT NOT NULL, updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP);
		CREATE TABLE service_releases (
			service_id TEXT PRIMARY KEY, repo TEXT NOT NULL, latest_version TEXT NOT NULL DEFAULT '',
			latest_url TEXT NOT NULL DEFAULT '', seen_version TEXT NOT NULL DEFAULT '', checked_at TIMESTAMP,
			last_error TEXT NOT NULL DEFAULT ''
		);

		INSERT INTO groups (id, user_id, board_id, name) VALUES
			('` + sharedChild + `', '` + boardAdminID + `', '` + sharedBoardID + `', 'Films'),
			('` + privateChild + `', '` + boardAdminID + `', '` + privateBoardID + `', 'Storage');
		INSERT INTO group_parents (group_id, parent_id) VALUES
			('` + sharedChild + `', '` + sharedGroupID + `'), ('` + privateChild + `', '` + privateGroupID + `');
		INSERT INTO group_layouts (group_id, layout) VALUES
			('` + sharedGroupID + `', '{"v":1,"cols":8}'), ('` + privateGroupID + `', '{"v":1,"cols":12}');
		INSERT INTO service_tags (service_id, tag) VALUES
			('` + sharedServiceID + `', 'media'), ('` + privateServiceID + `', 'infra');
		INSERT INTO service_checks (service_id, check_type, check_target, interval_seconds, accepted_codes, maintenance_until, cert_expires_at) VALUES
			('` + sharedServiceID + `', 'tcp', 'jellyfin.lan:8096', 600, '200-399,401', '2030-01-01 00:00:00+00:00', '2030-02-01 00:00:00+00:00'),
			('` + privateServiceID + `', 'dns', 'pve.lan@192.168.1.20', 0, '', NULL, NULL);
		INSERT INTO service_releases (service_id, repo, latest_version, seen_version, last_error) VALUES
			('` + sharedServiceID + `', 'jellyfin/jellyfin', 'v10.11.0', 'v10.10.0', 'GitHub answered with status 502'),
			('` + privateServiceID + `', 'proxmox/pve', '', '', '');
	`)
	require.NoError(t, err)

	serviceRepo, groupRepo := repository.NewServiceRepository(f.db), repository.NewGroupRepository(f.db)
	scope := NewBoardScope(services.NewBoardService(repository.NewBoardRepository(f.db)), serviceRepo, groupRepo)
	releaseRepo := repository.NewServiceReleaseRepository(f.db)
	f.app.Get("/personal/checks", NewServiceCheckHandler(repository.NewServiceCheckRepository(f.db), serviceRepo, scope).List)
	f.app.Get("/personal/tags", NewServiceTagHandler(repository.NewServiceTagRepository(f.db), serviceRepo, scope).List)
	f.app.Get("/personal/releases", NewServiceReleaseHandler(releaseRepo, serviceRepo, nil, scope).List)
	f.app.Get("/personal/parents", NewGroupParentHandler(repository.NewGroupParentRepository(f.db), groupRepo, scope).List)
	layouts := NewGroupLayoutHandler(repository.NewGroupLayoutRepository(f.db), groupRepo, scope)
	f.app.Get("/personal/layouts", layouts.List)
	f.app.Put("/personal/groups/:id/layout", layouts.Set)
	f.app.Delete("/personal/groups/:id/layout", layouts.Delete)
	return f
}

// scopeGet asks a list as a user and decodes the answer into out
func scopeGet(t *testing.T, f *boardFixture, userID, path string, out any) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-User", userID)
	resp, err := f.app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK && out != nil {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(out))
	}
	return resp.StatusCode
}

func TestPersonalLists_OwnerSeesEverything(t *testing.T) {
	f := newScopeFixture(t)

	// Whatever board is on screen, the owner's lists cover all their boards
	for _, query := range []string{"", "?board=" + sharedBoardID, "?board=" + privateBoardID} {
		var tags map[string][]string
		require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/tags"+query, &tags), query)
		assert.Equal(t, map[string][]string{sharedServiceID: {"media"}, privateServiceID: {"infra"}}, tags, query)

		var parents map[string]string
		require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/parents"+query, &parents), query)
		assert.Len(t, parents, 2, query)

		var checks []models.ServiceCheck
		require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/checks"+query, &checks), query)
		require.Len(t, checks, 2, query)
		for _, check := range checks {
			if check.ServiceID == sharedServiceID {
				assert.Equal(t, "tcp", check.CheckType)
				assert.Equal(t, "jellyfin.lan:8096", check.CheckTarget)
				assert.Equal(t, 600, check.IntervalSeconds)
			}
		}

		var releases []models.ServiceRelease
		require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/releases"+query, &releases), query)
		assert.Len(t, releases, 2, query)
	}
}

func TestPersonalLists_ViewerOfASharedBoard(t *testing.T) {
	f := newScopeFixture(t)
	shared := "?board=" + sharedBoardID

	// What is on the shared board, and nothing of the private one
	var tags map[string][]string
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, "/personal/tags"+shared, &tags))
	assert.Equal(t, map[string][]string{sharedServiceID: {"media"}}, tags)

	var parents map[string]string
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, "/personal/parents"+shared, &parents))
	assert.Len(t, parents, 1)
	for _, parent := range parents {
		assert.Equal(t, sharedGroupID, parent)
	}

	// The marks of the tiles, without how the service is checked
	var checks []models.ServiceCheck
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, "/personal/checks"+shared, &checks))
	require.Len(t, checks, 1)
	assert.Equal(t, sharedServiceID, checks[0].ServiceID)
	assert.NotNil(t, checks[0].MaintenanceUntil)
	assert.NotNil(t, checks[0].CertExpiresAt)
	assert.Equal(t, "http", checks[0].CheckType)
	assert.Empty(t, checks[0].CheckTarget)
	assert.Empty(t, checks[0].AcceptedCodes)
	assert.Zero(t, checks[0].IntervalSeconds)

	var releases []models.ServiceRelease
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, "/personal/releases"+shared, &releases))
	require.Len(t, releases, 1)
	assert.Equal(t, "v10.11.0", releases[0].LatestVersion)
	assert.True(t, releases[0].UpdateAvailable)
	assert.Empty(t, releases[0].LastError)
}

func TestPersonalLists_NothingOfOthersWithoutASharedBoard(t *testing.T) {
	f := newScopeFixture(t)

	for _, list := range []string{"checks", "tags", "releases", "parents"} {
		// A board that is not shared answers like one that does not exist
		assert.Equal(t, http.StatusNotFound, scopeGet(t, f, boardUserID, "/personal/"+list+"?board="+privateBoardID, nil), list)
		assert.Equal(t, http.StatusNotFound, scopeGet(t, f, boardUserID, "/personal/"+list+"?board=not-a-board", nil), list)
		// Not logged in
		assert.Equal(t, http.StatusUnauthorized, scopeGet(t, f, "", "/personal/"+list+"?board="+sharedBoardID, nil), list)
	}

	// Without a board the lists are the caller's own: this user has nothing
	var tags map[string][]string
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, "/personal/tags", &tags))
	assert.Empty(t, tags)
	var checks []models.ServiceCheck
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, "/personal/checks", &checks))
	assert.Empty(t, checks)
}

// scopeSend sends a body as a user and returns the status
func scopeSend(t *testing.T, f *boardFixture, userID, method, path, body string) int {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-User", userID)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestGroupLayouts(t *testing.T) {
	f := newScopeFixture(t)
	type layoutDoc struct {
		V    int `json:"v"`
		Cols int `json:"cols"`
	}

	// The owner gets every layout; a viewer the ones of the board on screen
	var own map[string]layoutDoc
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/layouts", &own))
	assert.Equal(t, map[string]layoutDoc{sharedGroupID: {V: 1, Cols: 8}, privateGroupID: {V: 1, Cols: 12}}, own)
	var seen map[string]layoutDoc
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, "/personal/layouts?board="+sharedBoardID, &seen))
	assert.Equal(t, map[string]layoutDoc{sharedGroupID: {V: 1, Cols: 8}}, seen)
	var none map[string]layoutDoc
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, "/personal/layouts", &none))
	assert.Empty(t, none)

	// Only the owner of the group writes, and only a JSON object
	path := "/personal/groups/" + sharedGroupID + "/layout"
	assert.Equal(t, http.StatusNotFound, scopeSend(t, f, boardUserID, http.MethodPut, path, `{"v":1,"cols":6}`))
	assert.Equal(t, http.StatusNotFound, scopeSend(t, f, boardUserID, http.MethodDelete, path, ""))
	assert.Equal(t, http.StatusBadRequest, scopeSend(t, f, boardAdminID, http.MethodPut, path, `[1,2]`))
	assert.Equal(t, http.StatusBadRequest, scopeSend(t, f, boardAdminID, http.MethodPut, path, `not json`))
	assert.Equal(t, http.StatusBadRequest, scopeSend(t, f, boardAdminID, http.MethodPut, path, `null`))
	assert.Equal(t, http.StatusNotFound, scopeSend(t, f, boardAdminID, http.MethodPut, "/personal/groups/not-a-uuid/layout", `{}`))
	assert.Equal(t, http.StatusRequestEntityTooLarge, scopeSend(t, f, boardAdminID, http.MethodPut, path,
		`{"notes":"`+strings.Repeat("x", maxGroupLayoutBytes)+`"}`))
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/layouts", &own))
	assert.Equal(t, 8, own[sharedGroupID].Cols, "refused writes change nothing")

	require.Equal(t, http.StatusOK, scopeSend(t, f, boardAdminID, http.MethodPut, path, `{"v":1,"cols":6}`))
	own = nil
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/layouts", &own))
	assert.Equal(t, 6, own[sharedGroupID].Cols)

	require.Equal(t, http.StatusOK, scopeSend(t, f, boardAdminID, http.MethodDelete, path, ""))
	own = nil
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/layouts", &own))
	assert.Equal(t, map[string]layoutDoc{privateGroupID: {V: 1, Cols: 12}}, own)

	// A stored document that does not parse is left out of the list
	_, err := f.db.Exec(`UPDATE group_layouts SET layout = '{broken' WHERE group_id = ?`, privateGroupID)
	require.NoError(t, err)
	own = nil
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, "/personal/layouts", &own))
	assert.Empty(t, own)
}
