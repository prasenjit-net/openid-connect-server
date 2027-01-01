package config

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/spf13/viper"
)

func TestLoadFromViper(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	v.Set("app.name", "Template")
	v.Set("server.port", 9090)
	v.Set("server.readTimeout", "30s")

	cfg, err := Load(v)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.App.Name != "Template" {
		t.Fatalf("expected app name override, got %q", cfg.App.Name)
	}
	if cfg.Server.Port != 9090 {
		t.Fatalf("expected port 9090, got %d", cfg.Server.Port)
	}
	if cfg.Server.ReadTimeout != 30*time.Second {
		t.Fatalf("expected duration decode, got %s", cfg.Server.ReadTimeout)
	}
}

func TestInitProjectWritesSelectedProtocolOptions(t *testing.T) {
	dir := t.TempDir()
	registration, refresh := true, true
	options := InitProjectOptions{
		RegistrationEnabled:  &registration,
		RefreshTokensEnabled: &refresh,
		Resources:            []identity.Resource{{Audience: "https://api.example.com", Enabled: true, Scopes: []string{"items:read", "items:write"}}},
	}
	if err := InitProjectWithOptions(dir, false, options); err != nil {
		t.Fatal(err)
	}
	v := viper.New()
	SetDefaults(v)
	v.SetConfigFile(filepath.Join(dir, "config.yaml"))
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OIDC.Enabled || !cfg.OIDC.RegistrationEnabled || !cfg.OAuth.RefreshTokensEnabled || len(cfg.OAuth.Resources) != 0 {
		t.Fatalf("unexpected configuration: %+v", cfg)
	}
}

func TestProductionRequiresHTTPSAndSecureCookies(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	v.Set("app.env", "production")
	if _, err := Load(v); err == nil {
		t.Fatal("production HTTP config accepted")
	}
	v.Set("app.url", "https://identity.example.com")
	v.Set("auth.cookieSecure", false)
	cfg, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Auth.CookieSecure {
		t.Fatal("production cookie is not secure")
	}
	v.Set("auth.sessionTTL", "0s")
	if _, err = Load(v); err == nil {
		t.Fatal("invalid session lifetime accepted")
	}
}

func TestOIDCIssuerDefaultsToAppURL(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	v.Set("oidc.enabled", true)
	v.Set("app.url", "http://localhost:8080")
	cfg, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.Issuer != "http://localhost:8080" {
		t.Fatalf("expected issuer to default to app.url, got %q", cfg.OIDC.Issuer)
	}
}

func TestOIDCRejectsPathPrefixedIssuer(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	v.Set("oidc.enabled", true)
	v.Set("oidc.issuer", "https://identity.example.com/issuer")
	if _, err := Load(v); err == nil {
		t.Fatal("path-prefixed issuer accepted")
	}
}

func TestOIDCRequiresHTTPSOutsideDevelopment(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	v.Set("app.env", "production")
	v.Set("app.url", "https://identity.example.com")
	v.Set("oidc.enabled", true)
	v.Set("oidc.issuer", "http://identity.example.com")
	if _, err := Load(v); err == nil {
		t.Fatal("HTTP issuer accepted outside development")
	}
}

func TestOIDCRejectsNonPositiveTTLs(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	v.Set("oidc.enabled", true)
	v.Set("oidc.codeTTL", "0s")
	if _, err := Load(v); err == nil {
		t.Fatal("non-positive code TTL accepted")
	}
}

func TestOIDCDisabledSkipsIssuerValidation(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	// oidc.enabled defaults to false and oidc.issuer is empty; this must not
	// fail even though an empty issuer would otherwise be invalid.
	if _, err := Load(v); err != nil {
		t.Fatalf("disabled OIDC config should not require an issuer: %v", err)
	}
}

func TestOIDCIssuerNormalizationAndForbiddenComponents(t *testing.T) {
	for _, issuer := range []string{"https://user@identity.example.com", "https://identity.example.com?x=1", "https://identity.example.com?", "https://identity.example.com/%2f", "https://identity.example.com/%2F", "https://identity.example.com#fragment", "https://identity.example.com#"} {
		v := viper.New()
		SetDefaults(v)
		v.Set("oidc.enabled", true)
		v.Set("oidc.issuer", issuer)
		if _, err := Load(v); err == nil {
			t.Errorf("invalid issuer accepted: %s", issuer)
		}
	}
	v := viper.New()
	SetDefaults(v)
	v.Set("oidc.enabled", true)
	v.Set("oidc.issuer", "https://identity.example.com/")
	cfg, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.Issuer != "https://identity.example.com" {
		t.Fatalf("issuer not normalized: %s", cfg.OIDC.Issuer)
	}
}
func TestOIDCAllowedOriginsValidation(t *testing.T) {
	for _, origin := range []string{"*", "null", "https://rp.example.com/", "https://rp.example.com/path", "https://user@rp.example.com", "https://rp.example.com?x=1", "https://rp.example.com#"} {
		v := viper.New()
		SetDefaults(v)
		v.Set("oidc.enabled", true)
		v.Set("oidc.allowedOrigins", []string{origin})
		if _, err := Load(v); err == nil {
			t.Errorf("invalid origin accepted: %s", origin)
		}
	}
	v := viper.New()
	SetDefaults(v)
	v.Set("oidc.enabled", true)
	v.Set("oidc.allowedOrigins", []string{"https://rp.example.com"})
	cfg, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.OIDC.AllowedOrigins) != 1 {
		t.Fatal("allowed origins not loaded")
	}
}

