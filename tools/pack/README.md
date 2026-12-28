# The ready-made download

`sh tools/pack/pack.sh 0.1` makes `afloat-0.1-x86_64.tar.xz` in `tmp/pack/`: unpack it, click on `Afloat`, and Afloat is in the app menu. The `.tar.gz` beside it holds the same, a third larger; installed ones fetch that as a newer version. It needs bubblewrap, about 1.5 GB of room and, the first time, the network.

It is built in a small Debian 12 of its own (`tmp/pack/box`), so that it runs on systems from 2022 on. What it brings along: Qt, libOpenGL, its lettering (IBM Plex and Inter), and an ffmpeg with only what Afloat reads. What it leaves to the computer: the C and C++ libraries, the graphics driver, sound, other fonts, the basics of X11 and Wayland; yt-dlp is fetched by Afloat itself and needs Python.

- `pack.sh` makes that Debian from the packages named in it, checked by Debian's own signatures, and fetches ffmpeg's source by its sum.
- `inside.sh` builds ffmpeg and Afloat there and gathers all in one folder.

## Windows

`sh tools/pack/windows/pack.sh 0.1` makes `Afloat-0.1.exe` in `tmp/pack-windows/`, on Linux too: a click on it installs Afloat for the one who clicks, without an administrator. It needs 7z, cmake, nasm, ninja, zstd, Qt 6.10.2 for its tools, about 2 GB of room and, the first time, the network.

- Built with llvm-mingw, Qt as Qt built it for that, and ANGLE from MSYS2, which draws through Direct3D. ffmpeg has the parts that `inside.sh` names.
- That file is the starter with the archive behind it (`internal/carry`). The archive alone is what installed ones fetch as a newer version.
- Unless it and all programs in it are signed for Windows (below), that says at the first click that it doesn't know who made it: "Windows protected your PC", then "More info" and "Run anyway". With Smart App Control on it doesn't start them at all.

## SoundCloud and YouTube

A download that is made with a key and an address holds nothing that asks the two. They are add-ons (`addons/`), which Afloat fetches from that address when the listener presses on one, takes only if signed with that key, and keeps up to date. One made without a key has both in itself and is only for trying it.

## A version for everybody

1. Once: `go run ./tools/sign key FILE` makes the key and prints its public half. Whoever has the file can give every listener any program, so it is kept where only its owner gets at it, a password store say, with a copy somewhere else, and never in a repository or with a service that builds or hosts the files. Without it no listener gets another version by itself: they have to download one again.
2. `sh tools/pack/pack.sh 0.2 PUBLIC-KEY ADDRESS` and `sh tools/pack/windows/pack.sh 0.2 PUBLIC-KEY ADDRESS`. ADDRESS is the https folder where the files will lie; on GitHub `https://github.com/OWNER/REPOSITORY/releases/latest/download/`.
3. Try both.
4. Sign for Windows, with a certificate for signing programs and with timestamps, first what is inside, then the file that carries it. Windows looks at every program and library by itself when it is to run; where Smart App Control is on it doesn't start one that nobody signed, and there is no "Run anyway".
   - Sign each file in `tmp/pack-windows/programs/` and put it into `tmp/pack-windows/programs-signed/` under the same name. These are the programs, the add-ons and the libraries that their makers didn't sign. What is signed already and hasn't changed since the last version isn't asked for again.
   - `sh tools/pack/windows/close.sh 0.2 signed` puts them in their places and makes `Afloat-0.2.exe` and the archive anew.
   - Sign `tmp/pack-windows/Afloat-0.2.exe` and put the result into `tmp/pack-windows/signed/` under the same name.

   A version that was published can't be repaired under its own number: where it is installed, its files stay. Windows may still warn at the first click until enough people have opened files signed with that certificate.
5. `sh tools/pack/release.sh KEY-FILE 0.2 ADDRESS` signs them and the add-ons, and gathers all files in `tmp/release/`. It stops if a program for Windows in there isn't signed (`unsigned` behind the address: goes on, for a trial, and a file `TRIAL` in the folder says so). A file that was signed for Windows is taken if it is the packed one with nothing but that signature put to it, and signature and timestamp hold (SHA-256, 384 or 512).
6. Try what lies in `tmp/release/` on a Windows with Smart App Control on, which nobody else can do for the listeners:
   - Settings says "On" there, not "Evaluation", which refuses nothing. It has the network, since Windows asks Microsoft, and no Afloat, or an older version: one of the same number stays as it is.
   - Install `Afloat-0.2.exe`, close Afloat and open it from the start menu. Take the two add-ons from the files in that folder ("Add a source"): pressed on, they would come from the version that is out. Play something from each source.
   - yt-dlp comes from its own makers, who don't sign it. If Windows refuses it, YouTube doesn't play there, and Sources says why.
7. The files go to that address, the lists (`*.json`, `*.sig`, `*.list`) last. On GitHub they are one release's files: made as a draft, it appears with all of them at once.
8. Once it is out: on a Windows with the version before and Smart App Control off, wait until Afloat says that the new one is ready, start it anew, and look a quarter of an hour later whether `Afloat.exe` in `%LOCALAPPDATA%\Programs\Afloat` is signed. An update brings only the version's own folder, so the new version puts its starter there itself. Before it is out only a version made for a trial address can show that: opening the new file replaces the starter in another way.

An installed Afloat asks there once a day for `afloat-x86_64.json` (on Windows `afloat-windows-x86_64.json`) and its signature. What they name is fetched, checked, tried, and taken at the next start; where it doesn't come up, the one before does.

A new format of what Afloat saves goes out in two versions: first one that reads it, later one that writes it.
