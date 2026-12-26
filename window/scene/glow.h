#pragma once
#include "shared.h"

// What lies in the river changes its light: what a hand holds gives off its colours, and round words that stand clear it is
// calmer.
class Glow {
public:
    explicit Glow(Shared &on) : on_(on) {}
    void holds(float dt, const Thing *);            // nothing: what glowed goes out
    void holds(float dt, const world::Box &);       // a place, which gives off the song's own
    void calms(const world::Box &line, float deep); // the song's line, and how far it has gone down

private:
    Shared &on_;
    float much_ = 0; // how much what is held gives off
    int64_t what_ = 0;
    std::vector<float> calm_;
};
