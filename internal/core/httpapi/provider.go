package httpapi

import (
	"context"
	"iter"
	"net/http"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/google/jsonschema-go/jsonschema"
)

// ProviderEntry is one provider of GET /api/provider. It states whether
// credentials are stored, never the credential itself.
type ProviderEntry struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	HasCredentials bool   `json:"has_credentials"`
	// Usable: the provider can serve a request now (it has a key, or needs
	// none and is active, like a running local server or plugin provider).
	Usable bool `json:"usable"`
}

// CredentialRequest is the body of PUT /api/credential/{provider}. A key
// credential sets key; an oauth credential sets access, refresh and expires.
type CredentialRequest struct {
	Type    string `json:"type,omitempty" jsonschema:"key (default) or oauth"`
	Key     string `json:"key,omitempty"`
	Access  string `json:"access,omitempty"`
	Refresh string `json:"refresh,omitempty"`
	Expires int64  `json:"expires,omitempty" jsonschema:"Unix milliseconds"`
}

func init() {
	declare(
		contract.Op{ID: "provider.list", Method: "GET", Path: "/api/provider",
			Response: map[int]any{200: DataList[ProviderEntry]{}}},
		contract.Op{ID: "credential.set", Method: "PUT", Path: "/api/credential/{provider}", Request: CredentialRequest{},
			Response: map[int]any{204: nil}, Errors: []int{400, 404},
			Refine: func(req, _ *jsonschema.Schema) {
				req.Properties["type"].Enum = []any{credential.TypeKey, credential.TypeOAuth}
			}},
		contract.Op{ID: "credential.delete", Method: "DELETE", Path: "/api/credential/{provider}",
			Response: map[int]any{204: nil}, Errors: []int{404}},
	)
}

func (c *Core) hasCredentials(id string) bool {
	return c.d.Credentials != nil && c.d.Credentials.HasCredentials(id)
}

// knownProviders returns every provider id of the catalog, the config and
// the registry, with a display name.
func (c *Core) knownProviders() map[string]string {
	names := map[string]string{}
	cfg := c.cfg()
	if c.d.Catalog != nil {
		for _, p := range c.d.Catalog.Providers(cfg.Providers) {
			names[p.ID] = p.Name
		}
	}
	for id, p := range cfg.Providers {
		if _, ok := names[id]; !ok {
			names[id] = p.Name
		}
	}
	if c.d.Providers != nil {
		for _, id := range c.d.Providers.IDs() {
			if _, ok := names[id]; !ok {
				names[id] = ""
			}
		}
	}
	for id, n := range names {
		if n == "" {
			names[id] = id
		}
	}
	return names
}

func (c *Core) providerList(w http.ResponseWriter, r *http.Request) error {
	names := c.knownProviders()
	out := make([]ProviderEntry, 0, len(names))
	for id, n := range names {
		out = append(out, ProviderEntry{ID: id, Name: n, HasCredentials: c.hasCredentials(id), Usable: c.resolver().Usable(id)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return ok(w, http.StatusOK, list(out))
}

func (c *Core) credentialSet(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("provider")
	req, err := DecodeBody[CredentialRequest](r)
	if err != nil {
		return err
	}
	cred := credential.Credential{Type: req.Type}
	if cred.Type == "" {
		cred.Type = credential.TypeKey
	}
	switch cred.Type {
	case credential.TypeKey:
		if strings.TrimSpace(req.Key) == "" {
			return invalid("body.key", "required")
		}
		cred.Key = credential.Secret(req.Key)
	case credential.TypeOAuth:
		if req.Access == "" {
			return invalid("body.access", "required")
		}
		cred.Access, cred.Refresh = credential.Secret(req.Access), credential.Secret(req.Refresh)
		cred.Expires = req.Expires
	}
	if _, known := c.knownProviders()[id]; !known {
		return notFound("provider " + id)
	}
	if c.d.Credentials == nil {
		return ErrUnavailable
	}
	if err := c.d.Credentials.Set(id, cred); err != nil {
		return err
	}
	return noContent(w)
}

func (c *Core) credentialDelete(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("provider")
	if _, known := c.knownProviders()[id]; !known {
		return notFound("provider " + id)
	}
	if c.d.Credentials == nil {
		return ErrUnavailable
	}
	if err := c.d.Credentials.Delete(id); err != nil {
		return err
	}
	return noContent(w)
}

// router sends each request to the provider named by the "provider/model"
// prefix of Request.Model.
type router struct{ reg *provider.Registry }

func (router) ID() string             { return "router" }
func (router) NeedsCredentials() bool { return false }

func (r router) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	pid, mid, found := strings.Cut(req.Model, "/")
	if !found {
		return failStream(provider.NewError("", req.Model, 0, provider.KindUnknownModel, "model must be provider/model"))
	}
	p, ok := r.reg.Get(pid)
	if !ok {
		return failStream(provider.NewError(pid, mid, 0, provider.KindUnknownModel, "unknown provider "+pid))
	}
	req.Model = mid
	return p.Stream(ctx, req)
}

func failStream(err error) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) { yield(nil, err) }
}

// ProvidersConnected counts the providers that have credentials, the same
// has_credentials flag GET /api/provider reports.
func (c *Core) ProvidersConnected(context.Context) (int, error) {
	n := 0
	for id := range c.knownProviders() {
		if c.hasCredentials(id) {
			n++
		}
	}
	return n, nil
}
