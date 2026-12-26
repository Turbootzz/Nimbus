package oauthserver

import (
	"net/http"
	"time"
)

// For the tests that sign in over HTTP (package oauthserver_test, because
// mcpserver imports this package)

// UseTransport fetches metadata documents with a transport of the test
func (s *Server) UseTransport(transport http.RoundTripper) {
	s.documents.http.Transport = transport
}

// UseClock replaces the time
func (s *Server) UseClock(now func() time.Time) {
	s.now, s.documents.now = now, now
}
