#include "ear.h"
#include <algorithm>

void Ear::hear(double low, double middle, double high)
{
    const double now = .65 * std::max(low, last_) + .35 * std::min(low, last_);
    last_ = low;
    const double struck = std::max(0., low - floor_);
    floor_ += (low - floor_) * (low > floor_ ? .10 : .16);
    beat_ = std::max(beat_ * .86, std::min(1., 1.6 * struck));

    double before = 0;
    for (int i = 4; i < 64; ++i)
        before = std::max(before, before_[(looks_ + 64 - i) & 63]);
    before_[looks_ & 63] = now;
    ++looks_;
    ++since_;
    if (looks_ > 45 && since_ > 150 && now > .16 && now > before * 1.5 + .07) {
        drop_ = true;
        since_ = 0;
    }

    low_ += low;
    all_ += std::max({low, middle, high});
    if (looks_ % 4)
        return;
    const double full = .62 * low_ / 4 + .38 * all_ / 4;
    full_ += (full - full_) * .2;
    usual_ = heard_ ? usual_ + (full - usual_) * .012 : full;
    heard_ = true;
    low_ = all_ = 0;
}

world::Music Ear::take()
{
    const world::Music m{float(beat_), heard_ ? float(std::clamp(.8 * full_ + 1.3 * (full_ - usual_), 0., 1.)) : world::Music().lively, drop_};
    drop_ = false;
    return m;
}
