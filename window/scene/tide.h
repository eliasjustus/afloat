#pragma once
#include "../world/current.h"

// A bar that is pulled raises a wave in the river, as high as the song is loud there. The hand only pushes the water: every
// part of the wave has its own weight and drags its neighbours along. After a quick pull it runs past the hand, turns round
// there first and settles after one swing. Further off it is later and weaker. Let go it breaks.
class Tide {
public:
    struct Pull {
        bool on = false, lies = false; // the volume's lies: how high the water stands
        float from = 0, to = 0;        // where the bar stood and where it is now, in pixels
        float hand = 0;                // where along the wave
        float loud = 0;                // 0 to 1
        float length = 1, cover = 1;   // of the wave and of the cover, in pixels
    };
    void advance(float dt, const Pull &, const world::River &);
    const world::Prow *wave() const { return there_ ? &prow_ : nullptr; }

private:
    static constexpr int cells = world::Prow::cells;
    struct Part { float at = 0, v = 0, strong = 0, high = 0, quick = 0, crash = 0; }; // in covers
    std::array<Part, cells> parts_{};
    world::Prow prow_;
    bool there_ = false, on_ = false, lies_ = false;
    float due_ = 0, start_ = 0, to_ = 0, toV_ = 0, let_ = 9, hit_ = 0, hang_ = 0, loud_ = 0, quick_ = 0, cover_ = 0;
};