func TestDynamicRegistrationConfiguration(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	cfg, err := Load(v)
	if err != nil || cfg.OIDC.RegistrationEnabled {
		t.Fatal("registration should default to disabled")
	}
	v.Set("oidc.registrationEnabled", true)
	if _, err = Load(v); err == nil {
		t.Fatal("registration enabled without provider")
	}
	v.Set("oidc.enabled", true)
	if _, err = Load(v); err != nil {
		t.Fatal("loopback development registration rejected", err)
	}
	v.Set("oidc.issuer", "http://insecure.example.com")
	if _, err = Load(v); err == nil {
		t.Fatal("insecure non-loopback registration accepted")
	}
	v.Set("oidc.issuer", "https://issuer.example.com")
	cfg, err = Load(v)
	if err != nil || !cfg.OIDC.RegistrationEnabled {
		t.Fatal("HTTPS registration rejected", err)
	}
}

func TestOAuthConfigurationValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   string
		value any
	}{
		{"HTTP audience", "oauth.resources", []map[string]any{{"audience": "http://api.example", "scopes": []string{"read"}, "enabled": true}}},
		{"OIDC scope", "oauth.resources", []map[string]any{{"audience": "https://api.example", "scopes": []string{"openid"}, "enabled": true}}},
		{"no scopes", "oauth.resources", []map[string]any{{"audience": "https://api.example", "enabled": true}}},
		{"same audience twice", "oauth.resources", []map[string]any{{"audience": "https://api.example", "scopes": []string{"read"}}, {"audience": "https://api.example", "scopes": []string{"write"}}}},
		{"oversized idle", "oidc.refreshInactivityTTL", "800h"},
		{"zero maximum", "oidc.refreshMaxTTL", "0s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := viper.New()
			SetDefaults(v)
			v.Set("oidc.enabled", true)
			v.Set(tc.key, tc.value)
			if _, err := Load(v); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
	v := viper.New()
	SetDefaults(v)
	v.Set("oauth.refreshTokensEnabled", true)
	if _, err := Load(v); err == nil {
		t.Fatal("refresh enabled without protocol")
	}
	v.Set("oidc.enabled", true)
	v.Set("oauth.resources", []map[string]any{{"audience": "https://api.example", "scopes": []string{"read"}, "enabled": true}})
	cfg, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.OAuth.Resources) != 1 || !cfg.OAuth.RefreshTokensEnabled || cfg.OAuth.PasswordGrantEnabled {
		t.Fatal("incorrect defaults or decoding")
	}
}

func TestStorageBackendConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*viper.Viper)
		ok   bool
	}{
		{"json default", func(v *viper.Viper) {}, true},
		{"unknown", func(v *viper.Viper) { v.Set("storage.backend", "sqlite") }, false},
		{"postgres missing dsn", func(v *viper.Viper) { v.Set("storage.backend", "postgres") }, false},
		{"postgres valid", func(v *viper.Viper) {
			v.Set("storage.backend", "postgres")
			v.Set("storage.postgres.dsn", "postgres://user:secret@db.example/openid")
		}, true},
		{"mongo missing uri", func(v *viper.Viper) { v.Set("storage.backend", "mongodb") }, false},
		{"mongo valid", func(v *viper.Viper) {
			v.Set("storage.backend", "mongodb")
			v.Set("storage.mongodb.uri", "mongodb://user:secret@db.example/?replicaSet=rs0")
		}, true},
		{"postgres sslmode disable outside development", func(v *viper.Viper) {
			v.Set("storage.backend", "postgres")
			v.Set("storage.postgres.dsn", "postgres://user:secret@db.example/openid")
			v.Set("storage.postgres.sslMode", "disable")
			v.Set("app.env", "production")
			v.Set("app.url", "https://issuer.example")
		}, false},
		{"postgres sslmode verify-full outside development", func(v *viper.Viper) {
			v.Set("storage.backend", "postgres")
			v.Set("storage.postgres.dsn", "postgres://user:secret@db.example/openid")
			v.Set("storage.postgres.sslMode", "verify-full")
			v.Set("app.env", "production")
			v.Set("app.url", "https://issuer.example")
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := viper.New()
			SetDefaults(v)
			tc.set(v)
			_, err := Load(v)
			if (err == nil) != tc.ok {
				t.Fatalf("Load error=%v, expected success=%t", err, tc.ok)
			}
		})
	}
}

