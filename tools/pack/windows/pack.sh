#!/bin/sh
# Makes the download for Windows out of the last commit, on Linux: sh tools/pack/windows/pack.sh 0.1 [KEY ADDRESS], as tools/pack/pack.sh.
set -eu
fail() { printf 'pack: %s\n' "$*" >&2; exit 1; }
version=${1-}
printf '%s' "$version" | grep -qxE '(0|[1-9][0-9]{0,3})(\.(0|[1-9][0-9]{0,3})){1,2}' || fail "usage: sh tools/pack/windows/pack.sh 0.1 [KEY ADDRESS]"
key=${2-} from=${3-}
if [ -n "$key$from" ]; then
	printf '%s' "$key" | grep -qxE '[A-Za-z0-9+/]{43}=' || fail "that is no public key."
	printf '%s' "$from" | grep -qxE '(https://[A-Za-z0-9.-]+|http://127\.0\.0\.1:[0-9]+)/([A-Za-z0-9._~/-]*/)?' || fail "the address has to begin with https:// and end with a slash."
fi
repo=$(cd "$(dirname "$0")/../../.." && pwd -P)
cd "$repo"
[ -z "$(git status --porcelain)" ] || fail "there are changes that aren't committed."
PATH=$PATH:/usr/lib/go-1.26/bin
for tool in 7z cmake curl dpkg-deb go make nasm ninja unzip zstd; do command -v $tool >/dev/null || fail "$tool is needed."; done
jobs=6 qtv=6.10.2 ffmpeg=8.0.3
[ "$(qmake6 -query QT_VERSION)" = $qtv ] || fail "Qt $qtv is needed here, too: its tools make parts of the window."
work=$repo/tmp/pack-windows
get=$work/get
mkdir -p "$get"

