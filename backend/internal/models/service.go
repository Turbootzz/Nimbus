package models

import "time"

// Service status constants
const (
	StatusOnline  = "online"
	StatusOffline = "offline"
	StatusUnknown = "unknown"
)

// Icon type constants
const (
	IconTypeEmoji       = "emoji"
	IconTypeImageUpload = "image_upload"
	IconTypeImageURL    = "image_url"
)

// Card size constants
const (
	CardSize1x1 = "1x1" // Compact square
	CardSize2x1 = "2x1" // Standard rectangle (default)
	CardSize2x2 = "2x2" // Large square
	CardSize1x2 = "1x2" // Narrow and tall, for widgets only
)

const (
	DefaultCardSize = CardSize2x1
)

const (
	DefaultIcon = "🔗"
)

// Column limits of services.name and services.icon, in characters
const (
	MaxServiceNameLen = 255
	MaxServiceIconLen = 50
)

// IsValidWidgetCardSize checks a widget size: the service sizes plus 1x2
func IsValidWidgetCardSize(size string) bool {
	return size == CardSize1x2 || IsValidCardSize(size)
}

// IsValidCardSize checks if the given size is a valid card size
func IsValidCardSize(size string) bool {
	switch size {
	case CardSize1x1, CardSize2x1, CardSize2x2:
		return true
	}
	return false
}

// SameID reports whether two optional IDs are equal
func SameID(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Service represents a service/link in the homelab dashboard
type Service struct {
	ID                string    `json:"id" db:"id"`
	UserID            string    `json:"user_id" db:"user_id"`
	BoardID           string    `json:"board_id" db:"board_id"` // The board the tile is on; "" on create means the default board
	Name              string    `json:"name" db:"name"`
	URL               string    `json:"url" db:"url"`
	Icon              string    `json:"icon" db:"icon"`                       // Emoji text (used when IconType is 'emoji')
	IconType          string    `json:"icon_type" db:"icon_type"`             // 'emoji', 'image_upload', or 'image_url'
	IconImagePath     string    `json:"icon_image_path" db:"icon_image_path"` // File path or URL for image icons
	Description       string    `json:"description" db:"description"`
	Status            string    `json:"status" db:"status"`                         // StatusOnline, StatusOffline, or StatusUnknown
	ResponseTime      *int      `json:"response_time" db:"response_time"`           // Response time in milliseconds (nil if never checked)
	Position          int       `json:"position" db:"position"`                     // User-defined position for dashboard ordering
	CardSize          string    `json:"card_size" db:"card_size"`                   // '1x1', '2x1', or '2x2'
	GroupID           *string   `json:"group_id" db:"group_id"`                     // Optional group for organizing services
	IntegrationID     *string   `json:"integration_id" db:"integration_id"`         // Optional app connection whose KPIs the tile shows
	MonitoringEnabled bool      `json:"monitoring_enabled" db:"monitoring_enabled"` // Whether to include in health checks, metrics, and webhooks
	CreatedAt         time.Time `json:"created_at" db:"created_at"`
	UpdatedAt         time.Time `json:"updated_at" db:"updated_at"`
}

// ServiceCreateRequest represents the data needed to create a new service
type ServiceCreateRequest struct {
	Name              string  `json:"name" validate:"required"`
	URL               string  `json:"url" validate:"required,url"`
	Icon              string  `json:"icon"`
	IconType          string  `json:"icon_type"`       // 'emoji', 'image_upload', or 'image_url'
	IconImagePath     string  `json:"icon_image_path"` // File path or URL for image icons
	Description       string  `json:"description"`
	CardSize          string  `json:"card_size"`          // '1x1', '2x1', or '2x2' (defaults to '2x1')
	GroupID           *string `json:"group_id"`           // Optional group ID
	BoardID           *string `json:"board_id"`           // Optional board; the default board when omitted
	IntegrationID     *string `json:"integration_id"`     // Optional integration for the KPI row
	MonitoringEnabled *bool   `json:"monitoring_enabled"` // Optional, defaults to true
}

// ServiceUpdateRequest represents the data needed to update a service
type ServiceUpdateRequest struct {
	Name              string  `json:"name" validate:"required"`
	URL               string  `json:"url" validate:"required,url"`
	Icon              string  `json:"icon"`
	IconType          string  `json:"icon_type"`       // 'emoji', 'image_upload', or 'image_url'
	IconImagePath     string  `json:"icon_image_path"` // File path or URL for image icons
	Description       string  `json:"description"`
	CardSize          string  `json:"card_size"`          // '1x1', '2x1', or '2x2' (preserves existing if empty)
	GroupID           *string `json:"group_id"`           // Omit to preserve existing; empty string clears the group
	BoardID           *string `json:"board_id"`           // Omit to stay; another board moves the tile there, ungrouped
	IntegrationID     *string `json:"integration_id"`     // Omit to preserve existing; empty string unlinks
	MonitoringEnabled *bool   `json:"monitoring_enabled"` // Optional, preserves existing if nil
}

// ServiceResponse is the safe service data to return to clients
type ServiceResponse struct {
	ID                string    `json:"id"`
	BoardID           string    `json:"board_id"`
	Name              string    `json:"name"`
	URL               string    `json:"url"`
	Icon              string    `json:"icon"`
	IconType          string    `json:"icon_type"`
	IconImagePath     string    `json:"icon_image_path,omitempty"` // Omitted if empty
	Description       string    `json:"description"`
	Status            string    `json:"status"`
	ResponseTime      *int      `json:"response_time,omitempty"` // Response time in milliseconds (omitted if nil)
	Position          int       `json:"position"`
	CardSize          string    `json:"card_size"`
	GroupID           *string   `json:"group_id,omitempty"` // Optional group ID
	IntegrationID     *string   `json:"integration_id,omitempty"`
	MonitoringEnabled bool      `json:"monitoring_enabled"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ToResponse converts Service to ServiceResponse
func (s *Service) ToResponse() ServiceResponse {
	return ServiceResponse{
		ID:                s.ID,
		BoardID:           s.BoardID,
		Name:              s.Name,
		URL:               s.URL,
		Icon:              s.Icon,
		IconType:          s.IconType,
		IconImagePath:     s.IconImagePath,
		Description:       s.Description,
		Status:            s.Status,
		ResponseTime:      s.ResponseTime,
		Position:          s.Position,
		CardSize:          s.CardSize,
		GroupID:           s.GroupID,
		IntegrationID:     s.IntegrationID,
		MonitoringEnabled: s.MonitoringEnabled,
		CreatedAt:         s.CreatedAt,
		UpdatedAt:         s.UpdatedAt,
	}
}

// ServicePosition represents a service ID and its new position
type ServicePosition struct {
	ID       string `json:"id" validate:"required"`
	Position int    `json:"position" validate:"min=0"`
}

// ServiceReorderRequest represents bulk position updates
type ServiceReorderRequest struct {
	Services []ServicePosition `json:"services" validate:"required,dive"`
}
