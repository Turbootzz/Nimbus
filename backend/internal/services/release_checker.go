package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/utils"
)

// Personal fork (docs/PERSONAL.md): looks up the newest GitHub release of
// the app behind a service, for the apps no image watcher sees.

// githubAPIURL is a variable so tests can point it at a fake server
var githubAPIURL = "https://api.github.com"

const (
	// A repository is looked at this often. GitHub allows 60 requests an
	// hour without a token; ReleaseBatch a run stays well below that.
	ReleaseCheckEvery = 6 * time.Hour
	ReleaseBatch      = 20
	releaseTimeout    = 10 * time.Second
	maxReleaseBody    = 1 << 20
	maxVersionLength  = 80
)

// ReleaseStore is what the checker reads and writes
type ReleaseStore interface {
	ListDue(ctx context.Context, before time.Time, limit int) ([]models.ServiceRelease, error)
	SaveCheck(ctx context.Context, serviceID, version, url, lastError string, at time.Time) error
}

// ReleaseChecker asks GitHub for the newest release of tracked repositories
type ReleaseChecker struct {
	store  ReleaseStore
	client *http.Client
}

func NewReleaseChecker(store ReleaseStore) *ReleaseChecker {
	return &ReleaseChecker{store: store, client: utils.NewSafeClient(true, releaseTimeout)}
}

// errNoRelease means the repository exists without a published release
var errNoRelease = errors.New("the repository has no releases")

// LatestRelease returns the tag and page of the newest release of a
// repository (owner/name), without pre-releases and drafts
func (c *ReleaseChecker) LatestRelease(ctx context.Context, repo string) (version, page string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPIURL+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Nimbus-ReleaseCheck/1.0")
	resp, err := c.client.Do(req)
	if err != nil {
		return "", "", utils.WithoutURL(err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return "", "", errNoRelease
	case http.StatusForbidden, http.StatusTooManyRequests:
		return "", "", errors.New("GitHub's request limit was reached; it is tried again later")
	default:
		return "", "", fmt.Errorf("GitHub answered with status %d", resp.StatusCode)
	}
	var release struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseBody)).Decode(&release); err != nil || release.TagName == "" {
		return "", "", errors.New("GitHub's answer could not be read")
	}
	if len(release.TagName) > maxVersionLength {
		release.TagName = release.TagName[:maxVersionLength]
	}
	return release.TagName, release.HTMLURL, nil
}

// CheckDue looks at the repositories that are due and returns how many it
// looked at. One that fails keeps its last known version.
func (c *ReleaseChecker) CheckDue(ctx context.Context) (int, error) {
	due, err := c.store.ListDue(ctx, time.Now().Add(-ReleaseCheckEvery), ReleaseBatch)
	if err != nil {
		return 0, err
	}
	for _, release := range due {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		c.check(ctx, release.ServiceID, release.Repo)
	}
	return len(due), nil
}

// Check looks at one repository now
func (c *ReleaseChecker) Check(ctx context.Context, serviceID, repo string) {
	c.check(ctx, serviceID, repo)
}

func (c *ReleaseChecker) check(ctx context.Context, serviceID, repo string) {
	version, page, err := c.LatestRelease(ctx, repo)
	lastError := ""
	if err != nil {
		lastError = err.Error()
	}
	if saveErr := c.store.SaveCheck(ctx, serviceID, version, page, lastError, time.Now()); saveErr != nil {
		log.Printf("Failed to save the release check of service %s: %v", serviceID, saveErr)
	}
}
