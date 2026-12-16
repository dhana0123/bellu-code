//go:build !belluscan_embed

package sandbox

func embeddedBinary() ([]byte, string, bool) { return nil, "", false }
