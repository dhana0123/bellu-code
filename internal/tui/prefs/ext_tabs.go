package prefs

// Preference names of the tab and route screen group (Requirements 21.5, 21.11).
const (
	// KeyTabsPosition places the Session_Tab strip: top, bottom or side.
	KeyTabsPosition = "tui.tabs_position"
	// KeyGallery lists the Component gallery in the Command_Palette.
	KeyGallery = "tui.gallery"
)

// Tab strip positions.
const (
	TabsTop    = "top"
	TabsBottom = "bottom"
	TabsSide   = "side"
)

func init() {
	RegisterExt(Key{
		Name: KeyTabsPosition, Env: "BELLU_TUI_TABS_POSITION", Kind: KindString,
		Default: TabsTop, Enum: []string{TabsTop, TabsBottom, TabsSide},
		Doc: "Where the Session_Tab strip is drawn: top, bottom or side.",
	})
	RegisterExt(Key{
		Name: KeyGallery, Env: "BELLU_TUI_GALLERY", Kind: KindBool, Default: false,
		Doc: "List the Component gallery in the Command_Palette.",
	})
}
