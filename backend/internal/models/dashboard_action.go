package models

import (
	"encoding/json"
	"time"
)

// DashboardActionRetention is how long a change made over MCP can be undone
const DashboardActionRetention = 7 * 24 * time.Hour

// Row is a database row as JSON values by column name
type Row map[string]json.RawMessage

// RowChange is one row an action changed, as it was before and after; nil
// when the row did not exist then
type RowChange struct {
	Table  string `json:"table"`
	ID     string `json:"id"`
	Before Row    `json:"before,omitempty"`
	After  Row    `json:"after,omitempty"`
}

// DashboardAction is one change an AI assistant made to a user's dashboard.
// Never return Changes to a client: they hold widget secrets and encrypted
// credentials.
type DashboardAction struct {
	ID        string
	UserID    string
	Client    string // the app that made it, as the user knows it
	Note      string // what the assistant said about it
	Changes   []RowChange
	CreatedAt time.Time
	UndoneAt  *time.Time
}

// Why undoing an action stops, or asks first
const (
	ConflictChanged       = "changed"         // edited again since
	ConflictInUse         = "in_use"          // other tiles use it now
	ConflictBoardNotEmpty = "board_not_empty" // things were added to the board since
	ConflictSlugTaken     = "slug_taken"      // another board has its address now
	ConflictLimit         = "limit"           // no room to put it back
)

// ActionConflict is something undoing an action would overwrite or can't do
type ActionConflict struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	// Blocking conflicts can't be forced
	Blocking bool `json:"blocking"`
}
