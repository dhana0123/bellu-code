package credential

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// FileName is the credential file inside the store folder.
const FileName = "credentials.json"

// Credential kinds.
const (
	TypeKey   = "key"
	TypeOAuth = "oauth"
)

// Credential is what is stored for one provider. Fields not used by a kind are
// empty: a key credential sets Key; an oauth credential sets Access, Refresh
// and Expires (Unix milliseconds).
type Credential struct {
	Type     string
	Key      Secret
	Access   Secret
	Refresh  Secret
	Expires  int64
	Metadata map[string]string
}

// record is the on-disk form. It holds plain strings because Secret refuses to
// marshal its value.
type record struct {
	Type     string            `json:"type"`
	Key      string            `json:"key,omitempty"`
	Access   string            `json:"access,omitempty"`
	Refresh  string            `json:"refresh,omitempty"`
	Expires  int64             `json:"expires,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

type fileDoc struct {
	Providers map[string]record `json:"providers"`
}

// Store reads and writes credentials.json. It is safe for concurrent use
// within one process.
type Store struct {
	dir string
	mu  sync.Mutex

	// env, when set, names the environment variables that may hold the key
	// of a provider; getenv reads them. See SetEnv.
	env    func(provider string) []string
	getenv func(string) string
}

// Open returns a Store for the folder dir. The folder is created (mode 0700)
// on the first write.
func Open(dir string) *Store { return &Store{dir: dir} }

// SourceEnv is the Metadata["source"] value of a credential read from an
// environment variable.
const SourceEnv = "env"

// SetEnv makes Get fall back to environment variables: when no credential
// is stored for a provider, the first variable of names(provider) that
// getenv reports non-empty is returned as a key credential. Call it before
// the store is shared.
func (s *Store) SetEnv(names func(provider string) []string, getenv func(string) string) {
	s.env, s.getenv = names, getenv
}

// fromEnv returns the key held by the environment for provider, if any.
func (s *Store) fromEnv(provider string) (Credential, bool) {
	if s.env == nil || s.getenv == nil {
		return Credential{}, false
	}
	for _, name := range s.env(provider) {
		if v := strings.TrimSpace(s.getenv(name)); v != "" {
			return Credential{Type: TypeKey, Key: Secret(v), Metadata: map[string]string{"source": SourceEnv}}, true
		}
	}
	return Credential{}, false
}

// Path returns the credential file path.
func (s *Store) Path() string { return filepath.Join(s.dir, FileName) }

// HasCredentials reports whether a credential is stored for provider, or
// set in its environment variables (SetEnv). An unreadable file counts as
// none.
func (s *Store) HasCredentials(provider string) bool {
	_, ok, err := s.Get(provider)
	return err == nil && ok
}

// Get returns the credential for provider. A stored credential wins over
// one from the environment (SetEnv).
func (s *Store) Get(provider string) (Credential, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.read()
	if err != nil {
		return Credential{}, false, err
	}
	r, ok := doc.Providers[provider]
	if !ok {
		c, ok := s.fromEnv(provider)
		return c, ok, nil
	}
	return Credential{
		Type: r.Type, Key: Secret(r.Key), Access: Secret(r.Access), Refresh: Secret(r.Refresh),
		Expires: r.Expires, Metadata: r.Metadata,
	}, true, nil
}

// Set stores the credential for provider, replacing any existing one.
func (s *Store) Set(provider string, c Credential) error {
	if provider == "" {
		return errors.New("credential: provider id is empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.read()
	if err != nil {
		return err
	}
	doc.Providers[provider] = record{
		Type: c.Type, Key: c.Key.Reveal(), Access: c.Access.Reveal(), Refresh: c.Refresh.Reveal(),
		Expires: c.Expires, Metadata: c.Metadata,
	}
	return s.write(doc)
}

// Delete removes the credential for provider. Removing an absent one is not an
// error.
func (s *Store) Delete(provider string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.read()
	if err != nil {
		return err
	}
	if _, ok := doc.Providers[provider]; !ok {
		return nil
	}
	delete(doc.Providers, provider)
	return s.write(doc)
}

func (s *Store) read() (fileDoc, error) {
	doc := fileDoc{Providers: map[string]record{}}
	b, err := os.ReadFile(s.Path())
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return doc, fmt.Errorf("credential: read %s: %w", FileName, err)
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		// The error text from encoding/json never includes the document.
		return fileDoc{}, fmt.Errorf("credential: %s is not valid JSON: %w", FileName, err)
	}
	if doc.Providers == nil {
		doc.Providers = map[string]record{}
	}
	return doc, nil
}

// write replaces the file atomically: the data goes to a 0600 temp file in the
// same folder, is synced, then renamed over credentials.json.
func (s *Store) write(doc fileDoc) (err error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("credential: create folder: %w", err)
	}
	if err := os.Chmod(s.dir, 0o700); err != nil {
		return fmt.Errorf("credential: restrict folder: %w", err)
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("credential: encode: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, FileName+".*.tmp") // created with mode 0600
	if err != nil {
		return fmt.Errorf("credential: temp file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("credential: restrict file: %w", err)
	}
	if _, err = tmp.Write(b); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("credential: write: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("credential: sync: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("credential: close: %w", err)
	}
	if err = os.Rename(tmp.Name(), s.Path()); err != nil {
		return fmt.Errorf("credential: replace %s: %w", FileName, err)
	}
	return nil
}
