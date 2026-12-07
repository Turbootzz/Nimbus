package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nimbus/backend/internal/models"
	widgettypes "github.com/nimbus/backend/internal/widgets"
)

// Personal fork (docs/PERSONAL.md): tools that show how the dashboard is
// organized (tabs, sections, tiles, free layouts) and change it.
//
// They do not touch the database. Each one makes the requests the web page
// would make, against the REST API of this same server and with the token of
// the caller (Deps.API). So a tool can do what that token can do there and
// nothing else: the scopes, the ownership checks, the validation and the
// config-file lock are the ones of the API, in one place. They are only
// there when Deps.API is set.

// APIFunc runs one request against the REST API of this server
type APIFunc func(req *http.Request) (*http.Response, error)

// apiTimeoutMs is how long one request to the API may take
const apiTimeoutMs = 30000

// AppAPI runs the requests inside the app itself, with no network between:
// they go through its router and middleware like any other
func AppAPI(app *fiber.App) APIFunc {
	return func(req *http.Request) (*http.Response, error) {
		return app.Test(req, apiTimeoutMs)
	}
}

// DeleteAllowed reports whether MCP_ALLOW_DELETE=true turns on the tools
// that delete. They are off unless asked for.
func DeleteAllowed() bool {
	return os.Getenv("MCP_ALLOW_DELETE") == "true"
}

const manageInstructions = `

This Nimbus also has tools that show how the dashboard is organized and tools that change it. Where the lines above say everything is read-only, these lines win.

- get_structure shows a board as the user sees it: its tabs, the sections inside each tab and the tiles (services and widgets) in each one. Call it before changing anything, and again after a batch of changes.
- A tab is a group that is not inside another group. A section is a group inside a tab; groups nest one level. A tile is in a section because its group is that section.
- The tools that change the dashboard need a token with the write:services scope and work on the default board: add_service, update_service, move_service, move_services, set_service_tags, set_maintenance, create_group, update_group, move_group, set_layout and remove_layout.
- Only make the changes the user asked for. For a reorganization of many tiles or groups, tell the user the plan first, then say what was changed.
- Service URLs are listed without their query string and credentials. Never send "url" to update_service unless the user gives a new address: the stored one would lose that part.
- A tab can have a free layout (get_layout): a document that gives every section a width and every tile a cell. Without one the tab shows the standard grid. set_layout replaces the whole document, so read it first and send it back complete.
- Widgets can be read, not created, edited or moved from here.
- The user keeps the accounts they sign in to their services with (get_login_accounts): a label and an email each, never a password. assign_login_account says which one a service uses; set_login_accounts replaces the list. The emails are the user's own: use them only for what was asked.`

const deleteInstructions = `
- delete_service and delete_group delete for good; there is no undo. Use them only when the user asked to delete that very thing, and repeat its exact name in "confirm".`

const (
	// What the API of this server is called at from inside; the host is
	// never resolved
	apiBase        = "http://nimbus.internal/api/v1"
	maxAPIResponse = 8 << 20
	maxBatch       = 100
)

const readScopeNeeded = "this API token can't read the dashboard through the API; the tool needs the read:services or write:services scope"

// TileInfo is a service or a widget as it sits on a board
type TileInfo struct {
	Key  string   `json:"key" jsonschema:"service:<id> or widget:<id>; the name a free layout knows the tile by"`
	ID   string   `json:"id"`
	Kind string   `json:"kind" jsonschema:"service or widget"`
	Name string   `json:"name"`
	URL  string   `json:"url,omitempty" jsonschema:"without query string or credentials"`
	Size string   `json:"size,omitempty" jsonschema:"card size on the standard grid: 1x1, 2x1 or 2x2"`
	Tags []string `json:"tags,omitempty"`
}

// SectionInfo is a group inside a tab
type SectionInfo struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Color     string     `json:"color"`
	TileStyle string     `json:"tile_style"`
	TileCount int        `json:"tile_count"`
	Tiles     []TileInfo `json:"tiles,omitempty"`
}

// TabInfo is a group with a tab of its own, and the groups inside it
type TabInfo struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Color      string        `json:"color"`
	TileStyle  string        `json:"tile_style"`
	IsDefault  bool          `json:"is_default,omitempty" jsonschema:"the default group: it holds the tiles without a group and can't be deleted"`
	FreeLayout bool          `json:"free_layout" jsonschema:"true when the tab has a free layout (get_layout); false: the standard grid"`
	TileCount  int           `json:"tile_count" jsonschema:"tiles of the tab and of its sections"`
	Tiles      []TileInfo    `json:"tiles,omitempty" jsonschema:"tiles of the tab that are in none of its sections"`
	Sections   []SectionInfo `json:"sections,omitempty"`
}

// Structure is how a board is organized
type Structure struct {
	Board  string    `json:"board,omitempty"`
	Tabs   []TabInfo `json:"tabs"`
	Groups int       `json:"groups" jsonschema:"tabs and sections together"`
	Tiles  int       `json:"tiles"`
}

// GroupInfo is a group after a tool created or changed it
type GroupInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	TileStyle string `json:"tile_style"`
	Inside    string `json:"inside,omitempty" jsonschema:"the tab it is a section of; empty: it is a tab"`
}

