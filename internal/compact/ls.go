package compact

import (
	"fmt"
	"strings"
)

type lsEntry struct {
	perms string
	owner string
	group string
	size  string
	date  string
	name  string
}

// CompactLs compacts `ls -l` / `ls -la` / `ls -lh` listings by hoisting the dominant
// owner:group into a single header, dropping link-count noise, and emitting BPE-friendly TSV.
// Non-long `ls` outputs pass through untouched.
func CompactLs(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")

	type rawOrParsed struct {
		raw   string
		entry *lsEntry
	}
	parsed := make([]rawOrParsed, 0, len(lines))
	ownerCounts := map[string]int{}
	longCount := 0

	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "total ") {
			continue
		}
		if e, ok := parseLsLongLine(line); ok {
			// Drop `.` and `..` directory entries in `ls -la`
			if e.name == "." || e.name == ".." {
				continue
			}
			parsed = append(parsed, rawOrParsed{entry: &e})
			ownerCounts[e.owner+":"+e.group]++
			longCount++
		} else {
			parsed = append(parsed, rawOrParsed{raw: t})
		}
	}

	if longCount == 0 {
		return input
	}

	// Find dominant owner:group (hoist when shared by >= 2 entries)
	dominant := ""
	dominantN := 0
	for og, n := range ownerCounts {
		if n > dominantN {
			dominant = og
			dominantN = n
		}
	}

	var out strings.Builder
	out.Grow(len(input) / 2)
	if dominantN >= 2 {
		fmt.Fprintf(&out, "# owner=%s\n", dominant)
	}
	for _, item := range parsed {
		if item.entry == nil {
			out.WriteString(item.raw)
			out.WriteByte('\n')
			continue
		}
		e := item.entry
		og := e.owner + ":" + e.group
		if dominantN >= 2 && og == dominant {
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n", e.perms, e.size, e.date, e.name)
		} else {
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\n", e.perms, og, e.size, e.date, e.name)
		}
	}
	return []byte(out.String())
}

// parseLsLongLine parses GNU/BSD `ls -l` lines:
// `-rw-r--r-- 1 user group 4096 Dec 17 14:22 file.txt`
// or `--time-style=long-iso`: `-rw-r--r-- 1 user group 4096 2026-12-17 14:22 file.txt`
func parseLsLongLine(line string) (lsEntry, bool) {
	if len(line) < 12 {
		return lsEntry{}, false
	}
	// First char is file type (-, d, l, c, b, s, p) followed by r/w/x/- permission triplets.
	switch line[0] {
	case '-', 'd', 'l', 'c', 'b', 's', 'p':
	default:
		return lsEntry{}, false
	}
	fields := strings.Fields(line)
	if len(fields) < 8 || len(fields[0]) < 10 {
		return lsEntry{}, false
	}
	perms := fields[0]
	owner := fields[2]
	group := fields[3]
	size := fields[4]

	// Determine whether date is 2 tokens (`2026-12-17 14:22`) or 3 tokens (`Dec 17 14:22`).
	dateTokens := 3
	if len(fields[5]) == 10 && fields[5][4] == '-' && fields[5][7] == '-' {
		dateTokens = 2
	}
	if len(fields) < 5+dateTokens+1 {
		return lsEntry{}, false
	}
	date := strings.Join(fields[5:5+dateTokens], " ")

	// Extract name preserving any spaces/symlinks (`a -> b`) from the original line.
	name := extractTailAfterNFields(line, 5+dateTokens)
	return lsEntry{
		perms: perms,
		owner: owner,
		group: group,
		size:  size,
		date:  date,
		name:  name,
	}, true
}

func extractTailAfterNFields(line string, skip int) string {
	i := 0
	n := len(line)
	for f := 0; f < skip && i < n; f++ {
		for i < n && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		for i < n && line[i] != ' ' && line[i] != '\t' {
			i++
		}
	}
	for i < n && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return line[i:]
}
