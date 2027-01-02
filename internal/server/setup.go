package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/prasenjit-net/openid-connect-server/internal/api"
	"github.com/prasenjit-net/openid-connect-server/internal/clientaddr"
	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/oidc"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

const (
	setupPollInterval = 2 * time.Second
	// setupStartTimeout allows for a setup elsewhere that has created the
	// administrator but is still creating the signing key.
	setupStartTimeout = time.Minute
	setupTimeout      = time.Minute
)

// SettingsFile saves the settings chosen during setup.
type SettingsFile interface {
	// Writable reports whether Save can create the file.
	Writable() bool
	// Save creates the file and returns the resulting configuration, and a
	// function that removes the file again.
	Save(cfg config.Config, options config.InitProjectOptions) (config.Config, func(), error)
}

// Setup serves the setup page until the server has its first administrator,
// and the full application from then on.
type Setup struct {
	cfg      config.Config
	logger   *slog.Logger
	build    version.Info
	options  Options
	settings SettingsFile
	started  func(*App)
	code     string
	proxies  []netip.Prefix

	mu     sync.Mutex // held while setting up or starting the application
	setup  http.Handler
	active atomic.Pointer[http.Handler]
}

// NeedsSetup reports whether the store has no users.
func NeedsSetup(ctx context.Context, store identity.Store) (bool, error) {
	var empty bool
	err := store.Read(ctx, func(tx identity.ReadTx) error { empty = len(tx.Users()) == 0; return nil })
	return empty, err
}

// NewSetup requires options.Store. It calls started once, when the application
// takes over.
func NewSetup(cfg config.Config, logger *slog.Logger, build version.Info, options Options, settings SettingsFile, started func(*App)) (*Setup, error) {
	proxies, err := clientaddr.ParseTrusted(cfg.Server.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("server.trustedProxies: %w", err)
	}
	text := rand.Text()[:20] // 100 bits
	code := strings.Join([]string{text[:5], text[5:10], text[10:15], text[15:]}, "-")
	s := &Setup{cfg: cfg, logger: logger, build: build, options: options, settings: settings, started: started, code: code, proxies: proxies}
	s.setup = s.setupHandler()
	return s, nil
}

// LogCode tells whoever can read the log how to set up the server. It is shown
// at every log level, because setup is impossible without it.
func (s *Setup) LogCode() {
	level := slog.LevelWarn
	if !s.logger.Enabled(context.Background(), level) {
		level = slog.LevelError
	}
	s.logger.Log(context.Background(), level, "this server has no users yet: open the setup page and enter the setup code", "setup_url", strings.TrimSuffix(s.cfg.App.URL, "/")+"/setup", "setup_code", s.code)
}

func (s *Setup) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if active := s.active.Load(); active != nil {
		(*active).ServeHTTP(w, r)
		return
	}
	s.setup.ServeHTTP(w, r)
}

