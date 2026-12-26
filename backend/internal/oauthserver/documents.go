package oauthserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nimbus/backend/internal/utils"
)

// Limits for a client ID metadata document
const (
	maxDocumentBytes = 16 << 10 // the draft recommends 5 KB
	documentTimeout  = 5 * time.Second
	maxDocuments     = 100
	maxClientID      = 1024 // also of an app that registered itself

	defaultDocumentAge = time.Hour
	// The lower bound covers showing the request and answering it
	minDocumentAge = time.Minute
	maxDocumentAge = 24 * time.Hour
)

var (
	errBadClientID   = errors.New("invalid client ID")
	errDocumentFetch = errors.New("client metadata document could not be read")
	errBadDocument   = errors.New("client metadata document is invalid")
)

// documents fetches and remembers client ID metadata documents
type documents struct {
	http  *http.Client
	now   func() time.Time
	mu    sync.Mutex
	known map[string]knownDocument
}

type knownDocument struct {
	client  *client
	expires time.Time
}

// newDocumentClient returns the HTTP client for the documents. Whoever makes
// the link to the consent page chooses the URL, so it only connects to
// addresses on the internet and follows no redirects.
func newDocumentClient(resolver *net.Resolver) *http.Client {
	dialer := &net.Dialer{Timeout: documentTimeout, Control: utils.PublicIPControl, Resolver: resolver}
	return &http.Client{
		Timeout:       documentTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			// No Proxy: it would do the connecting, past the check on the address
			DialContext:            dialer.DialContext,
			DisableKeepAlives:      true,
			MaxResponseHeaderBytes: maxDocumentBytes,
		},
	}
}

// isDocumentID tells the URL of a metadata document from the ID of an app
// that registered itself
func isDocumentID(clientID string) bool {
	return strings.HasPrefix(clientID, "https://")
}

// parseDocumentID checks a client ID against section 3 of the draft
func parseDocumentID(clientID string) (*url.URL, error) {
	// Plain ASCII only: the user has to recognise the host
	if len(clientID) > maxClientID || strings.ContainsFunc(clientID, func(r rune) bool {
		return r <= ' ' || r > '~' || r == '\\' || r == '#'
	}) {
		return nil, errBadClientID
	}
	u, err := url.Parse(clientID)
	if err != nil || u.Scheme != "https" || u.User != nil || !hostPattern.MatchString(u.Hostname()) || len(u.Path) < 2 {
		return nil, errBadClientID
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return nil, errBadClientID
		}
	}
	return u, nil
}

// get returns the app behind a client ID that is a URL
func (d *documents) get(ctx context.Context, clientID string) (*client, error) {
	u, err := parseDocumentID(clientID)
	if err != nil {
		return nil, err
	}

	d.mu.Lock()
	known, ok := d.known[clientID]
	d.mu.Unlock()
	if ok && d.now().Before(known.expires) {
		return known.client, nil
	}

	found, age, err := d.fetch(ctx, u, clientID)
	if err != nil {
		return nil, err // never remembered: the next try may work
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.known) >= maxDocuments {
		clear(d.known) // a few apps in practice; the next use fetches again
	}
	d.known[found.id] = knownDocument{client: found, expires: d.now().Add(age)}
	return found, nil
}

func (d *documents) fetch(ctx context.Context, u *url.URL, clientID string) (*client, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, documentTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clientID, nil)
	if err != nil {
		return nil, 0, errBadClientID
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Nimbus")
	resp, err := d.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", errDocumentFetch, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("%w: status %d", errDocumentFetch, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDocumentBytes+1))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", errDocumentFetch, err)
	}
	if len(body) > maxDocumentBytes {
		return nil, 0, fmt.Errorf("%w: larger than %d bytes", errBadDocument, maxDocumentBytes)
	}

	var document struct {
		ClientID     string   `json:"client_id"`
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
		AuthMethod   string   `json:"token_endpoint_auth_method"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", errBadDocument, err)
	}
	name := cleanName(document.ClientName)
	switch {
	case document.ClientID != clientID:
		return nil, 0, fmt.Errorf("%w: it is for another client_id", errBadDocument)
	case name == "" || len(document.RedirectURIs) == 0:
		return nil, 0, fmt.Errorf("%w: client_name or redirect_uris is missing", errBadDocument)
	case document.AuthMethod != "" && document.AuthMethod != "none":
		// The app expects a check at the token endpoint that is not done here
		return nil, 0, fmt.Errorf("%w: only token_endpoint_auth_method none is supported", errBadDocument)
	}
	return &client{id: document.ClientID, name: name, host: u.Host, redirectURIs: document.RedirectURIs},
		documentAge(resp.Header, d.now()), nil
}

// documentAge is how long the server lets a document be kept, within bounds
func documentAge(header http.Header, now time.Time) time.Duration {
	age := defaultDocumentAge
	if expires, err := http.ParseTime(header.Get("Expires")); err == nil {
		age = expires.Sub(now)
	}
	for _, directive := range strings.Split(strings.ToLower(header.Get("Cache-Control")), ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(directive), "=")
		if name == "no-store" || name == "no-cache" {
			return minDocumentAge
		}
		if seconds, err := strconv.Atoi(value); name == "max-age" && err == nil {
			age = time.Duration(min(seconds, int(maxDocumentAge.Seconds()))) * time.Second
		}
	}
	return min(max(age, minDocumentAge), maxDocumentAge)
}
