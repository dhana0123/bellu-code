package vulnsource

import (
	"context"
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/config"
	"pgregory.net/rapid"
)

// Feature: onboarding-and-vuln-sources, Property 13: Own_Graph storage is all-or-nothing
//
// Validates: Requirements 9.8
//
// Policy for a failed rollback: the service cannot restore the old pair, so
// the stored pair may be mixed. The property then requires only that each
// component is either its old or its new value, that the op reports
// storage_failed, and that State reflects what is stored. The next op starts
// from whatever is stored.

var errP13 = errors.New("p13 injected failure")

type p13Pair struct {
	url, key       string
	hasURL, hasKey bool
}

type p13Keys struct {
	p13Pair   *p13Pair
	fail      [2]bool // failure of the 1st and 2nd mutation of the current op
	mutations int
}

func (k *p13Keys) Get(context.Context) (config.Secret, bool, error) {
	return config.Secret(k.p13Pair.key), k.p13Pair.hasKey, nil
}
func (k *p13Keys) mut() error {
	i := k.mutations
	k.mutations++
	if i < 2 && k.fail[i] {
		return errP13
	}
	return nil
}
func (k *p13Keys) Put(_ context.Context, s config.Secret) error {
	if err := k.mut(); err != nil {
		return err
	}
	k.p13Pair.key, k.p13Pair.hasKey = s.Reveal(), true
	return nil
}
func (k *p13Keys) Delete(context.Context) error {
	if err := k.mut(); err != nil {
		return err
	}
	k.p13Pair.key, k.p13Pair.hasKey = "", false
	return nil
}

type p13URLs struct {
	p13Pair *p13Pair
	fail    bool
}

func (u *p13URLs) Get(context.Context) (string, bool, error) {
	return u.p13Pair.url, u.p13Pair.hasURL, nil
}
func (u *p13URLs) Set(_ context.Context, s string) error {
	if u.fail {
		return errP13
	}
	u.p13Pair.url, u.p13Pair.hasURL = s, true
	return nil
}
func (u *p13URLs) Clear(context.Context) error {
	if u.fail {
		return errP13
	}
	u.p13Pair.url, u.p13Pair.hasURL = "", false
	return nil
}

func TestProperty13OwnGraphStorageAllOrNothing(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		ctx := context.Background()
		st := &p13Pair{}
		keys := &p13Keys{p13Pair: st}
		urls := &p13URLs{p13Pair: st}
		svc := NewOwnGraph(keys, urls, func(context.Context, string, config.Secret) TestResult { return TestResult{OK: true} })

		// Start from either empty or a consistent pair.
		if rapid.Bool().Draw(rt, "seeded") {
			*st = p13Pair{url: "https://old.example", key: "oldkey", hasURL: true, hasKey: true}
		}
		n := rapid.IntRange(1, 12).Draw(rt, "ops")
		for i := 0; i < n; i++ {
			old := *st
			keys.fail = [2]bool{rapid.Bool().Draw(rt, "kf0"), rapid.Bool().Draw(rt, "kf1")}
			keys.mutations = 0
			urls.fail = rapid.Bool().Draw(rt, "uf")
			save := rapid.Bool().Draw(rt, "save")
			newURL := rapid.SampledFrom([]string{"https://a.example", "https://b.example"}).Draw(rt, "url")
			newKey := rapid.SampledFrom([]string{"k1", "k2", "k3"}).Draw(rt, "key")

			var err error
			want := old
			rollbackFailed := false
			if save {
				_, err = svc.Save(ctx, newURL, newKey)
				switch {
				case keys.fail[0]:
				case urls.fail:
					if keys.fail[1] {
						rollbackFailed = true
						want.key, want.hasKey = newKey, true
					}
				default:
					want = p13Pair{url: newURL, key: newKey, hasURL: true, hasKey: true}
				}
			} else {
				_, err = svc.Remove(ctx)
				switch {
				case keys.fail[0]:
				case urls.fail:
					want.key, want.hasKey = "", false
					if !keys.fail[1] {
						want = old
					} else {
						rollbackFailed = true
					}
				default:
					want = p13Pair{}
				}
			}

			failed := keys.fail[0] || urls.fail
			if failed {
				if ErrorCode(err) != CodeStorageFailed || !errors.Is(err, ErrStorage) {
					rt.Fatalf("op %d: want storage_failed, got %v", i, err)
				}
			} else if err != nil {
				rt.Fatalf("op %d: unexpected error %v", i, err)
			}
			if *st != want {
				rt.Fatalf("op %d (save=%v) stored %+v, want %+v (old %+v)", i, save, *st, want, old)
			}
			if !rollbackFailed {
				// All-or-nothing: old pair, or the complete new pair.
				newPair := p13Pair{}
				if save {
					newPair = p13Pair{url: newURL, key: newKey, hasURL: true, hasKey: true}
				}
				if *st != old && *st != newPair {
					rt.Fatalf("op %d: partial pair %+v (old %+v new %+v)", i, *st, old, newPair)
				}
			}
			wantState := State{}
			if st.hasURL && st.url != "" && st.hasKey && st.key != "" {
				wantState = State{Configured: true, URL: st.url}
			}
			if got := svc.State(ctx); got != wantState {
				rt.Fatalf("op %d: State %+v, want %+v", i, got, wantState)
			}
		}
	})
}
