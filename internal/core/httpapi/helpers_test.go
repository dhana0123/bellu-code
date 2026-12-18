package httpapi

import "github.com/dhana0123/bellu-code/internal/core/tool"

func toolArtifact(title string, files map[string]string) tool.ArtifactInput {
	return tool.ArtifactInput{Title: title, Files: files}
}
