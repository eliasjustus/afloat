#pragma once
#include "../world/world.h"
#include <array>
#include <string>
#include <vector>

// Threads in the river, out of the same cloth as the song's line (see Strand): four strands each, twisted round each other.
class Threads {
public:
    // way: from, two points that bend it, to; pulse: where a light runs along it, 0 to 1; frays: at its beginning (less
    // than 0) or its end; grown: how much of it is there, from its beginning.
    struct Thread { std::array<float, 8> way{}; float lit = 0, pulse = -9, show = 1, seed = 0, frays = 0, grown = 1; };
    struct Look { std::array<float, 3> lit{}, other{}, ink{}; float scale = 1, day = 0; }; // ink: where the water is light; day: how light, less than 0 where words on it are light too

    std::string open(); // what is wrong, or nothing
    void close();
    void advance(double dt, std::vector<Thread>, const Look &);
    void paint(world::World &);

private:
    world::Program program_;
    GLuint points_ = 0, buffer_ = 0;
    std::vector<Thread> all_;
    Look look_;
    double time_ = 0;
};
