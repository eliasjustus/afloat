# What leaves this computer

Every request Afloat makes, and to whom. The short version is in the [README](../README.md#what-leaves-your-computer).

- What you type to look for goes to SoundCloud and YouTube, from two characters on and as soon as you stop typing for a moment.
- Your SoundCloud profile, if you gave one, is read again every few hours, and a sign-in is renewed at SoundCloud.
- Songs, covers and similar songs are fetched from the service they are on.
- A song that you point at for a moment, or that the keys have in hand, is made ready to play, so that it starts at once when you press: the service
  it is on is asked for it as if you played it, and for the address of up to three songs beside it. These are at most twelve such questions at once and then one
  every half minute, and none for ten minutes after a service asked for quiet. Nobody else is asked, and nothing is noted as played.
- To show a song's words, also the line under the song that plays, its title and artist go to [LRCLIB](https://lrclib.net). With “Find lyrics on
  lrclib.net” turned off in the settings nothing goes there, and Lyrics shows only words from your own files and those found before. When a song
  can't be played where it is, they go to SoundCloud and YouTube to find it elsewhere. A song that SoundCloud calls private is named to
  nobody else, and a file of yours that is on neither isn't named at all. A YouTube video counts as public, an unlisted one too.
- A playlist from a file is only names. Once you say yes to it, the title and artist of a song from it go to YouTube and SoundCloud when it is to
  play, and to LRCLIB for its words unless finding lyrics is turned off. Songs that Spotify calls files of your own aren't named, and nothing else in Spotify's zip is read.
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
- github.com is asked for a newer yt-dlp when a YouTube song plays or is made ready, at most once a day, and when one can't be played, at most once an hour, or once a
  minute while there is none at all. Nothing about you or the song is said there. Not while YouTube is off, or yt-dlp left to you.
- SoundCloud or YouTube is asked nothing at all while it isn't added or is turned off. Its songs stay in your lists, and play from elsewhere where they can.
- What you write to the makers of Afloat ("Message in a bottle", at the upper right) goes to their inbox at
  `feedback.eliasjustus.workers.dev`, once you press "Send it on". Along go only Afloat's name and version, the word "Linux" or
  "Windows" and a random number for this one message. The inbox doesn't keep the address you connect from. A song's name is only in it if you add it, which is
  offered only for songs that are public. Afloat never asks the inbox for anything.
- There is no Afloat account and no counting of users. How long you listen, which decides when a bottle floats by, is counted on this
  computer and stays here.

What Afloat saves on this computer, and where: [Using Afloat](using.md#where-things-are).
