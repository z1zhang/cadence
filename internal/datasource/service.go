package datasource

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"cadence/internal/platform/secret"
	"cadence/internal/platform/webutil"
	"cadence/internal/provider"
	pkgerrors "cadence/pkg/errors"
)

// ErrSecretKeyNotConfigured is returned when a secret is supplied but
// CADENCE_SECRET_KEY is unset.
var ErrSecretKeyNotConfigured = pkgerrors.New(
	http.StatusBadRequest, "secret_key_not_configured",
	"set CADENCE_SECRET_KEY before saving provider credentials")

// Options tunes behaviour that comes from configuration.
type Options struct {
	// IconCacheTTL bounds how long provider results are reused.
	IconCacheTTL time.Duration
	// IconSearchLimit is the maximum number of results a search returns.
	IconSearchLimit int
}

const (
	defaultIconCacheTTL    = 24 * time.Hour
	defaultIconSearchLimit = 12
	maxIconQueryLength     = 100
)

// Service implements the data-source business rules.
type Service struct {
	repo     Repository
	registry *provider.Registry
	secrets  *secret.Service
	iconTTL  time.Duration
	iconMax  int
}

// NewService builds the service.
func NewService(repo Repository, registry *provider.Registry, secrets *secret.Service, opts Options) *Service {
	if opts.IconCacheTTL <= 0 {
		opts.IconCacheTTL = defaultIconCacheTTL
	}
	if opts.IconSearchLimit <= 0 {
		opts.IconSearchLimit = defaultIconSearchLimit
	}
	return &Service{
		repo:     repo,
		registry: registry,
		secrets:  secrets,
		iconTTL:  opts.IconCacheTTL,
		iconMax:  opts.IconSearchLimit,
	}
}

// Providers returns driver metadata for a kind.
func (s *Service) Providers(kind string) ([]provider.DriverInfo, error) {
	if !ValidKind(kind) {
		return nil, webutil.Field("kind", "must be exchange_rate or icon")
	}
	return s.registry.Drivers(provider.Kind(kind)), nil
}

// List returns the workspace's sources of one kind.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, kind string) ([]SourceDTO, error) {
	if !ValidKind(kind) {
		return nil, webutil.Field("kind", "must be exchange_rate or icon")
	}
	sources, err := s.repo.List(ctx, workspaceID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]SourceDTO, len(sources))
	for i := range sources {
		out[i] = sources[i].toDTO(s.configMap(sources[i]))
	}
	return out, nil
}

// Get returns one source in the workspace.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (SourceDTO, error) {
	src, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return SourceDTO{}, err
	}
	return src.toDTO(s.configMap(src)), nil
}

// Create adds a disabled source.
func (s *Service) Create(ctx context.Context, workspaceID uuid.UUID, in Input) (SourceDTO, error) {
	if !ValidKind(in.Kind) {
		return SourceDTO{}, webutil.Field("kind", "must be exchange_rate or icon")
	}
	info, err := s.driverInfo(in.Kind, in.Driver)
	if err != nil {
		return SourceDTO{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 200 {
		return SourceDTO{}, webutil.Field("name", "must be 1-200 characters")
	}
	config, err := normalizeConfig(info, in.Config)
	if err != nil {
		return SourceDTO{}, err
	}
	encrypted, err := s.sealSecret(info, in.Secret)
	if err != nil {
		return SourceDTO{}, err
	}
	created, err := s.repo.Create(ctx, Source{
		ID:              uuid.New(),
		WorkspaceID:     workspaceID,
		Kind:            in.Kind,
		Driver:          in.Driver,
		Name:            name,
		Config:          marshalConfig(config),
		EncryptedSecret: encrypted,
	})
	if err != nil {
		return SourceDTO{}, err
	}
	return created.toDTO(config), nil
}

// Update patches a source. Nil fields are unchanged.
func (s *Service) Update(ctx context.Context, workspaceID, id uuid.UUID, in UpdateInput) (SourceDTO, error) {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return SourceDTO{}, err
	}

	driver := existing.Driver
	if in.Driver != nil {
		driver = *in.Driver
	}
	info, err := s.driverInfo(existing.Kind, driver)
	if err != nil {
		return SourceDTO{}, err
	}

	name := existing.Name
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 200 {
			return SourceDTO{}, webutil.Field("name", "must be 1-200 characters")
		}
	}

	rawConfig := in.Config
	if rawConfig == nil {
		rawConfig = s.configMap(existing)
	}
	config, err := normalizeConfig(info, rawConfig)
	if err != nil {
		return SourceDTO{}, err
	}

	encrypted := existing.EncryptedSecret
	switch {
	case in.ClearSecret:
		encrypted = nil
	case in.Secret != nil && *in.Secret != "":
		sealed, err := s.sealSecret(info, in.Secret)
		if err != nil {
			return SourceDTO{}, err
		}
		encrypted = sealed
	}
	if info.RequiresSecret && (encrypted == nil || *encrypted == "") {
		return SourceDTO{}, webutil.Field("secret", "is required for this driver")
	}

	previousDriver := existing.Driver
	existing.Driver = driver
	existing.Name = name
	existing.Config = marshalConfig(config)
	existing.EncryptedSecret = encrypted
	updated, err := s.repo.Update(ctx, existing)
	if err != nil {
		return SourceDTO{}, err
	}
	// Icon results embed the provider's URLs, so a changed driver or
	// base_url must not keep serving the old ones. The cache is keyed by
	// driver, so the previous driver's rows have to be cleared too when the
	// driver changes. Best-effort: the TTL bounds staleness if this fails.
	if info.Kind == provider.KindIcon {
		if previousDriver != driver {
			_ = s.repo.ClearIconCache(ctx, workspaceID, previousDriver)
		}
		_ = s.repo.ClearIconCache(ctx, workspaceID, driver)
	}
	return updated.toDTO(config), nil
}

