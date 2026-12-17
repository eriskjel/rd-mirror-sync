## rd-mirror-sync v1.1.1

### Fixes

- **Resume unfinished file selection:** If a magnet was added to a destination but selecting its files failed, or the run timed out in between, the torrent stayed in `waiting_files_selection` and later runs skipped it because its hash was already there. Each run now finishes file selection for those torrents. Torrents that are not in the source library are left alone, and `dry_run` only logs.

### Other

- Sync log line and `/healthz` stats now include a `resumed` count.

No config changes needed.
