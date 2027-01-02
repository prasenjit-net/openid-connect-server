package identity

import "path/filepath"

// databaseSecretKeys keeps the keys on disk: in the database, they would protect
// nothing from someone who can read it.
func databaseSecretKeys(dataDir string) (*SecretKeys, error) {
	return newSecretKeys(filepath.Join(dataDir, ".secret-protector"))
}
