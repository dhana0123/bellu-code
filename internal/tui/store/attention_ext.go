package store

// Window attention (Requirement 21.156): while the terminal is unfocused, a new
// permission or question request rings the terminal bell once. The request id
// is sent with the effect so the runner rings once per request even when the
// Core sends the request again. A request whose notification is raised by
// notifyEffects already rings the bell with it, so only the others ring here.

func init() {
	RegisterReducer("attention.bell", func(s State, m Msg) (State, []Effect) {
		if s.Focused {
			return s, nil
		}
		switch v := m.(type) {
		case PermissionRequested:
			if !AttentionRaised(s, NotifyPermission) {
				return s, []Effect{NewEffect(EffBell, "id", "permission:"+v.Data.ID)}
			}
		case QuestionAsked:
			if !AttentionRaised(s, NotifyQuestion) {
				return s, []Effect{NewEffect(EffBell, "id", "question:"+v.Data.ID)}
			}
		}
		return s, nil
	})
}

// AttentionPending reports whether the terminal shows the window attention
// title prefix: it is unfocused and a permission or question request waits.
func AttentionPending(s State) bool {
	return !s.Focused && len(s.Prompts.Permissions)+len(s.Prompts.Questions) > 0
}
