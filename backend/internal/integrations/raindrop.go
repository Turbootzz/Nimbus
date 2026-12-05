package integrations

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/nimbus/backend/internal/models"
)

// raindrop reads the bookmarks of a Raindrop.io account. Its actions copy
// them to the dashboard; the server does that work (see
// services.RaindropSync), this kind only talks to the API.
type raindrop struct{}

func init() { Register(raindrop{}) }

func (raindrop) Kind() string { return "raindrop" }

const (
	// The API returns 50 bookmarks a page at most
	raindropPageSize = 50
	// 40 pages are 2000 bookmarks
	raindropMaxPages = 40
)

// Raindrop collection IDs with a meaning
const (
	RaindropAllCollections = 0
	RaindropUnsorted       = -1
)

func (raindrop) Meta() Meta {
	return Meta{
		Name:        "Raindrop.io",
		Icon:        "raindrop",
		DefaultPort: 443,
		// A test token from an app under Settings, Integrations
		AuthTypes: []string{models.IntegrationAuthToken},
		KPIs: []KPI{
			{Key: "bookmarks", Label: "Bookmarks"},
			{Key: "collections", Label: "Collections"},
		},
		Options: []Option{
			{
				Key:         "collection",
				Label:       "Collection ID",
				Help:        "Only the bookmarks of this collection. Leave empty for all.",
				Placeholder: "12345678",
				MaxLength:   12,
				Pattern:     `[0-9]+`,
			},
			{
				Key:         "auto",
				Label:       "Sync every 6 hours",
				Help:        "yes adds new bookmarks by itself. Run \"Adopt\" once before turning this on.",
				Placeholder: "no",
				MaxLength:   3,
				Pattern:     `yes|no`,
			},
		},
		URLHint:  "https://api.raindrop.io",
		ReadOnly: true,
	}
}

func (raindrop) Actions() []Action {
	return []Action{
		{
			Key:     "adopt",
			Label:   "Adopt",
			Confirm: "Link the bookmarks that already have a tile and ignore all others? Later syncs then only add bookmarks that are new.",
		},
		{
			Key:     "sync",
			Label:   "Sync",
			Confirm: "Add a tile for every bookmark that has none and was not removed before?",
		},
	}
}

func raindropAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+conn.Creds.Token) }
}

// RaindropCollection is the collection the integration reads: the one in
// its options, or all of them
func RaindropCollection(conn *Conn) int64 {
	id, err := strconv.ParseInt(conn.Option("collection"), 10, 64)
	if err != nil {
		return RaindropAllCollections
	}
	return id
}

// RaindropBookmark is one saved link
type RaindropBookmark struct {
	ID         int64  `json:"_id"`
	Title      string `json:"title"`
	Link       string `json:"link"`
	Excerpt    string `json:"excerpt"`
	Collection struct {
		ID int64 `json:"$id"`
	} `json:"collection"`
}

type raindropPage struct {
	Items []RaindropBookmark `json:"items"`
	Count int                `json:"count"`
}

func raindropBookmarksPage(ctx context.Context, conn *Conn, collection int64, page, perPage int) (*raindropPage, error) {
	path := fmt.Sprintf("/rest/v1/raindrops/%d?perpage=%d&page=%d", collection, perPage, page)
	var reply raindropPage
	if err := getJSON(ctx, conn, path, raindropAuth(conn), &reply); err != nil {
		return nil, err
	}
	return &reply, nil
}

// RaindropBookmarks returns the bookmarks of a collection, at most 2000
func RaindropBookmarks(ctx context.Context, conn *Conn, collection int64) ([]RaindropBookmark, error) {
	var bookmarks []RaindropBookmark
	for page := range raindropMaxPages {
		reply, err := raindropBookmarksPage(ctx, conn, collection, page, raindropPageSize)
		if err != nil {
			return nil, err
		}
		bookmarks = append(bookmarks, reply.Items...)
		if len(reply.Items) < raindropPageSize {
			break
		}
	}
	return bookmarks, nil
}

// RaindropCollections returns the titles of all collections by ID, nested
// ones included
func RaindropCollections(ctx context.Context, conn *Conn) (map[int64]string, error) {
	titles := map[int64]string{}
	for _, path := range []string{"/rest/v1/collections", "/rest/v1/collections/childrens"} {
		var reply struct {
			Items []struct {
				ID    int64  `json:"_id"`
				Title string `json:"title"`
			} `json:"items"`
		}
		if err := getJSON(ctx, conn, path, raindropAuth(conn), &reply); err != nil {
			return nil, err
		}
		for _, item := range reply.Items {
			titles[item.ID] = item.Title
		}
	}
	return titles, nil
}

func (raindrop) Test(ctx context.Context, conn *Conn) error {
	_, err := raindropBookmarksPage(ctx, conn, RaindropCollection(conn), 0, 1)
	return err
}

func (raindrop) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	page, err := raindropBookmarksPage(ctx, conn, RaindropCollection(conn), 0, 1)
	if err != nil {
		return nil, err
	}
	collections, err := RaindropCollections(ctx, conn)
	if err != nil {
		return nil, err
	}
	return &Payload{KPIs: map[string]any{
		"bookmarks":   page.Count,
		"collections": len(collections),
	}}, nil
}

// Run is only reached on a server that has no sync service wired in
func (raindrop) Run(context.Context, *Conn, string) (string, error) {
	return "", errors.New("syncing is not available on this server")
}
