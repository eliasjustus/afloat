#pragma once
#include "shared.h"

// The next songs lie behind the cover of the one that plays, and look out when a hand comes near.
class Peeks {
public:
    explicit Peeks(Shared &on) : on_(on) {}
    void advance(double dt, float to, bool may); // to: as far to the right as there is room; may: they are to look out
    void arrange(float to, bool names);         // names: there is room for whose cover is held
    void leave() { last_ = -99; }               // whatever hand is there
    bool moves() const { return std::abs((near() ? 1 : 0) - out_) > .01f; }

private:
    Shared &on_;
    float edge_ = 0; // how far the first glimpse has come, never a target by itself
    float out_ = 0;                 // how far they do
    double from_ = 0, last_ = -99; // since when a hand is there, and when it last was

    bool near() const { return last_ - from_ > .12 && on_.time_ - last_ < .4; }
    float step() const; // how far the last of so many looks out
    float room(float to) const;
    std::vector<int> next(float to) const; // their places in the queue
};