// LayoutInfo is the free layout of a tab
type LayoutInfo struct {
	Tab    string `json:"tab"`
	TabID  string `json:"tab_id"`
	Layout any    `json:"layout,omitempty" jsonschema:"the layout document; left out when the tab has none and shows the standard grid"`
	Format string `json:"format" jsonschema:"what the fields of the document mean"`
}

// MoveFailure is a service a batch could not move
type MoveFailure struct {
	Service string `json:"service"`
	Error   string `json:"error"`
}

// MoveResult is what move_services did
type MoveResult struct {
	Group  string        `json:"group"`
	Moved  []string      `json:"moved"`
	Failed []MoveFailure `json:"failed,omitempty"`
}

// TagsResult is the tags of a service after set_service_tags
type TagsResult struct {
	Service string   `json:"service"`
	Tags    []string `json:"tags"`
}

// MaintenanceResult is what set_maintenance set
type MaintenanceResult struct {
	Service string `json:"service,omitempty" jsonschema:"empty: every service"`
	Minutes int    `json:"minutes"`
	Result  any    `json:"result,omitempty" jsonschema:"what the API answered: until when it lasts"`
}

// Deleted names what a delete tool removed
type Deleted struct {
	Deleted string `json:"deleted"`
	ID      string `json:"id"`
}

type structureInput struct {
	Board   string `json:"board,omitempty" jsonschema:"board name, slug or ID; default: the default board"`
	Tab     string `json:"tab,omitempty" jsonschema:"only the tab with this name or ID (or the tab a section with it is in)"`
	NoTiles bool   `json:"no_tiles,omitempty" jsonschema:"true leaves the tiles out and only counts them; for a first look at a large board"`
}

type updateServiceInput struct {
	Service     string  `json:"service" jsonschema:"service ID or name"`
	Name        *string `json:"name,omitempty" jsonschema:"new name"`
	URL         *string `json:"url,omitempty" jsonschema:"new http or https address. Leave it out unless the address itself changes: URLs are listed without their query string"`
	Description *string `json:"description,omitempty" jsonschema:"new text under the name; an empty text clears it"`
	Icon        *string `json:"icon,omitempty" jsonschema:"an emoji for the tile"`
	IconURL     *string `json:"icon_url,omitempty" jsonschema:"https address of an image for the tile, instead of an emoji"`
	CardSize    string  `json:"card_size,omitempty" jsonschema:"1x1, 2x1 or 2x2"`
	Monitored   *bool   `json:"monitored,omitempty" jsonschema:"false turns its health checks off, true turns them on"`
	Group       *string `json:"group,omitempty" jsonschema:"group to move it to (name or ID)"`
}

type moveServicesInput struct {
	Services []string `json:"services" jsonschema:"service IDs or names, up to 100"`
	Group    string   `json:"group" jsonschema:"group on the default board to move them to (name or ID)"`
}

type tagsInput struct {
	Service string   `json:"service" jsonschema:"service ID or name"`
	Tags    []string `json:"tags" jsonschema:"all the tags the service should have; an empty list removes them"`
}

type maintenanceInput struct {
	Service string `json:"service,omitempty" jsonschema:"service ID or name; left out: every service"`
	Minutes int    `json:"minutes" jsonschema:"how long from now, in minutes; 0 ends the maintenance"`
}

type createGroupInput struct {
	Name      string `json:"name" jsonschema:"up to 35 characters"`
	Inside    string `json:"inside,omitempty" jsonschema:"tab to make it a section of (name or ID); left out: a tab of its own"`
	Color     string `json:"color,omitempty" jsonschema:"#RRGGBB"`
	TileStyle string `json:"tile_style,omitempty" jsonschema:"how its tiles are drawn: cards (default), chips, list, icons, compact, monitor, banner, dock, pill, status, detail, featured, table or actions"`
}

type updateGroupInput struct {
	Group     string `json:"group" jsonschema:"group ID or name"`
	Name      string `json:"name,omitempty" jsonschema:"new name, up to 35 characters"`
	Color     string `json:"color,omitempty" jsonschema:"#RRGGBB"`
	TileStyle string `json:"tile_style,omitempty" jsonschema:"cards, chips, list, icons, compact, monitor, banner, dock, pill, status, detail, featured, table or actions"`
	Monitored *bool  `json:"monitored,omitempty" jsonschema:"false turns the health checks of all its services off"`
}

type moveGroupInput struct {
	Group  string  `json:"group" jsonschema:"group ID or name"`
	Inside *string `json:"inside,omitempty" jsonschema:"tab to put it in as a section (name or ID); an empty text makes it a tab of its own; left out: it stays where it is"`
	Before string  `json:"before,omitempty" jsonschema:"the group it goes in front of (name or ID): a tab to order tabs, a section of the same tab to order sections; left out: it keeps its place"`
}

type layoutInput struct {
	Tab string `json:"tab" jsonschema:"tab name or ID"`
}

type setLayoutInput struct {
	Tab    string         `json:"tab" jsonschema:"tab name or ID"`
	Layout map[string]any `json:"layout" jsonschema:"the whole layout document, as get_layout returns it"`
}

