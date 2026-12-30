package app

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/oidc"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func TestKeyRotationIsAudited(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	config.SetDefaults(viper.GetViper())
	dir := t.TempDir()
	viper.Set("storage.dataDir", dir)
	keys, err := oidc.NewFileKeyStore(filepath.Join(dir, "signing-keys"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keys.Provision(t.Context()); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	command := &cobra.Command{}
	command.SetContext(t.Context())
	command.SetOut(&output)
	if err := runKeysRotate(command, nil); err != nil {
		t.Fatal(err)
	}
	store, err := identity.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Read(t.Context(), func(tx identity.ReadTx) error {
		entries, err := tx.AuditEntries(identity.AuditFilter{}, 0, 10)
		if err != nil {
			return err
		}
		if len(entries) != 1 || entries[0].Action != identity.AuditKeyRotate || entries[0].Actor != identity.AuditCommandLine() || !strings.Contains(output.String(), entries[0].Target.ID) {
			t.Fatalf("unexpected entries: %+v", entries)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Without the audit log, the key must stay as it was.
	before, _, err := keys.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	viper.Set("storage.backend", "postgres")
	viper.Set("storage.postgres.dsn", "postgres://nobody@127.0.0.1:1/none")
	if err := runKeysRotate(command, nil); err == nil {
		t.Fatal("rotated without a reachable audit log")
	}
	if after, _, err := keys.Status(t.Context()); err != nil || after != before {
		t.Fatalf("active key changed from %s to %s (%v)", before, after, err)
	}
}
