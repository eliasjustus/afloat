#!/bin/sh
# Runs in the box that pack.sh makes: builds Afloat and gathers it in one folder.
set -eu
jobs=6

# ffmpeg and ffprobe with only what engine/, files/ and covers/ ask for: its LGPL parts, no network but http for Afloat's own relay.
ff=/out/ffmpeg-$FFMPEG
recipe=$(sed -n '/^ff=/,/^fi$/p' "$0" | sha256sum | cut -c1-16)
if [ ! -f "$ff/made-$recipe" ]; then
	rm -rf "$ff"
	mkdir "$ff"
	tar -xJf "/get/ffmpeg-$FFMPEG.tar.xz" -C "$ff" --no-same-owner --strip-components=1
	(cd "$ff" && ./configure --disable-everything --disable-autodetect --disable-doc --disable-debug --disable-ffplay --disable-avdevice --enable-zlib \
		--enable-protocol=file,pipe,http,tcp \
		--enable-demuxer=concat,aac,ac3,aiff,amr,ape,asf,au,caf,dsf,dts,eac3,flac,iff,matroska,mov,mp3,mpc,mpc8,ogg,shorten,tak,tta,w64,wav,wv,image_jpeg_pipe,image_png_pipe,image_webp_pipe,image2 \
		--enable-decoder=aac,aac_latm,ac3,alac,amrnb,amrwb,ape,dca,dsd_lsbf,dsd_msbf,dsd_lsbf_planar,dsd_msbf_planar,eac3,flac,mp1,mp1float,mp2,mp2float,mp3,mp3float,mpc7,mpc8,opus,shorten,tak,tta,vorbis,wavpack,wmav1,wmav2,wmapro,wmalossless,wmavoice,'pcm_*',adpcm_ima_wav,adpcm_ms,mjpeg,png,webp,vp8,bmp,gif \
		--enable-parser=aac,aac_latm,ac3,amr,dca,flac,mpegaudio,opus,tak,vorbis,mjpeg,png,webp,vp8 --enable-bsf=aac_adtstoasc \
		--enable-filter=abuffer,abuffersink,aformat,anull,aresample,atrim,buffer,buffersink,crop,format,null,premultiply,scale \
		--enable-muxer=pcm_f32le,rawvideo --enable-encoder=pcm_f32le,rawvideo >configure.log 2>&1 || { tail -5 configure.log; exit 1; }
	nice make -s -j$jobs ffmpeg ffprobe >make.log 2>&1 || { tail -20 make.log; exit 1; })
	touch "$ff/made-$recipe"
fi

export GOCACHE=/out/go GOMODCACHE=/mod GOFLAGS=-mod=readonly GOPROXY=off GOTOOLCHAIN=local
top=/out/Afloat # what is unpacked: the starter, and hidden beside it all else
in=$top/.afloat
to=$in/$VERSION
rm -rf "$top"
mkdir -p "$to/lib" "$to/plugins" "$to/parts" "$to/licences"
cd /src
flags="-s -w -X afloat/internal/version.Number=$VERSION -X afloat/internal/updates.Key=$KEY -X afloat/internal/updates.From=$FROM"
# With a key SoundCloud and YouTube are add-ons, made here too, and Afloat itself holds nothing that asks them.
tags=
if [ -n "$KEY" ]; then
	tags=download
	for id in soundcloud youtube; do CGO_ENABLED=0 nice go build -trimpath -buildvcs=false -ldflags "$flags" -o "/out/$id-linux-amd64" "./addons/$id"; done
fi
nice go build -trimpath -buildvcs=false -tags "$tags" -ldflags "$flags -X main.makers=$KEY -X main.given=$FROM" -o "$to/afloat" ./cmd/afloat
CGO_ENABLED=0 nice go build -trimpath -buildvcs=false -ldflags "$flags" -o "$top/Afloat" ./cmd/starter
nice cmake -S window -B /out/window -G Ninja -DCMAKE_BUILD_TYPE=Release -DAFLOAT_VERSION="$VERSION" >/dev/null
nice cmake --build /out/window --target afloat-window -j $jobs >/dev/null
strip -o "$to/afloat-window" /out/window/afloat-window
strip -o "$to/parts/ffmpeg" "$ff/ffmpeg"
strip -o "$to/parts/ffprobe" "$ff/ffprobe"
cp tools/install/afloat.svg "$in/afloat.svg"

# The window's lettering, in the weights it uses (window/things/ink.cpp); other scripts come from the computer.
mkdir "$to/fonts"
. ./tools/pack/common.sh
copy_fonts /get /usr/share/fonts/opentype/inter "$to/fonts" /tmp/taken

# Qt's parts for X11 and Wayland and for covers, which are JPEG, and what they need.
from=$(qmake6 -query QT_INSTALL_PLUGINS)
for part in platforms/libqxcb.so platforms/libqwayland-generic.so platforms/libqwayland-egl.so xcbglintegrations wayland-shell-integration \
	wayland-graphics-integration-client wayland-decoration-client platforminputcontexts imageformats/libqjpeg.so imageformats/libqico.so; do
	[ -e "$from/$part" ] || { echo "Qt has no $part" >&2; exit 1; }
	mkdir -p "$to/plugins/$(dirname "$part")"
	cp -rL "$from/$part" "$to/plugins/$(dirname "$part")/"
