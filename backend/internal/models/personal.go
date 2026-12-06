package models

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Personal fork: tags, subgroups and release tracking (docs/PERSONAL.md)

const (
	// MaxServiceTags is how many tags one service can carry
	MaxServiceTags = 10
	maxTagLength   = 30
)

var serviceTag = regexp.MustCompile(`^[\p{L}\p{N}_\-]+$`)

// NormalizeTags cleans a list of tags: lower case, without a leading #,
// without duplicates, sorted. It reports a tag that can't be one.
func NormalizeTags(tags []string) ([]string, error) {
	seen := map[string]bool{}
	clean := []string{}
	for _, tag := range tags {
		tag = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(tag), "#"))
		if tag == "" || seen[tag] {
			continue
		}
		if len([]rune(tag)) > maxTagLength || !serviceTag.MatchString(tag) {
			return nil, errors.New("A tag is up to 30 letters, digits, - or _, without spaces")
		}
		seen[tag] = true
		clean = append(clean, tag)
	}
	if len(clean) > MaxServiceTags {
		return nil, errors.New("A service can have 10 tags at most")
	}
	sort.Strings(clean)
	return clean, nil
}

// ServiceRelease is the GitHub repository of the app behind a service and
// the newest release seen there
type ServiceRelease struct {
	ServiceID     string     `json:"service_id"`
	Repo          string     `json:"repo"`
	LatestVersion string     `json:"latest_version"`
	LatestURL     string     `json:"latest_url"`
	SeenVersion   string     `json:"seen_version"`
	CheckedAt     *time.Time `json:"checked_at"`
	LastError     string     `json:"last_error"`
	// UpdateAvailable is derived: a release newer than the acknowledged one
	UpdateAvailable bool `json:"update_available"`
}

// Derive fills in the fields that follow from the stored ones
func (r *ServiceRelease) Derive() {
	r.UpdateAvailable = r.LatestVersion != "" && r.SeenVersion != "" && r.LatestVersion != r.SeenVersion
}

var githubRepo = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9\-]{0,38}/[A-Za-z0-9._\-]{1,100}$`)

// NormalizeGitHubRepo accepts owner/name or a github.com URL and returns
// owner/name; "" for an empty input, which means no repository
func NormalizeGitHubRepo(input string) (string, error) {
	repo := strings.TrimSpace(input)
	if repo == "" {
		return "", nil
	}
	for _, prefix := range []string{"https://", "http://", "www.", "github.com/"} {
		repo = strings.TrimPrefix(repo, prefix)
	}
	repo = strings.TrimSuffix(strings.TrimSuffix(repo, "/"), ".git")
	// A URL may go on after the name: /releases, /tree/main
	if parts := strings.Split(repo, "/"); len(parts) > 2 {
		repo = parts[0] + "/" + parts[1]
	}
	if !githubRepo.MatchString(repo) || strings.Contains(repo, "..") {
		return "", errors.New("The repository looks like owner/name, as on GitHub")
	}
	return repo, nil
}

// SessionRoleGuest is the role in the session of a LAN guest: someone on
// the home network who was let in without a password. It exists in sessions
// only, never in the users table, and such a session can only read.
const SessionRoleGuest = "guest"

// PersonalTileStyles are the tile styles of the personal fork, on top of
// upstream's cards and chips (docs/PERSONAL.md). The frontend draws them;
// here they are only names a group may carry. Migration 900006 lists the
// same names in the check on groups.tile_style.
var PersonalTileStyles = []string{
	"list", "icons", "compact", "monitor", "banner", "dock",
	"pill", "status", "detail", "featured", "table", "actions",
}

func isPersonalTileStyle(style string) bool {
	for _, known := range PersonalTileStyles {
		if style == known {
			return true
		}
	}
	return false
}
