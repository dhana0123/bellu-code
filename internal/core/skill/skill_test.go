package skill

import "testing"

func TestParseAcceptsNonStringScalars(t *testing.T) {
	name, desc, body, err := Parse([]byte("---\nname: v2\ndescription: 0\n---\nbody\n"))
	if err != nil || name != "v2" || desc != "0" || body != "body\n" {
		t.Fatalf("got %q %q %q %v", name, desc, body, err)
	}
	if _, _, _, err := Parse([]byte("---\nname: x\ndescription: [a]\n---\n")); err == nil {
		t.Fatal("a list is not a description")
	}
}
