// Package asset stores small uploaded images (subscription icons) in the
// database and serves them back. Single-node personal edition: no object
// storage, no image processing — the bytes are kept exactly as uploaded
// and the UI scales them with CSS.
package asset

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // register the GIF decoder
	_ "image/jpeg" // register the JPEG decoder
	"image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"golang.org/x/image/draw"
	"gorm.io/gorm"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
)

// Limits keep the row (and every list response carrying its URL) small.
const (
	// MaxBytes is the largest upload accepted.
	MaxBytes = 10 << 20
	// MaxDimension is the largest raster width/height accepted on input.
	MaxDimension = 8192
	// MaxStoredDimension is the size oversized rasters are downscaled to
	// before storing, so an icon never costs more than a few tens of KB.
	MaxStoredDimension = 512
)

// Asset is one stored image. Bytes are the original upload.
type Asset struct {
	ID          uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID uuid.UUID `gorm:"column:workspace_id;type:uuid"`
	Mime        string    `gorm:"column:mime"`
	Size        int       `gorm:"column:size"`
	Width       int       `gorm:"column:width"`
	Height      int       `gorm:"column:height"`
	Bytes       []byte    `gorm:"column:bytes"`
	CreatedAt   time.Time `gorm:"column:created_at;type:timestamptz"`
}

// TableName pins the singular table name (migration 0007).
func (Asset) TableName() string { return "cadence_asset" }

// Service stores and loads assets.
type Service struct{ db *gorm.DB }

// NewService builds the service.
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

// allowedTypes are the content types accepted for an icon.
var allowedTypes = map[string]bool{
	"image/png":     true,
	"image/jpeg":    true,
	"image/gif":     true,
	"image/webp":    true,
	"image/svg+xml": true,
}

// Store validates and persists an upload. filename is only used to detect
// SVG (whose bytes are XML, not an image the stdlib can decode).
func (s *Service) Store(ctx context.Context, workspaceID uuid.UUID, filename string, data []byte) (Asset, error) {
	if len(data) == 0 {
		return Asset{}, webutil.Field("file", "is empty")
	}
	if len(data) > MaxBytes {
		return Asset{}, webutil.Field("file", fmt.Sprintf("must be at most %d KiB", MaxBytes>>10))
	}

	mime := detectType(filename, data)
	if !allowedTypes[mime] {
		return Asset{}, webutil.Field("file", "must be a PNG, JPEG, GIF, WebP or SVG image")
	}

	stored, mime, width, height, err := normalizeImage(mime, data)
	if err != nil {
		return Asset{}, err
	}
	data = stored

	a := Asset{
		ID:          uuid.New(),
		WorkspaceID: workspaceID,
		Mime:        mime,
		Size:        len(data),
		Width:       width,
		Height:      height,
		Bytes:       data,
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.db.WithContext(ctx).Create(&a).Error; err != nil {
		return Asset{}, fmt.Errorf("store asset: %w", err)
	}
	return a, nil
}

// Get returns one asset scoped to the workspace.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (Asset, error) {
	var a Asset
	err := s.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		First(&a).Error
	if err != nil {
		return Asset{}, webutil.MapDBError(err)
	}
	return a, nil
}

// isRasterDecodable reports whether the stdlib can measure this type.
// WebP has no stdlib decoder (x/image/webp would be a new dependency), so
// WebP uploads skip the pixel-dimension check; SVG is vector.
func isRasterDecodable(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/gif":
		return true
	}
	return false
}

// normalizeImage downscales oversized rasters to MaxStoredDimension and
// re-encodes them as PNG (with transparency preserved). Small rasters keep
// their original bytes and format; SVG and WebP pass through untouched.
func normalizeImage(mime string, data []byte) ([]byte, string, int, int, error) {
	if !isRasterDecodable(mime) {
		return data, mime, 0, 0, nil
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", 0, 0, webutil.Field("file", "is not a readable image")
	}
	if cfg.Width > MaxDimension || cfg.Height > MaxDimension {
		return nil, "", 0, 0, webutil.Field("file",
			fmt.Sprintf("must be at most %d×%d pixels", MaxDimension, MaxDimension))
	}

	if cfg.Width <= MaxStoredDimension && cfg.Height <= MaxStoredDimension {
		return data, mime, cfg.Width, cfg.Height, nil
	}

	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", 0, 0, webutil.Field("file", "is not a readable image")
	}
	dst := scaleToFit(src, MaxStoredDimension)

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, "", 0, 0, fmt.Errorf("encode resized image: %w", err)
	}
	b := dst.Bounds()
	return buf.Bytes(), "image/png", b.Dx(), b.Dy(), nil
}

