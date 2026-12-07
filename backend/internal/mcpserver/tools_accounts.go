package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nimbus/backend/internal/models"
)

// Personal fork (docs/PERSONAL.md): the accounts the user signs in to their
// services with. A label, an email and a color each, and which service uses
// which; never a password. They are one document of the REST API
// (/login-accounts), read and written here as the caller, like the rest of
// tools_manage.go.

const (
	maxLoginAccounts  = 50
	maxAccountName    = 40
	maxAccountEmail   = 254
	loginAccountsPath = "/login-accounts"
)

// What a new account is painted with until the user picks a color
var accountColors = []string{"#f59e0b", "#22c55e", "#0ea5e9", "#8b5cf6", "#ec4899", "#64748b", "#ef4444", "#14b8a6"}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// accountEntry is one account as the document keeps it
type accountEntry struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Color string `json:"color"`
}

// accountsDoc is the document: the accounts, and the account of each
// service that has one, by service ID
type accountsDoc struct {
	V        int               `json:"v"`
	Accounts []accountEntry    `json:"accounts"`
	Services map[string]string `json:"services"`
}

// AccountInfo is an account and the services signed in to with it
type AccountInfo struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Email    string   `json:"email"`
	Color    string   `json:"color"`
	Services []string `json:"services" jsonschema:"names of the services of the default board signed in to with it"`
}

// AccountsInfo is the list of accounts of the caller
type AccountsInfo struct {
	Accounts   []AccountInfo `json:"accounts"`
	Unassigned int           `json:"unassigned" jsonschema:"services of the default board with no account"`
}

type accountInput struct {
	ID    string `json:"id,omitempty" jsonschema:"the ID of an account that exists, to change it and keep its services; empty for a new one"`
	Name  string `json:"name" jsonschema:"a short label, like Games"`
	Email string `json:"email"`
	Color string `json:"color,omitempty" jsonschema:"hex, like #22c55e; one is chosen when empty"`
}

type setAccountsInput struct {
	Accounts []accountInput `json:"accounts" jsonschema:"the whole list: an account that is left out is removed, and its services are left with none"`
}

type assignAccountInput struct {
	Account  string   `json:"account,omitempty" jsonschema:"account ID, name or email; empty takes the account off the services"`
	Services []string `json:"services,omitempty" jsonschema:"service IDs or names, up to 100"`
	Group    string   `json:"group,omitempty" jsonschema:"a tab or a section, by ID or name: every service in it and, for a tab, in its sections"`
}

func (t *tools) registerAccounts(server *mcp.Server) {
	no := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_login_accounts",
		Description: "The accounts the user signs in to their services with: a label and an email each (never a password), and the services that use each one.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, t.getLoginAccounts)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "set_login_accounts",
		Description: "Replace the list of accounts the user signs in with. Send the whole list, with the id of the ones that stay. Needs the write:services scope.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true},
	}, t.setLoginAccounts)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "assign_login_account",
		Description: "Say which account the user signs in with to some services of the default board: the ones listed, or every one in a group. Needs the write:services scope.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true},
	}, t.assignLoginAccount)
}

// loginAccounts reads the document of the caller. One that was never
// saved, or that is not version 1, reads as empty.
func (t *tools) loginAccounts(ctx context.Context, who caller) (accountsDoc, error) {
	var doc accountsDoc
	if err := t.api(ctx, who, http.MethodGet, loginAccountsPath, nil, &doc); err != nil {
		return accountsDoc{}, err
	}
	if doc.V != 1 {
		doc = accountsDoc{}
	}
	doc.V = 1
	if doc.Accounts == nil {
		doc.Accounts = []accountEntry{}
	}
	known := map[string]bool{}
	for _, account := range doc.Accounts {
		known[account.ID] = true
	}
	services := map[string]string{}
	for serviceID, accountID := range doc.Services {
		if known[accountID] {
			services[serviceID] = accountID
		}
	}
	doc.Services = services
	return doc, nil
}

