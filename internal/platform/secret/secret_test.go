package secret

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func testKey(t *testing.T) string {
	t.Helper()
	var key [32]byte
	_, err := rand.Read(key[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(key[:])
}

func TestRoundTrip(t *testing.T) {
	svc, err := New(testKey(t))
	require.NoError(t, err)
	require.True(t, svc.Configured())

	sealed, err := svc.Encrypt("super-secret-api-key")
	require.NoError(t, err)
	require.NotContains(t, sealed, "super-secret-api-key")

	plain, err := svc.Decrypt(sealed)
	require.NoError(t, err)
	require.Equal(t, "super-secret-api-key", plain)
}

func TestEmptyPlaintextAndCiphertext(t *testing.T) {
	svc, err := New(testKey(t))
	require.NoError(t, err)
	plain, err := svc.Decrypt("")
	require.NoError(t, err)
	require.Empty(t, plain)
}

func TestUnconfiguredFailsClosed(t *testing.T) {
	svc, err := New("")
	require.NoError(t, err)
	require.False(t, svc.Configured())

	_, err = svc.Encrypt("x")
	require.True(t, errors.Is(err, ErrNotConfigured))
}

func TestRejectsMalformedKeyAndCiphertext(t *testing.T) {
	_, err := New("not-base64")
	require.Error(t, err)
	_, err = New(base64.StdEncoding.EncodeToString([]byte("short")))
	require.Error(t, err)

	svc, err := New(testKey(t))
	require.NoError(t, err)
	_, err = svc.Decrypt("v2:abc:def")
	require.True(t, errors.Is(err, ErrInvalidCiphertext))
	_, err = svc.Decrypt("v1:not-base64:not-base64")
	require.True(t, errors.Is(err, ErrInvalidCiphertext))
}

func TestWrongKeyCannotDecrypt(t *testing.T) {
	first, err := New(testKey(t))
	require.NoError(t, err)
	sealed, err := first.Encrypt("x")
	require.NoError(t, err)

	second, err := New(testKey(t))
	require.NoError(t, err)
	_, err = second.Decrypt(sealed)
	require.True(t, errors.Is(err, ErrInvalidCiphertext))
}
