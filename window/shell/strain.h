#pragma once
#include <algorithm>
#include <string_view>

// How much of the river a computer can keep up with. The window says now and then how long some of its pictures took. Where
// that is nearly all the time there is, less of it is drawn, and more again once there is room for it.
class Strain {
public:
    struct Level { float sheets, paint; double each, most; }; // see World::Detail; and how many pictures a second at most
    static constexpr Level levels[] = {{1, 1, 1 / 20., 1000}, {1, 1, 1 / 20., 60}, {.5f, .5f, 1 / 20., 60}, {.5f, .5f, 1 / 20., 30}, {.34f, .34f, 1 / 10., 15}};
    static constexpr int last = int(std::size(levels)) - 1;

    const Level &level() const { return levels[at_]; }

    // The processor draws, there is no graphics card: that is hard work whatever the clock says.
    void drawnBy(std::string_view card)
    {
        for (const std::string_view s : {"llvmpipe", "softpipe", "swrast", "SwiftShader", "Software"})
            if (card.find(s) != card.npos) {
                at_ = last;
                fixed_ = true;
            }
    }

    // Before the first picture the river runs in: how much of a second's time a second of it takes. True as in took.
    bool begins(double busy)
    {
        if (fixed_ || busy < .6 || at_ == last)
            return false;
        at_ = busy > 2.4 ? last : std::max(at_ + 1, 2);
        return true;
    }

    // Whether the picture at this time is one of those that are timed, while it draws so many a second. Few of them, because
    // little goes on, say nothing; few because no more are allowed do.
    bool looks(double now, double rate) const { return !fixed_ && now >= from_ && rate >= std::min(level().most, 20.); }

    // How long its water and its painting took, and how long ago the one before it was. True: the level is another one now.
    bool took(double now, double water, double paint, double passed)
    {
        water_ += water;
        paint_ = pictures_ ? std::min(paint_, paint) : paint; // one that had to wait for the desktop says nothing
        passed_ += passed;
        ++pictures_;
        if (passed_ < .4 || (pictures_ < 8 && passed_ < 1))
            return false;
        const double busy = (water_ + paint_ * pictures_) / passed_;
        const bool many = pictures_ > passed_ * (levels[1].most + 5);
        rest();
        if (busy > .8) {
            from_ = now + .3;
            if (++over_ < 2 || at_ == last)
                return false;
            if (now - eased_ < 60)
                wait_ = std::min(wait_ * 2, 1800.);
            return go(std::min(at_ + (busy > 1.2 || (!at_ && !many) ? 2 : 1), last), now);
        }
        over_ = 0;
        from_ = now + 3;
        if (busy > .15 || !at_ || now - changed_ < wait_)
            return false;
        eased_ = now;
        return go(at_ - 1, now);
    }
    void rest() { water_ = paint_ = passed_ = 0, pictures_ = 0; } // it draws less often now, which says nothing

private:
    int at_ = 0, over_ = 0, pictures_ = 0;
    bool fixed_ = false;
    double water_ = 0, paint_ = 0, passed_ = 0, from_ = 2, changed_ = 0, eased_ = -100, wait_ = 20;

    bool go(int to, double now)
    {
        at_ = to;
        over_ = 0;
        changed_ = now;
        from_ = now + .5;
        return true;
    }
};
