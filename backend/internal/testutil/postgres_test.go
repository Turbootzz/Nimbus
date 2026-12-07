package testutil

import (
	"net"
	"testing"
	"time"
)

// A server that accepts the connection and never answers would hold a ping
// without a connect timeout forever
func TestOpenPostgresGivesUpOnASilentServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
		}
	}()

	start := time.Now()
	database, err := OpenPostgres("postgres://nobody@"+listener.Addr().String()+"/none?sslmode=disable", 300*time.Millisecond, 200*time.Millisecond)
	if err == nil {
		database.Close()
		t.Fatal("a server that never answers was accepted")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("gave up after %s, want about 0.5s", elapsed)
	}
}
