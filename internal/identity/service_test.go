package identity

import (
	"strings"
	"testing"

	pkgerrors "cadence/pkg/errors"
)

func TestValidateEmail(t *testing.T) {
	valid := []string{"a@example.com", "first.last+tag@sub.example.co"}
	for _, e := range valid {
		if err := validateEmail(e); err != nil {
			t.Errorf("validateEmail(%q) = %v, want nil", e, err)
		}
	}
	invalid := []string{"", "nope", "a@b", "a b@example.com", "@example.com", "a@"}
	for _, e := range invalid {
		if err := validateEmail(e); err == nil {
			t.Errorf("validateEmail(%q) = nil, want error", e)
		}
	}
}

func TestValidateUserName(t *testing.T) {
	for _, name := range []string{"alice", "运维-01", "a.b_c"} {
		if err := validateUserName(name); err != nil {
			t.Errorf("validateUserName(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{"", " ", strings.Repeat("x", 101)} {
		if err := validateUserName(name); err == nil {
			t.Errorf("validateUserName(%q) = nil, want error", name)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	valid := []string{"password1", "abcdefgh1", "PASSword12345"}
	for _, p := range valid {
		if err := validatePassword(p); err != nil {
			t.Errorf("validatePassword(%q) = %v, want nil", p, err)
		}
	}
	invalid := []struct {
		pw   string
		want string
	}{
		{"short1", "too short"},
		{"allletters", "no digit"},
		{"12345678", "no letter"},
		{"", "empty"},
	}
	for _, tc := range invalid {
		err := validatePassword(tc.pw)
		if err == nil {
			t.Errorf("validatePassword(%q) = nil, want error (%s)", tc.pw, tc.want)
		}
	}
}

func TestTokenHashingIsOneWayAndDeterministic(t *testing.T) {
	token, err := newSessionToken()
	if err != nil {
		t.Fatalf("newSessionToken: %v", err)
	}
	if len(token) < 32 {
		t.Errorf("token too short: %d chars", len(token))
	}

	h1 := hashToken(token)
	h2 := hashToken(token)
	if h1 != h2 {
		t.Error("hashToken is not deterministic")
	}
	if len(h1) != 64 { // sha-256 hex
		t.Errorf("token hash length = %d, want 64", len(h1))
	}

	// Two different tokens must never collide (practically).
	other, _ := newSessionToken()
	if hashToken(other) == h1 {
		t.Error("different tokens produced the same hash")
	}
}

func TestEmailTakenErrorShape(t *testing.T) {
	e := pkgerrors.AsError(ErrEmailTaken)
	if e == nil {
		t.Fatal("ErrEmailTaken is not an *pkgerrors.Error")
	}
	if e.Status != 409 {
		t.Errorf("ErrEmailTaken status = %d, want 409", e.Status)
	}
	if _, ok := e.Details["email"]; !ok {
		t.Error("ErrEmailTaken missing email detail")
	}
}

func TestUsernameTakenErrorShape(t *testing.T) {
	e := pkgerrors.AsError(ErrUsernameTaken)
	if e == nil {
		t.Fatal("ErrUsernameTaken is not an *pkgerrors.Error")
	}
	if e.Status != 409 {
		t.Errorf("ErrUsernameTaken status = %d, want 409", e.Status)
	}
	if _, ok := e.Details["username"]; !ok {
		t.Error("ErrUsernameTaken missing username detail")
	}
}
