package compact

import (
	"fmt"
	"strings"
)

// CompactJournalctl hoists repeated `Dec 17 14:22:01 host unit[pid]: ` prefixes into
// `=== host / unit ===` headers, strips ANSI, and collapses consecutive duplicates into `(xN)`.
func CompactJournalctl(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")

	var out strings.Builder
	out.Grow(len(input) * 2 / 3)

	curScope := ""
	prevLine := ""
	hasPrev := false
	repeatCount := 0

	flushPrev := func() {
		if !hasPrev {
			return
		}
		out.WriteString(prevLine)
		if repeatCount > 0 {
			fmt.Fprintf(&out, " (x%d)", repeatCount+1)
		}
		out.WriteByte('\n')
		hasPrev = false
		repeatCount = 0
	}

	for _, raw := range lines {
		line := strings.TrimRight(ResolveCR(raw), " \t")
		if strings.HasPrefix(line, "-- Journal begins") || strings.HasPrefix(line, "-- Boot ") || strings.HasPrefix(line, "-- No entries --") {
			flushPrev()
			out.WriteString(line)
			out.WriteByte('\n')
			continue
		}

		scope, tsShort, msg, ok := parseJournalLine(line)
		if ok {
			if scope != curScope {
				flushPrev()
				fmt.Fprintf(&out, "\n=== %s ===\n", scope)
				curScope = scope
			}
			// Compare messages without timestamp so identical healthcheck/keepalive spam collapses!
			if hasPrev && prevLine == msg && msg != "" {
				repeatCount++
				continue
			}
			flushPrev()
			if tsShort != "" && !strings.HasPrefix(msg, tsShort) {
				// Keep deduplicatable body as prevLine; emit message cleanly
				prevLine = msg
			} else {
				prevLine = msg
			}
			hasPrev = true
			continue
		}

		if hasPrev && prevLine == line && line != "" {
			repeatCount++
			continue
		}
		flushPrev()
		prevLine = line
		hasPrev = true
	}
	flushPrev()
	return []byte(strings.TrimLeft(out.String(), "\n"))
}

// parseJournalLine matches classic syslog/journald short format:
// `Dec 17 14:22:01 myhost nginx[1234]: message`
// or ISO format: `2026-12-17T14:22:01+0000 myhost nginx[1234]: message`
func parseJournalLine(line string) (scope, ts, msg string, ok bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 {
		return "", "", "", false
	}

	var host, unitTok string
	var msgIdx int
	if len(fields[0]) == 3 && len(fields[2]) == 8 && fields[2][2] == ':' && fields[2][5] == ':' {
		// `Dec 17 14:22:01 host unit[pid]: ...`
		ts = fields[2]
		host = fields[3]
		unitTok = fields[4]
		msgIdx = 5
	} else if len(fields[0]) >= 19 && fields[0][4] == '-' && fields[0][10] == 'T' {
		// ISO journald format
		ts = fields[0][11:19]
		host = fields[1]
		unitTok = fields[2]
		msgIdx = 3
	} else {
		return "", "", "", false
	}

	if !strings.HasSuffix(unitTok, ":") {
		return "", "", "", false
	}
	unit := strings.TrimSuffix(unitTok, ":")
	if br := strings.IndexByte(unit, '['); br > 0 {
		unit = unit[:br]
	}
	msg = extractTailAfterNFields(line, msgIdx)
	return host + " / " + unit, ts, msg, true
}

// CompactSystemctl compacts `systemctl status` (strips box-drawing noise & vendor preset filler)
// and `systemctl list-units` (drops redundant `loaded` column, outputs TSV).
func CompactSystemctl(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 0 {
		return input
	}

	// Detect `systemctl list-units` table
	if strings.Contains(lines[0], "UNIT") && strings.Contains(lines[0], "ACTIVE") {
		return compactSystemctlListUnits(lines)
	}

	// Otherwise compact `systemctl status`
	var out strings.Builder
	out.Grow(len(input))
	for _, raw := range lines {
		line := strings.TrimRight(raw, " \t")
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		// Strip leading status bullet (`●`, `○`, `×`) and tree-drawing glyphs (`├─`, `└─`, `│`)
		clean := strings.TrimLeft(t, "●○×* ")
		if strings.HasPrefix(clean, "Docs:") {
			continue
		}
		// Trim verbose `; vendor preset: enabled)` suffix from `Loaded:` line
		if strings.HasPrefix(clean, "Loaded:") {
			if semi := strings.Index(clean, "; preset:"); semi > 0 {
				clean = clean[:semi] + ")"
			} else if semi := strings.Index(clean, "; vendor preset:"); semi > 0 {
				clean = clean[:semi] + ")"
			}
		}
		// Strip journal timestamp/host prefix from trailing status logs
		if _, _, msg, ok := parseJournalLine(clean); ok {
			out.WriteString("  ")
			out.WriteString(msg)
			out.WriteByte('\n')
			continue
		}
		out.WriteString(clean)
		out.WriteByte('\n')
	}
	return []byte(out.String())
}

func compactSystemctlListUnits(lines []string) []byte {
	var out strings.Builder
	out.WriteString("UNIT\tACTIVE\tSUB\tDESCRIPTION\n")
	for _, raw := range lines[1:] {
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "Legend:") || strings.HasPrefix(t, "To show all") ||
			strings.HasPrefix(t, "LOAD ") || strings.HasPrefix(t, "ACTIVE ") || strings.HasPrefix(t, "SUB ") {
			break
		}
		if strings.Contains(t, "loaded units listed") {
			out.WriteString("# ")
			out.WriteString(t)
			out.WriteByte('\n')
			break
		}
		t = strings.TrimLeft(t, "●○× ")
		fields := strings.Fields(t)
		if len(fields) < 4 {
			continue
		}
		unit := fields[0]
		active := fields[2]
		sub := fields[3]
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n", unit, active, sub, desc)
	}
	return []byte(out.String())
}

// CompactLogs provides generic CI/container log compaction: CR resolution, ANSI strip,
// RFC3339 timestamp removal, `##[group]`/`##[debug]` skip, and `(xN)` duplicate collapse.
func CompactLogs(input []byte) []byte {
	text := string(input)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")

	var out strings.Builder
	out.Grow(len(input) * 3 / 4)

	prev := ""
	hasPrev := false
	rep := 0

	flush := func() {
		if !hasPrev {
			return
		}
		out.WriteString(prev)
		if rep > 0 {
			fmt.Fprintf(&out, " (x%d)", rep+1)
		}
		out.WriteByte('\n')
		hasPrev = false
		rep = 0
	}

	for _, raw := range lines {
		line := StripANSI(ResolveCR(raw))
		line = strings.TrimPrefix(line, "\ufeff")
		line = StripRFC3339Prefix(line)
		line = strings.TrimRight(line, " \t")

		if strings.HasPrefix(line, "##[group]") || line == "##[endgroup]" || strings.HasPrefix(line, "##[debug]") {
			continue
		}
		if hasPrev && prev == line && line != "" {
			rep++
			continue
		}
		flush()
		prev = line
		hasPrev = true
	}
	flush()
	return []byte(out.String())
}
