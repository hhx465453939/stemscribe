package llmstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/hhx465453939/stemscribe/internal/vault"
)

// secretFile is the plaintext shape before DPAPI encryption.
//
// It is a struct, not a bare map, so a future migration can add fields without
// guessing whether an old file was a map or a list.
type secretFile struct {
	Schema    int               `json:"schema"`
	Providers map[string]string `json:"providers"`
}

// loadSecrets decrypts secrets.bin. A missing file is not an error.
//
// An unreadable or undecryptable file is reported through the returned error but
// does not fail Open: the provider list is still usable, only the keys are gone.
// That is the honest failure mode — a hard error here would make the whole
// settings page unreachable because one file was copied from another machine.
func loadSecrets(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return map[string]string{}, fmt.Errorf("read secrets: %w", err)
	}
	if !vault.Available() {
		return map[string]string{}, vault.ErrUnsupported
	}
	plain, err := vault.Unprotect(raw)
	if err != nil {
		return map[string]string{}, fmt.Errorf("decrypt secrets: %w", err)
	}
	var f secretFile
	if err = json.Unmarshal(plain, &f); err != nil {
		return map[string]string{}, fmt.Errorf("parse secrets: %w", err)
	}
	if f.Providers == nil {
		f.Providers = map[string]string{}
	}
	return f.Providers, nil
}

// saveSecrets encrypts the key map. An empty map removes the file instead of
// leaving an encrypted "{}" behind.
//
// When the platform has no secret store the keys stay in memory and the reason is
// recorded in *vaultErr. Returning nil here is deliberate: the user can still use
// the endpoint for this session, and the UI shows "not persisted" rather than
// refusing to work. Nothing is ever written in plaintext.
func saveSecrets(path string, keys map[string]string, vaultErr *error) error {
	if len(keys) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove secrets: %w", err)
		}
		return nil
	}
	if !vault.Available() {
		if vaultErr != nil {
			*vaultErr = vault.ErrUnsupported
		}
		return nil
	}
	plain, err := json.Marshal(secretFile{Schema: 1, Providers: keys})
	if err != nil {
		return fmt.Errorf("marshal secrets: %w", err)
	}
	enc, err := vault.Protect(plain)
	if err != nil {
		if vaultErr != nil {
			*vaultErr = err
		}
		return fmt.Errorf("encrypt secrets: %w", err)
	}
	if err = os.WriteFile(path, enc, 0o600); err != nil {
		return fmt.Errorf("write secrets: %w", err)
	}
	if vaultErr != nil {
		*vaultErr = nil
	}
	return nil
}
