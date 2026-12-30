package panels

import (
	"sort"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// TreeRow is one row of the Diff_Viewer file tree. A directory row has File -1.
type TreeRow struct {
	Dir   bool
	Depth int
	Name  string // directory name (a chain "a/b" is one row) or file base name
	Path  string // full path of the file; the directory path for a directory row
	File  int    // index into the file list, -1 for a directory
}

type treeNode struct {
	name  string
	dirs  map[string]*treeNode
	files []int
}

// BuildDiffTree groups the changed files by directory. Directories come before
// files at each level, both in name order, and a chain of directories that
// hold nothing else is one row ("internal/tui"). order lists the file indexes
// in the order the tree shows them; next-file and previous-file follow it.
func BuildDiffTree(files []wire.FileChange) (rows []TreeRow, order []int) {
	root := &treeNode{dirs: map[string]*treeNode{}}
	for i, f := range files {
		parts := strings.Split(strings.Trim(f.Path, "/"), "/")
		n := root
		for _, d := range parts[:len(parts)-1] {
			c := n.dirs[d]
			if c == nil {
				c = &treeNode{name: d, dirs: map[string]*treeNode{}}
				n.dirs[d] = c
			}
			n = c
		}
		n.files = append(n.files, i)
	}
	var walk func(n *treeNode, depth int, prefix string)
	walk = func(n *treeNode, depth int, prefix string) {
		names := make([]string, 0, len(n.dirs))
		for d := range n.dirs {
			names = append(names, d)
		}
		sort.Strings(names)
		for _, d := range names {
			c, name := n.dirs[d], d
			for len(c.files) == 0 && len(c.dirs) == 1 {
				for k, only := range c.dirs {
					name += "/" + k
					c = only
				}
			}
			dirPath := prefix + name
			rows = append(rows, TreeRow{Dir: true, Depth: depth, Name: name, Path: dirPath, File: -1})
			walk(c, depth+1, dirPath+"/")
		}
		fs := append([]int(nil), n.files...)
		sort.SliceStable(fs, func(a, b int) bool { return baseName(files[fs[a]].Path) < baseName(files[fs[b]].Path) })
		for _, i := range fs {
			rows = append(rows, TreeRow{Depth: depth, Name: baseName(files[i].Path), Path: files[i].Path, File: i})
			order = append(order, i)
		}
	}
	walk(root, 0, "")
	return rows, order
}

func baseName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// fileCounts returns the "+a -d" text of a file, "binary" for a binary file.
func fileCounts(f wire.FileChange) (add, del string) {
	if f.Binary {
		return "binary", ""
	}
	return "+" + strconv.Itoa(f.Additions), "-" + strconv.Itoa(f.Deletions)
}
