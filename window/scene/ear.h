#pragma once
#include "../world/current.h"

// The music as the river feels it: a beat, a drop and a mood, from the levels of its low, middle and high tones, thirty
// times a second. The low ones are hardly ever still, so a beat is what stands out of what was there before it.
class Ear {
public:
    void hear(double low, double middle, double high);
    world::Music take(); // since it was asked last
private:
    double floor_ = 0, last_ = 0, beat_ = 0;
    double before_[64] = {}; // the last two seconds
    double low_ = 0, all_ = 0, full_ = 0, usual_ = 0;
    int looks_ = 0, since_ = 999; // since the last drop
    bool drop_ = false, heard_ = false;
};
