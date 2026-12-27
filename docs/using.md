# Using Afloat

**Type** to look for a song, **Enter** plays it, and **?** shows all keys.

## Installing

The download brings what it needs along, except Python on Linux. You need no administrator and no root.

- **Windows 11, 64-bit**: open the downloaded file. It is signed, but Windows may warn while Afloat is new: choose **More info**, then **Run anyway**.
- **Linux from 2022 on** (glibc 2.35), 64-bit Intel or AMD: unpack the download and open `Afloat` in it, or run `./Afloat` there in a terminal. It is
  then in the app menu, and the unpacked folder isn't needed any more. YouTube's songs also need Python 3.11 or newer.

Then type a song. SoundCloud and YouTube are add-ons: Afloat offers them, and one press adds each. Newer versions come by themselves. "Remove Afloat"
in the settings takes it away again.

It has been tried on Ubuntu 22.04, Arch, openSUSE and Windows 11, mostly in virtual machines so far.

## Where your music comes from

While nothing plays, your music, SoundCloud and YouTube stand beside the search, each with a thread that runs into it. SoundCloud and YouTube
hang loose until you add them. Press one to see your lists or choose a folder, sign in, or turn it off. "More" shows all of them, a home server
too. Later that is in the settings, under "Sources".

- **Your files**: what lies in your computer's music folder is there by itself, as the playlist "Downloads". Another folder: press "Your music",
  or `afloat sources music <folder>`. Single files: `afloat play <file or folder>`.
- **SoundCloud**: songs play without an account. For your likes and playlists sign in, or choose "Use my public profile", which reads what is public
  there. Signing in opens SoundCloud's own page in a browser window; Afloat never sees your password. Likes and playlists are only read from
  SoundCloud. A like you give in Afloat stays on this computer.
- **YouTube** changes often, and [yt-dlp](https://github.com/yt-dlp/yt-dlp), which Afloat plays it with, changes along. So Afloat keeps a copy of its
  own up to date: from yt-dlp's releases on github.com, taken only if its makers signed it and it is newer than what you have. Like every program
  you start, it can do on this computer what you can. A yt-dlp of your own is never changed, and runs if it is the newer one. To care for it
  yourself: "Sources", "YouTube", "Leave yt-dlp to me", or `afloat sources yt-dlp off`.
  A playlist comes by its address: paste that into the search, then keep the list. Afloat can't sign in at YouTube, so your likes and private playlists
  there don't come along.
- **A music server of your own**, such as [Navidrome](https://www.navidrome.org) or another that speaks Subsonic: "Sources", "Home server", then its
  address, your name and your password there. Its songs, likes and playlists come here; nothing is changed there.
- **Playlists from Spotify or elsewhere**: drop the file on the window. Afloat takes a CSV, as many services and programs give, and the zip that
  Spotify sends you when you ask for your data there. Each song is looked for on YouTube, then SoundCloud, when it is to play. One that is
  nowhere stays in the list and says so. "Not this song?" under a song that plays looks for another. The same file again brings a list up to date.
  Also: "Sources", "Your music", "Add playlists from a file", or `afloat keep <file>`.

## What plays next

First what you added with the + beside a song, in that order, then the rest of the list you are in, then songs like it. A single song from the search is followed
by songs like it at once, a file of yours by more of your files. Press the cover to see it all; "Back to ..." there leads to the list you left.

Songs from SoundCloud and YouTube play from there. Afloat doesn't keep them for when you are offline.

## Closing

Closing the window ends nothing: the music goes on. `afloat quit` ends it, on Linux in a terminal.

## In a terminal

On Linux, `afloat help` lists the commands: Afloat plays, searches and queues without the window, too. `afloat sources` lists where your music
comes from, and `afloat sources youtube off` turns one off. On Windows the command `afloat` isn't set up; use the window.

## Where things are

| | Linux | Windows, in `%LOCALAPPDATA%\Afloat` |
|---|---|---|
| Library, queue, settings, what opens SoundCloud and your home server, if you connected them, and what you wrote to Afloat's makers, until you have opened the answer to it | `~/.local/state/afloat` | `State` |
| The add-ons and what they keep | `~/.local/share/afloat` | `Data` |
| What can be fetched again; can be deleted while Afloat isn't running | `~/.cache/afloat` | `Cache` |

"Remove Afloat" in the settings takes Afloat back. These folders stay.

## When something goes wrong

"Message in a bottle", at the upper right while a song is shown (move the mouse to see it), reaches us directly. Or write on the
[issue page](../../../issues), which everybody can read.
