# Working on Afloat

## Where things are

- `cmd/afloat` is the player and its commands. It runs without a window and keeps playing when the window is closed.
- `window/` is the window, in C++ with Qt 6. It talks to the player over a socket.
- `cmd/starter` is what a ready-made download is opened with. It starts the newest version that works and goes back where a new one doesn't.
- `engine` plays, `library` keeps the songs, `soundcloud`, `youtube`, `homeserver` and `files` are where they come from.
- `tools/pack` makes the ready-made download, `tools/install` puts what is built from source in the app menu.

## Before you send a change

- Run `go mod download` once, then `.agents/preflight`, which asks nothing of the internet. It takes 10 to 20 minutes. A part alone: `go test ./library`, or for the window
  `cmake -S window -B tmp/window -G Ninja && cmake --build tmp/window && tmp/window/scene_test settings`.
- A repaired fault gets a test that fails without the repair.
- Say what you tried by hand, and on which system.

## What a change has to keep

- **What the listener saved is never lost**, whatever breaks off: a full disk, a crash, an older version after a newer one.
- **What leaves the computer is listed in the README.** A new request to anybody is written there in the same change. A song that SoundCloud
  calls private is named to nobody else.
- **Tests never use the listener's real home, sound, desktop or accounts**, and never ask a real service. Names in tests are invented.
- **What it says is true and short**, in everyday words.
- Large ideas are better talked about first, in an issue.

What you send comes under the [GNU General Public License, version 3](LICENSE).
