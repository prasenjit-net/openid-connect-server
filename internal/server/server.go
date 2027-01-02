package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/prasenjit-net/openid-connect-server/internal/accountmail"
	"github.com/prasenjit-net/openid-connect-server/internal/api"
	"github.com/prasenjit-net/openid-connect-server/internal/clientaddr"
	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/metrics"
	"github.com/prasenjit-net/openid-connect-server/internal/oidc"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

type Options struct {
	Store   identity.Store
	DevMode bool
	UIFS    fs.FS
}

type App struct {
	metrics  *metrics.Metrics // nil when metrics are off
	mail     *accountmail.Service
	identity *identity.Service
	oidc     *oidc.Service
	cfg      config.Config
	logger   *slog.Logger
	build    version.Info
	options  Options
	proxies  []netip.Prefix // trusted to forward client addresses
}

func New(cfg config.Config, logger *slog.Logger, build version.Info, options Options) (*App, error) {
	proxies, err := clientaddr.ParseTrusted(cfg.Server.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("server.trustedProxies: %w", err)
	}
	store := options.Store
	if store == nil {
		var err error
		store, err = identity.OpenStore(context.Background(), cfg.Storage.Options(cfg.Storage.DataDir))
		if err != nil {
			return nil, err
		}
	}
	var recorder *metrics.Metrics
	if cfg.Metrics.Enabled {
		recorder = metrics.New()
		store = identity.ObserveStore(store, recorder.StorageOperation)
	}
	auth, err := identity.NewService(store, cfg.Auth.SessionTTL)
	if err != nil {
		return nil, err
	}
	auth.ConfigureOAuthResources(cfg.OAuth.Resources)
	overridden, err := auth.OverriddenResources(context.Background())
	if err != nil {
		return nil, fmt.Errorf("read API resources: %w", err)
	}
	for _, audience := range overridden {
		logger.Warn("an API resource is defined both in the configuration file and on the API resources page; the file is used", "audience", audience)
	}
	auth.ConfigureLogoutURLs(cfg.App.Env == "development" || cfg.App.Env == "test")
	if cfg.Auth.SelfRegistration.Enabled && !cfg.SelfRegistrationAvailable() {
		logger.Warn("self-registration is unavailable: configure email, or set auth.selfRegistration.allowUnverifiedEmail")
	}
	mail, err := accountmail.New(cfg, auth, logger)
	if err != nil {
		return nil, fmt.Errorf("configure email: %w", err)
	}
	app := &App{metrics: recorder, mail: mail, cfg: cfg, logger: logger, build: build, options: options, identity: auth, proxies: proxies}
	if cfg.OIDC.Enabled {
		keys, err := oidc.NewFileKeyStore(filepath.Join(cfg.Storage.DataDir, "signing-keys"))
		if err != nil {
			return nil, fmt.Errorf("prepare signing key directory: %w", err)
		}
		keys.OnReloadError = func(err error) {
			logger.Error("the signing keys have changed but cannot be loaded; still using the previous ones", "error", err)
		}
		// Load never generates a key: with OIDC enabled, startup must fail
		// closed on missing/invalid/expired signing material rather than run
		// with an ephemeral key. Run `init` or `keys rotate` to fix this.
		if _, err := keys.Load(context.Background()); err != nil {
			return nil, fmt.Errorf("load signing keys: %w", err)
		}
		app.oidc = oidc.New(auth, store, keys, oidc.Config{
			AppName:               cfg.App.Name,
			Theme:                 cfg.UI.Theme,
			LogoutAllowedCIDRs:    cfg.OIDC.LogoutAllowedCIDRs,
			PasswordGrantEnabled:  cfg.OAuth.PasswordGrantEnabled,
			RefreshTokensEnabled:  cfg.OAuth.RefreshTokensEnabled,
			RefreshMaxTTL:         cfg.OIDC.RefreshMaxTTL,
			RefreshInactivityTTL:  cfg.OIDC.RefreshInactivityTTL,
			RegistrationEnabled:   cfg.OIDC.RegistrationEnabled,
			RegistrationAllowHTTP: cfg.App.Env == "development" || cfg.App.Env == "test",
			Issuer:                cfg.OIDC.Issuer,
			AllowedOrigins:        cfg.OIDC.AllowedOrigins,
			TransactionTTL:        cfg.OIDC.TransactionTTL,
			CodeTTL:               cfg.OIDC.CodeTTL,
			AccessTokenTTL:        cfg.OIDC.AccessTokenTTL,
			IDTokenTTL:            cfg.OIDC.IDTokenTTL,
			CookieSecure:          cfg.Auth.CookieSecure,
		})
		app.oidc.Metrics = recorder
		recorder.SigningKeyExpiry(keys.ActiveExpiry)
	}
	return app, nil
}

// MetricsHandler serves the metrics, or is nil when they are off. It has no
// access control, so it belongs on its own listener.
func (a *App) MetricsHandler() http.Handler {
	if a.metrics == nil {
		return nil
	}
	return a.metrics.Handler()
}