type deleteServiceInput struct {
	Service string `json:"service" jsonschema:"service ID or name"`
	Confirm string `json:"confirm" jsonschema:"the exact name of the service, to confirm"`
}

type deleteGroupInput struct {
	Group          string `json:"group" jsonschema:"group ID or name"`
	Confirm        string `json:"confirm" jsonschema:"the exact name of the group, to confirm"`
	DeleteServices bool   `json:"delete_services,omitempty" jsonschema:"true also deletes the services in the group; false (default) leaves them without a group, in the default one"`
}

const layoutFormat = `v: always 1. cols: columns of the page, 6, 8 or 12. row: height of a row, compact, normal or tall. ` +
	`order: section IDs in the order they are placed on the page. ` +
	`sections: by section ID, {width: columns of the page it takes (2 to cols), mode: "auto" (its tiles pack themselves, without gaps) or "free" (each tile stays in its cell), collapsed: true when folded, cells: true gives the tiles of a group whose tile style is not cards a cell each (chips, list, icons, compact, monitor, banner, pill, status, detail and actions; without it that style arranges them itself and they have no cells)}. ` +
	`tiles: by tile key (service:<id>, widget:<id> or note:<id>), {x, y: the cell, counted from 0 inside its section; w, h: columns and rows it takes, h up to 12; pin: true keeps other tiles from pushing it}. ` +
	`notes: [{id, section, text}], cards of text that exist only in the layout. ` +
	`widgetSections: true gives every widget of the tab a section of its own, whose ID is its tile key. ` +
	`A section ID is the ID of the group of the tab or of a group inside it. Which section a tile is in is its group, not the layout: move it with move_services. ` +
	`A tile the layout does not mention gets the first free cell, and what no longer exists is dropped when the page loads.`

func (t *tools) registerManage(server *mcp.Server) {
	if t.deps.API == nil {
		return
	}
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	no, yes := false, true
	change := &mcp.ToolAnnotations{DestructiveHint: &no}
	sameAgain := &mcp.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true}
	replaces := &mcp.ToolAnnotations{DestructiveHint: &yes, IdempotentHint: true}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_structure",
		Description: "How a board is organized: its tabs, the sections inside each tab, and the services and widgets in each one, in the order of the page. Needs a token with the read:services or write:services scope.",
		Annotations: readOnly,
	}, t.getStructure)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_layout",
		Description: "The free layout of a tab of the default board: the width and order of its sections and the cell of every tile. Without a layout in the answer, the tab shows the standard grid.",
		Annotations: readOnly,
	}, t.getLayout)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_service",
		Description: "Change a service of the default board: its name, address, description, icon, card size, monitoring or group. Only what is given changes. Needs the write:services scope.",
		Annotations: sameAgain,
	}, t.updateService)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "move_services",
		Description: "Move several services of the default board to one group (a tab or a section) at once. Needs the write:services scope.",
		Annotations: sameAgain,
	}, t.moveServices)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "set_service_tags",
		Description: "Set the tags of a service. The list replaces the ones it had. Needs the write:services scope.",
		Annotations: sameAgain,
	}, t.setServiceTags)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "set_maintenance",
		Description: "Put one service, or all of them, in maintenance for some minutes: no alerts and no offline status meanwhile. 0 minutes ends it. Needs the write:services scope.",
		Annotations: sameAgain,
	}, t.setMaintenance)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_group",
		Description: "Create a group on the default board: a tab, or a section inside a tab. Needs the write:services scope.",
		Annotations: change,
	}, t.createGroup)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_group",
		Description: "Change the name, color, tile style or monitoring of a group of the default board. Only what is given changes. Needs the write:services scope.",
		Annotations: sameAgain,
	}, t.updateGroup)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "move_group",
		Description: "Put a group inside a tab as a section, make a section a tab of its own, or change the order of tabs or sections. Its tiles go with it. Needs the write:services scope.",
		Annotations: sameAgain,
	}, t.moveGroup)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "set_layout",
		Description: "Save the free layout of a tab of the default board. Replaces the whole document: read it with get_layout, change it and send it back complete. On a tab without one, this starts it. Needs the write:services scope.",
		Annotations: replaces,
	}, t.setLayout)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "remove_layout",
		Description: "Remove the free layout of a tab: it goes back to the standard grid. The tiles stay; their cells, sizes in the layout and its notes are lost. Needs the write:services scope.",
		Annotations: replaces,
	}, t.removeLayout)

	t.registerAccounts(server)

	if !t.deps.AllowDelete {
		return
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "delete_service",
		Description: "Delete a service of the default board for good, with its history. There is no undo. Needs the write:services scope.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes},
	}, t.deleteService)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "delete_group",
		Description: "Delete a group of the default board for good. Its services go to the default group unless delete_services is true. The default group can't be deleted. There is no undo. Needs the write:services scope.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes},
	}, t.deleteGroup)
}

// reader is the caller of a tool that reads through the API
func reader(req *mcp.CallToolRequest) (caller, error) {
	who, err := callerOf(req.Extra)
	if err != nil {
		return caller{}, err
	}
	if !slices.Contains(who.scopes, models.ScopeReadServices) && !slices.Contains(who.scopes, models.ScopeWriteServices) {
		return caller{}, errors.New(readScopeNeeded)
	}
	return who, nil
}

