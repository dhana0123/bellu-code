package composer

import "strings"

// MaxDirRows is the most directory rows an `@` completion adds (Requirement 22.75).
const MaxDirRows = 5

// DirKind is the Item kind of a directory row.
const DirKind = "dir"

// DirRows derives directory rows from the file paths of the Core result. Each
// row is an ancestor directory of at least one path, ends with "/", has a last
// segment that contains query as a case-insensitive subsequence, and appears
// once. Rows come in the order of the paths, outer directory first, at most
// MaxDirRows.
func DirRows(paths []string, query string) []string {
	q := strings.ToLower(query)
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		p = strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
		for i := 0; i < len(p); i++ {
			if p[i] != '/' || i == 0 {
				continue
			}
			dir := p[:i+1]
			if seen[dir] || strings.HasSuffix(dir, "//") {
				continue
			}
			seg := dir[strings.LastIndex(dir[:i], "/")+1 : i]
			if seg == "" || !isSubsequence(q, strings.ToLower(seg)) {
				continue
			}
			seen[dir] = true
			out = append(out, dir)
			if len(out) == MaxDirRows {
				return out
			}
		}
	}
	return out
}

func isSubsequence(q, s string) bool {
	qr := []rune(q)
	k := 0
	for _, r := range s {
		if k < len(qr) && r == qr[k] {
			k++
		}
	}
	return k == len(qr)
}
