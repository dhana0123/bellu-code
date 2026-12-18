package httpapi

import (
	"errors"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
)

// SessionSummary is the answer of POST /api/session/{id}/summary.
type SessionSummary struct {
	Summary string `json:"summary" jsonschema:"Two or three sentences on what the session changed, like a pull request description"`
	Model   string `json:"model" jsonschema:"provider/model that wrote it"`
}

func init() {
	declare(contract.Op{ID: "session.summary", Method: "POST", Path: "/api/session/{id}/summary",
		Response: map[int]any{200: SessionSummary{}}, Errors: []int{404, 409}})
}

// sessionSummary writes a summary of what the session changed with the
// model its turns use. Nothing is stored.
func (c *Core) sessionSummary(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(r.Context(), id)
	if err != nil {
		return err
	}
	ag, _ := agent.Resolve(c.cfg(), sess.Agent)
	choice, err := c.resolver().Turn(sess.Model, ag.Model)
	if err != nil {
		var ue *modelpick.ErrUnavailable
		if errors.As(err, &ue) || errors.Is(err, modelpick.ErrNoModel) {
			return &codedError{code: CodeConflict, message: err.Error()}
		}
		return err
	}
	text, err := agent.Summarize(r.Context(), c.d.Store, c.d.Runner.Provider, id, choice.Ref())
	switch {
	case errors.Is(err, agent.ErrNothingToSummarize), errors.Is(err, agent.ErrNoSummaryProvider):
		return &codedError{code: CodeConflict, message: err.Error()}
	case err != nil:
		return err
	}
	return ok(w, http.StatusOK, SessionSummary{Summary: text, Model: choice.Ref()})
}
