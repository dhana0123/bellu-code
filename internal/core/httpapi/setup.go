package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/setup"
)

// Setup is the first-run setup service behind /api/setup/*. The concrete
// type is *setup.Service; tests supply a fake. Nil answers 503.
type Setup interface {
	Status(ctx context.Context) (setup.Status, error)
	Finish(ctx context.Context) (setup.Status, error)
	SkipIntel(ctx context.Context) (setup.Status, error)
	Dismiss(ctx context.Context) (setup.Status, error)
}

func init() {
	declare(
		contract.Op{ID: "setup.status", Method: "GET", Path: "/api/setup/status",
			Response: map[int]any{200: setup.Status{}}, Errors: []int{503}},
		contract.Op{ID: "setup.finish", Method: "POST", Path: "/api/setup/finish",
			Response: map[int]any{200: setup.Status{}}, Errors: []int{409, 500, 503}},
		contract.Op{ID: "setup.intel.skip", Method: "POST", Path: "/api/setup/intel/skip",
			Response: map[int]any{200: setup.Status{}}, Errors: []int{500, 503}},
		contract.Op{ID: "setup.dismiss", Method: "POST", Path: "/api/setup/dismiss",
			Response: map[int]any{200: setup.Status{}}, Errors: []int{500, 503}},
	)
}

func errSetupUnavailable() error {
	return &codedError{code: CodeUnavailable, message: "setup is not available"}
}

func (c *Core) setupStatus(w http.ResponseWriter, r *http.Request) error {
	if c.d.Setup == nil {
		return errSetupUnavailable()
	}
	s, err := c.d.Setup.Status(r.Context())
	if err != nil {
		return errSetupUnavailable()
	}
	return ok(w, http.StatusOK, s)
}

func (c *Core) setupFinish(w http.ResponseWriter, r *http.Request) error {
	return c.setupMutate(w, r, func(s Setup) (setup.Status, error) { return s.Finish(r.Context()) })
}

func (c *Core) setupIntelSkip(w http.ResponseWriter, r *http.Request) error {
	return c.setupMutate(w, r, func(s Setup) (setup.Status, error) { return s.SkipIntel(r.Context()) })
}

func (c *Core) setupDismiss(w http.ResponseWriter, r *http.Request) error {
	return c.setupMutate(w, r, func(s Setup) (setup.Status, error) { return s.Dismiss(r.Context()) })
}

// setupMutate maps ErrNoProvider to 409; any other failure is a 500
// storage_failed with the generic message (Classify hides the cause).
func (c *Core) setupMutate(w http.ResponseWriter, _ *http.Request, f func(Setup) (setup.Status, error)) error {
	if c.d.Setup == nil {
		return errSetupUnavailable()
	}
	s, err := f(c.d.Setup)
	switch {
	case errors.Is(err, setup.ErrNoProvider):
		return &codedError{code: CodeConflict, message: "no provider is connected"}
	case err != nil:
		return &codedError{code: CodeStorageFailed, message: "setup could not be saved"}
	}
	return ok(w, http.StatusOK, s)
}
