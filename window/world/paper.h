#pragma once
#include "cover.h"
#include <array>

namespace world {

using Colour = std::array<float, 3>; // as shown on a screen, 0 to 1

// A light river is printed in its cover's own colours: its main colour at its own lightness, a second one running through
// it, and lettering in its darkest or in a light ink, whichever reads. No colour is averaged out of others: every one is
// found on the cover. Taken over from the player before Afloat, number by number.
struct Paper {
    bool on = false;       // not of a dark cover: that has its colours in the river it has
    bool darkInk = false;
    Colour stock{}, second{}, ink{}, accent{};
};

Paper paperOf(const Cover &);
float contrast(const Colour &, const Colour &);

} // namespace world
