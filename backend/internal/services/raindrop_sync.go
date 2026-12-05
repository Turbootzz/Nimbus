package services

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/nimbus/backend/internal/integrations"
	"github.com/nimbus/backend/internal/models"
)

// Personal fork (docs/PERSONAL.md): copies Raindrop bookmarks to the
// dashboard as tiles that are not monitored, one group per collection.
//
// A bookmark is handled once and never again: when it gets a tile, when
// "adopt" ignores it, and so also after its tile was deleted. That is what
// keeps a sync from bringing back what the user removed.

const (
	// raindropMaxNew is how many tiles one sync adds at most
	raindropMaxNew = 500
	// raindropFallbackGroup holds the bookmarks without a collection
	raindropFallbackGroup  = "Raindrop"
	raindropDescriptionLen = 200
)

// RaindropLinks remembers the handled bookmarks
type RaindropLinks interface {
	Handled(ctx context.Context, userID string) (map[int64]bool, error)
	Link(ctx context.Context, userID string, raindropID int64, url string, serviceID *string) error
}

// RaindropServices is what the sync needs of the services
type RaindropServices interface {
	GetAllByUserID(ctx context.Context, userID string) ([]*models.Service, error)
	Create(ctx context.Context, service *models.Service) error
}

// RaindropGroups is what the sync needs of the groups
type RaindropGroups interface {
	GetAllOnDefaultBoard(ctx context.Context, userID string) ([]*models.Group, error)
	Create(ctx context.Context, group *models.Group) error
}

// RaindropSync runs the actions of the Raindrop integration
type RaindropSync struct {
	// One run at a time: the periodic sync and a click at the same moment
	// would both add the same tiles
	mu       sync.Mutex
	links    RaindropLinks
	services RaindropServices
	groups   RaindropGroups
}

func NewRaindropSync(links RaindropLinks, services RaindropServices, groups RaindropGroups) *RaindropSync {
	return &RaindropSync{links: links, services: services, groups: groups}
}

// sameLink reduces a URL to what makes two bookmarks the same page: no
// scheme, no www., no trailing slash, no fragment, host in lower case
func sameLink(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	host := strings.TrimPrefix(strings.ToLower(parsed.Host), "www.")
	key := host + strings.TrimSuffix(parsed.EscapedPath(), "/")
	if parsed.RawQuery != "" {
		key += "?" + parsed.RawQuery
	}
	return key
}

func clipRunes(text string, max int) string {
	if utf8.RuneCountInString(text) <= max {
		return text
	}
	return string([]rune(text)[:max])
}

// Run is the ActionRunner of the raindrop kind: "adopt" links the bookmarks
// that already have a tile and ignores the rest, "sync" adds a tile for
// every bookmark not handled before.
func (s *RaindropSync) Run(ctx context.Context, integration *models.Integration, conn *integrations.Conn, action string) (string, error) {
	if action != "adopt" && action != "sync" {
		return "", errors.New("unknown action")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	userID := integration.UserID
	bookmarks, err := integrations.RaindropBookmarks(ctx, conn, integrations.RaindropCollection(conn))
	if err != nil {
		return "", err
	}
	handled, err := s.links.Handled(ctx, userID)
	if err != nil {
		return "", err
	}
	existing, err := s.services.GetAllByUserID(ctx, userID)
	if err != nil {
		return "", err
	}
	byLink := make(map[string]string, len(existing))
	for _, service := range existing {
		byLink[sameLink(service.URL)] = service.ID
	}

	var collections map[int64]string
	groupIDs := map[string]string{} // lower-case name -> group ID
	if action == "sync" {
		if collections, err = integrations.RaindropCollections(ctx, conn); err != nil {
			return "", err
		}
		groups, err := s.groups.GetAllOnDefaultBoard(ctx, userID)
		if err != nil {
			return "", err
		}
		for _, group := range groups {
			groupIDs[strings.ToLower(group.Name)] = group.ID
		}
	}

	var added, linked, ignored, skipped, left int
	for _, bookmark := range bookmarks {
		if handled[bookmark.ID] {
			continue
		}
		key := sameLink(bookmark.Link)
		if serviceID, ok := byLink[key]; ok {
			if err := s.links.Link(ctx, userID, bookmark.ID, bookmark.Link, &serviceID); err != nil {
				return "", err
			}
			linked++
			continue
		}
		if action == "adopt" {
			if err := s.links.Link(ctx, userID, bookmark.ID, bookmark.Link, nil); err != nil {
				return "", err
			}
			ignored++
			continue
		}
		if added >= raindropMaxNew {
			left++
			continue
		}

		// The tile first: a link that can't be one must not leave an empty group behind
		service, err := s.newTile(bookmark)
		if err != nil {
			// Not http, or too long. Handled, so it is not tried again on every sync.
			if linkErr := s.links.Link(ctx, userID, bookmark.ID, bookmark.Link, nil); linkErr != nil {
				return "", linkErr
			}
			skipped++
			continue
		}
		groupID, err := s.groupFor(ctx, userID, collections[bookmark.Collection.ID], groupIDs)
		if err != nil {
			return "", err
		}
		service.GroupID = &groupID
		service.UserID = userID
		if err := s.services.Create(ctx, service); err != nil {
			return "", fmt.Errorf("failed to add %q: %w", service.Name, err)
		}
		if err := s.links.Link(ctx, userID, bookmark.ID, bookmark.Link, &service.ID); err != nil {
			return "", err
		}
		byLink[key] = service.ID
		added++
	}

	message := fmt.Sprintf("%d added, %d linked to tiles that were there, %d ignored", added, linked, ignored)
	if skipped > 0 {
		message += fmt.Sprintf(", %d skipped (not a web link)", skipped)
	}
	if left > 0 {
		message += fmt.Sprintf(". %d more are waiting: run the sync again", left)
	}
	return message + ".", nil
}

// newTile builds the service of a bookmark: a link without monitoring,
// still without its owner and group
func (s *RaindropSync) newTile(bookmark integrations.RaindropBookmark) (*models.Service, error) {
	name := strings.TrimSpace(bookmark.Title)
	if name == "" {
		name = bookmark.Link
	}
	monitoring := false
	return NewServiceFromRequest(&models.ServiceCreateRequest{
		Name:              clipRunes(name, models.MaxServiceNameLen),
		URL:               strings.TrimSpace(bookmark.Link),
		Description:       clipRunes(strings.TrimSpace(bookmark.Excerpt), raindropDescriptionLen),
		CardSize:          models.CardSize1x1,
		MonitoringEnabled: &monitoring,
	})
}

// groupFor returns the group of a collection on the default board, making
// it as a row of chips when it is not there yet
func (s *RaindropSync) groupFor(ctx context.Context, userID, collection string, groupIDs map[string]string) (string, error) {
	name := clipRunes(strings.TrimSpace(collection), models.MaxGroupNameLen)
	if name == "" {
		name = raindropFallbackGroup
	}
	if id, ok := groupIDs[strings.ToLower(name)]; ok {
		return id, nil
	}
	group, err := NewGroupFromRequest(&models.GroupCreateRequest{Name: name, TileStyle: models.TileStyleChips})
	if err != nil {
		return "", err
	}
	group.UserID = userID
	if err := s.groups.Create(ctx, group); err != nil {
		return "", fmt.Errorf("failed to add the group %q: %w", name, err)
	}
	groupIDs[strings.ToLower(name)] = group.ID
	return group.ID, nil
}
