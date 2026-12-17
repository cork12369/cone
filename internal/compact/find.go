package compact

import (
	"path"
	"strings"
)

// CompactFind groups `find` output paths by parent directory so long directory prefixes
// aren't repeated on every line (`dir/\n  file1\n  file2`).
func CompactFind(input []byte) []byte {
	text := strings.TrimSpace(string(input))
	if text == "" {
		return input
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 4 {
		return input
	}

	type dirGroup struct {
		dir   string
		files []string
	}
	groupIdx := map[string]int{}
	var groups []dirGroup

	for _, raw := range lines {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		// Keep bare directory markers cleanly
		d := path.Dir(p)
		base := path.Base(p)
		if p == "." || p == "/" {
			continue
		}
		idx, ok := groupIdx[d]
		if !ok {
			idx = len(groups)
			groupIdx[d] = idx
			groups = append(groups, dirGroup{dir: d})
		}
		groups[idx].files = append(groups[idx].files, base)
	}

	// Only rewrite when grouping actually eliminates prefix repetition
	var out strings.Builder
	out.Grow(len(input))
	for _, g := range groups {
		if len(g.files) == 1 {
			if g.dir == "." {
				out.WriteString(g.files[0])
			} else {
				out.WriteString(g.dir)
				out.WriteByte('/')
				out.WriteString(g.files[0])
			}
			out.WriteByte('\n')
			continue
		}
		out.WriteString(g.dir)
		out.WriteString("/\n")
		for _, f := range g.files {
			out.WriteString("  ")
			out.WriteString(f)
			out.WriteByte('\n')
		}
	}
	res := []byte(out.String())
	if len(res) >= len(input) {
		return input
	}
	return res
}
