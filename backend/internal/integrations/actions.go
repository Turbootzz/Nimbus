package integrations

import "context"

// Personal fork: kinds that can do something on request, not only read
// (docs/PERSONAL.md). The dashboard shows an action as a button.

// Action is one thing a kind can do
type Action struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Confirm is the question to ask before running it; empty runs at once
	Confirm string `json:"confirm,omitempty"`
}

// Actor is implemented by kinds with actions. Run returns a short message
// for the user. A kind with actions must not be ReadOnly when its actions
// send anything but GET.
type Actor interface {
	Actions() []Action
	Run(ctx context.Context, conn *Conn, action string) (string, error)
}

// ActionsOf returns the actions of a kind; none for a kind without any
func ActionsOf(impl Integration) []Action {
	if actor, ok := impl.(Actor); ok {
		return actor.Actions()
	}
	return nil
}

// HasAction reports whether a kind has the action
func HasAction(impl Integration, key string) bool {
	for _, action := range ActionsOf(impl) {
		if action.Key == key {
			return true
		}
	}
	return false
}

// ActorKinds lists the kinds that have actions
func ActorKinds() []string {
	var kinds []string
	for _, meta := range Kinds() {
		if len(meta.Actions) > 0 {
			kinds = append(kinds, meta.Kind)
		}
	}
	return kinds
}