// protocolEndpoints lists the methods each one supports.
var protocolEndpoints = map[string]string{"/logout": "GET, POST", "/logout/interaction/{id}": "GET, POST", "/.well-known/openid-configuration": "GET", "/jwks": "GET", "/authorize": "GET, POST", "/token": "POST, OPTIONS", "/userinfo": "GET, POST, OPTIONS", "/register": "POST, OPTIONS", "/introspect": "POST", "/revoke": "POST, OPTIONS", "/.well-known/oauth-authorization-server": "GET", "/register/{clientID}": "GET, OPTIONS"}

func useCommonMiddleware(r chi.Router, cfg config.Config, proxies []netip.Prefix) {
	r.Use(securityHeaders)
	if cfg.Auth.CookieSecure {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Strict-Transport-Security", "max-age=31536000")
				next.ServeHTTP(w, r)
			})
		})
	}
	r.Use(middleware.RequestID)
	r.Use(clientaddr.Middleware(proxies))
	r.Use(auditRequest)
	r.Use(middleware.Heartbeat("/livez"))
}

func (a *App) Handler() http.Handler {
	r := chi.NewRouter()
	useCommonMiddleware(r, a.cfg, a.proxies)
	r.Use(a.metrics.Middleware) // outside Recoverer, to count panics as status 500
	r.Use(middleware.Recoverer)
	r.Use(requestLogger(a.logger))

	r.Mount("/api", api.NewRouter(a.cfg, a.logger, a.build, a.identity, a.oidc, a.mail, a.metrics))

	// Protocol routes are registered directly on the top-level router (not a
	// wildcard sub-mount) so they take priority over the SPA/dev-proxy
	// catch-all below, in both hosting modes, without shadowing unrelated
	// paths. They deliberately sit outside /api's JSON/CSRF middleware.
	// Reserve protocol paths even for wrong methods, disabled OIDC, or trailing
	// segments so an OAuth request can never fall through to SPA HTML.
	for endpoint, methods := range protocolEndpoints {
		r.Handle(endpoint, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			if a.oidc == nil {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"invalid_request","error_description":"Endpoint is disabled."}`))
				return
			}
			w.Header().Set("Allow", methods)
			w.WriteHeader(http.StatusMethodNotAllowed)
			_, _ = w.Write([]byte(`{"error":"invalid_request","error_description":"Unsupported HTTP method."}`))
		}))
		r.Handle(endpoint+"/*", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"invalid_request","error_description":"Unknown protocol endpoint."}`))
		}))
	}
	if a.oidc != nil {
		r.Get("/.well-known/openid-configuration", a.oidc.DiscoveryHandler)
		r.Get("/jwks", a.oidc.JWKSHandler)
		r.Get("/pages/style.css", a.oidc.PageStyleHandler)
		r.Get("/logout", a.oidc.LogoutHandler)
		r.Post("/logout", a.oidc.LogoutHandler)
		r.Get("/logout/interaction/{id}", a.oidc.LogoutInteractionHandler)
		r.Post("/logout/interaction/{id}", a.oidc.LogoutInteractionHandler)
		r.Get("/.well-known/oauth-authorization-server", a.oidc.OAuthMetadataHandler)
		r.Post("/introspect", a.oidc.IntrospectHandler)
		r.Post("/revoke", a.oidc.WithCORS(a.oidc.RevokeHandler))
		r.Options("/revoke", a.oidc.CORSPreflight)
		r.Get("/authorize", a.oidc.AuthorizeHandler)
		r.Post("/authorize", a.oidc.AuthorizeHandler)
		r.Post("/token", a.oidc.WithCORS(a.oidc.TokenHandler))
		r.Get("/userinfo", a.oidc.WithCORS(a.oidc.UserInfoHandler))
		r.Post("/userinfo", a.oidc.WithCORS(a.oidc.UserInfoHandler))
		r.Post("/register", a.oidc.WithCORS(a.oidc.RegistrationHandler))
		r.Get("/register/{clientID}", a.oidc.WithCORS(a.oidc.RegistrationReadHandler))
		r.Options("/register", a.oidc.CORSPreflight)
		r.Options("/register/{clientID}", a.oidc.CORSPreflight)
		r.Options("/token", a.oidc.CORSPreflight)
		r.Options("/userinfo", a.oidc.CORSPreflight)
	}

	r.Handle("/*", newUIHandler(a.cfg, a.logger, a.options))
	return r
}

func newUIHandler(cfg config.Config, logger *slog.Logger, options Options) http.Handler {
	if options.DevMode && strings.TrimSpace(cfg.UI.DevProxyURL) != "" {
		return newDevProxy(cfg.UI.DevProxyURL, logger)
	}
	distFS, err := fs.Sub(options.UIFS, "ui/dist")
	if err != nil {
		logger.Error("embedded ui not available", "error", err)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "embedded UI missing; run `make build-ui` before building the binary", http.StatusServiceUnavailable)
		})
	}
	return newSPAHandler(distFS, cfg.UI)
}