// Delete removes a source. It may be enabled; the caller confirms first.
func (s *Service) Delete(ctx context.Context, workspaceID, id uuid.UUID) error {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, workspaceID, id); err != nil {
		return err
	}
	if existing.Kind == string(provider.KindIcon) {
		_ = s.repo.ClearIconCache(ctx, workspaceID, existing.Driver)
	}
	return nil
}

// Enable atomically switches the active source of its kind.
func (s *Service) Enable(ctx context.Context, workspaceID, id uuid.UUID) error {
	return s.repo.Enable(ctx, workspaceID, id)
}

// Disable turns a source off.
func (s *Service) Disable(ctx context.Context, workspaceID, id uuid.UUID) error {
	return s.repo.Disable(ctx, workspaceID, id)
}

// Test probes the configured provider. Provider failures are reported in
// the result rather than as an error, so the UI can show the reason.
// in.Config / in.Secret, when set, replace the stored values for this
// probe only — the settings page tests the values currently on screen.
func (s *Service) Test(ctx context.Context, workspaceID, id uuid.UUID, in TestInput) (TestResult, error) {
	src, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return TestResult{}, err
	}
	info, err := s.driverInfo(src.Kind, src.Driver)
	if err != nil {
		return TestResult{}, err
	}
	raw := s.configMap(src)
	if in.Config != nil {
		normalized, err := normalizeConfig(info, in.Config)
		if err != nil {
			return TestResult{}, err
		}
		raw = normalized
	}
	cfg, err := s.providerConfigFrom(src, raw, in.Secret)
	if err != nil {
		return TestResult{}, err
	}

	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	start := time.Now()
	switch info.Kind {
	case provider.KindExchangeRate:
		p, _, err := s.registry.Exchange(src.Driver, cfg)
		if err == nil {
			err = p.TestConnection(probeCtx)
		}
		return testResult(start, err), nil
	case provider.KindIcon:
		p, _, err := s.registry.Icon(src.Driver, cfg)
		if err == nil {
			err = p.TestConnection(probeCtx)
		}
		return testResult(start, err), nil
	default:
		return TestResult{}, webutil.Field("kind", "unsupported data source kind")
	}
}

func testResult(start time.Time, err error) TestResult {
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return TestResult{OK: false, LatencyMS: latency, Message: err.Error()}
	}
	return TestResult{OK: true, LatencyMS: latency, Message: "connection ok"}
}

// ActiveExchange returns the enabled exchange source and a provider.
func (s *Service) ActiveExchange(ctx context.Context, workspaceID uuid.UUID) (Source, provider.ExchangeProvider, error) {
	src, err := s.active(ctx, workspaceID, string(KindExchangeRate))
	if err != nil {
		return Source{}, nil, err
	}
	cfg, err := s.providerConfig(src)
	if err != nil {
		return Source{}, nil, err
	}
	p, _, err := s.registry.Exchange(src.Driver, cfg)
	if err != nil {
		return Source{}, nil, err
	}
	return src, p, nil
}

