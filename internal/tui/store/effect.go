package store

// EffectKind names a side effect the app executes on behalf of the reducer.
type EffectKind string

// Effect kinds. Args keys per kind are listed beside each constant.
const (
	EffLoadMessages    EffectKind = "load_messages"    // session_id
	EffLoadPermissions EffectKind = "load_permissions" // (none)
	EffLoadQuestions   EffectKind = "load_questions"   // (none)
	EffLoadSessions    EffectKind = "load_sessions"    // (none)
	EffRetryLoad       EffectKind = "retry_load"       // session_id, attempt, delay_ms
	EffExpireToast     EffectKind = "expire_toast"     // toast_id, after_ms
	EffNotify          EffectKind = "notify"           // title, body
	EffSound           EffectKind = "attention_sound"  // event, volume (0 to 1)
	EffBell            EffectKind = "attention_bell"   // id (one bell per request)
	EffReplyPermission EffectKind = "reply_permission" // id, reply, message
	EffReplyQuestion   EffectKind = "reply_question"   // id, answers (JSON)
	EffSavePrefs       EffectKind = "save_prefs"       // key, value
	EffSaveDraft       EffectKind = "save_draft"       // session_id
	EffQuit            EffectKind = "quit"             // (none)
)

// Effect is a side effect as data. Execution results return as Msgs.
type Effect struct {
	Kind EffectKind
	Args map[string]string
}

// NewEffect builds an Effect from alternating key, value strings.
func NewEffect(kind EffectKind, kv ...string) Effect {
	e := Effect{Kind: kind}
	if len(kv) >= 2 {
		e.Args = make(map[string]string, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			e.Args[kv[i]] = kv[i+1]
		}
	}
	return e
}
