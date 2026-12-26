# The ready-made download

`sh tools/pack/pack.sh 0.1` makes `afloat-0.1-x86_64.tar.gz` in `tmp/pack/`: unpack it, click on `Afloat`, and Afloat is in the app menu. It needs bubblewrap, about 1.5 GB of room and, the first time, the network.

It is built in a small Debian 12 of its own (`tmp/pack/box`), so that it runs on systems from 2022 on. What it brings along: Qt, libOpenGL, its lettering (IBM Plex and Inter), and an ffmpeg with only what Afloat reads. What it leaves to the computer: the C and C++ libraries, the graphics driver, sound, other fonts, the basics of X11 and Wayland; yt-dlp is fetched by Afloat itself and needs Python.

- `pack.sh` makes that Debian from the packages named in it, checked by Debian's own signatures, and fetches ffmpeg's source by its sum.
- `inside.sh` builds ffmpeg and Afloat there and gathers all in one folder.

## Windows

`sh tools/pack/windows/pack.sh 0.1` makes `Afloat-0.1.exe` in `tmp/pack-windows/`, on Linux too: a click on it installs Afloat for the one who clicks, without an administrator. It needs 7z, cmake, nasm, ninja, zstd, Qt 6.10.2 for its tools, about 2 GB of room and, the first time, the network.

- Built with llvm-mingw, Qt as Qt built it for that, and ANGLE from MSYS2, which draws through Direct3D. ffmpeg has the parts that `inside.sh` names.
- That file is the starter with the archive behind it (`internal/carry`). The archive alone is what installed ones fetch as a newer version.
- Unless it is signed for Windows (below), that says at the first click that it doesn't know who made it: "Windows protected your PC", then "More info" and "Run anyway".

## SoundCloud and YouTube

A download that is made with a key and an address holds nothing that asks the two. They are add-ons (`addons/`), which Afloat fetches from that address when the listener presses on one, takes only if signed with that key, and keeps up to date. One made without a key has both in itself and is only for trying it.

## A version for everybody

1. Once: `go run ./tools/sign key FILE` makes the key and prints its public half. Whoever has the file can give every listener any program, so it is kept where only its owner gets at it, a password store say, with a copy somewhere else, and never in a repository or with a service that builds or hosts the files. Without it no listener gets another version by itself: they have to download one again.
2. `sh tools/pack/pack.sh 0.2 PUBLIC-KEY ADDRESS` and `sh tools/pack/windows/pack.sh 0.2 PUBLIC-KEY ADDRESS`. ADDRESS is the https folder where the files will lie; on GitHub `https://github.com/OWNER/REPOSITORY/releases/latest/download/`.
3. Try both.
4. If you have a certificate for signing programs: sign `tmp/pack-windows/Afloat-0.2.exe` with it, with a timestamp, and put the result into `tmp/pack-windows/signed/` under the same name. It is one signature for a version, over all that the file carries, and shows the name in the certificate. Windows may still warn until enough people have opened files signed with it.
5. `sh tools/pack/release.sh KEY-FILE 0.2 ADDRESS` signs them and the add-ons, and gathers all files in `tmp/release/`. A file that was signed for Windows is taken if it is the packed one with nothing but that signature put to it, and signature and timestamp hold (SHA-256, 384 or 512).
6. The files go to that address, the lists (`*.json`, `*.sig`, `*.list`) last. On GitHub they are one release's files: made as a draft, it appears with all of them at once.

An installed Afloat asks there once a day for `afloat-x86_64.json` (on Windows `afloat-windows-x86_64.json`) and its signature. What they name is fetched, checked, tried, and taken at the next start; where it doesn't come up, the one before does.

A new format of what Afloat saves goes out in two versions: first one that reads it, later one that writes it.
