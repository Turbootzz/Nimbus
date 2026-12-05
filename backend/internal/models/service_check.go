package models

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Check types of a service. Personal fork: see docs/PERSONAL.md.
const (
	CheckTypeHTTP = "http"
	CheckTypeTCP  = "tcp"
	CheckTypeDNS  = "dns"
)

const (
	// MinCheckInterval and MaxCheckInterval bound a service's own interval, in seconds
	MinCheckInterval = 30
	MaxCheckInterval = 24 * 60 * 60
	// MaxMaintenanceMinutes is the longest a service can be silenced at once
	MaxMaintenanceMinutes = 7 * 24 * 60
	// CertWarningDays is how long before its end a certificate counts as expiring
	CertWarningDays = 15
	// checkIntervalSlack lets a check run when its interval has almost
	// passed: cycles never start at the exact same second
	checkIntervalSlack     = 5 * time.Second
	maxCheckTargetLength   = 255
	maxAcceptedCodesLength = 120
)

// ServiceCheck is how one service is checked, and what its last check
// learned. A service without one gets the default HTTP check.
type ServiceCheck struct {
	ServiceID        string     `json:"service_id"`
	CheckType        string     `json:"check_type"`
	CheckTarget      string     `json:"check_target"`
	IntervalSeconds  int        `json:"interval_seconds"`
	AcceptedCodes    string     `json:"accepted_codes"`
	MaintenanceUntil *time.Time `json:"maintenance_until"`
	CertExpiresAt    *time.Time `json:"cert_expires_at"`
	LastCheckedAt    *time.Time `json:"last_checked_at"`
}

// DefaultServiceCheck is the check of a service without settings
func DefaultServiceCheck(serviceID string) *ServiceCheck {
	return &ServiceCheck{ServiceID: serviceID, CheckType: CheckTypeHTTP}
}

// InMaintenance reports whether checks are paused at now
func (c *ServiceCheck) InMaintenance(now time.Time) bool {
	return c != nil && c.MaintenanceUntil != nil && c.MaintenanceUntil.After(now)
}

// Due reports whether a periodic check should run at now: not during
// maintenance, and not before the service's own interval has passed. A nil
// check is always due.
func (c *ServiceCheck) Due(now time.Time) bool {
	if c == nil {
		return true
	}
	if c.InMaintenance(now) {
		return false
	}
	if c.IntervalSeconds <= 0 || c.LastCheckedAt == nil {
		return true
	}
	return now.Sub(*c.LastCheckedAt) >= time.Duration(c.IntervalSeconds)*time.Second-checkIntervalSlack
}

// CertExpiring reports whether the certificate seen at the last check ends
// within CertWarningDays of now, or has ended
func (c *ServiceCheck) CertExpiring(now time.Time) bool {
	return c != nil && c.CertExpiresAt != nil && c.CertExpiresAt.Before(now.Add(CertWarningDays*24*time.Hour))
}

// ServiceCheckRequest is the body that sets how a service is checked
type ServiceCheckRequest struct {
	CheckType       string `json:"check_type"`
	CheckTarget     string `json:"check_target"`
	IntervalSeconds int    `json:"interval_seconds"`
	AcceptedCodes   string `json:"accepted_codes"`
}

// Normalize trims the request, fills in defaults and reports what is wrong
// with it in words a user can act on
func (r *ServiceCheckRequest) Normalize() error {
	r.CheckType = strings.ToLower(strings.TrimSpace(r.CheckType))
	r.CheckTarget = strings.TrimSpace(r.CheckTarget)
	r.AcceptedCodes = strings.ReplaceAll(r.AcceptedCodes, " ", "")
	if r.CheckType == "" {
		r.CheckType = CheckTypeHTTP
	}
	if len(r.CheckTarget) > maxCheckTargetLength {
		return errors.New("The target is too long")
	}
	if len(r.AcceptedCodes) > maxAcceptedCodesLength {
		return errors.New("The list of status codes is too long")
	}
	if r.IntervalSeconds != 0 && (r.IntervalSeconds < MinCheckInterval || r.IntervalSeconds > MaxCheckInterval) {
		return fmt.Errorf("The interval must be 0 (the server's) or %d to %d seconds", MinCheckInterval, MaxCheckInterval)
	}

	switch r.CheckType {
	case CheckTypeHTTP:
		r.CheckTarget = ""
		if _, err := ParseAcceptedCodes(r.AcceptedCodes); err != nil {
			return err
		}
	case CheckTypeTCP:
		r.AcceptedCodes = ""
		if err := ValidateTCPTarget(r.CheckTarget); err != nil {
			return err
		}
	case CheckTypeDNS:
		r.AcceptedCodes = ""
		if _, _, err := SplitDNSTarget(r.CheckTarget); err != nil {
			return err
		}
	default:
		return errors.New("The check type must be http, tcp or dns")
	}
	return nil
}

// StatusCodeRange is an inclusive range of HTTP status codes
type StatusCodeRange struct {
	From, To int
}

// ParseAcceptedCodes reads a list like "200-399,401". An empty list gives
// no ranges, which means the default.
func ParseAcceptedCodes(list string) ([]StatusCodeRange, error) {
	list = strings.ReplaceAll(list, " ", "")
	if list == "" {
		return nil, nil
	}
	invalid := errors.New("Status codes look like 200-399,401: codes from 100 to 599, with a dash for a range")
	var ranges []StatusCodeRange
	for _, part := range strings.Split(list, ",") {
		from, to, isRange := strings.Cut(part, "-")
		if !isRange {
			to = from
		}
		low, errLow := strconv.Atoi(from)
		high, errHigh := strconv.Atoi(to)
		if errLow != nil || errHigh != nil || low < 100 || high > 599 || low > high {
			return nil, invalid
		}
		ranges = append(ranges, StatusCodeRange{From: low, To: high})
	}
	return ranges, nil
}

// StatusAccepted reports whether an HTTP status counts as online: within
// the ranges, or 200 to 399 when there are none
func StatusAccepted(ranges []StatusCodeRange, code int) bool {
	if len(ranges) == 0 {
		return code >= 200 && code < 400
	}
	for _, r := range ranges {
		if code >= r.From && code <= r.To {
			return true
		}
	}
	return false
}

// ValidateTCPTarget checks a host:port target
func ValidateTCPTarget(target string) error {
	host, port, err := net.SplitHostPort(target)
	if err != nil || host == "" {
		return errors.New("A TCP check needs a target like 192.168.1.75:47989")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return errors.New("The port must be 1 to 65535")
	}
	return nil
}

// SplitDNSTarget reads a DNS check target, name@server or name@server:port,
// and returns the name to look up and the server address with its port
// (53 when none is given)
func SplitDNSTarget(target string) (name, server string, err error) {
	invalid := errors.New("A DNS check needs a target like nimbus.home.arpa@192.168.1.20")
	at := strings.LastIndex(target, "@")
	if at <= 0 || at == len(target)-1 {
		return "", "", invalid
	}
	name, server = strings.TrimSpace(target[:at]), strings.TrimSpace(target[at+1:])
	if name == "" || server == "" || strings.ContainsAny(name, " /:") {
		return "", "", invalid
	}
	host, port, splitErr := net.SplitHostPort(server)
	if splitErr != nil {
		// No port: a bare host or IPv6 address
		return name, net.JoinHostPort(strings.Trim(server, "[]"), "53"), nil
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || host == "" {
		return "", "", invalid
	}
	return name, server, nil
}
