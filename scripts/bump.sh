#!/usr/bin/env bash
set -euo pipefail

if [ $# -ne 1 ]; then
  echo "Usage: $0 <version|patch|minor|major>" >&2
  exit 1
fi

cur="$(jq -r .version mygo.json)"
IFS='.' read -r maj min pat <<< "$cur"

case "$1" in
  patch) next="$maj.$min.$((pat + 1))" ;;
  minor) next="$maj.$((min + 1)).0" ;;
  major) next="$((maj + 1)).0.0" ;;
  *) next="${1#v}" ;;
esac

tmp="$(mktemp)"
jq --arg v "$next" '.version = $v' mygo.json > "$tmp" && mv "$tmp" mygo.json

python3 - "$next" <<'PY'
import pathlib, re, sys
v = sys.argv[1]
p = pathlib.Path("internal/updater/updater.go")
s = p.read_text(encoding="utf-8")
s2 = re.sub(r'const CurrentVersion = "v[^"]+"', f'const CurrentVersion = "v{v}"', s, count=1)
p.write_text(s2, encoding="utf-8")

cl = pathlib.Path("CHANGELOG.md")
c = cl.read_text(encoding="utf-8")
c2 = c.replace("## Unreleased", f"## Unreleased\n\n## {v}", 1)
cl.write_text(c2, encoding="utf-8")
PY

git add mygo.json internal/updater/updater.go CHANGELOG.md
git commit -m "chore: release v$next"
git tag -a "v$next" -m "GoWrite v$next"
echo "Created commit and tag v$next. Push with:"
echo "  git push origin main && git push origin v$next"
