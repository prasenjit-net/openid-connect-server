package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/viper"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

// settingsFile is the configuration file that browser setup may create. Like
// init, it never changes an existing one.
type settingsFile struct{ path string }

// newSettingsFile finds where the running server would read its configuration.
// An empty path means that a file is already in use.
func newSettingsFile(v *viper.Viper) (settingsFile, error) {
	path := cfgFile
	if path == "" {
		if v.ConfigFileUsed() != "" {
			return settingsFile{}, nil
		}
		path = "config.yaml"
	}
	path, err := filepath.Abs(path)
	return settingsFile{path}, err
}

func (f settingsFile) Writable() bool {
	if ext := filepath.Ext(f.path); ext != ".yaml" && ext != ".yml" {
		return false
	}
	if _, err := os.Lstat(f.path); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	probe, err := os.CreateTemp(filepath.Dir(f.path), ".setup-*")
	if err != nil {
		return false
	}
	_ = probe.Close()
	return os.Remove(probe.Name()) == nil
}

// Save checks the settings before it writes anything. The new file repeats the
// defaults for everything else, so only the OIDC and OAuth sections of cfg can
// change.
func (f settingsFile) Save(cfg config.Config, options config.InitProjectOptions) (config.Config, func(), error) {
	content := config.ConfigYAML(options)
	v := newViper()
	v.SetConfigType("yaml")
	if err := v.ReadConfig(strings.NewReader(content)); err != nil {
		return cfg, nil, fmt.Errorf("read new configuration: %w", err)
	}
	loaded, err := config.Load(v)
	if err != nil {
		return cfg, nil, identity.ValidationError("These settings are not valid: " + err.Error() + ".")
	}
	is := func(want *bool, got bool) bool { return want == nil || *want == got }
	if loaded.OIDC.Enabled != options.EnablesOIDC() || !is(options.RegistrationEnabled, loaded.OIDC.RegistrationEnabled) ||
		!is(options.RefreshTokensEnabled, loaded.OAuth.RefreshTokensEnabled) || !is(options.PasswordGrantEnabled, loaded.OAuth.PasswordGrantEnabled) ||
		!slices.EqualFunc(loaded.OAuth.Resources, options.Resources, func(a, b identity.Resource) bool {
			return a.Audience == b.Audience && slices.Equal(a.Scopes, b.Scopes)
		}) {
		return cfg, nil, identity.ValidationError("An environment variable on the server overrides one of these settings. Change it there instead.")
	}
	cfg.OIDC, cfg.OAuth = loaded.OIDC, loaded.OAuth

	file, err := os.OpenFile(f.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return cfg, nil, fmt.Errorf("create configuration file: %w", err)
	}
	undo := func() { _ = os.Remove(f.path) }
	_, err = file.WriteString(content)
	if err = errors.Join(err, file.Close()); err != nil {
		undo()
		return cfg, nil, fmt.Errorf("write configuration file: %w", err)
	}
	return cfg, undo, nil
}
