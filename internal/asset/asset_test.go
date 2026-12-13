package asset

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
)

// 1×1 PNG.
func tinyPNG(t *testing.T) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(
		"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	require.NoError(t, err)
	return b
}

func TestDetectType(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`)
	svgDecl := []byte(`<?xml version="1.0" encoding="UTF-8"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`)

	cases := []struct {
		name     string
		filename string
		data     []byte
		want     string
	}{
		{"png", "a.png", tinyPNG(t), "image/png"},
		{"jpeg", "a.jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, "image/jpeg"},
		{"gif", "a.gif", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), "image/gif"},
		{"svg", "a.svg", svg, "image/svg+xml"},
		{"svg with declaration", "a.svg", svgDecl, "image/svg+xml"},
		{"svg sniffed without extension", "blob", svg, "image/svg+xml"},
		{"webp", "a.webp", append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 40)...), "image/webp"},
		{"text", "a.txt", []byte("hello"), "text/plain"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, detectType(tc.filename, tc.data))
		})
	}
}

// SVG is XML, so the sniffed type is text/xml — the allow-list must not
// depend on http.DetectContentType alone. WebP is not decodable by the
// stdlib without x/image, so it must not go through image.DecodeConfig.
func TestStoreAcceptsEveryAllowedType(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`)
	require.Equal(t, "image/svg+xml", detectType("icon.svg", svg))
	require.True(t, allowedTypes["image/svg+xml"])

	webp := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 40)...)
	require.Equal(t, "image/webp", detectType("icon.webp", webp))
	require.True(t, allowedTypes["image/webp"])

	// A raster image we cannot measure must not be rejected as unreadable.
	require.False(t, isRasterDecodable("image/webp"))
	require.True(t, isRasterDecodable("image/png"))
}

var _ = bytes.MinRead