func TestEnvironmentAloneConfiguresDatabasesAndLists(t *testing.T) {
	fromEnvironment := func(t *testing.T) Config {
		t.Helper()
		v := viper.New()
		SetDefaults(v)
		v.SetEnvPrefix("APP")
		v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
		v.AutomaticEnv()
		cfg, err := Load(v)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	t.Run("postgres", func(t *testing.T) {
		t.Setenv("APP_STORAGE_BACKEND", "postgres")
		t.Setenv("APP_STORAGE_POSTGRES_DSN", "postgres://db.example.com/identity")
		if got := fromEnvironment(t).Storage.Postgres.DSN; got != "postgres://db.example.com/identity" {
			t.Fatalf("unexpected DSN %q", got)
		}
	})
	t.Run("mongodb", func(t *testing.T) {
		t.Setenv("APP_STORAGE_BACKEND", "mongodb")
		t.Setenv("APP_STORAGE_MONGODB_URI", "mongodb://db.example.com")
		if got := fromEnvironment(t).Storage.MongoDB.URI; got != "mongodb://db.example.com" {
			t.Fatalf("unexpected URI %q", got)
		}
	})
	t.Run("lists", func(t *testing.T) {
		t.Setenv("APP_OIDC_ENABLED", "true")
		t.Setenv("APP_OIDC_ALLOWEDORIGINS", "https://a.example.com,https://b.example.com")
		t.Setenv("APP_OIDC_LOGOUTALLOWEDCIDRS", "10.0.0.0/8,192.168.0.0/16")
		t.Setenv("APP_SERVER_TRUSTEDPROXIES", "10.0.0.5,2001:db8::/64")
		cfg := fromEnvironment(t)
		if !slices.Equal(cfg.Server.TrustedProxies, []string{"10.0.0.5", "2001:db8::/64"}) {
			t.Fatalf("unexpected proxies %q", cfg.Server.TrustedProxies)
		}
		if !slices.Equal(cfg.OIDC.AllowedOrigins, []string{"https://a.example.com", "https://b.example.com"}) {
			t.Fatalf("unexpected origins %q", cfg.OIDC.AllowedOrigins)
		}
		if !slices.Equal(cfg.OIDC.LogoutAllowedCIDRs, []string{"10.0.0.0/8", "192.168.0.0/16"}) {
			t.Fatalf("unexpected CIDRs %q", cfg.OIDC.LogoutAllowedCIDRs)
		}
	})
}

// The server ignores unknown variables, so a misspelled one goes unnoticed.
func TestExampleEnvironmentVariablesMatchSettings(t *testing.T) {
	v := viper.New()
	SetDefaults(v)
	known := map[string]bool{}
	for _, key := range v.AllKeys() {
		known["APP_"+strings.ToUpper(strings.ReplaceAll(key, ".", "_"))] = true
	}
	examples := map[string]string{"DefaultEnvExample": DefaultEnvExample}
	for _, name := range []string{".env.example", "compose.yaml"} {
		content, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		examples[name] = string(content)
	}
	variable := regexp.MustCompile(`(?m)^\s*(APP_\w+)[=:]`)
	for name, content := range examples {
		matches := variable.FindAllStringSubmatch(content, -1)
		if len(matches) == 0 {
			t.Errorf("%s has no variables", name)
		}
		for _, match := range matches {
			if !known[match[1]] {
				t.Errorf("%s: %s does not match any setting", name, match[1])
			}
		}
	}
}

func TestSelfRegistrationAvailability(t *testing.T) {
	for _, tc := range []struct{ enabled, unverified, email, available bool }{
		{false, false, false, false},
		{false, true, true, false},
		{true, false, false, false},
		{true, false, true, true},
		{true, true, false, true},
		{true, true, true, true},
	} {
		cfg := Default()
		cfg.Auth.SelfRegistration = SelfRegistrationConfig{Enabled: tc.enabled, AllowUnverifiedEmail: tc.unverified}
		if tc.email {
			cfg.Email.Host = "smtp.example.com"
		}
		if cfg.SelfRegistrationAvailable() != tc.available || cfg.SelfRegistrationNeedsVerification() == tc.unverified {
			t.Errorf("%+v: available=%t", tc, cfg.SelfRegistrationAvailable())
		}
	}
}

func TestEmailConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  map[string]any
		ok   bool
	}{
		{"off by default", nil, true},
		{"starttls by default", map[string]any{"email.from": "Identity <identity@example.com>"}, true},
		{"missing sender", nil, false},
		{"unknown tls mode", map[string]any{"email.from": "identity@example.com", "email.tls": "maybe"}, false},
		{"plain text in development", map[string]any{"email.from": "identity@example.com", "email.tls": "none"}, true},
		{"plain text in production", map[string]any{"email.from": "identity@example.com", "email.tls": "none", "app.env": "production", "app.url": "https://id.example.com"}, false},
		{"local relay in production", map[string]any{"email.host": "127.0.0.1", "email.from": "identity@example.com", "email.tls": "none", "app.env": "production", "app.url": "https://id.example.com"}, true},
		{"long-lived links", map[string]any{"email.from": "identity@example.com", "auth.passwordResetTTL": "24h"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := viper.New()
			SetDefaults(v)
			if tc.name != "off by default" {
				v.Set("email.host", "smtp.example.com")
			}
			for key, value := range tc.set {
				v.Set(key, value)
			}
			if _, err := Load(v); (err == nil) != tc.ok {
				t.Fatalf("Load error=%v, expected success=%t", err, tc.ok)
			}
		})
	}
}

