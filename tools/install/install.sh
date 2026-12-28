#!/bin/sh
# Installs Afloat for this user, or takes the installation back.
#
#   sh tools/install/install.sh        builds it into ~/.local/lib/afloat, with the
#                                      command afloat, an entry in the app menu and an icon
#   sh tools/install/install.sh undo   puts back what stood there before the first install
#
# What stood there is kept in ~/.local/lib/afloat/before. Nothing here touches
# what Afloat has saved. Stopped at any point, it is finished, or taken back,
# by running it again.
set -eu
say() { printf '%s\n' "$*"; }
fail() { say "install: $*" >&2; exit 1; }

case "$#,${1-}" in
0,) mode=install ;;
1,undo) mode=undo ;;
*) fail "usage: sh tools/install/install.sh [undo]" ;;
esac
case "${HOME-}" in /*) ;; *) fail "HOME is not set." ;; esac
case "${XDG_DATA_HOME-}" in /*) data=$XDG_DATA_HOME ;; *) data=$HOME/.local/share ;; esac
case "${XDG_CONFIG_HOME-}" in /*) config=$XDG_CONFIG_HOME ;; *) config=$HOME/.config ;; esac
bin=$HOME/.local/bin
lib=$HOME/.local/lib/afloat
menu=$data/applications/afloat.desktop
login=$config/autostart/afloat.desktop
icon=$data/icons/hicolor/scalable/apps/afloat.svg
before=$lib/before
repo=$(cd "$(dirname "$0")/../.." && pwd -P)

# What a desktop entry can't hold as it is would need escapes there.
case "$HOME$data$config" in *[!A-Za-z0-9/._@+,:-]*) fail "a folder's name has a character this script can't handle. Nothing was changed." ;; esac
if pgrep -u "$(id -u)" -x 'afloat|afloat-window' >/dev/null; then
	fail "Afloat is running. End it (afloat quit) and run this again. Nothing was changed."
fi

there() { [ -e "$1" ] || [ -L "$1" ]; }
# put FILE PLACE: a copy of FILE stands at PLACE, or what was there before does.
put() {
	mkdir -p "$(dirname "$2")"
	cp -pP "$1" "$2.afloat-new"
	mv -fT "$2.afloat-new" "$2"
}
# places does "$@" with each place this script changes and its name in $before.
places() {
	"$@" "$bin/afloat" afloat
	"$@" "$bin/afloat-window" afloat-window
	"$@" "$menu" menu.desktop
	"$@" "$login" login.desktop
	"$@" "$icon" icon.svg
}

if [ "$mode" = undo ]; then
	if [ ! -d "$before" ]; then # at most what a stopped install left
		if [ -d "$lib" ]; then rm -rf "$lib/before.part" "$lib/gone" "$lib"/new.* && rmdir "$lib"; fi
		fail "nothing is installed that could be taken back."
	fi
	back() {
		rm -f "$1.afloat-new"
		if there "$before/$2"; then put "$before/$2" "$1"; else rm -f "$1"; fi
	}
	places back
	# Only now, so that an undo that was stopped can go on.
	rm -rf "$lib"/version-* "$lib"/new.* "$lib/now" "$lib/now.new" "$lib/before.part"
	mv -T "$before" "$lib/gone"
	rm -r "$lib"
	say "Taken back. What Afloat has saved is still there."
	exit 0
fi

# --- built apart, then put in place as a whole ---
mkdir -p "$lib"
new=$(mktemp -d "$lib/new.XXXXXX")
trap 'rm -rf "$new"' EXIT
if [ -n "${AFLOAT_BUILT-}" ]; then
	cp "$AFLOAT_BUILT/afloat" "$AFLOAT_BUILT/afloat-window" "$new/"
else
	PATH=$PATH:/usr/lib/go-1.26/bin
	for tool in go cmake ninja c++; do command -v $tool >/dev/null || fail "$tool is needed to build it. Nothing was changed."; done
	# Which it is, for "afloat version"; unknown where there is no Git.
	commit=$(git -C "$repo" describe --always --dirty --exclude='*' 2>/dev/null || :)
	(cd "$repo" && go build -trimpath -ldflags "-X afloat/internal/version.Commit=$commit" -o "$new/afloat" ./cmd/afloat &&
		cmake -S window -B "$new/build" -G Ninja -DCMAKE_BUILD_TYPE=Release -DAFLOAT_VERSION="built from source${commit:+, $commit}" >/dev/null &&
		cmake --build "$new/build" --target afloat-window -j 4 >/dev/null) || fail "it could not be built. Nothing was changed."
	mv "$new/build/afloat-window" "$new/afloat-window"
	rm -r "$new/build"
fi
chmod 755 "$new" "$new/afloat" "$new/afloat-window"
# The download's own ffmpeg and ffprobe, where tools/pack has made them: they start in 2 ms, those of most systems in 50.
# Without them Afloat uses the computer's.
if [ -n "${AFLOAT_BUILT-}" ]; then
	set -- "$AFLOAT_BUILT/parts"
else
	main=$(git -C "$repo" rev-parse --path-format=absolute --git-common-dir 2>/dev/null || :) # of a worktree, too
	set -- "$repo"/tmp/pack/out/ffmpeg-* "${main%/.git}"/tmp/pack/out/ffmpeg-*
fi
for made; do
	if "$made/ffmpeg" -version >/dev/null 2>&1 && "$made/ffprobe" -version >/dev/null 2>&1; then
		mkdir "$new/parts"
		for part in ffmpeg ffprobe; do
			strip -o "$new/parts/$part" "$made/$part" 2>/dev/null || cp "$made/$part" "$new/parts/$part"
			chmod 755 "$new/parts/$part"
		done
		break
	fi
done

if [ ! -d "$before" ]; then
	rm -rf "$before.part"
	mkdir "$before.part"
	keep() { if there "$1"; then cp -pP "$1" "$before.part/$2"; fi; }
	places keep
	mv -T "$before.part" "$before"
fi

printf '%s\n' '[Desktop Entry]' 'Type=Application' 'Name=Afloat' 'Comment=Music from SoundCloud, YouTube and your own files' \
	"Exec=$bin/afloat window" 'Icon=afloat' 'StartupWMClass=afloat' 'Terminal=false' 'Categories=AudioVideo;Audio;Player;' >"$new/menu.desktop"
put "$repo/tools/install/afloat.svg" "$icon"

was=$(readlink "$lib/now" || :)
name=version-${new##*.}
mv -T "$new" "$lib/$name"
trap - EXIT
ln -sfn "$name" "$lib/now.new" # one that a stopped run left is replaced, not followed
mv -fT "$lib/now.new" "$lib/now"
ln -sf "$lib/now/afloat" "$bin/afloat.afloat-new" 2>/dev/null || { mkdir -p "$bin"; ln -sf "$lib/now/afloat" "$bin/afloat.afloat-new"; }
mv -fT "$bin/afloat.afloat-new" "$bin/afloat"
rm -f "$bin/afloat-window"
put "$lib/now/menu.desktop" "$menu"
# Start at login is the listener's choice: whoever had it goes on having it.
if [ -f "$login" ]; then
	if grep -q '^Hidden=true' "$login"; then rm -f "$login"; else put "$menu" "$login"; fi
fi
# The version before this one stays, older ones and what was left half done go.
for d in "$lib"/version-* "$lib"/new.* "$lib/gone"; do
	[ -d "$d" ] || continue
	case ${d##*/} in "$name" | "$was") ;; *) rm -r "$d" ;; esac
done
tidy() { rm -f "$1.afloat-new"; }
places tidy
say "Installed. Afloat is in the app menu."
if [ -f "$login" ]; then say "It starts at login."; fi
say "sh tools/install/install.sh undo takes it back."
