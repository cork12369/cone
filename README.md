# cone

Fast, single-binary CLI output compactor for AI agents on Linux servers.

Wide noisy stdout goes in the top; dense BPE-token-efficient signal comes out the tip.

Zero third-party dependencies (pure Go stdlib), static `CGO_ENABLED=0` binary (~3.2 MB), ~3–5 ms local startup, and automatic `0600` raw spill files so no detail is ever lost.

## Why cone?

Existing token compactors mostly target either local Git workflows or GitHub/Kubernetes APIs. Real Linux server administration burns far more tokens on `ls -la`, `find`, `ps aux`, `ss -tulpn`, `journalctl`, `systemctl`, `df -h`, `docker`, and `dig` — plus `git` and `curl`.

`cone` focuses on **lossless structural compaction** tuned for real BPE tokenizers (`o200k_base` / `cl100k_base`), using TSV (`\t`) instead of `" | "` padding, explicit JSON truncation sentinels, and private `.raw` spill recovery.

## Measured Live Server Savings (Ubuntu Linux)

| Command | Raw | `cone` | Saved | What it strips |
|---|---:|---:|---:|---|
| `dig github.com` | 506 B | 44 B | **91.3%** | `;;` DiG/OPT/Query boilerplate; keeps status + records |
| `df -h` | 674 B | 206 B | **69.4%** | `/dev/loop*`, `tmpfs`, `overlay` virtual mounts -> TSV |
| `ss -tulpn` | 13,200 B | 4,530 B | **65.7%** | Padded columns & `users:(("...",pid=...,fd=...))` noise |
| `ps aux` | 86,888 B | 33,007 B | **62.0%** | `[kworker]`/`[rcu]` kernel threads + VSZ/TTY filler |
| `git log -n 20` | 6,170 B | 2,433 B | **60.6%** | Multi-line commit headers -> `hash\tdate\tauthor\tsubject` |
| `find src tests` | 1,641 B | 797 B | **51.4%** | Repeated directory prefixes -> grouped dir blocks |
| `systemctl list-units` | 14,029 B | 6,856 B | **51.1%** | Legend filler + redundant `loaded` column -> TSV |
| `docker ps` | 2,657 B | 1,434 B | **46.0%** | Space padding + duplicate `0.0.0.0:`/`[::]:` port pairs |
| `ls -la ~` | 13,493 B | 7,936 B | **41.2%** | Repeated `owner:group` hoisted once, `.`/`..` & link counts |

## Install

### Remote server one-liner (after tagging a release)

```sh
curl -fsSL https://raw.githubusercontent.com/cork12369/cone/main/install.sh | sh
```

### Build from source (Go 1.22+)

```sh
git clone https://github.com/cork12369/cone.git
cd cone
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ~/.local/bin/cone ./cmd/cone
```

## Usage

```sh
# Wrap any supported Linux or dev command
cone ls -la /etc/nginx
cone ps aux
cone ss -tulpn
cone journalctl -u nginx -n 200 --no-pager
cone docker inspect my-container
cone git diff
cone curl -sL https://api.github.com/repos/cork12369/cone

# Pipe mode (works over SSH without installing on the remote host)
ssh prod "journalctl -u nginx -n 200 --no-pager" | cone pipe --journalctl
ssh prod "ps aux" | cone pipe

# Cumulative savings
cone stats
```

## Safety Guarantees

- **Allowlist routing:** Unknown commands and mutating commands (`git commit`, `docker rm`, etc.) pass straight through untouched.
- **Interactive/streaming bypass:** `-f`/`--follow`, `--help`, file-output flags (`curl -o`), binary/non-UTF-8 output, and `CONE_BYPASS=1` always bypass compaction.
- **Valid JSON stays valid JSON:** Truncated arrays emit an explicit `{"_cone_truncated":true,"shown":K,"total":N}` sentinel instead of silently dropping items; spill pointers go to `stderr`.
- **Private raw recovery:** When raw output >= 4 KB and >= 1 KB is saved (or compacted output > `CONE_MAX_BYTES`, default 32 KB), raw bytes are saved to a `0600` `.raw` file (auto-pruned after 24h) and its path is printed for `grep`/`head`.

## License

MIT
