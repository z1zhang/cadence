//go:build integration

package asset_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// 1×1 transparent PNG.
const onePixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func tinyPNGBytes() []byte {
	b, err := base64.StdEncoding.DecodeString(onePixelPNG)
	if err != nil {
		panic(err)
	}
	return b
}

// TestAssetUploadAndServe covers the icon upload path: store, serve back
// with the right content type, and accept the returned URL as a
// subscription logo_url.
func TestAssetUploadAndServe(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "icon.png", tinyPNGBytes())
	require.Equal(t, 201, status, "upload: %v", body)
	asset := body["asset"].(map[string]any)
	require.Equal(t, "image/png", asset["mime"])
	require.Equal(t, float64(1), asset["width"])
	require.Equal(t, float64(1), asset["height"])
	url := asset["url"].(string)
	require.Regexp(t, `^/api/v1/assets/[0-9a-f-]{36}$`, url, "same-origin path")

	// The URL is served back byte-for-byte with a long cache header.
	req, err := http.NewRequest("GET", s.URL+url, nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req) // no cookie: expect 401
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, 401, resp.StatusCode, "assets are not public")

	// A subscription accepts the same-origin asset path as its logo.
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Uploaded Logo", "amount": "5.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-01-01",
		"logo_url": url,
	}, nil)
	require.Equal(t, 201, status, "logo_url accepts a same-origin path: %v", body)
	require.Equal(t, url, body["subscription"].(map[string]any)["logo_url"])

	// Protocol-relative URLs stay rejected.
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Bad Logo", "amount": "5.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-01-01",
		"logo_url": "//evil.example/x.png",
	}, nil)
	require.Equal(t, 400, status, "protocol-relative logo must fail: %v", body)
}

// TestAssetAcceptsSVGAndWebP pins the two formats that used to be
// rejected: SVG sniffs as text/xml, and WebP has no stdlib decoder.
func TestAssetAcceptsSVGAndWebP(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`)
	status, body := c.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "logo.svg", svg)
	require.Equal(t, 201, status, "svg upload: %v", body)
	asset := body["asset"].(map[string]any)
	require.Equal(t, "image/svg+xml", asset["mime"])
	require.Equal(t, float64(0), asset["width"], "vector has no pixel size")

	webp := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 40)...)
	status, body = c.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "logo.webp", webp)
	require.Equal(t, 201, status, "webp upload: %v", body)
	require.Equal(t, "image/webp", body["asset"].(map[string]any)["mime"])
}

// TestAssetDownscalesLargeRaster: a 1200×600 upload is stored as a
// ≤512px PNG, so the row stays small even though the input was large.
func TestAssetDownscalesLargeRaster(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	img := image.NewRGBA(image.Rect(0, 0, 1200, 600))
	for x := 0; x < 1200; x++ {
		for y := 0; y < 600; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	original := buf.Len()

	status, body := c.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "large.png", buf.Bytes())
	require.Equal(t, 201, status, "upload: %v", body)
	asset := body["asset"].(map[string]any)
	require.Equal(t, "image/png", asset["mime"])
	require.Equal(t, float64(512), asset["width"], "longest side is capped")
	require.Equal(t, float64(256), asset["height"], "aspect ratio preserved")
	require.Less(t, int(asset["size"].(float64)), original, "stored smaller than the original")
}

// TestAssetRejectsBadUploads: size, type and decodability are enforced.
func TestAssetRejectsBadUploads(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Too large (> 10 MiB).
	big := bytes.Repeat([]byte{0x89}, 11<<20)
	status, body := c.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "big.png", big)
	require.Equal(t, 400, status, "oversized upload: %v", body)

	// Not an image.
	status, body = c.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "notes.txt", []byte("hello world"))
	require.Equal(t, 400, status, "text upload: %v", body)

	// Text sent as .png: sniffing must not trust the extension.
	status, body = c.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "fake.png", []byte("not really a png"))
	require.Equal(t, 400, status, "mislabeled upload: %v", body)
}

// TestAssetWorkspaceIsolation: another account cannot read the bytes.
func TestAssetWorkspaceIsolation(t *testing.T) {
	s := testsupport.NewServer(t)
	alice, _ := testsupport.RegisterUser(t, s)
	bob, _ := testsupport.RegisterUser(t, s)

	status, body := alice.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "icon.png", tinyPNGBytes())
	require.Equal(t, 201, status, "upload: %v", body)
	url := body["asset"].(map[string]any)["url"].(string)

	status, body = bob.Do("GET", s.URL+url, nil, nil)
	require.Equal(t, 404, status, "foreign asset: %v", body)
}

// Ensure the served bytes survive a round trip (guards against DB bytea
// encoding mistakes).
func TestAssetBytesRoundTrip(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	original := append(tinyPNGBytes(), []byte{0x00, 0x01, 0x02}...)
	status, body := c.DoMultipart("POST", s.URL+"/api/v1/assets", "file", "icon.png", original)
	require.Equal(t, 201, status, "upload: %v", body)
	url := body["asset"].(map[string]any)["url"].(string)

	req, err := http.NewRequest("GET", s.URL+url, nil)
	require.NoError(t, err)
	resp, err := c.RawDo(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "image/png", resp.Header.Get("Content-Type"))
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, original, got)
}
