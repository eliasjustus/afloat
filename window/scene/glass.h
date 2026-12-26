#pragma once
#include "../world/world.h"

// The bottle and the sheet from it. Both are of the river's own metal: they take its light, what lies around them is seen in
// them, and the water rises to the bottle where it lies.
class Glass {
public:
    struct Bottle {
        float x = 0, y = 0, turn = 0, along = 0; // its middle, how it is turned, how long it is; in pixels
        float seen = 0, lit = 0;                 // lit: by a hand
        float water = 1;                         // how far below its middle the water stands, in its lengths; 1: it is out of it
        float cork = 0, slides = 0;              // how far the cork is off, and the paper out
        float slope = 0, stirs = 0;              // how the water leans there, and how much it is stirred
        bool paper = true;                       // there is one in it
    };
    struct Paper {
        float x = 0, y = 0, turn = 0;      // the middle of its upper edge
        float w = 0, h = 0, roll = 0;      // h: as far as it is unrolled, with the roll
        float seen = 0;
    };
    // Where the middle of the paper is in the bottle, in its lengths, and how large that is.
    static constexpr float inside = -.17f, outside = .73f, rolled = .40f, thick = .062f;

    std::string open();
    void close();
    void paint(world::World &, const Bottle &, const world::Colour &ink, const world::Colour &accent, float unit, double time);
    void paint(world::World &, const Paper &, const world::Colour &ink, const world::Colour &accent, float unit);

private:
    world::Program bottle_, paper_;
    GLuint points_ = 0;
    void begin(world::World &, world::Program &, float seen, const world::Colour &ink, const world::Colour &accent, float unit);
    void end();
};
