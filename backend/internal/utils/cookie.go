package utils

import (
	"os"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
)

// Bounds of REMEMBER_ME_DAYS. Browsers cap a cookie's lifetime at about 400
// days, so a year is the most that still works everywhere.
const (
	defaultRememberMeDays = 30
	maxRememberMeDays     = 365
)

// RememberMeDuration is how long a "remember me" login lasts: the number of
// days in REMEMBER_ME_DAYS (1 to 365), or 30 days when it is unset or not a
// valid number. Read it once, when a handler is created.
func RememberMeDuration() time.Duration {
	days := defaultRememberMeDays
	if n, err := strconv.Atoi(os.Getenv("REMEMBER_ME_DAYS")); err == nil && n >= 1 && n <= maxRememberMeDays {
		days = n
	}
	return time.Duration(days) * 24 * time.Hour
}

// CookieConfig contains shared cookie configuration from environment
type CookieConfig struct {
	Secure bool
	Domain string
}

// GetCookieConfig returns cookie configuration from environment variables.
// This should be called once at handler initialization time (not per-request)
// as it reads from environment variables.
func GetCookieConfig() CookieConfig {
	return CookieConfig{
		Secure: os.Getenv("COOKIE_SECURE") != "false", // Default to true unless explicitly "false"
		Domain: os.Getenv("COOKIE_DOMAIN"),
	}
}

// NewAuthCookie creates a standardized auth cookie
func NewAuthCookie(token string, maxAge int, config CookieConfig) *fiber.Cookie {
	return &fiber.Cookie{
		Name:     "auth_token",
		Value:    token,
		Path:     "/",
		Domain:   config.Domain,
		HTTPOnly: true,
		Secure:   config.Secure,
		SameSite: "Lax",
		MaxAge:   maxAge,
	}
}

// ClearAuthCookie returns a cookie that will clear the auth token
func ClearAuthCookie(config CookieConfig) *fiber.Cookie {
	return &fiber.Cookie{
		Name:     "auth_token",
		Value:    "",
		Path:     "/",
		Domain:   config.Domain,
		HTTPOnly: true,
		Secure:   config.Secure,
		SameSite: "Lax",
		MaxAge:   -1, // Delete the cookie
	}
}
