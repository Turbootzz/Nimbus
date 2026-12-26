package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// NullableString represents a string that can be explicitly set to null
type NullableString struct {
	Value *string
	Set   bool // true if the field was present in JSON (even if null)
}

// UnmarshalJSON implements json.Unmarshaler to track presence
func (ns *NullableString) UnmarshalJSON(data []byte) error {
	ns.Set = true
	if string(data) == "null" {
		ns.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	ns.Value = &s
	return nil
}

// MarshalJSON implements json.Marshaler
func (ns NullableString) MarshalJSON() ([]byte, error) {
	if ns.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*ns.Value)
}

// IsSet returns true if the field was present in the JSON payload
func (ns NullableString) IsSet() bool {
	return ns.Set
}

// GetValue returns the string value (can be nil)
func (ns NullableString) GetValue() *string {
	return ns.Value
}

// StatusStrip is the row of KPI chips at the top of the dashboard
type StatusStrip struct {
	Enabled bool         `json:"enabled"`
	Chips   []StatusChip `json:"chips" validate:"max=6,unique,dive"`
}

// StatusChip shows one KPI of an integration, or one value of a custom API
// widget (its kpi is the field label)
type StatusChip struct {
	Source string `json:"source" validate:"oneof=integration widget"`
	ID     string `json:"id" validate:"uuid"`
	KPI    string `json:"kpi" validate:"required,max=40"`
}

// Value stores the strip as JSON; an empty chip list is [] not null
func (s StatusStrip) Value() (driver.Value, error) {
	if s.Chips == nil {
		s.Chips = []StatusChip{}
	}
	raw, err := json.Marshal(s)
	return string(raw), err
}

// Scan reads the strip from its JSON column
func (s *StatusStrip) Scan(src any) error {
	var raw []byte
	switch v := src.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	case nil:
		*s = StatusStrip{Chips: []StatusChip{}}
		return nil
	default:
		return fmt.Errorf("unexpected status_strip type %T", src)
	}
	if err := json.Unmarshal(raw, s); err != nil {
		return err
	}
	if s.Chips == nil {
		s.Chips = []StatusChip{}
	}
	return nil
}

// The values a new user starts with; same as the column defaults
const (
	DefaultThemePreset = "default"
	DefaultThemeFont   = "default"
	DefaultIconSource  = "dashboard-icons-svg"
)

// ThemePresetMode is the mode a theme preset exists in, light or dark; ""
// for the default preset, which has both
func ThemePresetMode(preset string) string {
	switch preset {
	case DefaultThemePreset, "":
		return ""
	case "catppuccin-latte", "gruvbox-light":
		return "light"
	}
	return "dark"
}

// Languages are the interface languages a user can pick (the frontend's
// locales); no language follows the browser
const Languages = "en nl de fr es"

// ValidLanguage reports whether code is one of Languages
func ValidLanguage(code string) bool {
	return slices.Contains(strings.Fields(Languages), code)
}

// UserPreferences represents a user's theme and UI preferences
type UserPreferences struct {
	ID                    string      `json:"id" db:"id"`
	UserID                string      `json:"user_id" db:"user_id"`
	ThemeMode             string      `json:"theme_mode" db:"theme_mode"`                 // "light", "dark", or "auto"
	ThemeBackground       *string     `json:"theme_background" db:"theme_background"`     // Background image URL or color
	ThemeAccentColor      *string     `json:"theme_accent_color" db:"theme_accent_color"` // Hex color like #3B82F6
	OpenInNewTab          bool        `json:"open_in_new_tab" db:"open_in_new_tab"`       // Whether to open services in new tab
	EnableCardResizing    bool        `json:"enable_card_resizing" db:"enable_card_resizing"`
	EnableServiceGrouping bool        `json:"enable_service_grouping" db:"enable_service_grouping"`
	CardScale             string      `json:"card_scale" db:"card_scale"`         // "small", "medium", or "large"
	ViewMode              string      `json:"view_mode" db:"view_mode"`           // "grid" or "list"
	WallpaperBlur         int         `json:"wallpaper_blur" db:"wallpaper_blur"` // px, 0-20
	WallpaperDim          int         `json:"wallpaper_dim" db:"wallpaper_dim"`   // %, 0-80
	CardOpacity           int         `json:"card_opacity" db:"card_opacity"`     // %, 0-100
	CardBlur              int         `json:"card_blur" db:"card_blur"`           // px, 0-40
	LayoutMode            string      `json:"layout_mode" db:"layout_mode"`       // "classic" or "canvas"
	GroupDisplay          *string     `json:"group_display" db:"group_display"`   // "tabs" or "sections"; nil follows the layout
	StatusStrip           StatusStrip `json:"status_strip" db:"status_strip"`
	ThemePreset           string      `json:"theme_preset" db:"theme_preset"` // see PreferencesUpdateRequest
	ThemeFont             string      `json:"theme_font" db:"theme_font"`
	KpiMono               bool        `json:"kpi_mono" db:"kpi_mono"`       // monospace KPI labels
	IconSource            string      `json:"icon_source" db:"icon_source"` // where auto-fetch looks for icons
	CustomCSS             string      `json:"custom_css" db:"custom_css"`   // passed utils.ValidateCustomCSS
	Language              *string     `json:"language" db:"language"`       // one of Languages; nil follows the browser
	CreatedAt             time.Time   `json:"created_at" db:"created_at"`
	UpdatedAt             time.Time   `json:"updated_at" db:"updated_at"`
}

