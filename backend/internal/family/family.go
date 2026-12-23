package family

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrForbidden   = errors.New("family access denied")
	ErrNotFound    = errors.New("family or guardian not found")
	ErrInvalidName = errors.New("invalid family name")
	ErrKeyConflict = errors.New("family creation key already used with another name")
)

// Actor describes the active membership selected from the authenticated session.
type Actor struct {
	UserID   string
	TenantID string
	Role     string
}

type Permission int

const (
	ViewFamilies Permission = iota
	ManageFamilies
)

func (actor Actor) Allows(permission Permission) bool {
	switch actor.Role {
	case "tenant_owner", "tenant_admin":
		return permission == ViewFamilies || permission == ManageFamilies
	case "guardian":
		return permission == ViewFamilies
	default:
		return false
	}
}

type Family struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenantId"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Guardian struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	Active      bool   `json:"active"`
}

func NormalizeName(name string) (string, error) {
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 160 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", ErrInvalidName
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrInvalidName
	}
	return name, nil
}
