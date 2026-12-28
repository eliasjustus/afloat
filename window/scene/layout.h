#pragma once
#include "../world/cover.h"
#include <array>

// Where one is. Everything but Home lies beside the song that plays. Mine: the likes and the lists, by name. Who: who the
// listener is at SoundCloud. Sound: how songs sound. Keys: what they do. Sources: where the music comes from. Folder and
// Source: the listener's own music, and any other one of them. Another: where one is added that isn't there by name.
// Into: which playlist a song goes into, or what a new one is called.
enum class Place { Home, Mine, Likes, Inside, Next, Words, Settings, Sound, Search, Who, Keys, Sources, Folder, Source, Server, Self, Another, Into };

// Where everything belongs in a view, in its pixels, taken over from the player before Afloat: alone, the names lie beside
// the cover or below it, whichever leaves it more room; with a list open the cover stays at its edge with everything of the
// song below it; in a narrow view the song is a small head above the list.
struct Layout {
    float w = 0, h = 0;
    float s = 1;                   // everything is so much larger than in a view of up to 1902 by 1062
    float k = 1;                   // the same, and smaller in small ones: of gaps and the like
    bool beside = true;            // the names, or the list, lie beside the cover
    bool folded = false;           // the song is a head above the list
    bool bends = false;            // there is room for a list along a bend

    world::Box art, title, artist, heart, line, elapsed, total;
    enum { Shuffle, Back, Play, Forth, Repeat };
    std::array<world::Box, 5> signs;
    world::Box volume, rail;       // all of it, and what one sets it on
    world::Box note;               // what there is to say
    world::Box search, gear;       // the line at the top, seen while somebody is there
    float titleSize = 0, leastTitle = 0, artistSize = 0, small = 0, sign = 0; // of letters and signs
    float room = 0;                // how far up a title of two lines may reach
    bool wideSearch = true;        // the search has room for words

    world::Box rows;               // where a list lies; its rows run on under everything above and below
    bool narrow = false;
    bool raised = false;           // nothing plays yet: the search stands large above it all
    bool threads = false;          // alone there is room for all that can be set round the song
};
Layout layoutOf(float w, float h, bool home, float scale = 1); // scale: how large the desktop wants things

// How a list lies in the water: what one is at stands above it, and the further a row is from there, the deeper it lies,
// the smaller it is and the closer to the next one.
class Ladder {
public:
    // pitch: from row to row; more: what the one in hand has beyond that; up, down: how far it is into the deep there; all in
    // pixels. steep: it goes down hardly at first and then more and more, and that far away is the ground.
    void set(float pitch, float more, float up, float down, float step, bool steep);
    float at(double away) const; // its middle, from the one in hand
    float deep(float y) const;   // 0 to 1, that far from the one in hand

private:
    struct Side { std::array<float, 181> way{}; float far = 0, step = 0; } up_, down_;
    bool steep_ = false;
    float pitch_ = 1, more_ = 0;
};
float smaller(float deep);  // a row that lies so deep
float opened(double away);  // 1: the one in hand

// Where the row in hand stands and where a heading does. further: how far down the list one is, in rows.
struct Dive {
    float unit = 1, open = 0, focus = 0;
    float cover = 0, words = 0, right = 0;         // the covers' right edge, where names begin and end
    float name = 0, base = 0, about = 0, signs = 0; // of a heading: its size, its base line, the line below it, its signs' middle
};
Dive diveOf(const Layout &, double further, bool heading);

// The keys: lines at one distance and of one size, all of them at once where there is room.
struct Chart {
    float first = 0, last = 0, apart = 0, size = 0; // where the first line stands and where the last may, their distance and their letters
    float over = 0;                                 // so much doesn't fit and passes by
};
Chart chartOf(const Layout &, int lines);

// Along a bend of the river: the near one large, the later ones further down the river, those before it gone off with it.
struct Berth { float x = 0, y = 0, side = 0, deep = 0, show = 0; };
Berth bend(const Layout &, double away);

// On the playlists page the song plays across the foot of the window.
Layout playlists(float w, float h, float scale);