func (s *Setup) setupHandler() http.Handler {
	r := chi.NewRouter()
	useCommonMiddleware(r, s.cfg, s.proxies)
	r.Use(middleware.Recoverer)
	r.Use(requestLogger(s.logger))
	r.Mount("/api", api.NewSetupRouter(s.cfg, s.logger, s.build, api.Setup{Code: s.code, CanSaveSettings: s.settings.Writable, Complete: s.complete}))
	unavailable := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"temporarily_unavailable","error_description":"This server has not been set up yet."}`))
	}
	for endpoint := range protocolEndpoints {
		r.HandleFunc(endpoint, unavailable)
		r.HandleFunc(endpoint+"/*", unavailable)
	}
	r.Handle("/*", newUIHandler(s.cfg, s.logger, s.options))
	return r
}

// complete creates the administrator last, once everything else is known to
// work. Until then the server still counts as new, so a failure can be retried,
// even after a restart.
func (s *Setup) complete(ctx context.Context, in api.SetupInput) error {
	// Finish even if the browser goes away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), setupTimeout)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if needed, err := NeedsSetup(ctx, s.options.Store); err != nil {
		return err
	} else if !needed || s.active.Load() != nil {
		return identity.ErrInitialized
	}
	if err := identity.ValidateNewUser(in.Name, in.Email, in.Password); err != nil {
		return err
	}
	cfg, undo := s.cfg, func() {}
	var resources []identity.Resource
	if in.Settings != nil {
		options, err := setupOptions(*in.Settings)
		if err != nil {
			return err
		}
		if !s.settings.Writable() {
			return identity.ValidationError("Settings cannot be saved from this page. Change them in the server's configuration.")
		}
		resources = options.Resources
		if cfg, undo, err = s.settings.Save(s.cfg, options); err != nil {
			return err
		}
	}
	app, err := s.prepare(ctx, cfg)
	if err == nil {
		_, err = app.identity.BootstrapAs(ctx, identity.AuditBrowserSetup(), in.Name, in.Email, in.Password, resources...)
	}
	if err != nil {
		undo()
		return err
	}
	s.activate(app)
	return nil
}

func (s *Setup) prepare(ctx context.Context, cfg config.Config) (*App, error) {
	if cfg.OIDC.Enabled {
		service, err := identity.NewService(s.options.Store, cfg.Auth.SessionTTL)
		if err != nil {
			return nil, err
		}
		if _, err := oidc.EnsureSigningKey(ctx, service, cfg.Storage.DataDir, identity.AuditBrowserSetup()); err != nil {
			return nil, err
		}
	}
	return New(cfg, s.logger, s.build, s.options)
}

func (s *Setup) activate(app *App) {
	handler := app.Handler()
	s.active.Store(&handler)
	s.logger.Info("setup is complete; the server is fully running")
	s.started(app)
}

// Watch starts the application if setup is finished elsewhere: by another
// server that shares the storage, or by the init command. It returns an error
// if the application then cannot start.
func (s *Setup) Watch(ctx context.Context) error {
	ticker := time.NewTicker(setupPollInterval)
	defer ticker.Stop()
	var deadline time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		done, err := s.startIfSetUp(ctx)
		if done || ctx.Err() != nil {
			return nil
		}
		if err == nil {
			continue
		}
		if deadline.IsZero() {
			deadline = time.Now().Add(setupStartTimeout)
			s.logger.Warn("setup was finished elsewhere, but this server cannot start yet", "error", err)
		} else if time.Now().After(deadline) {
			return err
		}
	}
}

func (s *Setup) startIfSetUp(ctx context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active.Load() != nil {
		return true, nil
	}
	needed, err := NeedsSetup(ctx, s.options.Store)
	if err != nil {
		s.logger.Debug("could not check whether setup is finished", "error", err)
		return false, nil
	}
	if needed {
		return false, nil
	}
	app, err := New(s.cfg, s.logger, s.build, s.options)
	if err != nil {
		return false, err
	}
	s.activate(app)
	return true, nil
}

func setupOptions(in api.SetupSettings) (config.InitProjectOptions, error) {
	audience := strings.TrimSpace(in.Audience)
	if audience == "" && len(in.Scopes) > 0 {
		return config.InitProjectOptions{}, identity.ValidationError("Enter an audience for the scopes.")
	}
	if audience != "" && len(in.Scopes) == 0 {
		return config.InitProjectOptions{}, identity.ValidationError("Enter at least one scope for the audience.")
	}
	options := config.InitProjectOptions{OIDCEnabled: &in.OIDC, RegistrationEnabled: &in.Registration, RefreshTokensEnabled: &in.RefreshTokens, PasswordGrantEnabled: &in.PasswordGrant}
	if audience != "" {
		options.Resources = []identity.Resource{{Audience: audience, Enabled: true, Scopes: in.Scopes}}
		if err := identity.ValidateResource(options.Resources[0]); err != nil {
			return config.InitProjectOptions{}, err
		}
	}
	if !in.OIDC && options.EnablesOIDC() {
		return config.InitProjectOptions{}, identity.ValidationError("These settings need OpenID Connect to be on.")
	}
	return options, nil
}