# get FILE SHA256 ADDRESS
get() {
	if [ ! -f "$get/$1" ] || ! printf '%s  %s\n' "$2" "$get/$1" | sha256sum -c --status; then
		curl -fsSL --proto '=https' -o "$get/$1.part" "$3"
		printf '%s  %s\n' "$2" "$get/$1.part" | sha256sum -c --status || fail "$1 isn't what it should be."
		mv "$get/$1.part" "$get/$1"
	fi
}
# once FOLDER COMMAND...: has the command fill a folder that is made anew when the command is another
once() {
	folder=$work/$1 made=$(printf '%s ' "$@" | sha256sum | cut -c1-16)
	shift
	[ -f "$folder/made-$made" ] && return
	rm -rf "$folder"
	mkdir -p "$folder"
	(cd "$folder" && "$@")
	touch "$folder/made-$made"
}
qt=https://download.qt.io/online/qtsdkrepository/windows_x86/desktop/qt6_6102/qt6_6102/qt.qt6.6102.win64_llvm_mingw
msys=https://mirror.msys2.org/mingw/clang64/mingw-w64-clang-x86_64
get llvm.tar.xz 7f4e94c4c3a22644d55d161c15c3c0cb4aae2373a83af87e460bb8c0af7058be https://github.com/mstorsjo/llvm-mingw/releases/download/20261215/llvm-mingw-20261215-ucrt-ubuntu-22.04-x86_64.tar.xz
get qtbase.7z 1d09f6e9b5cae93e4c34cb371321147e28fb78d0088233f029034b7291a75ee9 "$qt/6.10.2-0-202601261212qtbase-Windows-Windows_11_24H2-Clang-Windows-Windows_11_24H2-X86_64.7z"
get "ffmpeg-$ffmpeg.tar.xz" 6136812ea6d4e68bdba27e33c2a94382711cdf4f8602ffef056ff792bd6f9818 "https://ffmpeg.org/releases/ffmpeg-$ffmpeg.tar.xz"
get plex-6.1.1.zip ba04ca9b46686a2ebb305576a77897b61c88ba0c85237ab4a1e0581d01be9cd4 https://github.com/IBM/plex/releases/download/v6.1.1/TrueType.zip
get plex-licence.txt 7e6b2818edbd8f6a01ae80641cc8f16a51080d08fb4e532be3a0b6f74adb07da https://raw.githubusercontent.com/IBM/plex/v6.1.1/LICENSE.txt
get inter.deb 102037160e9a9d63574751e95d3b928ad57e061baa46afea1a45bba0d26497c2 https://snapshot.debian.org/file/9c9fdb6ad85abe781f6682713d5e536bb8b43f14
packages="angleproject-2.1.r25748.890b5d8f-6 6c2208dff82f19ba16528b2db5b7db7994b65d257a0c02bf9376ee9ecadd7fda
egl-headers-1.5.r284.3ae2b7c-1 b40c07b8010eadd892fbfa51d93de959da9ded6a5c84f81a0e89b89911b1c8b1
gles-headers-3.2.r1065.7fc154c-1 7b3a1b4402ea4c3dd48d79d21272437a9ec3cdb4c123179c5fd59bb1d9b73e16
libc++-runtime-23.1.8-1 4a5930642e2763b04c2d217d2c65fd07cf803ea5e99c4c190a7f73ecc14bc7c1
libunwind-23.1.8-1 8d4c687167cb1d9662b8c8e86e927c832204fe634a5af588645a790065c7970b
zlib-1.4-3 7aa94952f051c8fc18af1d0eb893f29935fba83fc9f1a5dc7714e77ad64dac0d"
angle_from() { echo "$packages" | while read -r name _; do zstd -dc "$get/$name.pkg.tar.zst" | tar -xf - clang64; done; }
echo "$packages" | while read -r name sum; do get "$name.pkg.tar.zst" "$sum" "$msys-$name-any.pkg.tar.zst"; done
once llvm tar -xJf "$get/llvm.tar.xz" --strip-components=1
once qt sh -c '7z x -y "$1" >/dev/null && find . -name "*.pdb" -delete' sh "$get/qtbase.7z"
once angle angle_from "$packages"
export LLVM="$work/llvm" QT="$work/qt" ANGLE="$work/angle/clang64"
export QT_HOST="$(qmake6 -query QT_HOST_PREFIX)" QT_HOST_CMAKE="$(qmake6 -query QT_HOST_LIBS)/cmake"
clang=x86_64-w64-mingw32

rm -rf "$work/source"
mkdir "$work/source"
git archive HEAD | tar -xf - -C "$work/source"
cd "$work/source"

# ffmpeg as in the download for Linux, whose recipe says what is in it.
parts=$(sed -n '/--disable-everything/,/--enable-muxer/p' tools/pack/inside.sh | sed 's/.*\.\/configure//; s/ >configure\.log.*//; s/\\$//' | tr '\n' ' ')
ffmpeg_made() {
	tar -xJf "$get/ffmpeg-$ffmpeg.tar.xz" --strip-components=1
	mkdir z
	cp "$ANGLE/lib/libz.a" z/
	export PATH="$LLVM/bin:$PATH"
	eval "./configure --target-os=mingw64 --arch=x86_64 --enable-cross-compile --cross-prefix=$clang- --cc=$clang-clang --cxx=$clang-clang++ --extra-cflags='-I$ANGLE/include' --extra-ldflags='-static -L$PWD/z' --pkg-config=false $parts" >configure.log 2>&1 || { tail -5 configure.log; exit 1; }
	nice make -s -j$jobs ffmpeg.exe ffprobe.exe >make.log 2>&1 || { tail -20 make.log; exit 1; }
}
once ffmpeg ffmpeg_made "$ffmpeg" "$parts"