// accountsInfo is the document as the tools answer it: each account with
// the names of its services
func (t *tools) accountsInfo(ctx context.Context, who caller, doc accountsDoc) (AccountsInfo, error) {
	services, _, err := t.userServices(ctx, who.userID, "")
	if err != nil {
		return AccountsInfo{}, err
	}
	names := map[string][]string{}
	unassigned := 0
	for _, service := range services {
		if accountID, assigned := doc.Services[service.ID]; assigned {
			names[accountID] = append(names[accountID], service.Name)
		} else {
			unassigned++
		}
	}
	out := AccountsInfo{Accounts: make([]AccountInfo, 0, len(doc.Accounts)), Unassigned: unassigned}
	for _, account := range doc.Accounts {
		used := names[account.ID]
		if used == nil {
			used = []string{}
		}
		sort.Strings(used)
		out.Accounts = append(out.Accounts, AccountInfo{ID: account.ID, Name: account.Name, Email: account.Email, Color: account.Color, Services: used})
	}
	return out, nil
}

func (t *tools) getLoginAccounts(ctx context.Context, req *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, AccountsInfo, error) {
	who, err := reader(req)
	if err != nil {
		return nil, AccountsInfo{}, err
	}
	doc, err := t.loginAccounts(ctx, who)
	if err != nil {
		return nil, AccountsInfo{}, err
	}
	out, err := t.accountsInfo(ctx, who, doc)
	return nil, out, err
}

func (t *tools) setLoginAccounts(ctx context.Context, req *mcp.CallToolRequest, in setAccountsInput) (*mcp.CallToolResult, AccountsInfo, error) {
	who, err := writer(req)
	if err != nil {
		return nil, AccountsInfo{}, err
	}
	if len(in.Accounts) > maxLoginAccounts {
		return nil, AccountsInfo{}, fmt.Errorf("at most %d accounts", maxLoginAccounts)
	}
	doc, err := t.loginAccounts(ctx, who)
	if err != nil {
		return nil, AccountsInfo{}, err
	}
	existing := map[string]bool{}
	for _, account := range doc.Accounts {
		existing[account.ID] = true
	}
	taken := map[string]bool{}
	for _, given := range in.Accounts {
		if id := strings.TrimSpace(given.ID); id != "" {
			if !existing[id] {
				return nil, AccountsInfo{}, fmt.Errorf("there is no account with the id %q; leave the id empty for a new one", id)
			}
			if taken[id] {
				return nil, AccountsInfo{}, fmt.Errorf("the id %q is given twice", id)
			}
			taken[id] = true
		}
	}
	next := make([]accountEntry, 0, len(in.Accounts))
	counter := 0
	for i, given := range in.Accounts {
		name, email, color := strings.TrimSpace(given.Name), strings.TrimSpace(given.Email), strings.TrimSpace(given.Color)
		switch {
		case name == "" || len(name) > maxAccountName:
			return nil, AccountsInfo{}, fmt.Errorf("account %d needs a name of at most %d characters", i+1, maxAccountName)
		case !strings.Contains(email, "@") || strings.ContainsAny(email, " \t\n") || len(email) > maxAccountEmail:
			return nil, AccountsInfo{}, fmt.Errorf("%q is not an email address", email)
		case color != "" && !hexColor.MatchString(color):
			return nil, AccountsInfo{}, fmt.Errorf("%q is not a color like #22c55e", color)
		}
		if color == "" {
			color = accountColors[i%len(accountColors)]
		}
		id := strings.TrimSpace(given.ID)
		for id == "" {
			counter++
			if candidate := "a" + strconv.Itoa(counter); !existing[candidate] && !taken[candidate] {
				id = candidate
				taken[id] = true
			}
		}
		next = append(next, accountEntry{ID: id, Name: name, Email: email, Color: strings.ToLower(color)})
	}
	// The services of an account that is gone are left with none
	for serviceID, accountID := range doc.Services {
		if !taken[accountID] {
			delete(doc.Services, serviceID)
		}
	}
	doc.Accounts = next
	if err := t.api(ctx, who, http.MethodPut, loginAccountsPath, doc, nil); err != nil {
		return nil, AccountsInfo{}, err
	}
	out, err := t.accountsInfo(ctx, who, doc)
	return nil, out, err
}