// writer is the caller of a tool that changes the dashboard
func writer(req *mcp.CallToolRequest) (caller, error) {
	who, err := callerOf(req.Extra)
	if err != nil {
		return caller{}, err
	}
	if !slices.Contains(who.scopes, models.ScopeWriteServices) {
		return caller{}, errors.New(writeScopeNeeded)
	}
	return who, nil
}

// api makes one request to the REST API as the caller. body and out are
// JSON, and either may be nil. What the API refuses comes back as its own
// message, which is written for the user.
func (t *tools) api(ctx context.Context, who caller, method, path string, body, out any) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return internalError("encode the request", err)
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+path, payload)
	if err != nil {
		return internalError("build the request", err)
	}
	req.Header.Set("Authorization", "Bearer "+who.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := t.deps.API(req)
	if err != nil {
		return internalError("reach the API", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponse))
	if err != nil {
		return internalError("read the answer of the API", err)
	}
	if method != http.MethodGet {
		// The trail of what an assistant changed: who, what and how it went
		log.Printf("MCP write: user=%s %s %s -> %d", who.userID, method, path, resp.StatusCode)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		var refused struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &refused) != nil || refused.Error == "" {
			refused.Error = fmt.Sprintf("the API answered %d", resp.StatusCode)
		}
		return errors.New(refused.Error)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return internalError("read the answer of the API", err)
	}
	return nil
}

// boardGroups loads the groups of one of the caller's boards, in the order
// of the page, and the ID of that board ("" when the server has no boards)
func (t *tools) boardGroups(ctx context.Context, userID, board string) ([]*models.Group, string, string, error) {
	content, err := t.board(ctx, userID, board)
	if err != nil {
		return nil, "", "", err
	}
	var groups []*models.Group
	var boardID, boardName string
	if content != nil {
		groups = content.Groups
		if content.Board != nil {
			boardID, boardName = content.Board.ID, content.Board.Name
		}
	} else if groups, err = t.deps.Groups.GetAllByUserID(ctx, userID); err != nil {
		return nil, "", "", internalError("load groups", err)
	}
	sorted := slices.Clone(groups)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Position < sorted[j].Position })
	return sorted, boardID, boardName, nil
}

// groupIn resolves an ID or a name (case-insensitive) to one of the groups
func groupIn(groups []*models.Group, ref string) (*models.Group, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errors.New("a group ID or name is required")
	}
	var matches []*models.Group
	for _, group := range groups {
		if group.ID == ref {
			return group, nil
		}
		if strings.EqualFold(group.Name, ref) {
			matches = append(matches, group)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, fmt.Errorf("no group %q on the board; get_structure lists them", ref)
	}
	ids := make([]string, len(matches))
	for i, match := range matches {
		ids[i] = match.ID
	}
	return nil, fmt.Errorf("%d groups are called %q; use one of these IDs: %s", len(matches), ref, strings.Join(ids, ", "))
}

// onBoard is the query that points a list of the API at a board
func onBoard(boardID string) string {
	if boardID == "" {
		return ""
	}
	return "?board=" + url.QueryEscape(boardID)
}