// ActiveIcon returns the enabled icon source and a provider.
func (s *Service) ActiveIcon(ctx context.Context, workspaceID uuid.UUID) (Source, provider.IconProvider, error) {
	src, err := s.active(ctx, workspaceID, string(KindIcon))
	if err != nil {
		return Source{}, nil, err
	}
	cfg, err := s.providerConfig(src)
	if err != nil {
		return Source{}, nil, err
	}
	p, _, err := s.registry.Icon(src.Driver, cfg)
	if err != nil {
		return Source{}, nil, err
	}
	return src, p, nil
}

// SearchIcons queries the workspace's active icon provider, reusing a
// cached result set until it expires. The cache is keyed by driver so
// switching providers never serves another driver's results.
func (s *Service) SearchIcons(ctx context.Context, workspaceID uuid.UUID, query string, limit int) ([]provider.Icon, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil, webutil.Field("q", "is required")
	}
	if len(query) > maxIconQueryLength {
		return nil, webutil.Field("q", "must be at most 100 characters")
	}
	if limit <= 0 || limit > s.iconMax {
		limit = s.iconMax
	}

	src, p, err := s.ActiveIcon(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	raw, hit, err := s.repo.GetIconCache(ctx, workspaceID, src.Driver, query)
	if err != nil {
		return nil, err
	}
	if hit {
		var cached []provider.Icon
		if err := json.Unmarshal(raw, &cached); err == nil {
			return truncateIcons(cached, limit), nil
		}
		// A corrupt cache entry is a miss, not an error.
	}

	// Always fetch and cache the maximum result set so a later request
	// with a larger limit is not served a smaller cached page.
	icons, err := p.SearchIcons(ctx, query, s.iconMax)
	if err != nil {
		return nil, fmt.Errorf("search icons: %w", err)
	}
	if icons == nil {
		icons = []provider.Icon{}
	}
	if encoded, err := json.Marshal(icons); err == nil {
		if err := s.repo.PutIconCache(ctx, workspaceID, src.Driver, query, encoded, time.Now().UTC().Add(s.iconTTL)); err != nil {
			// Cache writes are best-effort: a search still succeeds.
			return truncateIcons(icons, limit), nil
		}
	}
	return truncateIcons(icons, limit), nil
}

func truncateIcons(icons []provider.Icon, limit int) []provider.Icon {
	if len(icons) > limit {
		return icons[:limit]
	}
	return icons
}

// SourceForSync loads an enabled exchange source by ID (scheduler/manual sync).
func (s *Service) SourceForSync(ctx context.Context, id uuid.UUID) (Source, provider.ExchangeProvider, error) {
	src, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Source{}, nil, err
	}
	if src.Kind != string(KindExchangeRate) || !src.Enabled {
		return Source{}, nil, ErrNotConfigured
	}
	cfg, err := s.providerConfig(src)
	if err != nil {
		return Source{}, nil, err
	}
	p, _, err := s.registry.Exchange(src.Driver, cfg)
	if err != nil {
		return Source{}, nil, err
	}
	return src, p, nil
}

// Sync bookkeeping delegated to the repository.
func (s *Service) ListDueExchange(ctx context.Context, scheduledAt, retryBefore time.Time, maxFailures int) ([]Source, error) {
	return s.repo.ListDueExchange(ctx, scheduledAt, retryBefore, maxFailures)
}

// ListEnabledExchange returns every enabled exchange-rate source; used by
// a forced (manual) sync that ignores the daily due window. A non-nil
// workspaceID scopes it to that workspace.
func (s *Service) ListEnabledExchange(ctx context.Context, workspaceID *uuid.UUID) ([]Source, error) {
	return s.repo.ListEnabledExchange(ctx, workspaceID)
}

// ClaimSync marks a source as running; false means another process owns it.
func (s *Service) ClaimSync(ctx context.Context, id uuid.UUID) (bool, error) {
	return s.repo.ClaimSync(ctx, id)
}

// FinishSync records a sync outcome.
func (s *Service) FinishSync(ctx context.Context, id uuid.UUID, status, errMsg string) error {
	return s.repo.FinishSync(ctx, id, status, errMsg)
}

func (s *Service) active(ctx context.Context, workspaceID uuid.UUID, kind string) (Source, error) {
	sources, err := s.repo.List(ctx, workspaceID, kind)
	if err != nil {
		return Source{}, err
	}
	for i := range sources {
		if sources[i].Enabled {
			return sources[i], nil
		}
	}
	return Source{}, ErrNotConfigured
}