// accountIn resolves an ID, a name or an email (case-insensitive) to one
// of the accounts
func accountIn(accounts []accountEntry, ref string) (accountEntry, error) {
	var matches []accountEntry
	for _, account := range accounts {
		if account.ID == ref {
			return account, nil
		}
		if strings.EqualFold(account.Name, ref) || strings.EqualFold(account.Email, ref) {
			matches = append(matches, account)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		names := make([]string, 0, len(accounts))
		for _, account := range accounts {
			names = append(names, account.Name)
		}
		if len(names) == 0 {
			return accountEntry{}, errors.New("there are no accounts yet: create them with set_login_accounts")
		}
		return accountEntry{}, fmt.Errorf("no account is called %q; there are: %s", ref, strings.Join(names, ", "))
	}
	return accountEntry{}, fmt.Errorf("%d accounts match %q; use the id", len(matches), ref)
}

func (t *tools) assignLoginAccount(ctx context.Context, req *mcp.CallToolRequest, in assignAccountInput) (*mcp.CallToolResult, AccountsInfo, error) {
	who, err := writer(req)
	if err != nil {
		return nil, AccountsInfo{}, err
	}
	group := strings.TrimSpace(in.Group)
	if len(in.Services) == 0 && group == "" {
		return nil, AccountsInfo{}, errors.New("give the services, or a group")
	}
	if len(in.Services) > maxBatch {
		return nil, AccountsInfo{}, fmt.Errorf("at most %d services at a time", maxBatch)
	}
	doc, err := t.loginAccounts(ctx, who)
	if err != nil {
		return nil, AccountsInfo{}, err
	}
	accountID := ""
	if ref := strings.TrimSpace(in.Account); ref != "" {
		account, err := accountIn(doc.Accounts, ref)
		if err != nil {
			return nil, AccountsInfo{}, err
		}
		accountID = account.ID
	}
	services, _, err := t.userServices(ctx, who.userID, "")
	if err != nil {
		return nil, AccountsInfo{}, err
	}
	// Everything is resolved before anything is written
	var chosen []*models.Service
	for _, ref := range in.Services {
		service, err := findService(services, ref)
		if err != nil {
			return nil, AccountsInfo{}, err
		}
		chosen = append(chosen, service)
	}
	if group != "" {
		inGroup, err := t.servicesOfGroup(ctx, who, services, group)
		if err != nil {
			return nil, AccountsInfo{}, err
		}
		chosen = append(chosen, inGroup...)
	}
	for _, service := range chosen {
		if accountID == "" {
			delete(doc.Services, service.ID)
		} else {
			doc.Services[service.ID] = accountID
		}
	}
	if err := t.api(ctx, who, http.MethodPut, loginAccountsPath, doc, nil); err != nil {
		return nil, AccountsInfo{}, err
	}
	out, err := t.accountsInfo(ctx, who, doc)
	return nil, out, err
}

// servicesOfGroup are the services in a group and, when it is a tab, in
// the sections inside it
func (t *tools) servicesOfGroup(ctx context.Context, who caller, services []*models.Service, ref string) ([]*models.Service, error) {
	group, err := t.findGroup(ctx, who.userID, ref)
	if err != nil {
		return nil, err
	}
	parents := map[string]string{}
	if err := t.api(ctx, who, http.MethodGet, "/groups/parents", nil, &parents); err != nil {
		return nil, err
	}
	var inside []*models.Service
	for _, service := range services {
		groupID := ""
		if service.GroupID != nil {
			groupID = *service.GroupID
		}
		switch {
		case groupID == group.ID, groupID == "" && group.IsDefault, groupID != "" && parents[groupID] == group.ID:
			inside = append(inside, service)
		}
	}
	return inside, nil
}
