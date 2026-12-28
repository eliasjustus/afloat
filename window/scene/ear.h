#pragma once
#include "../world/current.h"

// The music as the river feels it: a drop and a mood, from the levels of its low, middle and high tones, thirty times a
// second. What is struck the player says.
class Ear {
public:
    void hear(double low, double middle, double high);
    world::Music take(); // since it was asked last
private:
    double last_ = 0;
    double before_[64] = {}; // the last two seconds
    double low_ = 0, all_ = 0, full_ = 0, usual_ = 0;
    int looks_ = 0, since_ = 999; // since the last drop
    bool drop_ = false, heard_ = false;
};
