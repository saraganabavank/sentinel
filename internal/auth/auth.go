package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Identity is the authenticated principal used across the request pipeline.
type Identity struct {
	Subject string         `json:"subject"`
	Tenant  string         `json:"tenant"`
	Roles   []string       `json:"roles"`
	Claims  map[string]any `json:"claims,omitempty"`
}

type Validator interface {
	ValidateJWT(ctx context.Context, token string) (*Identity, error)
}

type Claims struct {
	Tenant string         `json:"tenant"`
	Roles  []string       `json:"roles"`
	Meta   map[string]any `json:"meta,omitempty"`
	jwt.RegisteredClaims
}

type Manager struct {
	secret   []byte
	issuer   string
	audience string
	ttl      time.Duration
}

func NewManager(secret, issuer, audience string, ttl time.Duration) *Manager {
	return &Manager{
		secret:   []byte(secret),
		issuer:   issuer,
		audience: audience,
		ttl:      ttl,
	}
}

// Issue mints a token for identity. A non-positive ttl (m.ttl <= 0) omits
// the "exp" claim entirely rather than backdating it -- jwt.ParseWithClaims
// only enforces expiration when the claim is present (no
// jwt.WithExpirationRequired() option is set below), so a token issued this
// way never expires until the signing secret itself is rotated. Opt-in only
// (ttl-seconds must be explicitly set to 0), so the default TTL'd behavior
// is unchanged.
func (m *Manager) Issue(ctx context.Context, identity Identity) (string, error) {
	if identity.Subject == "" {
		return "", errors.New("subject is required")
	}
	claims := Claims{
		Tenant: identity.Tenant,
		Roles:  append([]string(nil), identity.Roles...),
		Meta:   identity.Claims,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:   m.issuer,
			Subject:  identity.Subject,
			Audience: jwt.ClaimStrings{m.audience},
			IssuedAt: jwt.NewNumericDate(time.Now().UTC()),
		},
	}
	if m.ttl > 0 {
		claims.ExpiresAt = jwt.NewNumericDate(time.Now().UTC().Add(m.ttl))
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(m.secret)
}

func (m *Manager) ValidateJWT(ctx context.Context, token string) (*Identity, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	parsed, err := jwt.ParseWithClaims(token, &Claims{}, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %s", t.Header["alg"])
		}
		return m.secret, nil
	}, jwt.WithAudience(m.audience), jwt.WithIssuer(m.issuer))
	if err != nil {
		return nil, err
	}
	claims, ok := parsed.Claims.(*Claims)
	if !ok || !parsed.Valid {
		return nil, errors.New("invalid jwt claims")
	}
	identity := &Identity{
		Subject: claims.Subject,
		Tenant:  claims.Tenant,
		Roles:   append([]string(nil), claims.Roles...),
		Claims:  make(map[string]any, len(claims.Meta)+4),
	}
	for key, value := range claims.Meta {
		identity.Claims[key] = value
	}
	identity.Claims["issuer"] = claims.Issuer
	identity.Claims["audience"] = strings.Join(claims.Audience, ",")
	identity.Claims["issued_at"] = claims.IssuedAt
	identity.Claims["expires_at"] = claims.ExpiresAt
	return identity, nil
}