// PreferencesUpdateRequest represents the data needed to update preferences
type PreferencesUpdateRequest struct {
	ThemeMode             *string        `json:"theme_mode" validate:"omitempty,oneof=light dark auto"`
	ThemeBackground       NullableString `json:"theme_background"`        // Tracks presence separately from value
	ThemeAccentColor      NullableString `json:"theme_accent_color"`      // Tracks presence separately from value
	OpenInNewTab          *bool          `json:"open_in_new_tab"`         // Optional, defaults to true if not provided
	EnableCardResizing    *bool          `json:"enable_card_resizing"`    // Optional, defaults to true if not provided
	EnableServiceGrouping *bool          `json:"enable_service_grouping"` // Optional, defaults to true if not provided
	CardScale             *string        `json:"card_scale" validate:"omitempty,oneof=small medium large"`
	ViewMode              *string        `json:"view_mode" validate:"omitempty,oneof=grid list"`
	WallpaperBlur         *int           `json:"wallpaper_blur" validate:"omitempty,min=0,max=20"`
	WallpaperDim          *int           `json:"wallpaper_dim" validate:"omitempty,min=0,max=80"`
	CardOpacity           *int           `json:"card_opacity" validate:"omitempty,min=0,max=100"`
	CardBlur              *int           `json:"card_blur" validate:"omitempty,min=0,max=40"`
	LayoutMode            *string        `json:"layout_mode" validate:"omitempty,oneof=classic canvas"`
	GroupDisplay          *string        `json:"group_display" validate:"omitempty,oneof=tabs sections"`
	// FollowLayout clears group_display when it is not given. Set by a
	// dashboard import only, never read from a request.
	FollowLayout bool         `json:"-"`
	StatusStrip  *StatusStrip `json:"status_strip"`
	// The presets and fonts are those of the frontend (lib/theme-presets.ts)
	ThemePreset *string `json:"theme_preset" validate:"omitempty,oneof=default catppuccin-mocha catppuccin-latte nord dracula gruvbox-dark gruvbox-light tokyo-night"`
	ThemeFont   *string `json:"theme_font" validate:"omitempty,oneof=default system inter jetbrains-mono"`
	KpiMono     *bool   `json:"kpi_mono"`
	IconSource  *string `json:"icon_source" validate:"omitempty,oneof=dashboard-icons-svg dashboard-icons-png dashboard-icons-webp selfhst"`
	// Checked with utils.ValidateCustomCSS by the handler; "" clears it
	CustomCSS *string `json:"custom_css"`
	// Checked with ValidLanguage by the handler; null follows the browser
	Language NullableString `json:"language"`
}

// PreferencesResponse is the safe preferences data to return to clients
type PreferencesResponse struct {
	ThemeMode             string      `json:"theme_mode"`
	ThemeBackground       *string     `json:"theme_background,omitempty"`
	ThemeAccentColor      *string     `json:"theme_accent_color,omitempty"`
	OpenInNewTab          bool        `json:"open_in_new_tab"`
	EnableCardResizing    bool        `json:"enable_card_resizing"`
	EnableServiceGrouping bool        `json:"enable_service_grouping"`
	CardScale             string      `json:"card_scale"`
	ViewMode              string      `json:"view_mode"`
	WallpaperBlur         int         `json:"wallpaper_blur"`
	WallpaperDim          int         `json:"wallpaper_dim"`
	CardOpacity           int         `json:"card_opacity"`
	CardBlur              int         `json:"card_blur"`
	LayoutMode            string      `json:"layout_mode"`
	GroupDisplay          *string     `json:"group_display"` // null: tabs in classic, sections in canvas
	StatusStrip           StatusStrip `json:"status_strip"`
	ThemePreset           string      `json:"theme_preset"`
	ThemeFont             string      `json:"theme_font"`
	KpiMono               bool        `json:"kpi_mono"`
	IconSource            string      `json:"icon_source"`
	CustomCSS             string      `json:"custom_css"`
	Language              *string     `json:"language"` // null: the browser's language
	UpdatedAt             time.Time   `json:"updated_at"`
}

// ToResponse converts UserPreferences to PreferencesResponse
func (p *UserPreferences) ToResponse() PreferencesResponse {
	return PreferencesResponse{
		ThemeMode:             p.ThemeMode,
		ThemeBackground:       p.ThemeBackground,
		ThemeAccentColor:      p.ThemeAccentColor,
		OpenInNewTab:          p.OpenInNewTab,
		EnableCardResizing:    p.EnableCardResizing,
		EnableServiceGrouping: p.EnableServiceGrouping,
		CardScale:             p.CardScale,
		ViewMode:              p.ViewMode,
		WallpaperBlur:         p.WallpaperBlur,
		WallpaperDim:          p.WallpaperDim,
		CardOpacity:           p.CardOpacity,
		CardBlur:              p.CardBlur,
		LayoutMode:            p.LayoutMode,
		GroupDisplay:          p.GroupDisplay,
		StatusStrip:           p.StatusStrip,
		ThemePreset:           p.ThemePreset,
		ThemeFont:             p.ThemeFont,
		KpiMono:               p.KpiMono,
		IconSource:            p.IconSource,
		CustomCSS:             p.CustomCSS,
		Language:              p.Language,
		UpdatedAt:             p.UpdatedAt,
	}
}