done
rm -f "$to"/plugins/wayland-graphics-integration-client/*-server.so
programs() { find "$to" -type f \( -name '*.so*' -o -path '*/parts/*' -o -name afloat -o -name afloat-window \); }
# The computer has these, or needs its own: C and C++, the driver, sound, the basics of X11 and Wayland, fonts.
theirs='^(ld-linux.*|lib(c|m|dl|rt|pthread|resolv|util|gcc_s|stdc\+\+)|lib(GL|EGL|GLX|GLESv2|GLdispatch|gbm|drm)|libasound|libX11|libX11-xcb|libxcb|libXau|libXdmcp|libwayland-(client|egl)|libfontconfig|libfreetype|libexpat|libz|libdbus-1|libsystemd)\.so'
programs | while read -r f; do ldd "$f"; done | awk '$2 == "=>" && $3 ~ /^\// {print $1, $3}' | sort -u >/tmp/needed
if programs | while read -r f; do ldd "$f"; done | grep 'not found'; then exit 1; fi
while read -r name path; do
	if ! echo "$name" | grep -qE "$theirs"; then
		cp -L "$path" "$to/lib/$name"
		realpath "$path" >>/tmp/taken
	fi
done </tmp/needed
find "$from" -name '*.so' >>/tmp/taken
strip --strip-unneeded "$to"/lib/*
sh tools/pack/icu.sh "$to"/lib/libicudata.so.*
for f in "$to"/lib/*; do patchelf --set-rpath '$ORIGIN' "$f"; done
find "$to/plugins" -name '*.so' | while read -r f; do patchelf --set-rpath "\$ORIGIN/$(realpath --relative-to="$(dirname "$f")" "$to/lib")" "$f"; done
patchelf --set-rpath '$ORIGIN/lib' "$to/afloat-window"
printf '[Paths]\nPrefix=.\nPlugins=plugins\n' >"$to/qt.conf"

# The licences of all of it, and where the sources are.
cp LICENSE NOTICE "$to/licences/"
mkdir "$to/licences/ffmpeg" "$to/licences/go"
cp /get/plex-licence.txt "$to/licences/ibm-plex"
cp "$ff"/COPYING.LGPLv2.1 "$ff"/LICENSE.md "$to/licences/ffmpeg/"
# Go's own is, word for word, that of golang.org/x/sys, which every Linux distribution leaves in place.
cp "$(go list -m -f '{{.Dir}}' golang.org/x/sys)/LICENSE" "$to/licences/go/go"
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' -tags "$tags" ./cmd/afloat ./cmd/starter | sort -u | while read -r path dir; do
	cp "$dir/LICENSE" "$to/licences/go/$(echo "$path" | tr / _)"
done
sort -u /tmp/taken | while read -r f; do dpkg -S "$f" 2>/dev/null || dpkg -S "${f#/usr}"; done | cut -d: -f1 | sort -u >/tmp/packages
while read -r package; do
	cp "/usr/share/doc/$package/copyright" "$to/licences/$package"
	dpkg-query -W -f '${source:Package} ${source:Version}\n' "$package"
done </tmp/packages | sort -u >/tmp/sources
{
	echo "Afloat $VERSION brings these along. Their licences lie beside this file."
	echo
	echo "ffmpeg $FFMPEG, https://ffmpeg.org/releases/ffmpeg-$FFMPEG.tar.xz, unchanged, built as tools/pack/inside.sh in Afloat's source says."
	echo
	echo "IBM Plex 6.1.1, https://github.com/IBM/plex/releases/tag/v6.1.1, unchanged."
	echo
	echo "From Debian 12, unchanged but for ICU's data, of which tools/pack/icu.sh leaves out what Afloat never asks for; the source of each lies at https://snapshot.debian.org/package/ under its name and version:"
	sed 's/^/  /' /tmp/sources
	[ -z "$KEY" ] || printf '\nNewer versions come from %s, signed with %s.\n' "$FROM" "$KEY"
} >"$to/licences/SOURCES"

oldest() { programs | xargs -r objdump -T 2>/dev/null | grep -oE "$1_[0-9.]+" | sort -uV | tail -1; }
echo "asks for $(oldest GLIBC), $(oldest GLIBCXX); left to the computer: $(programs | while read -r f; do ldd "$f"; done | awk '$2 == "=>" {print $1}' | sort -u | while read -r n; do [ -e "$to/lib/$n" ] || printf '%s ' "$n"; done)"
# The window draws with the computer's libGLESv2. The libOpenGL beside it is only there for Qt: on an older system it doesn't fit the driver, and the window ended at once.
needs=$(objdump -p "$to/afloat-window" | awk '$1 == "NEEDED" {print $2}')
case "$needs" in *libOpenGL*) echo "the window asks for libOpenGL" >&2; exit 1 ;; *libGLESv2*) ;; *) echo "the window doesn't ask for libGLESv2" >&2; exit 1 ;; esac
[ "$(env -i "$to/afloat" version)" = "Afloat $VERSION" ]
[ "$(env -i "$to/afloat-window" --version)" = "Afloat $VERSION" ]
echo "$VERSION" >"$to/whole"
ln -s "$VERSION" "$in/now"
tar -C /out --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$SOURCE_DATE_EPOCH" -cf - Afloat >/out/all.tar
gzip -9nc /out/all.tar >"/out/afloat-$VERSION-x86_64.tar.gz" &
xz -9ec /out/all.tar >"/out/afloat-$VERSION-x86_64.tar.xz" # a third smaller; the updates of versions up to 0.1 know only the other one
wait $!
rm /out/all.tar
