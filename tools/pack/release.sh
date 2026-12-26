#!/bin/sh
# Gathers in tmp/release what a version is published as, signed: sh tools/pack/release.sh KEY-FILE 0.1 ADDRESS
# Before it: pack.sh and windows/pack.sh with that version, the key's public half and that address. It needs no network.
set -eu
fail() { printf 'release: %s\n' "$*" >&2; exit 1; }
repo=$(cd "$(dirname "$0")/../.." && pwd -P)
to=$repo/tmp/release new=$repo/tmp/release.new
rm -rf "$to" "$new" # an older one would look like this one if this fails
[ $# = 3 ] || fail "usage: sh tools/pack/release.sh KEY-FILE 0.1 ADDRESS"
case $1 in /*) key=$1 ;; *) key=$PWD/$1 ;; esac # not where a link leads: it can be a file that is only in memory
version=$2 from=$3
cd "$repo"
PATH=$PATH:/usr/lib/go-1.26/bin
mkdir -p "$new"
trap 'rm -rf "$new"' EXIT
of=$(grep '^commit ' tmp/pack/made) && [ "$of" = "$(grep '^commit ' tmp/pack-windows/made)" ] || fail "the two systems weren't packed from the same commit."
for system in linux windows; do
	case $system in
	linux) made=tmp/pack archive=afloat-$version-x86_64.tar.gz one= ;;
	windows) made=tmp/pack-windows archive=afloat-$version-windows-x86_64.tar.gz one=Afloat-$version.exe ;;
	esac
	# All of it is from one call of the packing script, and whole.
	for part in "$archive" $one soundcloud-$system-amd64 youtube-$system-amd64; do
		grep -qxF -e "$(cd "$made" && sha256sum "$part")" "$made/made" || fail "$part isn't as it was packed."
	done
	cp "$made/$archive" "$new/"
	says=$(go run ./tools/sign list "$key" "$new/$archive")
	# What was built for another key or address would never take a newer one.
	tar -xOzf "$new/$archive" "Afloat/.afloat/$version/licences/SOURCES" >"$new/sources"
	grep -qxF -e "Newer versions come from $from, signed with ${says##* }." "$new/sources" || fail "$archive wasn't made with this key and address."
	rm "$new/sources"
	go run ./tools/pack -key "$key" -id soundcloud -name SoundCloud -version "$version" -from "$from" -system $system-amd64 "$made/soundcloud-$system-amd64" "$new"
	go run ./tools/pack -key "$key" -id youtube -name YouTube -version "$version" -from "$from" -system $system-amd64 "$made/youtube-$system-amd64" "$new"
done
# The file for Windows, signed for Windows or not (README.md).
one=Afloat-$version.exe
if [ -f "tmp/pack-windows/signed/$one" ]; then
	go run ./tools/pack/windows signer "tmp/pack-windows/$one" "tmp/pack-windows/signed/$one" || fail "signed/$one can't be used."
	cp "tmp/pack-windows/signed/$one" "$new/"
else
	[ -z "$(ls -A tmp/pack-windows/signed 2>/dev/null)" ] || fail "tmp/pack-windows/signed holds something, but no $one."
	echo "$one isn't signed for Windows, which will say that it doesn't know who made it."
	cp "tmp/pack-windows/$one" "$new/"
fi
go run ./tools/pack/windows carries "$new/$one" "$new/afloat-$version-windows-x86_64.tar.gz" || fail "$one carries another version."
(cd "$new" && sha256sum *.exe *.tar.gz *.afloat >SHA256SUMS)
mv "$new" "$to"
ls -l "$to"
