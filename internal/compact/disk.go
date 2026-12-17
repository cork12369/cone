package compact

import (
	"fmt"
	"strings"
)

// CompactDf filters virtual/loop/tmpfs/overlay noise from `df` output and formats real
// filesystems as compact TSV.
func CompactDf(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "Filesystem") {
		return input
	}

	var out strings.Builder
	out.Grow(len(input) / 2)
	out.WriteString("FS\tSIZE\tUSED\tAVAIL\tUSE%\tMOUNT\n")

	omitted := 0
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		fs := fields[0]
		mount := strings.Join(fields[5:], " ")
		if isVirtualOrLoopFS(fs, mount) {
			omitted++
			continue
		}
		// Handle `df -T` (7 columns: FS Type Size Used Avail Use% Mount)
		if len(fields) >= 7 && strings.HasSuffix(fields[5], "%") {
			mount = strings.Join(fields[6:], " ")
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\t%s\n",
				fs, fields[2], fields[3], fields[4], fields[5], mount)
			continue
		}
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\t%s\n",
			fs, fields[1], fields[2], fields[3], fields[4], mount)
	}
	if omitted > 0 {
		fmt.Fprintf(&out, "# omitted %d loop/tmpfs/virtual mounts\n", omitted)
	}
	return []byte(out.String())
}

func isVirtualOrLoopFS(fs, mount string) bool {
	if strings.HasPrefix(fs, "/dev/loop") {
		return true
	}
	switch fs {
	case "tmpfs", "devtmpfs", "udev", "overlay", "efivarfs", "squashfs", "nsfs", "shm", "none":
		return true
	}
	if strings.HasPrefix(mount, "/snap/") || strings.HasPrefix(mount, "/run/docker/") {
		return true
	}
	return false
}

// CompactDu compacts `du` output by trimming excess whitespace into clean TSV.
func CompactDu(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var out strings.Builder
	out.Grow(len(input))
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if idx := strings.IndexAny(t, " \t"); idx > 0 {
			size := t[:idx]
			p := strings.TrimSpace(t[idx+1:])
			out.WriteString(size)
			out.WriteByte('\t')
			out.WriteString(p)
			out.WriteByte('\n')
		} else {
			out.WriteString(t)
			out.WriteByte('\n')
		}
	}
	return []byte(out.String())
}
