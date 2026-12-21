package intellogin

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

const (
	// EntryRefreshToken is the Vault entry holding the Intel refresh token.
	EntryRefreshToken = "intel/refresh_token"
	// EntryAccessToken is the Vault entry holding the Intel access token. It is
	// the bearer for the Intel graph gateway.
	EntryAccessToken = "intel/access_token"
	// EntryAccount is the Vault entry holding the JSON Connection.
	EntryAccount = "intel/account"
)

// Vault is the secret storage used by Store. Get reports ok=false for a
// missing entry. Delete of a missing entry is not an error.
type Vault interface {
	Get(ctx context.Context, entry string) (value string, ok bool, err error)
	Put(ctx context.Context, entry, value string) error
	Delete(ctx context.Context, entry string) error
}

// Connection is the non-secret account record stored in intel/account.
type Connection struct {
	Email      string    `json:"email"`
	Name       string    `json:"name"`
	IntelURL   string    `json:"intelUrl"`
	VerifiedAt time.Time `json:"verifiedAt"`
	// KeyLast4 is the last four characters of the access token, for display.
	KeyLast4 string `json:"keyLast4,omitempty"`
}

// Store reads and writes the Intel entries in a Vault.
type Store struct{ v Vault }

// NewStore returns a Store over v.
func NewStore(v Vault) *Store { return &Store{v: v} }

type snapshot struct {
	val string
	ok  bool
}

func (s *Store) snap(ctx context.Context, entry string) (snapshot, error) {
	v, ok, err := s.v.Get(ctx, entry)
	return snapshot{v, ok}, err
}

func (s *Store) restore(ctx context.Context, entry string, p snapshot) {
	if p.ok {
		_ = s.v.Put(ctx, entry, p.val)
		return
	}
	_ = s.v.Delete(ctx, entry)
}

// Save writes the refresh token, the access token and the connection. If a
// later write fails, the earlier entries are restored to their previous values.
func (s *Store) Save(ctx context.Context, refreshToken, accessToken string, c Connection) error {
	if refreshToken == "" || accessToken == "" {
		return errors.New("intel: empty token")
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	entries := []struct{ name, val string }{
		{EntryRefreshToken, refreshToken}, {EntryAccessToken, accessToken}, {EntryAccount, string(b)},
	}
	prev := make([]snapshot, len(entries))
	for i, e := range entries {
		if prev[i], err = s.snap(ctx, e.name); err != nil {
			return err
		}
	}
	for i, e := range entries {
		if err := s.v.Put(ctx, e.name, e.val); err != nil {
			for j := 0; j < i; j++ {
				s.restore(ctx, entries[j].name, prev[j])
			}
			return err
		}
	}
	return nil
}

// SaveTokens replaces the refresh and access tokens (token rotation).
func (s *Store) SaveTokens(ctx context.Context, refreshToken, accessToken string) error {
	if refreshToken == "" || accessToken == "" {
		return errors.New("intel: empty token")
	}
	prev, err := s.snap(ctx, EntryRefreshToken)
	if err != nil {
		return err
	}
	if err := s.v.Put(ctx, EntryRefreshToken, refreshToken); err != nil {
		return err
	}
	if err := s.v.Put(ctx, EntryAccessToken, accessToken); err != nil {
		s.restore(ctx, EntryRefreshToken, prev)
		return err
	}
	return nil
}

// AccessToken returns the stored access token.
func (s *Store) AccessToken(ctx context.Context) (string, bool, error) {
	return s.v.Get(ctx, EntryAccessToken)
}

// RefreshToken returns the stored refresh token.
func (s *Store) RefreshToken(ctx context.Context) (string, bool, error) {
	return s.v.Get(ctx, EntryRefreshToken)
}

// Connection returns the stored account record. A corrupt record is reported
// as not found.
func (s *Store) Connection(ctx context.Context) (Connection, bool, error) {
	v, ok, err := s.v.Get(ctx, EntryAccount)
	if err != nil || !ok {
		return Connection{}, false, err
	}
	var c Connection
	if json.Unmarshal([]byte(v), &c) != nil {
		return Connection{}, false, nil
	}
	return c, true, nil
}

// Clear deletes the three Intel entries. All deletes are attempted; the first
// error is returned.
func (s *Store) Clear(ctx context.Context) error {
	var first error
	for _, e := range []string{EntryRefreshToken, EntryAccessToken, EntryAccount} {
		if err := s.v.Delete(ctx, e); err != nil && first == nil {
			first = err
		}
	}
	return first
}
