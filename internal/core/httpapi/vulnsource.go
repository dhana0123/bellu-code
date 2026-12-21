package httpapi

import (
	"context"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// VulnSource reports the active vulnerability source (*vulnsource.Resolver).
type VulnSource interface {
	Active(ctx context.Context) vulnsource.Active
}

// OwnGraph tests, stores and removes the user's own Bellu Graph
// (*vulnsource.OwnGraph). It never returns the key.
type OwnGraph interface {
	Test(ctx context.Context, url, key string) vulnsource.TestResult
	Save(ctx context.Context, url, key string) (vulnsource.State, error)
	Remove(ctx context.Context) (vulnsource.State, error)
	State(ctx context.Context) vulnsource.State
}

// VulnGaps lists the packages of an asset that have no answer
// (*vulnsource.Cache).
type VulnGaps interface {
	Gaps(ctx context.Context, assetID string) ([]vulnsource.GapRow, error)
}

// OwnGraphInput is the body of vuln.graph.test and vuln.graph.save.
type OwnGraphInput struct {
	URL string `json:"url" jsonschema:"Own Bellu Graph base URL, at most 2048 characters"`
	Key string `json:"key" jsonschema:"API key, at most 256 characters; never returned"`
}

// VulnGapsQuery is the query of GET /api/vuln/gaps. Root is the project
// folder; Asset is the repository asset id and wins when both are given.
type VulnGapsQuery struct {
	Root  string `json:"root,omitempty" jsonschema:"Project root folder"`
	Asset string `json:"asset,omitempty" jsonschema:"Asset id; used instead of root when set"`
}

// VulnGap is one package without an answer.
type VulnGap struct {
	Purl      string `json:"purl"`
	Ecosystem string `json:"ecosystem"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Cause     string `json:"cause"`
	Source    string `json:"source"`
}

func init() {
	declare(
		contract.Op{ID: "vuln.source", Method: "GET", Path: "/api/vuln/source",
			Response: map[int]any{200: vulnsource.Active{}}, Errors: []int{503}},
		contract.Op{ID: "vuln.graph.get", Method: "GET", Path: "/api/vuln/graph",
			Response: map[int]any{200: vulnsource.State{}}, Errors: []int{503}},
		contract.Op{ID: "vuln.graph.test", Method: "POST", Path: "/api/vuln/graph/test",
			Request: OwnGraphInput{}, Response: map[int]any{200: vulnsource.TestResult{}}, Errors: []int{400, 503}},
		contract.Op{ID: "vuln.graph.save", Method: "PUT", Path: "/api/vuln/graph",
			Request: OwnGraphInput{}, Response: map[int]any{200: vulnsource.State{}}, Errors: []int{400, 500, 503}},
		contract.Op{ID: "vuln.graph.remove", Method: "DELETE", Path: "/api/vuln/graph",
			Response: map[int]any{200: vulnsource.State{}}, Errors: []int{500, 503}},
		contract.Op{ID: "vuln.gaps", Method: "GET", Path: "/api/vuln/gaps",
			Query: VulnGapsQuery{}, Response: map[int]any{200: DataList[VulnGap]{}}, Errors: []int{400, 500, 503}},
	)
}

func errVulnUnavailable() error {
	return &codedError{code: CodeUnavailable, message: "vulnerability sources are not available"}
}

func (c *Core) vulnSource(w http.ResponseWriter, r *http.Request) error {
	if c.d.VulnSource == nil {
		return errVulnUnavailable()
	}
	return ok(w, http.StatusOK, c.d.VulnSource.Active(r.Context()))
}

func (c *Core) vulnGraphGet(w http.ResponseWriter, r *http.Request) error {
	if c.d.OwnGraph == nil {
		return errVulnUnavailable()
	}
	return ok(w, http.StatusOK, c.d.OwnGraph.State(r.Context()))
}

// vulnGraphTest answers 200 {ok, code} for every upstream failure; only an
// invalid URL is a 400.
func (c *Core) vulnGraphTest(w http.ResponseWriter, r *http.Request) error {
	if c.d.OwnGraph == nil {
		return errVulnUnavailable()
	}
	in, err := DecodeBody[OwnGraphInput](r)
	if err != nil {
		return err
	}
	res := c.d.OwnGraph.Test(r.Context(), in.URL, in.Key)
	if !res.OK && res.Code == vulnsource.CodeURLInvalid {
		return invalid("url", vulnsource.CodeURLInvalid)
	}
	return ok(w, http.StatusOK, res)
}

func (c *Core) vulnGraphSave(w http.ResponseWriter, r *http.Request) error {
	if c.d.OwnGraph == nil {
		return errVulnUnavailable()
	}
	in, err := DecodeBody[OwnGraphInput](r)
	if err != nil {
		return err
	}
	st, err := c.d.OwnGraph.Save(r.Context(), in.URL, in.Key)
	if err != nil {
		return ownGraphError(err, "url")
	}
	return ok(w, http.StatusOK, st)
}

func (c *Core) vulnGraphRemove(w http.ResponseWriter, r *http.Request) error {
	if c.d.OwnGraph == nil {
		return errVulnUnavailable()
	}
	st, err := c.d.OwnGraph.Remove(r.Context())
	if err != nil {
		return ownGraphError(err, "")
	}
	return ok(w, http.StatusOK, st)
}

// ownGraphError maps an OwnGraph failure: storage_failed is a 500; any test
// code is a 400 whose field carries the code. The key is never in the error.
func ownGraphError(err error, path string) error {
	code := vulnsource.ErrorCode(err)
	if code == "" || code == vulnsource.CodeStorageFailed {
		return &codedError{code: CodeStorageFailed, message: "the graph settings could not be saved"}
	}
	if path == "" {
		path = "url"
	}
	return invalid(path, code)
}

func (c *Core) vulnGaps(w http.ResponseWriter, r *http.Request) error {
	if c.d.VulnGaps == nil {
		return errVulnUnavailable()
	}
	q, err := DecodeQuery[VulnGapsQuery](r)
	if err != nil {
		return err
	}
	asset := q.Asset
	if asset == "" {
		if q.Root == "" {
			return invalid("root", "required")
		}
		if c.d.AssetID == nil {
			return errVulnUnavailable()
		}
		if asset, err = c.d.AssetID(q.Root); err != nil {
			return invalid("root", "invalid_root")
		}
	}
	rows, err := c.d.VulnGaps.Gaps(r.Context(), asset)
	if err != nil {
		return &codedError{code: CodeStorageFailed, message: "gaps could not be read"}
	}
	out := make([]VulnGap, 0, len(rows))
	for _, g := range rows {
		out = append(out, VulnGap{Purl: g.Purl, Ecosystem: g.Ecosystem, Name: g.Name, Version: g.Version, Cause: g.Cause, Source: g.Source})
	}
	return ok(w, http.StatusOK, list(out))
}
