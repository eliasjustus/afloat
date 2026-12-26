#pragma once
#include "../world/cover.h"
#include <cstdint>

// What the river runs out of when there is no picture.
world::Cover evening();            // before the first song: folds in the colours of a clear one
world::Cover plain(uint32_t seed); // of a song without a cover, always the same
