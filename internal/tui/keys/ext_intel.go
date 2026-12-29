package keys

// ActIntelConnect connects the Core to Bellu Intel, the hosted security
// knowledge graph. It has no default key and is listed in the Integration
// group of the Command_Palette.
const ActIntelConnect Action = "intel.connect"

func init() {
	RegisterGroup("bellu-intel", []ExtAction{
		{ID: ActIntelConnect, Title: "Connect to Bellu Intel"},
	})
}
