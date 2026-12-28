# Working on Afloat

## Where things are

- `cmd/afloat` is the player and its commands. It can run without a window. Closing the last window requests a graceful shutdown unless the listener enabled background playback.
- `window/` is the window, in C++ with Qt 6. It talks to the player over a socket.
- `cmd/starter` is what a ready-made download is opened with. It starts the newest version that works and goes back where a new one doesn't.
- `engine` plays, `library` keeps the songs, `soundcloud`, `youtube`, `homeserver` and `files` are where they come from.
- `tools/pack` makes the ready-made download, `tools/install` puts what is built from source in the app menu.

## Building it

On Linux, with SoundCloud and YouTube in it:

```sh
sh tools/install/install.sh        # Afloat is then in the app menu
sh tools/install/install.sh undo   # takes it back; what Afloat has saved stays
```

To build it: Go 1.26.8, a C and C++ compiler, CMake 3.25, Ninja, pkg-config, and the development files of ALSA,
OpenGL ES (glesv2), EGL and Qt 6 (Core, Gui, Network, Widgets, Test, and the ICO image plugin).
The first build fetches four Go modules from the internet.

To run it: ffmpeg with ffprobe, Python 3.11 or newer, and a graphics driver with OpenGL ES 3. YouTube's songs also need
[yt-dlp](https://github.com/yt-dlp/yt-dlp), which Afloat fetches itself, see [Using Afloat](docs/using.md#where-your-music-comes-from).
Its lettering is IBM Plex and Inter (`fonts-ibm-plex` and `fonts-inter` on Ubuntu); without them it takes others.

From source it has been built and used on Ubuntu only so far. The ready-made downloads: [tools/pack](tools/pack/README.md).

## Before you send a change

- Run `go mod download` once, then `.agents/preflight`, which asks nothing of the internet. It takes 10 to 20 minutes, and names everything that failed at its end. Run again on the same day in the same folder, it leaves out what passed and what the change can't have touched; `--all` leaves out nothing. Two run at once on a computer; another one says that it waits and begins by itself. A part alone: `go test ./library`, or for the window
  `cmake -S window -B tmp/window -G Ninja && cmake --build tmp/window && tmp/window/scene_test settings`.
- A repaired fault gets a test that fails without the repair.
- Say what you tried by hand, and on which system.

## What a change has to keep

- **What the listener saved is never lost**, whatever breaks off: a full disk, a crash, an older version after a newer one.
- **What leaves the computer is listed in [docs/privacy.md](docs/privacy.md).** A new request to anybody is written there in the same change, and in the README's short
  version if that is no longer true without it. A song that SoundCloud
  calls private is named to nobody else.
- **Tests never use the listener's real home, sound, desktop or accounts**, and never ask a real service. Names in tests are invented.
- **What it says is true and short**, in everyday words.
- Large ideas are better talked about first, in an issue.

What you send comes under the [GNU General Public License, version 3](LICENSE).
