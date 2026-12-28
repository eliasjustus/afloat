#pragma once
#include "../world/world.h"
#include "ink.h"
#include "pictures.h"
#include <cmath>
#include <deque>
#include <map>
#include <vector>

// Whatever lies in the river: words, signs and pictures. Each has a place, a size and a depth. Whoever arranges them says,
// every time, which are wanted and where; they swim there, come up and go down. One that isn't wanted any more sinks, and
// the current takes it along. Nothing jumps and nothing has a box.
struct Want {
    int64_t id = 0; // stays the same as long as it is the same thing
    enum Kind { Word, Picture } kind = Word;
    Inks::Ink ink;     // of words and signs
    QString path;      // of a picture; none: a still, dark one
    uint32_t seed = 0; // what tells it from others without a picture
    float x = 0, y = 0, w = 0, h = 0; // left, middle, width and height, in the river's pixels
    float deep = 0, show = 1;         // 0 on top, 1 at the ground
    float r = .95f, g = .955f, b = .965f;
    bool drifts = false; // this movement alone needs no extra frames
    bool lit = false;    // under the hand: it comes up and grows a little
    float swell = .07f;  // this much
    float quick = 14;    // how fast it follows; over 100 at once
    float wait = 0;      // seconds before it comes up
    float leaves = 0;    // how fast it is gone, a second; 0: as it sinks
    int over = 0;        // what is drawn later lies over it
    float letters = 0;   // how high its writing is, if it isn't as high as its picture says
    float rise = .92f;   // how much of its depth it leaves under the hand
    float shade = 0;     // of a picture: from here on, 0 to 1 across, it looks out from under another one
    float shine = 1;     // of a picture: how bright it is
    float edge = 0;      // more than 0: a picture larger than this many pixels is drawn from its large copy
};
using Wants = std::deque<Want>; // one that is there stays where it is when more come: whoever arranges them holds on to some

struct Thing : Want {
    float X = 0, Y = 0, S = 0; // where it is: left, middle, height
    float D = 1, V = 0, L = 0, B = 1; // how deep, how much of it is seen, how lit, how bright
    bool wanted = true;
    float vx = 0, vy = 0, vs = 0, aspect = 1;
    double born = 0;
};

class Things {
public:
    Inks inks;
    Pictures pictures;
    bool still = false; // all is where it belongs at once, and gone at once

    std::string open(); // what is wrong, or nothing
    void close();

    // near: about how large a usual thing is, by which small ways are measured (a pixel of a usual window).
    // unit: how large a pixel of a usual window is here, by which what lies deep is blurred.
    void advance(double dt, const Wants &, const world::River &, float near, float unit = 1);
    // A new one begins here, and not where it is wanted first.
    struct From { float left = 0, middle = 0, height = 0, deep = 1, show = 0; };
    void start(int64_t id, const From &);
    bool has(int64_t id) const { return all_.count(id); }
    void paint(world::World &, int from = -99, int to = 99); // what lies between these two, one over the other; over the water, into the same framebuffer and viewport

    const std::map<int64_t, Thing> &all() const { return all_; }
    bool moves() const; // something is on its way that an eye follows
    void settle(); // all is where it is wanted

private:
    world::Program program_, told_; // the second for coarse water, made when it is first needed
    bool toldFails_ = false;
    GLuint points_ = 0, buffer_ = 0;
    std::map<int64_t, Thing> all_;
    std::vector<float> rows_;
    double time_ = 0;
    float near_ = 1, unit_ = 1;
};

// The water's way at a place, in pixels a second.
void currentAt(const world::River &, float x, float y, float &vx, float &vy);

// How anything follows: which part of the way it goes in this time, and how it swings in without passing the place.
inline float toward(float dt, float rate) { return 1 - std::exp(-dt * rate); }
inline double toward(double dt, double rate) { return 1 - std::exp(-dt * rate); }
inline void spring(float &x, float &v, float to, float quick, float dt)
{
    const float e = std::exp(-quick * dt), d = x - to, t = (v + quick * d) * dt;
    v = (v - quick * t) * e;
    x = to + (d + t) * e;
}
