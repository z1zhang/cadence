package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	pkgerrors "subtrack/pkg/errors"
)

// SessionTTL is the default session lifetime; the composition root can
// override it per deployment via NewService.
const SessionTTL = 720 * time.Hour

// bcryptCost is deliberately generous: login is rare, hashing happens
// on a background-capable request path.
const bcryptCost = 12

var emailRe = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

// Service implements the identity business logic.
type Service struct {
	repo       Repository
	sessionTTL time.Duration
}

// NewService builds the service. sessionTTL <= 0 falls back to the
// SessionTTL default.
func NewService(repo Repository, sessionTTL time.Duration) *Service {
	if sessionTTL <= 0 {
		sessionTTL = SessionTTL
	}
	return &Service{repo: repo, sessionTTL: sessionTTL}
}

// SessionTTL reports the effective session lifetime; the HTTP layer
// mirrors it in the cookie Max-Age.
func (s *Service) SessionTTL() time.Duration { return s.sessionTTL }

// RegisterResult is returned by Register.
type RegisterResult struct {
	User        User
	WorkspaceID uuid.UUID
}

// Register validates the input, hashes the password and creates the
// user plus their personal workspace in one transaction.
func (s *Service) Register(ctx context.Context, email, password, displayName string) (RegisterResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)

	if err := validateEmail(email); err != nil {
		return RegisterResult{}, err
	}
	if err := validatePassword(password); err != nil {
		return RegisterResult{}, err
	}
	if len(displayName) > 100 {
		return RegisterResult{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("display_name", "must be at most 100 characters"))
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return RegisterResult{}, fmt.Errorf("hashing password: %w", err)
	}

	user := User{Email: email, PasswordHash: string(hash), DisplayName: displayName}
	created, workspaceID, err := s.repo.CreateRegistration(ctx, user)
	if err != nil {
		return RegisterResult{}, err
	}
	return RegisterResult{User: created, WorkspaceID: workspaceID}, nil
}

// LoginResult is returned by Login.
type LoginResult struct {
	User  User
	Token string // raw cookie value; store only the hash
}

// Login verifies credentials and creates a new session.
func (s *Service) Login(ctx context.Context, email, password string) (LoginResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if err := validateEmail(email); err != nil {
		return LoginResult{}, pkgerrors.ErrUnauthorized
	}

	user, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		// Do not reveal whether the account exists.
		return LoginResult{}, pkgerrors.ErrUnauthorized
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return LoginResult{}, pkgerrors.ErrUnauthorized
	}

	token, err := newSessionToken()
	if err != nil {
		return LoginResult{}, err
	}
	_, err = s.repo.CreateSession(ctx, Session{
		UserID:    user.ID,
		TokenHash: hashToken(token),
		ExpiresAt: time.Now().Add(s.sessionTTL),
	})
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{User: user, Token: token}, nil
}

// Authenticate resolves a raw session cookie token to the user.
func (s *Service) Authenticate(ctx context.Context, token string) (Login, error) {
	if token == "" {
		return Login{}, pkgerrors.ErrUnauthorized
	}
	user, sessionID, err := s.repo.SessionByTokenHash(ctx, hashToken(token))
	if err != nil {
		return Login{}, pkgerrors.ErrUnauthorized
	}
	return Login{User: user, SessionID: sessionID}, nil
}

// Logout revokes the current session.
func (s *Service) Logout(ctx context.Context, sessionID, userID uuid.UUID) error {
	return s.repo.RevokeSession(ctx, sessionID, userID)
}

// ChangePasswordResult carries the fresh login session.
type ChangePasswordResult struct {
	Token string
}

// ChangePassword verifies the old password, stores the new hash and
// revokes every existing session, then issues a fresh one so the
// current browser stays logged in.
func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, oldPassword, newPassword string) (ChangePasswordResult, error) {
	if err := validatePassword(newPassword); err != nil {
		return ChangePasswordResult{}, err
	}
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return ChangePasswordResult{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(oldPassword)) != nil {
		return ChangePasswordResult{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("current_password", "is incorrect"))
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcryptCost)
	if err != nil {
		return ChangePasswordResult{}, fmt.Errorf("hashing password: %w", err)
	}
	if err := s.repo.UpdateUserPassword(ctx, userID, string(hash)); err != nil {
		return ChangePasswordResult{}, err
	}

	// All sessions become invalid — including the current one — so a
	// stolen cookie dies with the password change. Issue a fresh token
	// for the caller.
	if _, err := s.repo.RevokeAllUserSessions(ctx, userID); err != nil {
		return ChangePasswordResult{}, err
	}
	token, err := newSessionToken()
	if err != nil {
		return ChangePasswordResult{}, err
	}
	if _, err := s.repo.CreateSession(ctx, Session{
		UserID:    userID,
		TokenHash: hashToken(token),
		ExpiresAt: time.Now().Add(s.sessionTTL),
	}); err != nil {
		return ChangePasswordResult{}, err
	}
	return ChangePasswordResult{Token: token}, nil
}

// NewSession issues a fresh login session for userID and returns the
// raw cookie token.
func (s *Service) NewSession(ctx context.Context, userID uuid.UUID) (string, error) {
	token, err := newSessionToken()
	if err != nil {
		return "", err
	}
	if _, err := s.repo.CreateSession(ctx, Session{
		UserID:    userID,
		TokenHash: hashToken(token),
		ExpiresAt: time.Now().Add(s.sessionTTL),
	}); err != nil {
		return "", err
	}
	return token, nil
}

// newSessionToken returns 32 random bytes, base64url-encoded.
func newSessionToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generating session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// hashToken is the only thing we persist about a session token.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// HashToken exposes token hashing for tests.
func HashToken(token string) string { return hashToken(token) }

func validateEmail(email string) error {
	if !emailRe.MatchString(email) || len(email) > 320 {
		return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("email", "must be a valid email address"))
	}
	return nil
}

func validatePassword(pw string) error {
	if len(pw) < PasswordMinLen || len(pw) > PasswordMaxLen {
		return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(
			"password", fmt.Sprintf("must be between %d and %d characters", PasswordMinLen, PasswordMaxLen)))
	}
	// Length is the main policy; require at least one letter and one
	// digit to block trivially guessed passwords.
	var hasLetter, hasDigit bool
	for _, r := range pw {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(
			"password", "must contain at least one letter and one digit"))
	}
	return nil
}
