package prefs

// Preference names of the tab and route screen group (Requirements 21.5, 21.11).
const (
	// KeyTabsPosition is the tab layout: horizontal or vertical. The old values
	// top and bottom are read as horizontal and side as vertical.
	KeyTabsPosition = "tui.tabs_position"
	// KeyGallery lists the Component gallery in the Command_Palette.
	KeyGallery = "tui.gallery"
)

// Tab layouts. Top, bottom and side are the values of earlier versions.
const (
	TabsHorizontal = "horizontal"
	TabsVertical   = "vertical"
	TabsTop        = "top"
	TabsBottom     = "bottom"
	TabsSide       = "side"
)

func init() {
	RegisterExt(Key{
		Name: KeyTabsPosition, Env: "BELLU_TUI_TABS_POSITION", Kind: KindString,
		Default: TabsHorizontal, Enum: []string{TabsHorizontal, TabsVertical},
		Aliases: map[string]string{TabsTop: TabsHorizontal, TabsBottom: TabsHorizontal, TabsSide: TabsVertical},
		Doc:     "Tab layout: horizontal or vertical (top and bottom are read as horizontal, side as vertical).",
	})
	RegisterExt(Key{
		Name: KeyGallery, Env: "BELLU_TUI_GALLERY", Kind: KindBool, Default: false,
		Doc: "List the Component gallery in the Command_Palette.",
	})
}
