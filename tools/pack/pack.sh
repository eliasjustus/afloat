#!/bin/sh
# Makes the ready-made download out of the last commit: sh tools/pack/pack.sh 0.1 [KEY ADDRESS]
# KEY is the public one that newer versions and the add-ons are signed with, ADDRESS the folder that has them. Without them it never looks
# for newer ones and has SoundCloud and YouTube in itself: only for trying it.
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd -P)
cd "$repo"
. ./tools/pack/common.sh
pack_inputs tools/pack/pack.sh "$@"
for tool in bwrap curl go; do command -v $tool >/dev/null || fail "$tool is needed."; done
work=$repo/tmp/pack
mkdir -p "$work/get" "$work/out"
get_common

# Debian 12 as Debian gives it to Docker, 18 December 2026. All else comes with apt, which checks Debian's signatures.
debian=4f533ded413922a274cb1da49863b31e97ccade8007d1238b7644a7534bc3200
goroot=$(go env GOROOT)
box() { # network or -, then the command
	net=--unshare-net
	if [ "$1" = network ]; then net="--share-net --ro-bind /etc/resolv.conf /etc/resolv.conf"; fi
	shift
	# shellcheck disable=SC2086
	bwrap --unshare-user --unshare-pid --unshare-ipc --uid 0 --gid 0 --die-with-parent --new-session --clearenv \
		--bind "$work/box" / --proc /proc --dev /dev --tmpfs /tmp $net --ro-bind "$goroot" "$goroot" \
		$(find "$goroot" -maxdepth 2 -type l | while read -r l; do t=$(readlink -f "$l"); case $t in "$goroot"/*) ;; *) echo "--ro-bind $t $t" ;; esac; done) \
		--ro-bind "$work/source" /src --ro-bind "$(go env GOMODCACHE)" /mod --ro-bind "$work/get" /get --bind "$work/out" /out \
		--setenv PATH "/usr/local/sbin:$goroot/bin:/usr/sbin:/usr/bin:/sbin:/bin" --setenv HOME /root --setenv LC_ALL C --setenv DEBIAN_FRONTEND noninteractive \
		--setenv VERSION "$version" --setenv KEY "$key" --setenv FROM "$from" --setenv FFMPEG "$ffmpeg" --setenv SOURCE_DATE_EPOCH "$(git log -1 --format=%ct)" "$@"
}
rm -rf "$work/source"
mkdir "$work/source"
git archive HEAD | tar -xf - -C "$work/source"
packages="g++ cmake ninja-build make nasm pkg-config patchelf xz-utils zlib1g-dev libasound2-dev libgles-dev libegl-dev qt6-base-dev qt6-wayland icu-devtools fonts-inter unzip"
# shellcheck disable=SC2086
if [ ! -f "$work/box/made" ]; then
	token=$(curl -fsS --proto '=https' 'https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/debian:pull' | sed -E 's/.*"token": ?"([^"]+)".*/\1/')
	get debian.tar.gz $debian "https://registry-1.docker.io/v2/library/debian/blobs/sha256:$debian" "Authorization: Bearer $token"
	rm -rf "$work/box"
	mkdir "$work/box"
	tar -xzf "$work/get/debian.tar.gz" -C "$work/box" --no-same-owner --exclude='dev/*'
	mkdir -p "$work/box/src" "$work/box/mod" "$work/box/get" "$work/box/out" "$work/box$goroot"
	for tool in chown chgrp; do # there is one user in the box, and packages ask for others
		printf '#!/bin/sh\n' >"$work/box/usr/local/sbin/$tool"
		chmod 755 "$work/box/usr/local/sbin/$tool"
	done
	echo 'APT::Sandbox::User "root"; DPkg::Path "/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin";' >"$work/box/etc/apt/apt.conf.d/90box"
	box network sh -c 'apt-get update -q && apt-get install -y -q --no-install-recommends "$@"' sh $packages >"$work/box.log" 2>&1 || fail "Debian's packages couldn't be put in: $work/box.log"
	touch "$work/box/made"
else # its repairs since then
	box network sh -c 'apt-get update -q && apt-get upgrade -y -q --no-install-recommends && apt-get install -y -q --no-install-recommends "$@"' sh $packages >"$work/box.log" 2>&1 || fail "Debian's repairs couldn't be put in: $work/box.log"
fi
(cd "$work/source" && go mod download)
box - sh /src/tools/pack/inside.sh
mv "$work/out/afloat-$version-x86_64.tar.gz" "$work/out/afloat-$version-x86_64.tar.xz" "$work/"
if [ -n "$key" ]; then mv "$work/out/soundcloud-linux-amd64" "$work/out/youtube-linux-amd64" "$work/"; fi
(cd "$work" && sha256sum "afloat-$version-x86_64.tar.gz" "afloat-$version-x86_64.tar.xz" ${key:+soundcloud-linux-amd64 youtube-linux-amd64} | tee made && echo "commit $(git -C "$repo" rev-parse HEAD)" >>made)
[ -n "$key" ] || echo "It was made without a key: it never looks for newer versions, and holds SoundCloud and YouTube itself."
