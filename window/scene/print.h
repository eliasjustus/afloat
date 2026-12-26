#pragma once
#include "../world/cover.h"
#include <QColor>
#include <array>

// What a cover prints on the song's line: how its threads fold and in which colours they run. Measured from the picture
// alone, so the same cover always gives the same line. Taken over from the player before Afloat, number by number.
struct Print {
    static constexpr int grid = 62, bands = 32;
    std::array<double, grid> relief{}; // how rough and light it is from left to right
    double density = .5, colour = .15, phase = 7;
    QColor pigment{0xc8, 0x8e, 0x92}, ink{0xff, 0xd3, 0xcb}; // its strongest colour, and that of what isn't heard yet

    std::array<float, bands> profile{};
    float lattice = 0, ruling = 0, calm = 0, etched = 0, curved = 0; // drawn as a grid, in lines, plain, scratched, in rings
    float period = 0, bias = 0, slant = 0;

    Print() = default;
    explicit Print(const world::Cover &);
    double hue() const;
    double strength() const;
    QColor heard() const; // the middle of what was heard, for whatever else is on

private:
    void measure(const world::Cover &);
    void read(const world::Cover &);
};
