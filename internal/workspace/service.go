package workspace

import (
	"context"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	pkgerrors "subtrack/pkg/errors"
	"subtrack/pkg/money"
)

// Service holds workspace business rules.
type Service struct {
	repo Repository
}

// NewService builds the service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

var validate = validator.New()

// Current returns the caller's personal workspace.
func (s *Service) Current(ctx context.Context, userID uuid.UUID) (Workspace, error) {
	return s.repo.PersonalForUser(ctx, userID)
}

// UpdateInput carries patchable settings. DisplayConverted is optional:
// nil leaves the current value untouched.
type UpdateInput struct {
	Name             string `json:"name" validate:"required,max=100"`
	BaseCurrency     string `json:"base_currency" validate:"required,len=3"`
	Timezone         string `json:"timezone" validate:"required,max=64"`
	DisplayConverted *bool  `json:"display_converted"`
}

// Update applies workspace settings (plan §8.2 PATCH /workspaces/current).
func (s *Service) Update(ctx context.Context, ws Workspace, in UpdateInput) (Workspace, error) {
	in.BaseCurrency = upper(in.BaseCurrency)
	if !money.Validate(in.BaseCurrency) {
		return Workspace{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("base_currency", "must be an ISO 4217 code"))
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return Workspace{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("timezone", "must be an IANA timezone name"))
	}
	if err := validate.Struct(in); err != nil {
		return Workspace{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("name", "must be 1-100 characters"))
	}

	updated := ws
	updated.Name = in.Name
	updated.BaseCurrency = in.BaseCurrency
	updated.Timezone = in.Timezone
	if in.DisplayConverted != nil {
		updated.DisplayConverted = *in.DisplayConverted
	}
	if err := s.repo.Update(ctx, updated); err != nil {
		return Workspace{}, err
	}
	return updated, nil
}

func upper(s string) string {
	out := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		out[i] = c
	}
	return string(out)
}