top=$work/Afloat in=$work/Afloat/.afloat
to=$in/$version
rm -rf "$top" "$work/signed" # what was signed is of an older one
mkdir -p "$to/platforms" "$to/imageformats" "$to/parts" "$to/fonts" "$to/licences/go" "$to/licences/ffmpeg"
# about NAME WHAT: its icon and what Windows shows of it
about() {
	go run ./tools/pack/windows about "$version" "$2" "$PWD/tools/install/afloat.ico" "$PWD/tools/pack/windows/program.manifest" "$work/$1.rc"
}
about afloat "Afloat's player"
about starter Afloat
about afloat-window Afloat
"$LLVM/bin/$clang-windres" "$work/afloat.rc" cmd/afloat/about_windows_amd64.syso
"$LLVM/bin/$clang-windres" "$work/starter.rc" cmd/starter/about_windows_amd64.syso
flags="-s -w -X afloat/internal/version.Number=$version -X afloat/internal/updates.Key=$key -X afloat/internal/updates.From=$from"
tags= # the add-ons as in tools/pack/inside.sh
if [ -n "$key" ]; then
	tags=download
	for id in soundcloud youtube; do GOOS=windows CGO_ENABLED=0 nice go build -trimpath -buildvcs=false -ldflags "$flags" -o "$work/$id-windows-amd64" "./addons/$id"; done
fi
GOOS=windows CGO_ENABLED=0 nice go build -trimpath -buildvcs=false -tags "$tags" -ldflags "$flags -X main.makers=$key -X main.given=$from" -o "$to/afloat.exe" ./cmd/afloat
GOOS=windows CGO_ENABLED=0 nice go build -trimpath -buildvcs=false -ldflags "$flags -H windowsgui" -o "$top/Afloat.exe" ./cmd/starter
nice cmake -S window -B "$work/window" -G Ninja -DCMAKE_TOOLCHAIN_FILE="$PWD/tools/pack/windows/toolchain.cmake" -DCMAKE_PREFIX_PATH="$QT" -DANGLE="$ANGLE" -DCMAKE_BUILD_TYPE=Release \
	-DAFLOAT_VERSION="$version" -DAFLOAT_RC="$work/afloat-window.rc" >"$work/window.log" 2>&1 || { tail -20 "$work/window.log"; exit 1; }
nice cmake --build "$work/window" --target afloat-window -j $jobs >"$work/window.log" 2>&1 || { tail -20 "$work/window.log"; exit 1; }
strip() { "$LLVM/bin/$clang-strip" -o "$2" "$1"; }
strip "$work/window/afloat-window.exe" "$to/afloat-window.exe"
strip "$work/ffmpeg/ffmpeg.exe" "$to/parts/ffmpeg.exe"
strip "$work/ffmpeg/ffprobe.exe" "$to/parts/ffprobe.exe"
cp "$QT"/bin/Qt6Core.dll "$QT"/bin/Qt6Gui.dll "$QT"/bin/Qt6Network.dll "$to/"
cp "$QT/plugins/platforms/qwindows.dll" "$to/platforms/"
cp "$QT/plugins/imageformats/qjpeg.dll" "$to/imageformats/"
cp "$ANGLE"/bin/libEGL.dll "$ANGLE"/bin/libGLESv2.dll "$ANGLE"/bin/libc++.dll "$ANGLE"/bin/libunwind.dll "$ANGLE"/bin/zlib1.dll "$to/"

# The window's lettering, as in the download for Linux.
for font in Serif/IBMPlexSerif-Regular Serif/IBMPlexSerif-Medium Serif/IBMPlexSerif-SemiBold Serif/IBMPlexSerif-Italic Sans/IBMPlexSans-Regular; do
	unzip -qjo "$get/plex-6.1.1.zip" "TrueType/IBM-Plex-$font.ttf" -d "$to/fonts"
done
once inter dpkg-deb -x "$get/inter.deb" .
for font in Regular Medium SemiBold; do cp "$work/inter/usr/share/fonts/opentype/inter/Inter-$font.otf" "$to/fonts/"; done

