# Afloat

A music player for Linux and Windows. Songs from SoundCloud, YouTube and your own files share one library, one search and one queue,
in a window whose moving water takes its colours from the cover of the song that plays.

![A cover's colours run out and become moving water around the player. Another song, another water. One search finds songs in your files, on SoundCloud and on YouTube. No account needed.](pictures/afloat.webp)

<details>
<summary><b>The whole film, 44 seconds, with sound</b></summary>

https://github.com/user-attachments/assets/64e5634d-7a22-4c34-8f63-e9cf8726d862

</details>

| ![The words of a song, line by line](pictures/words.jpg) | ![Your lists](pictures/lists.jpg) |
|---|---|

Songs, names and covers in the film and the pictures are made up, and the film's music is generated. The window itself is the real one.

## Install

[Ready-made](../../releases/latest), for 64-bit Intel and AMD computers. It brings all it needs along and is there for you alone, without root or an administrator.

- **Linux** from 2022 on (glibc 2.35): unpack `afloat-…-x86_64.tar.gz` and open `Afloat` in it. It is then in the app menu, and the unpacked
  folder isn't needed any more. If your file manager won't open it, run `./Afloat` in a terminal there. YouTube's songs also need Python 3.11 or newer.
- **Windows** 11: open `Afloat-….exe`. It is signed, but new to Windows, which may still say "Windows protected your PC": "More info", then "Run anyway".

SoundCloud and YouTube are add-ons: look for a song, and Afloat offers them; one press adds each. "Remove Afloat" in the settings takes Afloat
back; what it has saved stays, and the add-ons do.
Tried on Ubuntu 22.04, Arch, openSUSE and Windows 11, mostly in virtual machines so far.

**From source**, on Linux, with SoundCloud and YouTube in it:

```sh
sh tools/install/install.sh        # Afloat is then in the app menu
sh tools/install/install.sh undo   # takes it back; what Afloat has saved stays
```

To build it: Go 1.26.8, a C and C++ compiler, CMake 3.25, Ninja, pkg-config, and the development files of ALSA,
OpenGL ES (glesv2), EGL and Qt 6 (Core, Gui, Network, Test).
The first build fetches four Go modules from the internet.

To run it: ffmpeg with ffprobe, Python 3.11 or newer, and a graphics driver with OpenGL ES 3. YouTube's songs also need
[yt-dlp](https://github.com/yt-dlp/yt-dlp), which Afloat fetches itself, see "Good to know". Its lettering is IBM Plex and Inter
(`fonts-ibm-plex` and `fonts-inter` on Ubuntu); without them it takes others.

From source it has been built and used on Ubuntu only so far.

## First steps

- **Type** to look for a song in your music, on SoundCloud and on YouTube. Enter plays it.
- **What plays next**: first what you added with "+", in that order, then the rest of the list you are in, then songs like it. A single song from the
  search is followed by songs like it at once, a file of yours by more of your files. Press the cover to see it all; "Back to ..." there leads to the list you left.
- **Your SoundCloud likes and playlists**: "SoundCloud", then sign in, or "Use my public profile", which reads what is public there.
  Only this needs an account: songs play without one.
  Signing in opens SoundCloud's own page in a browser window; your password is never seen by Afloat.
- **Your files**: what lies in your computer's music folder is there by itself, as the playlist "Downloads". `afloat sources music <folder>`
  has it be another folder. Single files: `afloat play <file or folder>`.
- **A music server of your own**, such as [Navidrome](https://www.navidrome.org) or another that speaks Subsonic: "Sources", "Home server", then its
  address, your name and your password there. Its songs, likes and playlists come here; nothing is changed there.
- **Playlists from Spotify or elsewhere**: drop the file on the window. Afloat takes a CSV, as many services and programs give, and the zip that
  Spotify sends you when you ask for your data there. Each song is looked for on YouTube, then SoundCloud, when it is to play. One that is
  nowhere stays in the list and says so. "Not this song?" under a song that plays looks for another. The same again brings a list up to date.
  Also: "Sources", "Your music", "Add playlists from a file", or `afloat keep <file>`.
- **Where the music comes from**: while nothing plays, your music, SoundCloud and YouTube stand beside the search, each with a thread that runs into
  it. SoundCloud and YouTube hang loose until you add them. Press one to see your lists or choose a folder, sign in, or turn it off. "More" shows
  all of them, a home server too. Later that is in the settings, under "Sources". In a terminal: `afloat sources`, `afloat sources youtube off`.
- **?** shows all keys. `afloat help` lists the commands for a terminal: it plays, searches and queues without the window, too.

## Good to know

- Likes and playlists are only read from SoundCloud. A like you give in Afloat stays on this computer.
- YouTube changes often, and yt-dlp with it. So Afloat keeps a copy of its own up to date: from yt-dlp's releases on github.com, taken only if its
  makers signed it and it is newer than what you have. Like every program you start, it can do on this computer what you can. A yt-dlp of your own is never changed, and
  runs if it is the newer one. To care for it yourself: "Sources", "YouTube", "Leave yt-dlp to me", or `afloat sources yt-dlp off`.
- Closing the window ends nothing: the music goes on. `afloat quit` ends it.

## What leaves this computer

- What you type to look for goes to SoundCloud and YouTube, from two characters on and as soon as you stop typing for a moment.
- Your SoundCloud profile, if you gave one, is read again every few hours, and a sign-in is renewed at SoundCloud.
- Songs, covers and similar songs are fetched from the service they are on.
- To show a song's words, also the line under the song that plays, its title and artist go to [LRCLIB](https://lrclib.net). When a song
  can't be played where it is, they go to SoundCloud and YouTube to find it elsewhere. A song that SoundCloud calls private is named to
  nobody else, and a file of yours that is on neither isn't named at all. A YouTube video counts as public, an unlisted one too.
- A playlist from a file is only names. Once you say yes to it, the title and artist of a song from it go to YouTube and SoundCloud when it is to
  play, and to LRCLIB for its words. Songs that Spotify calls files of your own aren't named, and nothing else in Spotify's zip is read.
- If the name of a file in your music folder ends in a number of 6 to 15 digits in square brackets, as in `Song [123456789].mp3`, SoundCloud
  is asked about that number: downloads from there are often named like that. The rest of the name stays here.
- A home server, if you connect one, is asked for what you look for, its songs, its covers and every few hours for your likes and playlists there.
  Your password is neither sent nor kept: Afloat makes a key for that server from it and keeps the key in a file that only you can read. A server
  without encryption (https) is connected only if you agree, and only in your own network. The names of its songs are given to nobody else.
- SoundCloud and YouTube, when you add them, are fetched from where Afloat itself comes from. Once a day, or some hours after nobody answered, it is asked there for newer ones. Nothing
  about you is said there, and what comes is taken only if it is signed as Afloat's. The switch for updates in the settings is for them, too.
- An Afloat that was downloaded ready-made asks once a day, or some hours after nobody answered, whether there is a newer one, where "Afloat" in the settings says. Nothing about you, your
  music or your version is said there; as with every request, the other side sees your address on the internet. What comes is taken only if it is
  signed as Afloat's, and at the next start. There it can be turned off, too, or with `afloat updates off`. One built from source never asks.
- github.com is asked for a newer yt-dlp when a YouTube song plays, at most once a day, and when one can't be played, at most once an hour, or once a
  minute while there is none at all. Nothing about you or the song is said there. Not while YouTube is off, or yt-dlp left to you.
- SoundCloud or YouTube is asked nothing at all while it isn't added or is turned off. Its songs stay in your lists, and play from elsewhere where they can.
- What you write to the makers of Afloat ("Message in a bottle", at the upper right) goes to their inbox at
  `feedback.eliasjustus.workers.dev`, once you press "Send it on". Along go only Afloat's name and version, the word "Linux" or
  "Windows" and a random number for this one message. The inbox doesn't keep the address you connect from. A song's name is only in it if you add it, which is
  offered only for songs that are public. Afloat never asks the inbox for anything.
- There is no Afloat account and no counting of users. How long you listen, which decides when a bottle floats by, is counted on this
  computer and stays here.

On Linux, what Afloat saves lies in `~/.local/state/afloat` (library, queue, settings, what opens SoundCloud and your home server, if you connected them,
and what you wrote to its makers, until you have opened the answer to it), `~/.local/share/afloat` (the add-ons and what they keep) and
`~/.cache/afloat` (can be deleted while Afloat isn't running). On Windows these are `State`, `Data` and `Cache` in `%LOCALAPPDATA%\Afloat`.

## Work on it

`.agents/preflight` runs every test in a home of its own, offline once `go mod download` has fetched the Go modules. [GOAL.md](GOAL.md) says what Afloat is meant to be, and
[CONTRIBUTING.md](CONTRIBUTING.md) what a change has to keep.

## Licence

Afloat is free software under the [GNU General Public License, version 3](LICENSE): use it, change it and pass it on. Whoever passes on a
version, changed or not, gives its source under the same licence. It comes without any warranty.
Parts of it come from cliamp and stay under its MIT licence, see [NOTICE](NOTICE).