func newDevProxy(rawURL string, logger *slog.Logger) http.Handler {
	target, err := url.Parse(rawURL)
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, fmt.Sprintf("invalid UI dev proxy URL: %v", err), http.StatusInternalServerError)
		})
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, proxyErr error) {
		logger.Error("vite proxy error", "error", proxyErr)
		http.Error(w, "Vite dev server is unavailable. Start it with `make dev-ui` or `make dev-all`.", http.StatusBadGateway)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.ServeHTTP(w, r)
	})
}

type spaHandler struct {
	fsys       fs.FS
	fileServer http.Handler
	index      []byte // nil when the UI has not been built
	images     map[string][]byte
	policy     string
}

func newSPAHandler(fsys fs.FS, ui config.UIConfig) http.Handler {
	h := &spaHandler{fsys: fsys, fileServer: http.FileServer(http.FS(fsys)), images: themedImages(fsys, ui.Theme)}
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return h
	}
	// Render the initial theme before React loads.
	defaultTheme := ui.DefaultTheme
	if defaultTheme != "light" && defaultTheme != "dark" {
		defaultTheme = "auto"
	}
	h.index = bytes.ReplaceAll(index, []byte("__DEFAULT_THEME__"), []byte(defaultTheme))
	h.index = bytes.ReplaceAll(h.index, []byte("__THEME__"), []byte(ui.Theme))
	h.policy = spaContentSecurityPolicy(h.index)
	return h
}

func (h *spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if cleanPath == "." || cleanPath == "" {
		cleanPath = "index.html"
	}

	if image, themed := h.images[cleanPath]; themed {
		w.Header().Set("Content-Type", "image/svg+xml")
		http.ServeContent(w, r, cleanPath, time.Time{}, bytes.NewReader(image))
		return
	}
	if cleanPath != "index.html" && fileExists(h.fsys, cleanPath) {
		if strings.HasPrefix(cleanPath, "fonts/") {
			// Embedded files have no modification time, so without this
			// browsers would fetch the fonts again on every page.
			w.Header().Set("Cache-Control", "public, max-age=604800")
		}
		if strings.HasPrefix(cleanPath, "assets/") {
			// The name of a built file changes with its content.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		h.fileServer.ServeHTTP(w, r)
		return
	}

	if h.index != nil && strings.HasPrefix(cleanPath, "assets/") {
		// A page opened before an upgrade asks for a file of the old build.
		// A plain 404 makes the app reload; the index page would not.
		http.NotFound(w, r)
		return
	}
	if h.index == nil {
		http.Error(w, "embedded UI missing; run `make build-ui` before building the binary", http.StatusServiceUnavailable)
		return
	}
	// Serve the app at the requested URL, without redirecting.
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", h.policy)
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(h.index))
}

var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// spaContentSecurityPolicy allows the app's own files, plus the inline scripts
// present in index at startup by hash, so editing the theme script in
// ui/index.html needs no change here.
//
// There is deliberately no form-action: the consent screen posts form_post
// responses to whichever redirect URI the client registered, and browsers also
// apply form-action to any redirect that follows.
func spaContentSecurityPolicy(index []byte) string {
	scripts := "'self'"
	for _, match := range inlineScript.FindAllSubmatch(index, -1) {
		sum := sha256.Sum256(match[1])
		scripts += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return "default-src 'self'; script-src " + scripts + "; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"
}

func fileExists(fsys fs.FS, name string) bool {
	file, err := fsys.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return false
	}

	return !info.IsDir()
}

func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			logger.Info("request complete",
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"duration", time.Since(start).String(),
				"request_id", middleware.GetReqID(r.Context()),
			)
		})
	}
}

// auditRequest lets audit entries say where a request came from.
func auditRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(identity.WithAuditRequest(r.Context(), clientaddr.From(r), middleware.GetReqID(r.Context()))))
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// RunBackground binds durable logout delivery and account email to the hosting
// process lifetime.
func (a *App) RunBackground(ctx context.Context) {
	if a.mail != nil {
		go a.mail.Run(ctx)
	}
	if a.cfg.Audit.Retention > 0 {
		go a.runAuditCleanup(ctx)
	}
	if a.oidc != nil {
		a.oidc.RunLogoutWorker(ctx, func(err error) { a.logger.Error("logout worker failed", "error", err) })
	} else {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := a.identity.SweepSessions(ctx); err != nil && ctx.Err() == nil {
				a.logger.Error("session cleanup failed", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}
}

func (a *App) runAuditCleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		deleted, err := a.identity.PruneAuditLog(ctx, a.cfg.Audit.Retention)
		if err != nil && ctx.Err() == nil {
			a.logger.Error("audit log cleanup failed", "error", err)
		} else if deleted > 0 {
			a.logger.Info("expired audit entries deleted", "count", deleted)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
