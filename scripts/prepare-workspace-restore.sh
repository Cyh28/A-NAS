#!/usr/bin/env bash
# Run as the workspace service user, from its data directory. Print only
# the path of a validated candidate; the live database stays open.
set -euo pipefail
if [[ $# != 1 || ! $1 =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
  echo "usage: prepare-workspace-restore.sh YYYY-MM-DD" >&2
  exit 2
fi
umask 077
stage=$(mktemp -d "$PWD/restore-XXXXXXXX")
trap 'rm -f -- "$stage/workspace.db"; rmdir -- "$stage"' EXIT
trap 'exit 1' HUP INT TERM
gzip -dc -- "backups/workspace-$1.db.gz" > "$stage/workspace.db"
python3 - "$stage/workspace.db" <<'PY'
import sqlite3
import sys
from pathlib import Path

db = sqlite3.connect(Path(sys.argv[1]).as_uri() + "?immutable=1&mode=ro", uri=True)
if db.execute("PRAGMA integrity_check").fetchall() != [("ok",)]:
    sys.exit("workspace backup failed SQLite integrity_check")
db.execute("SELECT id, latest_version FROM pages LIMIT 0")
db.execute("SELECT page_id, version FROM versions LIMIT 0")
db.close()
PY
printf '%s\n' "$stage"
trap - EXIT
