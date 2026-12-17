package compact

import (
	"fmt"
	"strings"
)

// CompactPs compacts `ps aux` output by dropping `[kernel]` threads (`[kworker/...]`,
// `[ksoftirqd/...]`, `[rcu_...]`), stripping VSZ/TTY/TIME noise, and emitting clean TSV.
func CompactPs(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "USER") || !strings.Contains(lines[0], "COMMAND") {
		return input
	}

	var out strings.Builder
	out.Grow(len(input) / 2)
	out.WriteString("USER\tPID\t%CPU\t%MEM\tSTAT\tCMD\n")

	omittedKernel := 0
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 11 {
			continue
		}
		cmd := extractTailAfterNFields(line, 10)
		if strings.HasPrefix(cmd, "[") && strings.HasSuffix(cmd, "]") {
			omittedKernel++
			continue
		}
		// USER PID %CPU %MEM VSZ RSS TTY STAT START TIME COMMAND
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\t%s\n",
			fields[0], fields[1], fields[2], fields[3], fields[7], cmd)
	}
	if omittedKernel > 0 {
		fmt.Fprintf(&out, "# omitted %d kernel threads\n", omittedKernel)
	}
	return []byte(out.String())
}

// CompactSs compacts `ss -tulpn` / `ss -lntp` tables into clean TSV and simplifies
// verbose `users:(("sshd",pid=1024,fd=3))` strings into `sshd(1024)`.
func CompactSs(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) < 2 || (!strings.HasPrefix(lines[0], "Netid") && !strings.HasPrefix(lines[0], "State")) {
		return input
	}

	hasNetid := strings.HasPrefix(lines[0], "Netid")
	var out strings.Builder
	out.Grow(len(input) / 2)
	if hasNetid {
		out.WriteString("NETID\tSTATE\tLOCAL\tPEER\tPROC\n")
	} else {
		out.WriteString("STATE\tLOCAL\tPEER\tPROC\n")
	}

	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if hasNetid {
			// Netid State Recv-Q Send-Q Local Peer [Process]
			if len(fields) < 6 {
				continue
			}
			proc := ""
			if len(fields) >= 7 {
				proc = simplifySsUsers(strings.Join(fields[6:], " "))
			}
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\n",
				fields[0], fields[1], fields[4], fields[5], proc)
		} else {
			if len(fields) < 5 {
				continue
			}
			proc := ""
			if len(fields) >= 6 {
				proc = simplifySsUsers(strings.Join(fields[5:], " "))
			}
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n",
				fields[0], fields[3], fields[4], proc)
		}
	}
	return []byte(out.String())
}

// simplifySsUsers turns `users:(("sshd",pid=1024,fd=3),("sshd",pid=1025,fd=4))` into `sshd(1024),sshd(1025)`.
func simplifySsUsers(raw string) string {
	if !strings.Contains(raw, `users:((`) {
		return raw
	}
	var procs []string
	rest := raw
	for {
		q1 := strings.IndexByte(rest, '"')
		if q1 < 0 {
			break
		}
		rest = rest[q1+1:]
		q2 := strings.IndexByte(rest, '"')
		if q2 < 0 {
			break
		}
		name := rest[:q2]
		rest = rest[q2+1:]
		pid := ""
		if pIdx := strings.Index(rest, "pid="); pIdx >= 0 && pIdx < 16 {
			sub := rest[pIdx+4:]
			end := 0
			for end < len(sub) && sub[end] >= '0' && sub[end] <= '9' {
				end++
			}
			pid = sub[:end]
		}
		if pid != "" {
			procs = append(procs, name+"("+pid+")")
		} else {
			procs = append(procs, name)
		}
	}
	if len(procs) == 0 {
		return raw
	}
	return strings.Join(procs, ",")
}
