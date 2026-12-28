#!/bin/sh
# Shared by the two download builds. The Linux box also uses copy_fonts.
fail() { printf 'pack: %s\n' "$*" >&2; exit 1; }

# pack_inputs SCRIPT VERSION [KEY ADDRESS], from the repository root.
pack_inputs() {
	script=$1
	shift
	version=${1-}
	printf '%s' "$version" | grep -qxE '(0|[1-9][0-9]{0,3})(\.(0|[1-9][0-9]{0,3})){1,2}' || fail "usage: sh $script 0.1 [KEY ADDRESS]"
	key=${2-} from=${3-}
	if [ -n "$key$from" ]; then
		printf '%s' "$key" | grep -qxE '[A-Za-z0-9+/]{43}=' || fail "that is no public key."
		printf '%s' "$from" | grep -qxE '(https://[A-Za-z0-9.-]+|http://127\.0\.0\.1:[0-9]+)/([A-Za-z0-9._~/-]*/)?' || fail "the address has to begin with https:// and end with a slash."
	fi
	[ -z "$(git status --porcelain)" ] || fail "there are changes that aren't committed."
	PATH=$PATH:/usr/lib/go-1.26/bin
}

# get FILE SHA256 ADDRESS [HEADER]
get() {
	if [ ! -f "$work/get/$1" ] || ! printf '%s  %s\n' "$2" "$work/get/$1" | sha256sum -c --status; then
		curl -fsSL --proto '=https' ${4:+-H "$4"} -o "$work/get/$1.part" "$3"
		printf '%s  %s\n' "$2" "$work/get/$1.part" | sha256sum -c --status || fail "$1 isn't what it should be."
		mv "$work/get/$1.part" "$work/get/$1"
	fi
}

get_common() {
	ffmpeg=8.0.3
	get "ffmpeg-$ffmpeg.tar.xz" 6136812ea6d4e68bdba27e33c2a94382711cdf4f8602ffef056ff792bd6f9818 "https://ffmpeg.org/releases/ffmpeg-$ffmpeg.tar.xz"
	get plex-6.1.1.zip ba04ca9b46686a2ebb305576a77897b61c88ba0c85237ab4a1e0581d01be9cd4 https://github.com/IBM/plex/releases/download/v6.1.1/TrueType.zip
	get plex-licence.txt 7e6b2818edbd8f6a01ae80641cc8f16a51080d08fb4e532be3a0b6f74adb07da https://raw.githubusercontent.com/IBM/plex/v6.1.1/LICENSE.txt
}

# copy_fonts GET INTER-DIRECTORY DESTINATION [LIST-OF-DEBIAN-FILES]
copy_fonts() {
	for font in Serif/IBMPlexSerif-Regular Serif/IBMPlexSerif-Medium Serif/IBMPlexSerif-SemiBold Serif/IBMPlexSerif-Italic Sans/IBMPlexSans-Regular; do
		unzip -qjo "$1/plex-6.1.1.zip" "TrueType/IBM-Plex-$font.ttf" -d "$3"
	done
	for font in Regular Medium SemiBold; do
		cp "$2/Inter-$font.otf" "$3/"
		if [ -n "${4-}" ]; then echo "$2/Inter-$font.otf" >>"$4"; fi
	done
}