func (t *tools) getStructure(ctx context.Context, req *mcp.CallToolRequest, in structureInput) (*mcp.CallToolResult, Structure, error) {
	who, err := reader(req)
	if err != nil {
		return nil, Structure{}, err
	}
	groups, boardID, boardName, err := t.boardGroups(ctx, who.userID, in.Board)
	if err != nil {
		return nil, Structure{}, err
	}
	services, _, err := t.userServices(ctx, who.userID, in.Board)
	if err != nil {
		return nil, Structure{}, err
	}
	widgets, _, err := t.userWidgets(ctx, who.userID, in.Board)
	if err != nil {
		return nil, Structure{}, err
	}
	parents := map[string]string{}
	if err := t.api(ctx, who, http.MethodGet, "/groups/parents"+onBoard(boardID), nil, &parents); err != nil {
		return nil, Structure{}, err
	}
	layouts := map[string]json.RawMessage{}
	if err := t.api(ctx, who, http.MethodGet, "/groups/layouts"+onBoard(boardID), nil, &layouts); err != nil {
		return nil, Structure{}, err
	}
	tags := map[string][]string{}
	if err := t.api(ctx, who, http.MethodGet, "/services/tags"+onBoard(boardID), nil, &tags); err != nil {
		return nil, Structure{}, err
	}

	byID := make(map[string]*models.Group, len(groups))
	defaultID := ""
	for _, group := range groups {
		byID[group.ID] = group
		if group.IsDefault {
			defaultID = group.ID
		}
	}
	// A group is a section when its parent is a group of this board
	tabOf := func(group *models.Group) string {
		parent, nested := parents[group.ID]
		if _, known := byID[parent]; nested && known && parent != group.ID {
			return parent
		}
		return group.ID
	}
	only := ""
	if strings.TrimSpace(in.Tab) != "" {
		group, err := groupIn(groups, in.Tab)
		if err != nil {
			return nil, Structure{}, err
		}
		only = tabOf(group)
	}

	// Services and widgets share one order on the page
	type placed struct {
		position int
		group    string
		tile     TileInfo
	}
	all := make([]placed, 0, len(services)+len(widgets))
	home := func(groupID *string) string {
		if groupID == nil {
			return defaultID
		}
		if _, known := byID[*groupID]; !known {
			return defaultID
		}
		return *groupID
	}
	for _, service := range services {
		all = append(all, placed{service.Position, home(service.GroupID), TileInfo{
			Key:  "service:" + service.ID,
			ID:   service.ID,
			Kind: "service",
			Name: service.Name,
			URL:  widgettypes.StripURLSecrets(service.URL).(string),
			Size: service.CardSize,
			Tags: tags[service.ID],
		}})
	}
	for i := range widgets {
		widget := &widgets[i]
		name := widget.Title
		if name == "" {
			name = widget.Type
		}
		all = append(all, placed{widget.Position, home(widget.GroupID), TileInfo{
			Key:  "widget:" + widget.ID,
			ID:   widget.ID,
			Kind: "widget",
			Name: name,
			Size: widget.CardSize,
		}})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].position < all[j].position })
	tilesOf := map[string][]TileInfo{}
	for _, item := range all {
		tilesOf[item.group] = append(tilesOf[item.group], item.tile)
	}

	out := Structure{Board: boardName, Tabs: []TabInfo{}}
	index := map[string]int{}
	for _, group := range groups {
		if tabOf(group) != group.ID || (only != "" && group.ID != only) {
			continue
		}
		_, laidOut := layouts[group.ID]
		tab := TabInfo{
			ID:         group.ID,
			Name:       group.Name,
			Color:      group.Color,
			TileStyle:  group.TileStyle,
			IsDefault:  group.IsDefault,
			FreeLayout: laidOut,
			TileCount:  len(tilesOf[group.ID]),
		}
		if !in.NoTiles {
			tab.Tiles = tilesOf[group.ID]
		}
		index[group.ID] = len(out.Tabs)
		out.Tabs = append(out.Tabs, tab)
		out.Groups++
		out.Tiles += tab.TileCount
	}
	for _, group := range groups {
		at, shown := index[tabOf(group)]
		if tabOf(group) == group.ID || !shown {
			continue
		}
		section := SectionInfo{
			ID:        group.ID,
			Name:      group.Name,
			Color:     group.Color,
			TileStyle: group.TileStyle,
			TileCount: len(tilesOf[group.ID]),
		}
		if !in.NoTiles {
			section.Tiles = tilesOf[group.ID]
		}
		out.Tabs[at].Sections = append(out.Tabs[at].Sections, section)
		out.Tabs[at].TileCount += section.TileCount
		out.Groups++
		out.Tiles += section.TileCount
	}
	return nil, out, nil
}

// ownTab resolves a tab of the caller's default board: a group that is not
// inside another one
func (t *tools) ownTab(ctx context.Context, who caller, ref string) (*models.Group, error) {
	group, err := t.findGroup(ctx, who.userID, ref)
	if err != nil {
		return nil, err
	}
	parents := map[string]string{}
	if err := t.api(ctx, who, http.MethodGet, "/groups/parents", nil, &parents); err != nil {
		return nil, err
	}
	if parent, nested := parents[group.ID]; nested && parent != "" {
		return nil, fmt.Errorf("%q is a section, not a tab: the free layout belongs to the tab it is in", group.Name)
	}
	return group, nil
}

func (t *tools) getLayout(ctx context.Context, req *mcp.CallToolRequest, in layoutInput) (*mcp.CallToolResult, LayoutInfo, error) {
	who, err := reader(req)
	if err != nil {
		return nil, LayoutInfo{}, err
	}
	tab, err := t.ownTab(ctx, who, in.Tab)
	if err != nil {
		return nil, LayoutInfo{}, err
	}
	layouts := map[string]json.RawMessage{}
	if err := t.api(ctx, who, http.MethodGet, "/groups/layouts", nil, &layouts); err != nil {
		return nil, LayoutInfo{}, err
	}
	out := LayoutInfo{Tab: tab.Name, TabID: tab.ID, Format: layoutFormat}
	if raw, laidOut := layouts[tab.ID]; laidOut {
		out.Layout = decodeJSON(raw)
	}
	return nil, out, nil
}

func (t *tools) setLayout(ctx context.Context, req *mcp.CallToolRequest, in setLayoutInput) (*mcp.CallToolResult, LayoutInfo, error) {
	who, err := writer(req)
	if err != nil {
		return nil, LayoutInfo{}, err
	}
	tab, err := t.ownTab(ctx, who, in.Tab)
	if err != nil {
		return nil, LayoutInfo{}, err
	}
	// The page ignores a document it does not know, and the tab would show
	// the standard grid: better said here
	if version, _ := in.Layout["v"].(float64); version != 1 {
		return nil, LayoutInfo{}, errors.New(`the layout needs "v": 1; ` + layoutFormat)
	}
	if cols, given := in.Layout["cols"]; given {
		if n, _ := cols.(float64); n != 6 && n != 8 && n != 12 {
			return nil, LayoutInfo{}, errors.New(`"cols" must be 6, 8 or 12`)
		}
	}
	if err := t.api(ctx, who, http.MethodPut, "/groups/"+tab.ID+"/layout", in.Layout, nil); err != nil {
		return nil, LayoutInfo{}, err
	}
	return nil, LayoutInfo{Tab: tab.Name, TabID: tab.ID, Layout: in.Layout, Format: layoutFormat}, nil
}