# The licences of all of it, and where the sources are.
cp LICENSE NOTICE "$to/licences/"
cp "$get/plex-licence.txt" "$to/licences/ibm-plex"
cp "$work/inter/usr/share/doc/fonts-inter/copyright" "$to/licences/inter"
cp "$work/ffmpeg/COPYING.LGPLv2.1" "$work/ffmpeg/LICENSE.md" "$to/licences/ffmpeg/"
cp /usr/share/common-licenses/LGPL-3 "$to/licences/qt"
cp "$QT/sbom/qtbase-$qtv.spdx" "$to/licences/qt-parts.spdx"
cp "$LLVM/LICENSE.TXT" "$to/licences/llvm"
for p in angleproject zlib; do cat $(find "$ANGLE/share/licenses/$p" -type f | sort) >"$to/licences/$p"; done
cp "$(go list -m -f '{{.Dir}}' golang.org/x/sys)/LICENSE" "$to/licences/go/go"
GOOS=windows go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/afloat ./cmd/starter | sort -u | while read -r path dir; do
	cp "$dir/LICENSE" "$to/licences/go/$(echo "$path" | tr / _)"
done
cat >"$to/licences/SOURCES" <<END
Afloat $version for Windows brings these along. Their licences lie beside this file.

Qt $qtv (LGPL 3), https://download.qt.io/official_releases/qt/6.10/$qtv/submodules/qtbase-everywhere-src-$qtv.tar.xz, as Qt built it for llvm-mingw, unchanged. Its files can be replaced by others of the same version.
ffmpeg $ffmpeg, https://ffmpeg.org/releases/ffmpeg-$ffmpeg.tar.xz, unchanged, built as tools/pack/windows/pack.sh in Afloat's source says.
IBM Plex 6.1.1, https://github.com/IBM/plex/releases/tag/v6.1.1, unchanged.
Inter 4.0, https://snapshot.debian.org/package/fonts-inter/4.0+ds-1/, unchanged.
From MSYS2, unchanged; the source of each lies at https://repo.msys2.org/mingw/sources/ under mingw-w64- and its name:
$(echo "$packages" | grep -v headers | sed 's/ .*//; s/^/  /')
END
[ -z "$key" ] || printf '\nNewer versions come from %s, signed with %s.\n' "$from" "$key" >>"$to/licences/SOURCES"

# Whatever a program asks for is there, or is Windows' own.
find "$to" -name '*.exe' -o -name '*.dll' | while read -r f; do "$LLVM/bin/llvm-objdump" -p "$f" | sed -n 's/.*DLL Name: //p'; done | sort -uf | while read -r dll; do
	[ -e "$to/$dll" ] && continue
	echo "$dll" | grep -qixE '(api-ms-win-.*|kernel32|user32|gdi32|advapi32|shell32|ole32|oleaut32|shlwapi|shcore|dwmapi|uxtheme|imm32|winmm|wtsapi32|setupapi|cfgmgr32|comdlg32|d3d9|d3d11|d3d12|dxgi|dwrite|ws2_32|bcrypt|bcryptprimitives|crypt32|secur32|psapi|version|iphlpapi|dnsapi|netapi32|userenv|ntdll|mpr|winhttp|authz|ucrtbase|msvcrt)\.dll' || fail "$dll is missing."
done
echo "$version" >"$to/whole"
echo "$version" >"$in/now"
archive=afloat-$version-windows-x86_64.tar.gz
tar -C "$work" --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$(git -C "$repo" log -1 --format=%ct)" --mode=a+rX -cf - Afloat | gzip -9n >"$work/$archive"
go run ./tools/pack/windows one "$top/Afloat.exe" "$work/$archive" "$work/Afloat-$version.exe"
(cd "$work" && sha256sum "Afloat-$version.exe" "$archive" ${key:+soundcloud-windows-amd64 youtube-windows-amd64} | tee made && echo "commit $(git -C "$repo" rev-parse HEAD)" >>made && du -h "Afloat-$version.exe")
[ -n "$key" ] || echo "It was made without a key: it never looks for newer versions."
