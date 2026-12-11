package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
)

var jwtSecret = []byte("your-secret-key-change-in-production")

// GolangJWTTokenStore implements jwtauth.Store using github.com/golang-jwt/jwt
type GolangJWTTokenStore struct {
	secret   []byte
	mu       sync.RWMutex
	revoked  map[string]bool // map of jti/exp -> revoked
	sessions map[string]bool // map of sid -> revoked (revokes all tokens in session)
}

// NewGolangJWTTokenStore creates a new TokenStore using golang-jwt/jwt
func NewGolangJWTTokenStore(secret []byte) *GolangJWTTokenStore {
	return &GolangJWTTokenStore{
		secret:   secret,
		revoked:  make(map[string]bool),
		sessions: make(map[string]bool),
	}
}

// Validate parses and validates a JWT token
func (s *GolangJWTTokenStore) Validate(_ context.Context, tokenString string) (jwtauth.JWTClaims, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
		// Validate signing method
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return s.secret, nil
	})

	if err != nil || !token.Valid {
		return nil, err
	}

	return token.Claims, nil
}

// Generate creates a new JWT token for the given claims
func (s *GolangJWTTokenStore) Generate(_ context.Context, claims jwtauth.JWTClaims, tokenType jwtauth.TokenType, ttl time.Duration) (string, error) {
	mapClaims, ok := claims.(jwt.MapClaims)
	if !ok {
		// Convert map[string]any to jwt.MapClaims
		if m, ok := claims.(map[string]any); ok {
			mapClaims = jwt.MapClaims(m)
		} else {
			return "", fmt.Errorf("unsupported claims type")
		}
	}

	// exp is already set by jwtauth.GenerateAccessToken/GenerateRefreshToken
	// Just add type claim for refresh tokens
	if tokenType == jwtauth.RefreshToken {
		mapClaims["type"] = jwtauth.TokenTypeRefresh
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, mapClaims)
	return token.SignedString(s.secret)
}

// Revoke marks a token and its session as revoked
func (s *GolangJWTTokenStore) Revoke(ctx context.Context, claims map[string]any) error {
	key := revocationKey(claims)
	sid, _ := claims["sid"].(string)

	s.mu.Lock()
	defer s.mu.Unlock()
	if key != "" {
		s.revoked[key] = true
	}
	if sid != "" {
		s.sessions[sid] = true
	}
	return nil
}

// IsRevoked checks if a token has been revoked
func (s *GolangJWTTokenStore) IsRevoked(ctx context.Context, claims map[string]any) (bool, error) {
	key := revocationKey(claims)
	sid, _ := claims["sid"].(string)

	s.mu.RLock()
	defer s.mu.RUnlock()
	if sid != "" && s.sessions[sid] {
		return true, nil
	}
	return key != "" && s.revoked[key], nil
}

// Consume atomically checks and revokes a token and its session.
func (s *GolangJWTTokenStore) Consume(_ context.Context, claims map[string]any) (bool, error) {
	key := revocationKey(claims)
	sid, _ := claims["sid"].(string)
	if key == "" && sid == "" {
		return false, jwtauth.ErrTokenNotConsumable
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if sid != "" && s.sessions[sid] {
		return false, nil
	}
	if key != "" && s.revoked[key] {
		return false, nil
	}
	if key != "" {
		s.revoked[key] = true
	}
	if sid != "" {
		s.sessions[sid] = true
	}
	return true, nil
}

// revocationKey builds the per-token revocation key. A jti is used when
// present. The login handler gives the pair a shared sid, which revokes both
// tokens as a session. Legacy tokens without a jti fall back to sub and exp.
func revocationKey(claims map[string]any) string {
	if jti, _ := claims["jti"].(string); jti != "" {
		return "jti:" + jti
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return ""
	}
	switch exp := claims["exp"].(type) {
	case int64:
		return fmt.Sprintf("sub:%s:%d", sub, exp)
	case float64:
		return fmt.Sprintf("sub:%s:%d", sub, int64(exp))
	default:
		return ""
	}
}

// Close releases resources associated with the store.
// For GolangJWTTokenStore, this is a no-op.
func (s *GolangJWTTokenStore) Close() error {
	return nil
}

func main() {
	app := zh.New()

	// Create TokenStore using golang-jwt/jwt
	tokenStore := NewGolangJWTTokenStore(jwtSecret)

	jwtCfg := jwtauth.Config{
		Store:           tokenStore,
		RequiredClaims:  []string{"sub"},
		ExcludedPaths:   []string{"/login"},
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	}

	// Public login endpoint
	app.POST("/login", loginHandlerGolangJWT(jwtCfg))

	// Refresh token endpoint
	app.POST("/auth/refresh", jwtauth.RefreshTokenHandler(jwtCfg))

	// Protected endpoints
	app.Use(jwtauth.New(jwtCfg))

	app.GET("/api/profile", zh.HandlerFunc(profileHandlerGolangJWT))

	log.Fatal(app.Start(context.Background()))
}

func loginHandlerGolangJWT(cfg jwtauth.Config) zh.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}

		if err := zh.B.JSON(r.Body, &req); err != nil {
			return zh.R.JSON(w, http.StatusBadRequest, zh.M{"error": "invalid request"})
		}

		// Demo credentials
		if req.Username != "alice" || req.Password != "secret" {
			return zh.R.JSON(w, http.StatusUnauthorized, zh.M{"error": "invalid credentials"})
		}

		// Generate a session ID that links access and refresh tokens
		sessionID := fmt.Sprintf("%s_%d", req.Username, time.Now().UnixNano())

		claims := map[string]any{
			"sub":   req.Username,
			"scope": "read write",
			"sid":   sessionID,
		}

		accessToken, err := jwtauth.GenerateAccessToken(r, claims, cfg)
		if err != nil {
			return zh.R.JSON(w, http.StatusInternalServerError, zh.M{"error": "failed to generate token"})
		}

		refreshToken, err := jwtauth.GenerateRefreshToken(r, claims, cfg)
		if err != nil {
			return zh.R.JSON(w, http.StatusInternalServerError, zh.M{"error": "failed to generate token"})
		}

		return zh.R.JSON(w, http.StatusOK, zh.M{
			"access_token":  accessToken,
			"refresh_token": refreshToken,
			"token_type":    "Bearer",
			"expires_in":    int(cfg.AccessTokenTTL.Seconds()),
		})
	}
}

func profileHandlerGolangJWT(w http.ResponseWriter, r *http.Request) error {
	jwtWrapper := jwtauth.GetClaims(r)

	// Type assert to map[string]any (claims are normalized by middleware)
	claims := jwtWrapper.Raw()
	if claims == nil {
		return zh.R.JSON(w, http.StatusUnauthorized, zh.M{"error": "no claims found"})
	}

	m, ok := claims.(map[string]any)
	if !ok {
		return zh.R.JSON(w, http.StatusInternalServerError, zh.M{"error": "invalid claims type"})
	}

	subject, _ := m["sub"].(string)
	return zh.R.JSON(w, http.StatusOK, zh.M{
		"subject": subject,
		"message": "Hello from golang-jwt/jwt example",
		"scopes":  jwtWrapper.Scopes(),
	})
}