func (t *tools) removeLayout(ctx context.Context, req *mcp.CallToolRequest, in layoutInput) (*mcp.CallToolResult, LayoutInfo, error) {
	who, err := writer(req)
	if err != nil {
		return nil, LayoutInfo{}, err
	}
	tab, err := t.ownTab(ctx, who, in.Tab)
	if err != nil {
		return nil, LayoutInfo{}, err
	}
	if err := t.api(ctx, who, http.MethodDelete, "/groups/"+tab.ID+"/layout", nil, nil); err != nil {
		return nil, LayoutInfo{}, err
	}
	return nil, LayoutInfo{Tab: tab.Name, TabID: tab.ID, Format: layoutFormat}, nil
}

// ownService resolves one of the caller's own services on the default board
func (t *tools) ownService(ctx context.Context, who caller, ref string) (*models.Service, error) {
	services, _, err := t.userServices(ctx, who.userID, "")
	if err != nil {
		return nil, err
	}
	service, err := findService(services, ref)
	if err != nil {
		return nil, err
	}
	if service.UserID != who.userID {
		return nil, fmt.Errorf("%q is not yours to change", service.Name)
	}
	return service, nil
}

// groupField is what the API takes as the group of a service: the default
// group is no group
func groupField(group *models.Group) string {
	if group.IsDefault {
		return ""
	}
	return group.ID
}

func (t *tools) updateService(ctx context.Context, req *mcp.CallToolRequest, in updateServiceInput) (*mcp.CallToolResult, ServiceStatus, error) {
	who, err := writer(req)
	if err != nil {
		return nil, ServiceStatus{}, err
	}
	service, err := t.ownService(ctx, who, in.Service)
	if err != nil {
		return nil, ServiceStatus{}, err
	}
	// Only what was given: the API keeps the rest as it is stored
	change := map[string]any{}
	if in.Name != nil {
		change["name"] = strings.TrimSpace(*in.Name)
	}
	if in.URL != nil {
		change["url"] = strings.TrimSpace(*in.URL)
	}
	if in.Description != nil {
		change["description"] = strings.TrimSpace(*in.Description)
	}
	switch {
	case in.Icon != nil && in.IconURL != nil:
		return nil, ServiceStatus{}, errors.New(`give "icon" or "icon_url", not both`)
	case in.Icon != nil:
		change["icon"], change["icon_type"] = strings.TrimSpace(*in.Icon), models.IconTypeEmoji
	case in.IconURL != nil:
		change["icon_image_path"], change["icon_type"] = strings.TrimSpace(*in.IconURL), models.IconTypeImageURL
	}
	if in.CardSize != "" {
		change["card_size"] = in.CardSize
	}
	if in.Monitored != nil {
		change["monitoring_enabled"] = *in.Monitored
	}
	if in.Group != nil {
		group, err := t.findGroup(ctx, who.userID, *in.Group)
		if err != nil {
			return nil, ServiceStatus{}, err
		}
		change["group_id"] = groupField(group)
	}
	if len(change) == 0 {
		return nil, ServiceStatus{}, errors.New("nothing to change: give at least one of name, url, description, icon, icon_url, card_size, monitored or group")
	}
	if err := t.api(ctx, who, http.MethodPut, "/services/"+service.ID, change, nil); err != nil {
		return nil, ServiceStatus{}, err
	}
	return t.getServiceStatus(ctx, req, serviceInput{Service: service.ID})
}

func (t *tools) moveServices(ctx context.Context, req *mcp.CallToolRequest, in moveServicesInput) (*mcp.CallToolResult, MoveResult, error) {
	who, err := writer(req)
	if err != nil {
		return nil, MoveResult{}, err
	}
	if len(in.Services) == 0 {
		return nil, MoveResult{}, errors.New("no services to move")
	}
	if len(in.Services) > maxBatch {
		return nil, MoveResult{}, fmt.Errorf("%d services are too many for one call; move up to %d at a time", len(in.Services), maxBatch)
	}
	group, err := t.findGroup(ctx, who.userID, in.Group)
	if err != nil {
		return nil, MoveResult{}, err
	}
	services, _, err := t.userServices(ctx, who.userID, "")
	if err != nil {
		return nil, MoveResult{}, err
	}
	out := MoveResult{Group: group.Name, Moved: []string{}}
	fail := func(ref string, err error) {
		out.Failed = append(out.Failed, MoveFailure{Service: ref, Error: err.Error()})
	}
	for _, ref := range in.Services {
		service, err := findService(services, ref)
		if err != nil {
			fail(ref, err)
			continue
		}
		if service.UserID != who.userID {
			fail(ref, fmt.Errorf("%q is not yours to move", service.Name))
			continue
		}
		change := map[string]any{"group_id": groupField(group)}
		if err := t.api(ctx, who, http.MethodPut, "/services/"+service.ID, change, nil); err != nil {
			fail(ref, err)
			continue
		}
		out.Moved = append(out.Moved, service.Name)
	}
	return nil, out, nil
}