func TestAuditRetention(t *testing.T) {
	for value, want := range map[string]time.Duration{"": 365 * 24 * time.Hour, "0": 0, "24h": 24 * time.Hour, "1h": -1, "-48h": -1} {
		v := viper.New()
		SetDefaults(v)
		if value != "" {
			v.Set("audit.retention", value)
		}
		cfg, err := Load(v)
		if want < 0 {
			if err == nil {
				t.Errorf("accepted audit.retention %q", value)
			}
			continue
		}
		if err != nil || cfg.Audit.Retention != want {
			t.Errorf("audit.retention %q: got %v, %v", value, cfg.Audit.Retention, err)
		}
	}
}

func TestMetricsConfiguration(t *testing.T) {
	load := func(settings map[string]any) (Config, error) {
		v := viper.New()
		SetDefaults(v)
		for key, value := range settings {
			v.Set(key, value)
		}
		return Load(v)
	}
	cfg, err := load(nil)
	if err != nil || cfg.Metrics.Enabled || cfg.Metrics.Address() != "127.0.0.1:9464" {
		t.Fatalf("unexpected defaults: %+v, %v", cfg.Metrics, err)
	}
	if cfg, err = load(map[string]any{"metrics.enabled": true, "metrics.host": "::1", "metrics.port": 9100}); err != nil || cfg.Metrics.Address() != "[::1]:9100" {
		t.Fatalf("unexpected settings: %+v, %v", cfg.Metrics, err)
	}
	for _, port := range []int{0, 65536, 8080} {
		if _, err := load(map[string]any{"metrics.enabled": true, "metrics.port": port}); err == nil {
			t.Errorf("accepted metrics.port %d with server.port 8080", port)
		}
		if _, err := load(map[string]any{"metrics.port": port}); err != nil {
			t.Errorf("metrics.port %d matters while metrics are off: %v", port, err)
		}
	}
}

func TestTrustedProxiesConfiguration(t *testing.T) {
	load := func(proxies ...string) error {
		v := viper.New()
		SetDefaults(v)
		v.Set("server.trustedProxies", proxies)
		_, err := Load(v)
		return err
	}
	if err := load("10.0.0.0/8", "192.0.2.1", "2001:db8::/64"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"proxy.example.com", "10.0.0.0/33", "0.0.0.0/0", "::/0"} {
		if err := load(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestThemeConfiguration(t *testing.T) {
	load := func(theme string) (Config, error) {
		v := viper.New()
		if theme != "" {
			v.Set("ui.theme", theme)
		}
		return Load(v)
	}
	if cfg, err := load(""); err != nil || cfg.UI.Theme != DefaultPalette {
		t.Fatalf("default theme: %q %v", cfg.UI.Theme, err)
	}
	if cfg, err := load("graphite"); err != nil || cfg.UI.Theme != "graphite" {
		t.Fatalf("chosen theme: %q %v", cfg.UI.Theme, err)
	}
	if _, err := load("salmon"); err == nil || !strings.Contains(err.Error(), "petrol, cobalt, oxblood, graphite") {
		t.Fatalf("unknown theme: %v", err)
	}
}
