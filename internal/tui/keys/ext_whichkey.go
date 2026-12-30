package keys

// Actions of the Which_Key_Panel (Requirement 6.7, 6.11). Their ids are the
// reference names, so a user binding for the reference name binds them.
const (
	// ActWhichKeyToggle opens or closes the Which_Key_Panel.
	ActWhichKeyToggle Action = "which-key.toggle"
	// ActWhichKeyLayout switches the panel between filling columns first and
	// filling rows first.
	ActWhichKeyLayout Action = "which-key.layout.toggle"
	// ActWhichKeyPending shows or hides the pending sequence preview.
	ActWhichKeyPending Action = "which-key.pending.toggle"
)

// ActMigrationNote opens the Migration_Note (Requirement 3.6). It has no
// default chord: the Command_Palette row "Show migration note" runs it.
const ActMigrationNote Action = "help.migration_note"

// IsWhichKeyAction reports whether a is one of the Which_Key_Panel actions.
func IsWhichKeyAction(a Action) bool {
	return a == ActWhichKeyToggle || a == ActWhichKeyLayout || a == ActWhichKeyPending
}

func init() {
	RegisterGroup("whichkey", []ExtAction{
		{ID: ActWhichKeyToggle, Title: "Toggle which-key", Ctx: CtxGlobal, Key: "ctrl+alt+k"},
		{ID: ActWhichKeyLayout, Title: "Toggle which-key layout", Ctx: CtxGlobal, Key: "ctrl+alt+shift+k"},
		{ID: ActWhichKeyPending, Title: "Toggle which-key pending preview", Ctx: CtxGlobal, Key: "ctrl+alt+shift+p"},
		{ID: ActMigrationNote, Title: "Show migration note", Ctx: CtxGlobal},
	})
}
