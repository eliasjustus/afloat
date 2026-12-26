#pragma once
#include "cover.h"
#include <vector>

// What a cover becomes before it is water: a wide picture of folds. The cover is bent out of shape, drawn out into
// threads and read at a low angle, so that it is felt and not recognised.
namespace world {

// The folds go on this far outside the view, in shares of it, for the water to bring in.
constexpr float beyondX = .2f, beyondY = .3f;

struct Folds {
    int w = 0, h = 0;
    std::vector<float> light, soft; // of the fold, and of what lies around it
    float mean = .15f;
    int toneW = 64, toneH = 36;
    std::vector<float> tone; // the cover's own colour without its light, bent the same way; three to a place
};

Folds foldsOf(const Cover &cover, int w, int h);

// The colours the cover gives off along its rim, clockwise from the upper right corner. The coloured parts give more than
// the grey ones. Linear light; the fourth value is how much.
struct Rim {
    static constexpr int count = 256;
    float ink[count][4] = {};
    float vivid = 0; // how colourful it is as a whole
};

Rim rimOf(const Cover &cover);

float noise(float x, float y);
float ringNoise(double x, double y); // the same, coming round every 256: for what grows as long as the river runs
void blur(std::vector<float> &v, int w, int h, float rx, float ry, int times);

inline float ease(float t) { t = t < 0 ? 0 : t > 1 ? 1 : t; return t * t * (3 - 2 * t); }
inline float ramp(float from, float to, float x) { return ease((x - from) / (to - from)); }

} // namespace world