// scaleToFit resizes src so its longest side is at most max, keeping the
// aspect ratio.
func scaleToFit(src image.Image, max int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	longest := w
	if h > longest {
		longest = h
	}
	if longest <= max {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
		return dst
	}
	scale := float64(max) / float64(longest)
	nw := int(math.Round(float64(w) * scale))
	nh := int(math.Round(float64(h) * scale))
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

// detectType inspects the bytes, never the browser's content type.
// SVG is XML (sniffed as text/xml) and WebP sniffs as octet-stream, so
// both are recognised before falling back to http.DetectContentType.
func detectType(filename string, data []byte) string {
	head := data
	if len(head) > 1024 {
		head = head[:1024]
	}
	if isSVG(filename, head) {
		return "image/svg+xml"
	}
	if isWebP(head) {
		return "image/webp"
	}
	detected := http.DetectContentType(head)
	// Go may append "; charset=…" to text types.
	if i := strings.IndexByte(detected, ';'); i >= 0 {
		detected = strings.TrimSpace(detected[:i])
	}
	return detected
}

// isSVG checks for an SVG document: an XML prolog containing <svg, a body
// starting with <svg, or a .svg filename whose content starts with markup.
func isSVG(filename string, head []byte) bool {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(head, []byte{0xEF, 0xBB, 0xBF}))
	if bytes.HasPrefix(trimmed, []byte("<svg")) {
		return true
	}
	if bytes.HasPrefix(trimmed, []byte("<?xml")) && bytes.Contains(trimmed, []byte("<svg")) {
		return true
	}
	return strings.HasSuffix(strings.ToLower(filename), ".svg") &&
		bytes.HasPrefix(trimmed, []byte("<"))
}

func isWebP(head []byte) bool {
	return len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP"
}

// Handler exposes /assets.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts the asset endpoints. Requires auth + workspace.
func (h *Handler) Routes(r chi.Router) {
	r.Post("/assets", h.upload)
	r.Get("/assets/{id}", h.get)
}

// UploadDTO is the wire representation returned after an upload.
type UploadDTO struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Mime   string `json:"mime"`
	Size   int    `json:"size"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func toDTO(a Asset) UploadDTO {
	return UploadDTO{
		ID:     a.ID.String(),
		URL:    "/api/v1/assets/" + a.ID.String(),
		Mime:   a.Mime,
		Size:   a.Size,
		Width:  a.Width,
		Height: a.Height,
	}
}

func (h *Handler) scope(r *http.Request) (uuid.UUID, error) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		return uuid.Nil, pkgerrors.ErrForbidden
	}
	return auth.Workspace.ID, nil
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	// Cap the request above the file limit so the multipart envelope fits.
	r.Body = http.MaxBytesReader(w, r.Body, MaxBytes+64<<10)
	if err := r.ParseMultipartForm(MaxBytes + 64<<10); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpserver.RespondError(w, r, h.log,
				webutil.Field("file", fmt.Sprintf("must be at most %d KiB", MaxBytes>>10)))
			return
		}
		httpserver.RespondError(w, r, h.log,
			webutil.Field("file", "must be a multipart form with a file field"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpserver.RespondError(w, r, h.log, webutil.Field("file", "is required"))
		return
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, MaxBytes+1))
	if err != nil {
		httpserver.RespondError(w, r, h.log, webutil.Field("file", "could not be read"))
		return
	}

	stored, err := h.svc.Store(r.Context(), wsID, header.Filename, data)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"asset": toDTO(stored)})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := webutil.UUIDParam(r, "id")
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	a, err := h.svc.Get(r.Context(), wsID, id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	w.Header().Set("Content-Type", a.Mime)
	w.Header().Set("Content-Length", fmt.Sprint(len(a.Bytes)))
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// SVG is served to an <img> tag only; never let it run as a document.
	if a.Mime == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(a.Bytes)
}