func (t *tools) setServiceTags(ctx context.Context, req *mcp.CallToolRequest, in tagsInput) (*mcp.CallToolResult, TagsResult, error) {
	who, err := writer(req)
	if err != nil {
		return nil, TagsResult{}, err
	}
	service, err := t.ownService(ctx, who, in.Service)
	if err != nil {
		return nil, TagsResult{}, err
	}
	tags := in.Tags
	if tags == nil {
		tags = []string{}
	}
	var saved struct {
		Tags []string `json:"tags"`
	}
	if err := t.api(ctx, who, http.MethodPut, "/services/"+service.ID+"/tags", map[string]any{"tags": tags}, &saved); err != nil {
		return nil, TagsResult{}, err
	}
	if saved.Tags == nil {
		saved.Tags = []string{}
	}
	return nil, TagsResult{Service: service.Name, Tags: saved.Tags}, nil
}

func (t *tools) setMaintenance(ctx context.Context, req *mcp.CallToolRequest, in maintenanceInput) (*mcp.CallToolResult, MaintenanceResult, error) {
	who, err := writer(req)
	if err != nil {
		return nil, MaintenanceResult{}, err
	}
	if in.Minutes < 0 {
		return nil, MaintenanceResult{}, errors.New("minutes can't be negative; 0 ends the maintenance")
	}
	path, out := "/services/maintenance", MaintenanceResult{Minutes: in.Minutes}
	if strings.TrimSpace(in.Service) != "" {
		service, err := t.ownService(ctx, who, in.Service)
		if err != nil {
			return nil, MaintenanceResult{}, err
		}
		path, out.Service = "/services/"+service.ID+"/maintenance", service.Name
	}
	var raw json.RawMessage
	if err := t.api(ctx, who, http.MethodPut, path, map[string]any{"minutes": in.Minutes}, &raw); err != nil {
		return nil, MaintenanceResult{}, err
	}
	out.Result = decodeJSON(raw)
	return nil, out, nil
}

// groupAnswer is a group as the API returns it
type groupAnswer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	TileStyle string `json:"tile_style"`
}

func (g groupAnswer) info(inside string) GroupInfo {
	return GroupInfo{ID: g.ID, Name: g.Name, Color: g.Color, TileStyle: g.TileStyle, Inside: inside}
}

func (t *tools) createGroup(ctx context.Context, req *mcp.CallToolRequest, in createGroupInput) (*mcp.CallToolResult, GroupInfo, error) {
	who, err := writer(req)
	if err != nil {
		return nil, GroupInfo{}, err
	}
	// The tab it goes in is looked up first: nothing is created for a
	// section that has nowhere to go
	var parent *models.Group
	if strings.TrimSpace(in.Inside) != "" {
		if parent, err = t.findGroup(ctx, who.userID, in.Inside); err != nil {
			return nil, GroupInfo{}, err
		}
	}
	body := map[string]any{"name": strings.TrimSpace(in.Name)}
	if in.Color != "" {
		body["color"] = in.Color
	}
	if in.TileStyle != "" {
		body["tile_style"] = in.TileStyle
	}
	var created groupAnswer
	if err := t.api(ctx, who, http.MethodPost, "/groups", body, &created); err != nil {
		return nil, GroupInfo{}, err
	}
	if parent == nil {
		return nil, created.info(""), nil
	}
	if err := t.api(ctx, who, http.MethodPut, "/groups/"+created.ID+"/parent", map[string]any{"parent_id": parent.ID}, nil); err != nil {
		return nil, GroupInfo{}, fmt.Errorf("the group %q was created as a tab, but could not be put inside %q: %s", created.Name, parent.Name, err.Error())
	}
	return nil, created.info(parent.Name), nil
}

// insideOf names the tab a group of the default board is a section of
func (t *tools) insideOf(ctx context.Context, who caller, groupID string) (string, error) {
	parents := map[string]string{}
	if err := t.api(ctx, who, http.MethodGet, "/groups/parents", nil, &parents); err != nil {
		return "", err
	}
	parent, nested := parents[groupID]
	if !nested || parent == "" {
		return "", nil
	}
	groups, _, _, err := t.boardGroups(ctx, who.userID, "")
	if err != nil {
		return "", err
	}
	for _, group := range groups {
		if group.ID == parent {
			return group.Name, nil
		}
	}
	return "", nil
}

