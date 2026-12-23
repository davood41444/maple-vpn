#!/usr/bin/env bash
# Puts the source code and the release that release.sh made on GitHub. The apps find the new version there.
# Uses the GitHub sign-in that git already has on this computer.
set -e
here="$(cd "$(dirname "$0")" && pwd)"
root="${MAPLE_BUILD:?see README.md}"
prop() { sed -n "s/^$1=//p" "$here/version.properties" | tr -d '\r'; }
v="$(prop version)"
repo="$(prop source)"
out="$root/release/$v"
export GIT_TERMINAL_PROMPT=0
[ -s "$out/update.json" ] || { echo "run release.sh first"; exit 1; }
git -C "$here" ls-files --error-unmatch signing >/dev/null 2>&1 && { echo "signing/ must never be in the repository"; exit 1; }
[ -z "$(git -C "$here" status --porcelain)" ] || { echo "commit the changes first"; exit 1; }

git -C "$here" push "$repo.git" main

files="$root/release/push"
rm -rf "$files" && mkdir -p "$files/.github/workflows"
cp "$out"/MapleVPN-* "$out/update.json" "$files/"
cp "$here/publish/release.yml" "$files/.github/workflows/"
echo "$v" > "$files/VERSION"
python - "$here/notes.json" > "$files/NOTES.md" <<'PY'
import json, sys
n = json.load(open(sys.argv[1], encoding="utf-8"))
sys.stdout.reconfigure(encoding="utf-8")
print(n["en"] + "\n\n<div dir=\"rtl\">\n\n" + n["fa"] + "\n\n</div>\n\nAndroid: `MapleVPN-<version>.apk` · Windows: `MapleVPN-<version>.exe`")
PY
name="$(git -C "$here" config user.name)" mail="$(git -C "$here" config user.email)"
cd "$files"
git init -q -b release-files
git config core.autocrlf false
git add -A
git -c user.name="$name" -c user.email="$mail" commit -q -m "Files of version $v"
git push --force "$repo.git" release-files
cd "$here" && rm -rf "$files"

echo "waiting for the release"
for i in $(seq 40); do
  if curl -sL "$repo/releases/latest/download/update.json" | cmp -s - "$out/update.json"; then echo "published: $repo/releases/tag/v$v"; exit 0; fi
  sleep 5
done
echo "not there yet, look at $repo/actions"; exit 1
