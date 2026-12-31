package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func on() *bool { value := true; return &value }

func TestSettingsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	file := settingsFile{path}
	if !file.Writable() {
		t.Fatal("cannot create the file")
	}
	cfg := config.Default()
	cfg.Storage.DataDir = "/elsewhere"
	options := config.InitProjectOptions{OIDCEnabled: on(), RefreshTokensEnabled: on(), Resources: []identity.Resource{{Audience: "https://api.example.com", Enabled: true, Scopes: []string{"read"}}}}
	saved, undo, err := file.Save(cfg, options)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.OIDC.Enabled || saved.OIDC.Issuer != cfg.App.URL || !saved.OAuth.RefreshTokensEnabled || len(saved.OAuth.Resources) != 1 || saved.Storage.DataDir != "/elsewhere" {
		t.Fatalf("unexpected configuration: %+v", saved)
	}
	// A restart must read the same settings back.
	v := newViper()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if again, err := config.Load(v); err != nil || !again.OIDC.Enabled || !again.OAuth.RefreshTokensEnabled || len(again.OAuth.Resources) != 1 {
		t.Fatalf("unexpected saved configuration: %+v, %v", again, err)
	}
	if file.Writable() {
		t.Fatal("offered to replace an existing file")
	}
	if _, _, err := file.Save(cfg, options); err == nil {
		t.Fatal("replaced an existing file")
	}
	undo()
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 0 {
		t.Fatalf("left behind %v, %v", entries, err)
	}
}

func TestSettingsFileRefusesWithoutWriting(t *testing.T) {
	file := settingsFile{filepath.Join(t.TempDir(), "config.yaml")}
	refused := func(name string, options config.InitProjectOptions) {
		t.Helper()
		var validation identity.ValidationError
		if _, _, err := file.Save(config.Default(), options); !errors.As(err, &validation) {
			t.Errorf("%s: unexpected error %v", name, err)
		}
		if !file.Writable() {
			t.Errorf("%s: wrote the file", name)
		}
	}
	refused("invalid audience", config.InitProjectOptions{Resources: []identity.Resource{{Audience: "http://api.example.com", Enabled: true, Scopes: []string{"read"}}}})
	t.Setenv("APP_OAUTH_REFRESHTOKENSENABLED", "false")
	refused("overridden by the environment", config.InitProjectOptions{RefreshTokensEnabled: on()})
}

func TestSettingsFileLocation(t *testing.T) {
	old := cfgFile
	t.Cleanup(func() { cfgFile = old })
	dir := t.TempDir()
	t.Chdir(dir)
	cfgFile = ""
	if file, err := newSettingsFile(viper.New()); err != nil || filepath.Base(file.path) != "config.yaml" || !file.Writable() {
		t.Fatalf("unexpected %+v, %v", file, err)
	}
	for _, path := range []string{filepath.Join(dir, "missing", "config.yaml"), filepath.Join(dir, "config.json")} {
		cfgFile = path
		if file, err := newSettingsFile(viper.New()); err != nil || file.Writable() {
			t.Errorf("%s: offered to write it (%v)", path, err)
		}
	}
	cfgFile = ""
	used := viper.New()
	used.SetConfigFile(filepath.Join(dir, "config.yml"))
	if file, err := newSettingsFile(used); err != nil || file.Writable() {
		t.Fatalf("offered a second file: %+v, %v", file, err)
	}
}
