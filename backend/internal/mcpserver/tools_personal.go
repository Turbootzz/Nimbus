package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nimbus/backend/internal/models"
	svc "github.com/nimbus/backend/internal/services"
)

// Personal fork (docs/PERSONAL.md): tools that change the dashboard. They
// need a token with the write:services scope, and they are only there when
// Deps.Writer is set.

// ServiceWriter adds and changes services
type ServiceWriter interface {
	Create(ctx context.Context, service *models.Service) error
	Update(ctx context.Context, service *models.Service) error
}

type addServiceInput struct {
	Name        string `json:"name" jsonschema:"name on the tile"`
	URL         string `json:"url" jsonschema:"http or https address the tile opens and the health check calls"`
	Group       string `json:"group,omitempty" jsonschema:"group on the default board to put it in (name or ID); default: no group"`
	Description string `json:"description,omitempty" jsonschema:"short text under the name"`
	Monitored   *bool  `json:"monitored,omitempty" jsonschema:"false for a plain link without health checks; default true"`
}

type moveServiceInput struct {
	Service string `json:"service" jsonschema:"service ID or name"`
	Group   string `json:"group" jsonschema:"group on the same board to move it to (name or ID)"`
}

const writeScopeNeeded = "this API token is read-only; the tool needs the write:services scope"

func (t *tools) registerPersonal(server *mcp.Server) {
	if t.deps.Writer == nil {
		return
	}
	notDestructive := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        "add_service",
		Description: "Add a service (a tile with a link) to the default board. Needs a token with the write:services scope. Ask the user before adding anything they did not ask for.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive},
	}, t.addService)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "move_service",
		Description: "Move a service of the default board to another group of that board. Needs a token with the write:services scope.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive, IdempotentHint: true},
	}, t.moveService)
}

// findGroup returns the caller's group on their default board with the
// given ID or name
func (t *tools) findGroup(ctx context.Context, userID, ref string) (*models.Group, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errors.New("a group ID or name is required")
	}
	content, err := t.board(ctx, userID, "")
	if err != nil {
		return nil, err
	}
	var groups []*models.Group
	if content != nil {
		groups = content.Groups
	} else if groups, err = t.deps.Groups.GetAllByUserID(ctx, userID); err != nil {
		return nil, internalError("load groups", err)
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
		return nil, fmt.Errorf("no group %q on the default board", ref)
	}
	return nil, fmt.Errorf("%d groups are called %q; use the ID", len(matches), ref)
}

func (t *tools) addService(ctx context.Context, req *mcp.CallToolRequest, in addServiceInput) (*mcp.CallToolResult, ServiceStatus, error) {
	who, err := callerOf(req.Extra)
	if err != nil {
		return nil, ServiceStatus{}, err
	}
	if !slices.Contains(who.scopes, models.ScopeWriteServices) {
		return nil, ServiceStatus{}, errors.New(writeScopeNeeded)
	}
	service, err := svc.NewServiceFromRequest(&models.ServiceCreateRequest{
		Name:              strings.TrimSpace(in.Name),
		URL:               strings.TrimSpace(in.URL),
		Description:       strings.TrimSpace(in.Description),
		MonitoringEnabled: in.Monitored,
	})
	if err != nil {
		// What is wrong with the input is the assistant's to read
		return nil, ServiceStatus{}, errors.New(err.Error())
	}
	service.UserID = who.userID
	if strings.TrimSpace(in.Group) != "" {
		group, err := t.findGroup(ctx, who.userID, in.Group)
		if err != nil {
			return nil, ServiceStatus{}, err
		}
		service.GroupID, service.BoardID = &group.ID, group.BoardID
	}
	if err := t.deps.Writer.Create(ctx, service); err != nil {
		return nil, ServiceStatus{}, internalError("add the service", err)
	}
	return t.getServiceStatus(ctx, req, serviceInput{Service: service.ID})
}

func (t *tools) moveService(ctx context.Context, req *mcp.CallToolRequest, in moveServiceInput) (*mcp.CallToolResult, ServiceStatus, error) {
	who, err := callerOf(req.Extra)
	if err != nil {
		return nil, ServiceStatus{}, err
	}
	if !slices.Contains(who.scopes, models.ScopeWriteServices) {
		return nil, ServiceStatus{}, errors.New(writeScopeNeeded)
	}
	services, _, err := t.userServices(ctx, who.userID, "")
	if err != nil {
		return nil, ServiceStatus{}, err
	}
	service, err := findService(services, in.Service)
	if err != nil {
		return nil, ServiceStatus{}, err
	}
	if service.UserID != who.userID {
		return nil, ServiceStatus{}, fmt.Errorf("%q is not yours to move", service.Name)
	}
	group, err := t.findGroup(ctx, who.userID, in.Group)
	if err != nil {
		return nil, ServiceStatus{}, err
	}
	if group.BoardID != service.BoardID {
		return nil, ServiceStatus{}, fmt.Errorf("the group %q is on another board than %q", group.Name, service.Name)
	}
	// userServices shows a service as the dashboard does (its group's
	// monitoring, the default group filled in); what is written back must
	// be the stored row
	stored, err := t.storedService(ctx, who.userID, service.ID)
	if err != nil {
		return nil, ServiceStatus{}, err
	}
	stored.GroupID = &group.ID
	if err := t.deps.Writer.Update(ctx, stored); err != nil {
		return nil, ServiceStatus{}, internalError("move the service", err)
	}
	return t.getServiceStatus(ctx, req, serviceInput{Service: service.ID})
}

// storedService loads one of the caller's services as it is stored
func (t *tools) storedService(ctx context.Context, userID, id string) (*models.Service, error) {
	services, err := t.deps.Services.GetAllByUserID(ctx, userID)
	if err != nil {
		return nil, internalError("load services", err)
	}
	for _, service := range services {
		if service.ID == id {
			return service, nil
		}
	}
	return nil, errors.New("the service is gone")
}
