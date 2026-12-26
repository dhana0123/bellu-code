package prefs

// Attention preferences (Requirements 21.154 to 21.158). The keys are the
// `sound`, `volume` and `when` entries of the `attention` table of the `tui`
// section, so a configuration file writes {"tui": {"attention": {"sound": true}}}.
// The flat spelling {"tui": {"attention.sound": true}} works too.
const (
	// KeyAttentionSound turns the attention sound on.
	KeyAttentionSound = "attention.sound"
	// KeyAttentionVolume is the sound volume from 0 to 1.
	KeyAttentionVolume = "attention.volume"
	// KeyAttentionWhen says in which focus state the notification and sound are raised.
	KeyAttentionWhen = "attention.when"
)

// Values of KeyAttentionWhen.
const (
	AttentionBlurred = "blurred"
	AttentionFocused = "focused"
	AttentionAlways  = "always"
)

// DefaultAttentionVolume is the volume when the preference is not set.
const DefaultAttentionVolume = 0.5

func init() {
	RegisterExt(Key{
		Name: KeyAttentionSound, Env: "BELLU_TUI_ATTENTION_SOUND", Kind: KindBool, Default: false,
		Doc: "Play a sound for done, question, permission, error and subagent_done events.",
	})
	RegisterExt(Key{
		Name: KeyAttentionVolume, Env: "BELLU_TUI_ATTENTION_VOLUME", Kind: KindFloat,
		Default: DefaultAttentionVolume, Min: 0, Max: 1,
		Doc: "Volume of the attention sound, from 0 to 1.",
	})
	RegisterExt(Key{
		Name: KeyAttentionWhen, Env: "BELLU_TUI_ATTENTION_WHEN", Kind: KindString,
		Default: AttentionBlurred, Enum: []string{AttentionBlurred, AttentionFocused, AttentionAlways},
		Doc: "Raise the notification and sound while the terminal is blurred, focused or always.",
	})
}

// Attention is the attention group of the preferences.
type Attention struct {
	Sound  bool
	Volume float64
	When   string
}

// Attention returns the attention preferences. Values that are not set or not
// valid are the defaults.
func (p Prefs) Attention() Attention {
	a := Attention{Sound: p.Bool(KeyAttentionSound), Volume: p.Float(KeyAttentionVolume), When: p.String(KeyAttentionWhen)}
	if a.When == "" {
		a.When = AttentionBlurred
	}
	return a
}

// Matches reports whether the focus state allows an attention event under When:
// blurred only while the terminal is unfocused, focused only while it is
// focused, always in both. An unknown When counts as blurred.
func (a Attention) Matches(focused bool) bool {
	switch a.When {
	case AttentionAlways:
		return true
	case AttentionFocused:
		return focused
	}
	return !focused
}
