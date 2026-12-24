package shell

import (
	"os"
	"testing"
)

func openTemp(t *testing.T) (*os.File, error) {
	return os.CreateTemp(t.TempDir(), "out")
}
