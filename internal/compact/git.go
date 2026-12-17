package compact

import (
	"fmt"
	"path"
	"strings"
)

// CompactGitDiff omits dependency lockfiles and generated bundles from unified git diffs
// while preserving all source-code hunks intact.
func CompactGitDiff(input []byte) []byte {
	text := string(input)
	if !strings.Contains(text, "diff --git ") {
		return input
	}

	var out strings.Builder
	out.Grow(len(text) / 2)

	chunkStart := 0
	currentPath := ""
	offset := 0

	for offset < len(text) {
		nl := strings.IndexByte(text[offset:], '\n')
		lineEnd := len(text)
		if nl >= 0 {
			lineEnd = offset + nl + 1
		}
		line := text[offset:lineEnd]
		if strings.HasPrefix(line, "diff --git ") {
			if offset > chunkStart {
				flushDiffChunk(&out, text[chunkStart:offset], currentPath)
			}
			chunkStart = offset
			currentPath = parseDiffPath(line[len("diff --git "):])
		}
		offset = lineEnd
	}
	if offset > chunkStart {
		flushDiffChunk(&out, text[chunkStart:offset], currentPath)
	}
	return []byte(out.String())
}

func flushDiffChunk(out *strings.Builder, chunk, filePath string) {
	if chunk == "" {
		return
	}
	if filePath != "" {
		if isLockfile(filePath) {
			fmt.Fprintf(out, "[cone: omitted lockfile diff %s (%d lines)]\n", filePath, countLines(chunk))
			return
		}
		if isGeneratedFile(filePath) {
			fmt.Fprintf(out, "[cone: omitted generated diff %s (%d lines)]\n", filePath, countLines(chunk))
			return
		}
	}
	out.WriteString(chunk)
}

func parseDiffPath(rest string) string {
	fields := strings.Fields(rest)
	if len(fields) < 2 {
		return ""
	}
	return strings.TrimPrefix(fields[1], "b/")
}

func countLines(s string) int {
	n := strings.Count(s, "\n")
	if len(s) > 0 && s[len(s)-1] != '\n' {
		n++
	}
	return n
}

func isLockfile(p string) bool {
	switch path.Base(p) {
	case "Cargo.lock", "package-lock.json", "yarn.lock", "pnpm-lock.yaml",
		"poetry.lock", "uv.lock", "composer.lock", "Gemfile.lock", "go.sum",
		"bun.lockb", "bun.lock", "flake.lock", "deno.lock", "Podfile.lock",
		"Package.resolved", "gradle.lockfile", "mix.lock", "packages.lock.json":
		return true
	}
	return false
}

func isGeneratedFile(p string) bool {
	for _, suf := range []string{
		".min.js", ".min.css", ".js.map", ".css.map", ".d.ts.map",
		".snap", ".pb.go", ".pb.rs", "_pb2.py", ".generated.ts",
		".g.dart", ".freezed.dart",
	} {
		if strings.HasSuffix(p, suf) {
			return true
		}
	}
	return false
}

// CompactGitStatus strips verbose `(use "git ...")` instructional boilerplate from `git status`
// while keeping branch status and every changed/untracked path intact.
func CompactGitStatus(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(text, "\n")
	var out strings.Builder
	out.Grow(len(text))

	for _, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, `(use "git `) ||
			strings.HasPrefix(t, `no changes added to commit (use`) ||
			strings.HasPrefix(t, `nothing added to commit but untracked files present`) {
			continue
		}
		if t == "" {
			continue
		}
		out.WriteString(strings.TrimRight(line, " \t"))
		out.WriteByte('\n')
	}
	return []byte(out.String())
}

// CompactGitLog compacts verbose multi-line `git log` stanzas into `<hash7>\t<date>\t<author>\t<subject>`.
func CompactGitLog(input []byte) []byte {
	text := StripANSI(string(input))
	if !strings.Contains(text, "commit ") || !strings.Contains(text, "\nAuthor:") {
		return input
	}

	var out strings.Builder
	out.Grow(len(text) / 3)

	var hash, author, date, subject string
	flush := func() {
		if hash == "" {
			return
		}
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n", hash, date, author, subject)
		hash, author, date, subject = "", "", "", ""
	}

	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "commit ") {
			flush()
			h := strings.Fields(line[len("commit "):])
			if len(h) > 0 {
				hash = h[0]
				if len(hash) > 7 {
					hash = hash[:7]
				}
			}
			continue
		}
		if strings.HasPrefix(line, "Author:") {
			a := strings.TrimSpace(line[len("Author:"):])
			if lt := strings.IndexByte(a, '<'); lt > 0 {
				a = strings.TrimSpace(a[:lt])
			}
			author = a
			continue
		}
		if strings.HasPrefix(line, "Date:") {
			d := strings.TrimSpace(line[len("Date:"):])
			if len(d) >= 10 && d[4] == '-' && d[7] == '-' {
				date = d[:10]
			} else {
				date = d
			}
			continue
		}
		if strings.HasPrefix(line, "    ") && subject == "" {
			subject = strings.TrimSpace(line)
		}
	}
	flush()
	if out.Len() == 0 {
		return input
	}
	return []byte(out.String())
}
