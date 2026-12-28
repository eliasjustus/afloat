#pragma once
#include "cover.h"
#include <array>
#include <cmath>
#include <vector>

// What moves the water. No drawing in here. Distances are in covers, a cover being as wide as it is where the song is
// alone, so that every view flows alike.
namespace world {

// What the river feels of the music.
struct Music {
    float lively = .45f; // 0 to 1
    bool drop = false;   // the beat comes back after a quiet stretch
    // Where the player knows the song: how many seconds to the nearest drop, less than 0 after it, and how much it is one.
    double to = 0;
    float hard = 0; // 0: none is near
};

// How fast the river runs. Music feeds it. Without music it runs out by itself and only turns, a pool.
class Pace {
public:
    void advance(double dt, const Music &, bool playing);
    void pour() { since_ = 0; } // the current surges for a moment

    void carry(bool words) { words_ = words; } // it goes slowly enough for them to be read on their way
    double run() const; // the river's speed
    double pool() const { return pool_; } // 1: only a pool is left

    // Before a drop the river is held back: it sinks and draws back, more and more. With the drop a wave comes in from the
    // left, and behind it the river runs again, faster for a while.
    void nears(double to, float hard); // as Music has it
    void hold(double dt, bool playing);
    float held() const { return held_; } // 0 to 1
    float back() const { return back_; } // how much of that the water runs backwards
    float surge() const { return surge_; } // 1 when the wave is there, dying away
    float crest() const { return crest_; } // of the wave, while it comes in
    bool waves() const { return waves_; }  // it is about to come, or on its way through the window
    static constexpr double lead = .16; // seconds before the drop at which it sets out at the window's left: it is seen with the beat
    static float bend(float y) { return .15f * std::sin(y * 2.3f + 1) + .08f * std::sin(y * 5.9f + 4) + .04f * std::sin(y * 13.1f); } // of its front, y in covers

private:
    bool near() const { return hard_ > 0 && to_ > -4; }
    double to_ = 0, silent_ = 0; // since something was heard
    float hard_ = 0, held_ = 0, back_ = 0, surge_ = 0, crest_ = 0;
    bool waves_ = false, broke_ = false; // broke_: it can't be called off any more
    bool words_ = false;
    double flow_ = 1, speed_ = .02, since_ = 99, pool_ = 0;
};

// A wave a hand pulls through the water, piece by piece along itself. First, for each: where it stands in pixels, how strong,
// how fast in covers a second, how high. Then: how hard it breaks, how wild it is, nothing, nothing.
struct Prow {
    static constexpr int cells = 96;
    std::array<float, cells * 8> v{};
    bool lies = false; // from side to side and going up and down, not the other way round
    float at = 0;      // where it stands at the hand
    float hand = 0;    // where on it the hand is, in pixels
    float wide = 0;    // how many pixels a cover is to it; 0: as many as the one that stands there
};

// Between the places of a field: the first of four, and how far from there.
struct Reading {
    int at;
    float x, y;
};

// The river: one body of water on a coarse grid. It has a level, and it runs downhill: the river's slope pushes all of it
// at once, its bed slows it, and what presses on it anywhere (the cover, a hand, a wave) moves the rest of it by itself. It
// is a wide one that comes from the left, and the window shows a part of it, half as wide and as high. The cover floats in
// it: the water parts before it, and a little runs on below.
class River {
public:
    explicit River(double age = 0) : way_(3 + age * .15), time_(age) {}

    static constexpr float below = .1f; // of its speed: how fast it runs on under the cover, or it would pile up before it
    float calm = .5f; // 0 lively and curling, 1 broad and slow to turn

    // What the window shows of it.
    int columns = 0, rows = 0;
    float cell = 16;           // pixels to a cell
    std::vector<float> vx, vy; // the water, in covers a second

    // All of it, four to a place: how much higher it stands than usual, the strand of it that runs there (how far below the
    // river's upper end it came in, in covers), and the water.
    int allColumns = 0, allRows = 0;
    std::vector<float> all;

    // old: where in it the view that was lies; none: all over it.
    void resize(int w, int h, Box old = {});
    void source(Box cover, bool there = true); // in the window; not there: nothing stands in the river
    // What it measures by: how many pixels wide a cover is where the song is alone. A small one beside a list doesn't make
    // another river.
    float cover() const { return unit_; }
    void push(float x, float y, float vx, float vy); // a hand drawn through it, in pixels and covers a second
    void sweep(const Prow *p) { prow_ = p; } // a wave takes it along; none: no more
    // parts: in how many equal ones what that changes comes to be seen: the first by itself, the others with show.
    void advance(float dt, const Pace &, int parts = 1);
    void show(float part); // of what is still to come
    float comes() const { return comes_; } // how fast it comes in, in covers a second
    float strand(float x, float y) const; // that is at a place of the window: all round the cover it is the one that meets it
    float runs() const { return std::max(.02f, std::abs(runs_)); } // and how fast it runs now, by which its strands are told
    float stirred() const { return stirred_; } // by a cover on its way, up to 1
    double way() const { return way_; } // how far it has come, in covers

private:
    Box art_;
    std::array<float, 2> was_{}, goes_{}; // where the cover's middle was at the last step, and its own way, in covers a second
    bool lay_ = false;                    // there was one
    bool there_ = true, settled_ = false;
    int w_ = 0, h_ = 0, steps_ = 0;
    float unit_ = 1;
    double way_, time_;
    float comes_ = 0, runs_ = 0;             // how fast it comes, and how fast its slope and its bed would have it run
    float late_ = 0, quick_ = 0;             // how long since its last step, and how fast its fastest place is
    float rest_ = 1, crest_ = 0;             // how high it stands by itself; how much higher what comes in now
    std::vector<float> u_, v_, level_;       // through the faces between the cells, and in them
    std::vector<float> uWas_, vWas_, mid_, over_;
    std::vector<Reading> from_;
    std::vector<std::array<float, 2>> far_;
    std::vector<float> uFree_, vFree_, end_; // 0: under the cover; how near the river's ends are
    std::vector<float> held_;                // how much the cover holds the water beside it
    std::vector<float> to_, eddies_;         // where all of it is going; what turns a pool
    float stirred_ = 0;                      // how much a cover on its way has stirred it: that settles soon
    struct Hand { float x = 0, y = 0, vx = 0, vy = 0, strength = 0; } hand_;
    const Prow *prow_ = nullptr;

    void size(int w, int h, int across, Box old);
    void wall();
    void settle();
    void carry(float dt);
    void slope(float dt, float pool);
    void fall(float dt);
    void look();
    void turn(const std::vector<float> &round, float much);
    void eddy(float pool);
    void drag(float dt);
    void sweep(float dt);
    float open(float x, float y, float reach) const;
};

} // namespace world
