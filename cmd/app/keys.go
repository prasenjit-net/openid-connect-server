package app

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/oidc"
)

var keysCmd = &cobra.Command{Use: "keys", Short: "Manage OpenID Connect provider signing keys"}
var keysStatusCmd = &cobra.Command{Use: "status", Short: "Report the active and retired signing keys", Args: cobra.NoArgs, RunE: runKeysStatus}
var keysRotateCmd = &cobra.Command{Use: "rotate", Short: "Generate a signing key that takes over from all others", Args: cobra.NoArgs, RunE: runKeysRotate}

func init() {
	keysCmd.AddCommand(keysStatusCmd)
	keysCmd.AddCommand(keysRotateCmd)
	rootCmd.AddCommand(keysCmd)
}

// keyStoreFromConfig resolves the signing key directory the same way
// `serve` resolves the identity store: from the global viper instance that
// cobra.OnInitialize(initConfig) has already populated from config.yaml/
// .env/environment/flags, relative to the current working directory.
func keyStoreFromConfig() (*oidc.KeyStore, error) {
	cfg, err := config.Load(viper.GetViper())
	if err != nil {
		return nil, err
	}
	return oidc.NewFileKeyStore(filepath.Join(cfg.Storage.DataDir, "signing-keys"))
}

func runKeysStatus(cmd *cobra.Command, args []string) error {
	keys, err := keyStoreFromConfig()
	if err != nil {
		return err
	}
	active, purposes, records, err := keys.StatusByPurpose(cmd.Context())
	if err != nil {
		return err
	}
	if active == "" {
		fmt.Fprintln(cmd.OutOrStdout(), "No signing key has been provisioned. Run `init` with oidc.enabled: true, or `keys rotate`.")
		return nil
	}
	for _, r := range records {
		state := "not in use"
		if r.Retired {
			state = "retired"
		}
		if uses := purposes[r.KID]; len(uses) == len(oidc.Purposes) {
			state = "active"
		} else if len(uses) > 0 {
			state = "active for " + string(uses[0])
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\texpires %s\n", r.KID, state, r.NotAfter.Format(time.RFC3339))
	}
	return nil
}

func runKeysRotate(cmd *cobra.Command, args []string) error {
	keys, err := keyStoreFromConfig()
	if err != nil {
		return err
	}
	// Reach the audit log first, so that a rotation is not left unrecorded.
	cfg, err := config.Load(viper.GetViper())
	if err != nil {
		return err
	}
	store, err := identity.OpenStore(cmd.Context(), cfg.Storage.Options(cfg.Storage.DataDir))
	if err != nil {
		return fmt.Errorf("open identity storage to record the rotation: %w", err)
	}
	service, err := identity.NewService(store, cfg.Auth.SessionTTL)
	if err != nil {
		return err
	}
	record, err := keys.Rotate(cmd.Context())
	if err != nil {
		return err
	}
	if err := service.AuditSigningKey(cmd.Context(), identity.AuditCommandLine(), identity.AuditKeyRotate, record.KID, "", ""); err != nil {
		return fmt.Errorf("the signing key was rotated to %s, but not recorded in the audit log: %w", record.KID, err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Rotated to signing key %s (expires %s). Running servers switch to it by themselves. The previous keys stay published in /jwks until you delete them on the Keys page.\n", record.KID, record.NotAfter.Format(time.RFC3339))
	return nil
}
