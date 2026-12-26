#pragma once
#include <vector>

namespace world {

// A cover as the world needs it: square, its colours as shown on a screen, 0 to 1. At least 64 to a side.
struct Cover {
    int side = 0;
    std::vector<float> r, g, b;
};

// A rectangle in the world's pixels.
struct Box {
    float x = 0, y = 0, w = 1, h = 1;
};

} // namespace world
