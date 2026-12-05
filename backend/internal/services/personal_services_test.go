package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/integrations"
	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeRaindropStore is the links, services and groups of one user
type fakeRaindropStore struct {
	handled  map[int64]*string
	services []*models.Service
	groups   []*models.Group
}

func (f *fakeRaindropStore) Handled(context.Context, string) (map[int64]bool, error) {
	handled := map[int64]bool{}
	for id := range f.handled {
		handled[id] = true
	}
	return handled, nil
}

func (f *fakeRaindropStore) Link(_ context.Context, _ string, raindropID int64, _ string, serviceID *string) error {
	if _, done := f.handled[raindropID]; !done {
		f.handled[raindropID] = serviceID
	}
	return nil
}

func (f *fakeRaindropStore) GetAllByUserID(context.Context, string) ([]*models.Service, error) {
	return f.services, nil
}

func (f *fakeRaindropStore) Create(_ context.Context, service *models.Service) error {
	service.ID = fmt.Sprintf("new-%d", len(f.services)+1)
	f.services = append(f.services, service)
	return nil
}

func (f *fakeRaindropStore) GetAllOnDefaultBoard(context.Context, string) ([]*models.Group, error) {
	return f.groups, nil
}

// fakeRaindropGroups lets the store create groups under another method name
type fakeRaindropGroups struct{ *fakeRaindropStore }

func (f fakeRaindropGroups) Create(_ context.Context, group *models.Group) error {
	group.ID = "group-" + strings.ToLower(group.Name)
	f.groups = append(f.groups, group)
	return nil
}