func (s *Service) driverInfo(kind, driver string) (provider.DriverInfo, error) {
	info, ok := s.registry.DriverInfo(driver)
	if !ok {
		return provider.DriverInfo{}, webutil.Field("driver", "unknown data source driver")
	}
	if string(info.Kind) != kind {
		return provider.DriverInfo{}, webutil.Field("driver", "driver does not match the selected kind")
	}
	return info, nil
}

func (s *Service) sealSecret(info provider.DriverInfo, raw *string) (*string, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		if info.RequiresSecret {
			return nil, webutil.Field("secret", "is required for this driver")
		}
		return nil, nil
	}
	if !s.secrets.Configured() {
		return nil, ErrSecretKeyNotConfigured
	}
	sealed, err := s.secrets.Encrypt(strings.TrimSpace(*raw))
	if err != nil {
		return nil, fmt.Errorf("encrypt provider secret: %w", err)
	}
	return &sealed, nil
}

func (s *Service) providerConfig(src Source) (provider.Config, error) {
	return s.providerConfigFrom(src, s.configMap(src), nil)
}

// providerConfigFrom builds the runtime provider config from an explicit
// config map (and optional unsaved secret), so Test can probe edits.
func (s *Service) providerConfigFrom(src Source, raw map[string]any, secretOverride *string) (provider.Config, error) {
	cfg := provider.Config{Options: map[string]string{}}
	if v, ok := raw["base_url"].(string); ok {
		cfg.BaseURL = v
	}
	if v, ok := raw["timeout_ms"]; ok {
		if ms, err := toInt(v); err == nil {
			cfg.Timeout = time.Duration(ms) * time.Millisecond
		}
	}
	for k, v := range raw {
		if k == "base_url" || k == "timeout_ms" {
			continue
		}
		cfg.Options[k] = fmt.Sprint(v)
	}
	if secretOverride != nil && *secretOverride != "" {
		cfg.Secret = *secretOverride
		return cfg, nil
	}
	if src.EncryptedSecret != nil && *src.EncryptedSecret != "" {
		plain, err := s.secrets.Decrypt(*src.EncryptedSecret)
		if err != nil {
			return provider.Config{}, fmt.Errorf("decrypt provider secret: %w", err)
		}
		cfg.Secret = plain
	}
	return cfg, nil
}

func (s *Service) configMap(src Source) map[string]any {
	out := map[string]any{}
	if len(src.Config) > 0 {
		_ = json.Unmarshal(src.Config, &out)
	}
	return out
}

func normalizeConfig(info provider.DriverInfo, raw map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(info.ConfigFields))
	for _, f := range info.ConfigFields {
		if f.Secret {
			continue // credentials are write-only and stored separately
		}
		v, ok := raw[f.Key]
		text := ""
		if ok && v != nil {
			text = strings.TrimSpace(fmt.Sprint(v))
		}
		if text == "" {
			if f.Default != "" {
				out[f.Key] = f.Default
			}
			if f.Required && f.Default == "" {
				return nil, webutil.Field(f.Key, "is required")
			}
			continue
		}
		switch f.Type {
		case "number":
			n, err := toInt(v)
			if err != nil {
				return nil, webutil.Field(f.Key, "must be a number")
			}
			out[f.Key] = n
		default:
			out[f.Key] = text
		}
	}

	if v, ok := out["base_url"].(string); ok && v != "" {
		if err := provider.ValidateBaseURL(v); err != nil {
			return nil, webutil.Field("base_url", err.Error())
		}
	}
	if v, ok := out["timeout_ms"].(int); ok {
		out["timeout_ms"] = min(max(v, 1000), 60000)
	}
	return out, nil
}

func toInt(v any) (int, error) {
	switch n := v.(type) {
	case int:
		return n, nil
	case int64:
		return int(n), nil
	case float64:
		return int(n), nil
	case json.Number:
		i, err := n.Int64()
		return int(i), err
	case string:
		return strconv.Atoi(strings.TrimSpace(n))
	default:
		return 0, fmt.Errorf("not a number")
	}
}

func marshalConfig(config map[string]any) datatypes.JSON {
	if len(config) == 0 {
		return datatypes.JSON([]byte("{}"))
	}
	b, err := json.Marshal(config)
	if err != nil {
		return datatypes.JSON([]byte("{}"))
	}
	return b
}
