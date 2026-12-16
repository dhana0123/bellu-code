package all_test

import (
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/all"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

func TestRegisterBundlesEveryNativeProvider(t *testing.T) {
	store := credential.Open(t.TempDir())
	r := provider.NewRegistry()
	if err := all.Register(r, all.Options{Store: store}); err != nil {
		t.Fatal(err)
	}
	if got := r.IDs(); !reflect.DeepEqual(got, all.NativeIDs) {
		t.Fatalf("ids %v, want %v", got, all.NativeIDs)
	}
	for _, id := range all.NativeIDs {
		p, _ := r.Get(id)
		if !p.NeedsCredentials() {
			t.Errorf("%s should need credentials", id)
		}
	}
	if err := all.Register(r, all.Options{Store: store}); err == nil {
		t.Fatal("second Register accepted duplicates")
	}
}

func TestAvailableFollowsCredentials(t *testing.T) {
	store := credential.Open(t.TempDir())
	r := provider.NewRegistry()
	if err := all.Register(r, all.Options{Store: store}); err != nil {
		t.Fatal(err)
	}
	_ = r.Register(fake.New())
	if got := r.Available(store.HasCredentials); !reflect.DeepEqual(got, []string{"fake"}) {
		t.Fatalf("no credentials: %v", got)
	}
	if err := store.Set("anthropic", credential.Credential{Type: credential.TypeKey, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if got := r.Available(store.HasCredentials); !reflect.DeepEqual(got, []string{"anthropic", "fake"}) {
		t.Fatalf("with anthropic key: %v", got)
	}
}
