# Using Afloat

**Type** to look for a song, **Enter** plays it, and **?** shows all keys.

## Installing

The download brings what it needs along, except Python on Linux. You need no administrator and no root.

- **Windows 11, 64-bit**: open the downloaded file. It is signed, but Windows may warn while Afloat is new: choose **More info**, then **Run anyway**.
- **Linux from 2022 on** (glibc 2.35), 64-bit Intel or AMD: unpack the download and open `Afloat` in it, or run `./Afloat` there in a terminal. It is
  then in the app menu, and the unpacked folder isn't needed any more. YouTube's songs also need Python 3.11 or newer.

Then type a song. SoundCloud and YouTube are add-ons: Afloat offers them, and one press adds each. Newer versions come by themselves. "Remove Afloat"
in the settings takes it away again.

Where Smart App Control is on in Windows, it may refuse yt-dlp, which plays YouTube's songs and isn't signed by its makers. Afloat then says so under
"Sources", and your own files play all the same.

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
  nowhere stays in the list and says so. "Not this song?" under a song that plays looks for another. The same file again brings a list up to date,
  unless you have changed that list in Afloat: then yours stays as it is, and the file's comes beside it.
  Also: "Sources", "Your music", "Add playlists from a file", or `afloat keep <file>`.

## Playlists of your own

Songs from SoundCloud, YouTube, your files and your home server can lie in one playlist.

- **Put a song into one**: the sign with the lines and the + below or beside its heart, or **Ctrl+L**. Choose a playlist, or write the name of a new one.
  The one you changed last comes first, so **Ctrl+L**, **Enter** is usually enough. **Ctrl+Shift+L** puts a whole list in.
- **Make an empty one**: "New playlist" beside the search on the page with your lists, or **Ctrl+N**.
- **Change one**: open it and press the pen, or **F2**. Write another name, pull a song along by its arrows, take one out with the −, or delete the
  playlist. Without the pen, **Shift** with **↑** or **↓** moves the song in hand and **Del** takes it out.
- **Take back**: "Undo", or **Ctrl+Z**, step by step until you quit Afloat, up to 100 steps. A deleted playlist can be brought back that way for
  30 days, also after Afloat was closed, unless you have made 100 other changes or deleted 20 more playlists since, or gone back to version 0.1.

Lists that are kept elsewhere, such as those of your SoundCloud account or your home server, are only read from there, and so are your likes.
To change one, put all of it into a playlist of your own. That one doesn't follow the other any more.

A song that is gone, private or blocked where it came from keeps its place in your playlist, and Afloat plays the next one.

## What plays next

First what you added with the + beside a song, in that order, then the rest of the list you are in, then songs like it. A single song from the search is followed
by songs like it at once, a file of yours by more of your files. Press the cover to see it all; "Back to ..." there leads to the list you left.

Songs from SoundCloud and YouTube play from there. Afloat doesn't keep them for when you are offline.

## Closing and the tray

- Closing the last window quits Afloat and saves your place. To keep listening, turn on **Keep playing after close** under **Settings → Afloat** or
  in the tray menu.
- On desktops with a system tray, click the Afloat icon to show the window. Right-click for the current song, playback controls and **Quit Afloat**.
  You can also reopen Afloat from the app menu. **Ctrl+Q** in the window and `afloat quit` always quit, even with background playback on.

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