// raindropServer serves bookmarks {id, title, link, collection} and two collections
func raindropServer(t *testing.T, bookmarks *[]string) *integrations.Conn {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/rest/v1/raindrops/"):
			items := *bookmarks
			if r.URL.Query().Get("page") != "0" {
				items = nil
			}
			fmt.Fprintf(w, `{"items":[%s],"count":%d}`, strings.Join(items, ","), len(*bookmarks))
		case r.URL.Path == "/rest/v1/collections":
			fmt.Fprint(w, `{"items":[{"_id":7,"title":"Seguridad"}]}`)
		case r.URL.Path == "/rest/v1/collections/childrens":
			fmt.Fprint(w, `{"items":[{"_id":8,"title":"IA"}]}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	return &integrations.Conn{BaseURL: server.URL, Creds: models.IntegrationCredentials{Token: "token"}, Client: http.DefaultClient, State: &integrations.State{}}
}

func bookmark(id int, title, link string, collection int) string {
	return fmt.Sprintf(`{"_id":%d,"title":%q,"link":%q,"excerpt":"","collection":{"$id":%d}}`, id, title, link, collection)
}

func TestRaindropSync(t *testing.T) {
	bookmarks := []string{
		bookmark(1, "Shodan", "https://www.shodan.io/", 7),
		bookmark(2, "Removed earlier", "https://removed.example.com", 7),
		bookmark(3, "URLScan", "https://urlscan.io", 7),
	}
	conn := raindropServer(t, &bookmarks)
	store := &fakeRaindropStore{
		handled: map[int64]*string{},
		// Shodan has a tile already, written a little differently
		services: []*models.Service{{ID: "s-shodan", UserID: "user-1", Name: "Shodan", URL: "http://shodan.io"}},
		groups:   []*models.Group{{ID: "group-seguridad", Name: "seguridad"}},
	}
	sync := NewRaindropSync(store, store, fakeRaindropGroups{store})
	integration := &models.Integration{ID: "i-1", UserID: "user-1", Kind: "raindrop"}
	ctx := context.Background()

	// Adopt: what has a tile is linked, everything else is ignored for good
	message, err := sync.Run(ctx, integration, conn, "adopt")
	require.NoError(t, err)
	assert.Equal(t, "0 added, 1 linked to tiles that were there, 2 ignored.", message)
	assert.Len(t, store.services, 1)
	require.NotNil(t, store.handled[1])
	assert.Equal(t, "s-shodan", *store.handled[1])
	assert.Nil(t, store.handled[2])

	// A sync right after adds nothing: it does not bring back what was ignored
	message, err = sync.Run(ctx, integration, conn, "sync")
	require.NoError(t, err)
	assert.Equal(t, "0 added, 0 linked to tiles that were there, 0 ignored.", message)
	assert.Len(t, store.services, 1)

	// New bookmarks become tiles in the group of their collection
	bookmarks = append(bookmarks,
		bookmark(4, "VirusTotal", "https://www.virustotal.com", 7),
		bookmark(5, "Claude", "https://claude.ai", 8),
		bookmark(6, "", "https://no-title.example.com/page", -1),
		bookmark(7, "A file", "file:///etc/passwd", 7),
		bookmark(8, "Shodan again", "https://shodan.io/#search", 7),
	)
	message, err = sync.Run(ctx, integration, conn, "sync")
	require.NoError(t, err)
	assert.Equal(t, "3 added, 1 linked to tiles that were there, 0 ignored, 1 skipped (not a web link).", message)

	byName := map[string]*models.Service{}
	for _, service := range store.services {
		byName[service.Name] = service
	}
	virusTotal := byName["VirusTotal"]
	require.NotNil(t, virusTotal)
	assert.Equal(t, "user-1", virusTotal.UserID)
	assert.False(t, virusTotal.MonitoringEnabled, "a bookmark is a link, not a monitored service")
	assert.Equal(t, "group-seguridad", *virusTotal.GroupID, "the existing group, whatever its case")
	assert.Equal(t, "group-ia", *byName["Claude"].GroupID, "a new group for a new collection")
	assert.Equal(t, "group-raindrop", *byName["https://no-title.example.com/page"].GroupID, "no collection: the fallback group")
	for _, group := range store.groups {
		if group.ID == "group-ia" {
			assert.Equal(t, models.TileStyleChips, group.TileStyle)
		}
	}

	// A third sync is a no-op, and so is one after a tile was deleted
	store.services = store.services[:1]
	message, err = sync.Run(ctx, integration, conn, "sync")
	require.NoError(t, err)
	assert.Equal(t, "0 added, 0 linked to tiles that were there, 0 ignored.", message)
	assert.Len(t, store.services, 1)

	_, err = sync.Run(ctx, integration, conn, "purge")
	assert.Error(t, err)
}

func TestSameLink(t *testing.T) {
	same := [][2]string{
		{"https://www.shodan.io/", "http://shodan.io"},
		{"https://Example.com/a/", "https://example.com/a"},
		{"https://example.com/a#top", "https://example.com/a"},
	}
	for _, pair := range same {
		assert.Equal(t, sameLink(pair[0]), sameLink(pair[1]), pair[0])
	}
	different := [][2]string{
		{"https://example.com/a", "https://example.com/b"},
		{"https://example.com/a?x=1", "https://example.com/a?x=2"},
		{"https://one.example.com", "https://two.example.com"},
	}
	for _, pair := range different {
		assert.NotEqual(t, sameLink(pair[0]), sameLink(pair[1]), pair[0])
	}
}

// fakeReleaseStore keeps the release rows in memory
type fakeReleaseStore struct {
	due   []models.ServiceRelease
	saved map[string][3]string // service -> version, url, error
}

func (f *fakeReleaseStore) ListDue(_ context.Context, _ time.Time, limit int) ([]models.ServiceRelease, error) {
	return f.due[:min(limit, len(f.due))], nil
}

func (f *fakeReleaseStore) SaveCheck(_ context.Context, serviceID, version, url, lastError string, _ time.Time) error {
	f.saved[serviceID] = [3]string{version, url, lastError}
	return nil
}

func TestReleaseChecker(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		assert.Equal(t, "application/vnd.github+json", r.Header.Get("Accept"))
		switch r.URL.Path {
		case "/repos/Kareadita/Kavita/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v0.9.0", "html_url": "https://github.com/Kareadita/Kavita/releases/tag/v0.9.0", "prerelease": false})
		case "/repos/someone/no-releases/releases/latest":
			w.WriteHeader(http.StatusNotFound)
		case "/repos/someone/limited/releases/latest":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(server.Close)
	old := githubAPIURL
	githubAPIURL = server.URL
	t.Cleanup(func() { githubAPIURL = old })

	store := &fakeReleaseStore{
		saved: map[string][3]string{},
		due: []models.ServiceRelease{
			{ServiceID: "kavita", Repo: "Kareadita/Kavita"},
			{ServiceID: "none", Repo: "someone/no-releases"},
			{ServiceID: "limited", Repo: "someone/limited"},
			{ServiceID: "broken", Repo: "someone/broken"},
		},
	}
	checker := NewReleaseChecker(store)
	checked, err := checker.CheckDue(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 4, checked)
	assert.Equal(t, 4, requests)

	assert.Equal(t, [3]string{"v0.9.0", "https://github.com/Kareadita/Kavita/releases/tag/v0.9.0", ""}, store.saved["kavita"])
	assert.Equal(t, [3]string{"", "", "the repository has no releases"}, store.saved["none"])
	assert.Contains(t, store.saved["limited"][2], "request limit")
	assert.Contains(t, store.saved["broken"][2], "status 500")
}