func (t *tools) updateGroup(ctx context.Context, req *mcp.CallToolRequest, in updateGroupInput) (*mcp.CallToolResult, GroupInfo, error) {
	who, err := writer(req)
	if err != nil {
		return nil, GroupInfo{}, err
	}
	group, err := t.findGroup(ctx, who.userID, in.Group)
	if err != nil {
		return nil, GroupInfo{}, err
	}
	change := map[string]any{}
	if name := strings.TrimSpace(in.Name); name != "" {
		change["name"] = name
	}
	if in.Color != "" {
		change["color"] = in.Color
	}
	if in.TileStyle != "" {
		change["tile_style"] = in.TileStyle
	}
	if in.Monitored != nil {
		change["monitoring_enabled"] = *in.Monitored
	}
	if len(change) == 0 {
		return nil, GroupInfo{}, errors.New("nothing to change: give at least one of name, color, tile_style or monitored")
	}
	var updated groupAnswer
	if err := t.api(ctx, who, http.MethodPut, "/groups/"+group.ID, change, &updated); err != nil {
		return nil, GroupInfo{}, err
	}
	inside, err := t.insideOf(ctx, who, group.ID)
	if err != nil {
		return nil, GroupInfo{}, err
	}
	return nil, updated.info(inside), nil
}

func (t *tools) moveGroup(ctx context.Context, req *mcp.CallToolRequest, in moveGroupInput) (*mcp.CallToolResult, GroupInfo, error) {
	who, err := writer(req)
	if err != nil {
		return nil, GroupInfo{}, err
	}
	groups, _, _, err := t.boardGroups(ctx, who.userID, "")
	if err != nil {
		return nil, GroupInfo{}, err
	}
	group, err := groupIn(groups, in.Group)
	if err != nil {
		return nil, GroupInfo{}, err
	}
	if in.Inside == nil && strings.TrimSpace(in.Before) == "" {
		return nil, GroupInfo{}, errors.New(`nothing to move: give "inside", "before" or both`)
	}
	// Everything is looked up before anything is changed
	var parent, before *models.Group
	if in.Inside != nil && strings.TrimSpace(*in.Inside) != "" {
		if parent, err = groupIn(groups, *in.Inside); err != nil {
			return nil, GroupInfo{}, err
		}
	}
	if strings.TrimSpace(in.Before) != "" {
		if before, err = groupIn(groups, in.Before); err != nil {
			return nil, GroupInfo{}, err
		}
		if before.ID == group.ID {
			return nil, GroupInfo{}, errors.New("a group can't go in front of itself")
		}
	}

	if in.Inside != nil {
		parentID := ""
		if parent != nil {
			parentID = parent.ID
		}
		if err := t.api(ctx, who, http.MethodPut, "/groups/"+group.ID+"/parent", map[string]any{"parent_id": parentID}, nil); err != nil {
			return nil, GroupInfo{}, err
		}
	}
	if before != nil {
		// Groups share one order, tabs and sections alike: the group takes
		// the place in front of the other, and every position is sent
		type position struct {
			ID       string `json:"id"`
			Position int    `json:"position"`
		}
		order := make([]position, 0, len(groups))
		for _, other := range groups {
			if other.ID == group.ID {
				continue
			}
			if other.ID == before.ID {
				order = append(order, position{ID: group.ID})
			}
			order = append(order, position{ID: other.ID})
		}
		for i := range order {
			order[i].Position = i
		}
		if err := t.api(ctx, who, http.MethodPut, "/groups/reorder", map[string]any{"groups": order}, nil); err != nil {
			return nil, GroupInfo{}, err
		}
	}
	inside, err := t.insideOf(ctx, who, group.ID)
	if err != nil {
		return nil, GroupInfo{}, err
	}
	return nil, GroupInfo{ID: group.ID, Name: group.Name, Color: group.Color, TileStyle: group.TileStyle, Inside: inside}, nil
}

// confirmed checks that the caller repeated the name of what it deletes
func confirmed(what, name, confirm string) error {
	if strings.TrimSpace(confirm) != name {
		return fmt.Errorf(`to delete the %s %q, "confirm" must be its exact name`, what, name)
	}
	return nil
}

func (t *tools) deleteService(ctx context.Context, req *mcp.CallToolRequest, in deleteServiceInput) (*mcp.CallToolResult, Deleted, error) {
	who, err := writer(req)
	if err != nil {
		return nil, Deleted{}, err
	}
	service, err := t.ownService(ctx, who, in.Service)
	if err != nil {
		return nil, Deleted{}, err
	}
	if err := confirmed("service", service.Name, in.Confirm); err != nil {
		return nil, Deleted{}, err
	}
	if err := t.api(ctx, who, http.MethodDelete, "/services/"+service.ID, nil, nil); err != nil {
		return nil, Deleted{}, err
	}
	return nil, Deleted{Deleted: service.Name, ID: service.ID}, nil
}

func (t *tools) deleteGroup(ctx context.Context, req *mcp.CallToolRequest, in deleteGroupInput) (*mcp.CallToolResult, Deleted, error) {
	who, err := writer(req)
	if err != nil {
		return nil, Deleted{}, err
	}
	group, err := t.findGroup(ctx, who.userID, in.Group)
	if err != nil {
		return nil, Deleted{}, err
	}
	if err := confirmed("group", group.Name, in.Confirm); err != nil {
		return nil, Deleted{}, err
	}
	path := "/groups/" + group.ID
	if in.DeleteServices {
		path += "?delete_services=true"
	}
	if err := t.api(ctx, who, http.MethodDelete, path, nil, nil); err != nil {
		return nil, Deleted{}, err
	}
	return nil, Deleted{Deleted: group.Name, ID: group.ID}, nil
}
