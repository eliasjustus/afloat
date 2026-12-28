#!/bin/sh
# Closes what pack.sh built for Windows into the files of a version: sh tools/pack/windows/close.sh 0.1 [signed]
# With "signed" each program in it is the one from tmp/pack-windows/programs-signed. It can be called again.
set -eu
fail() { printf 'close: %s\n' "$*" >&2; exit 1; }
repo=$(cd "$(dirname "$0")/../../.." && pwd -P)
cd "$repo"
PATH=$PATH:/usr/lib/go-1.26/bin
version=${1-} how=${2-} work=$repo/tmp/pack-windows
[ -n "$version" ] && [ -f "$work/packed-$version" ] && case $how in ''|signed) ;; *) false ;; esac || fail "usage: sh tools/pack/windows/close.sh 0.1 [signed], after pack.sh with that version."
of=$(sed 's/^commit \([0-9a-f]*\).*/\1/' "$work/packed-$version")
archive=afloat-$version-windows-x86_64.tar.gz one=Afloat-$version.exe
rm -rf "$work/closed" "$work/signed" "$work/made" # what was signed is another file now
mkdir "$work/closed"
trap 'rm -rf "$work/closed"' EXIT
cp -a "$work/Afloat" "$work/addons" "$work/closed/"
[ -z "$how" ] || go run ./tools/pack/windows put "$work/programs-signed" "$work/closed/Afloat" "$work/closed/addons" || fail "not all programs are signed."
# An update brings only the version's folder, so the starter lies in there, too (Place.Renew).
cp -a "$work/closed/Afloat/Afloat.exe" "$work/closed/Afloat/.afloat/$version/afloat-starter.exe"
tar -C "$work/closed" --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$(git log -1 --format=%ct "$of")" --mode=a+rX -cf - Afloat | gzip -9n >"$work/$archive"
# The file that installs them has the starter as it was built: its own signature covers all of it.
go run ./tools/pack/windows one "$work/Afloat/Afloat.exe" "$work/$archive" "$work/$one"
addons=
for f in "$work"/closed/addons/*.exe; do
	[ -f "$f" ] || continue
	id=$(basename "$f" .exe)
	mv "$f" "$work/$id"
	addons="$addons $id"
done
(cd "$work" && sha256sum "$one" "$archive" $addons >made.new && echo "commit $of" >>made.new && mv made.new made && cat made && du -h "$one")
