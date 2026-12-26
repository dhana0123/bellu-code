package prefs

// KeyImagePreview shows up to 3 Half_Block_Previews of the images that a tool
// part holds under its tool row (Requirement 22.29). While it is false the
// tool row stays as it is without previews.
const KeyImagePreview = "tui.image_preview"

func init() {
	RegisterExt(Key{
		Name: KeyImagePreview, Env: "BELLU_TUI_IMAGE_PREVIEW", Kind: KindBool, Default: true,
		Doc: "Show previews of the images that a tool call returns under its tool row.",
	})
}
