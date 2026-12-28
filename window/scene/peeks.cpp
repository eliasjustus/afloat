#include "peeks.h"
#include "ids.h"
#include <algorithm>
#include <cmath>

using world::ease;
using world::ramp;

float Peeks::step() const { return std::clamp(on_.source_.w / 19, 5 * on_.l_.s, 26 * on_.l_.s); }
float Peeks::room(float to) const { return std::max(0.f, to - on_.source_.x - on_.source_.w - 2 * on_.l_.s); }

void Peeks::advance(double dt, float to, bool may)
{
    const world::Box &c = on_.source_;
    if (on_.inside_ && may && holds({c.x, c.y, c.w + room(to) * out_, c.h}, on_.px_, on_.py_)) {
        if (on_.time_ - last_ > .4)
            from_ = on_.time_;
        last_ = on_.time_;
    }
    edge_ += ((may ? .55f : 0) - edge_) * float(on_.still ? 1 : toward(dt, 8));
    out_ += ((near() ? 1 : 0) - out_) * float(on_.still ? 1 : toward(dt, near() ? 6 : 8));
}

// The next three, and round to the first where the list begins again: without what was added to it or came by itself.
std::vector<int> Peeks::next(float to) const
{
    const auto &q = on_.player_.queue();
    const int n = int(q.size()), at = on_.player_.at(), most = std::min(3, int(room(to) / step()));
    const bool round = on_.player_.now().repeat == "all" && (on_.player_.like().isEmpty() || !on_.player_.now().autoplay);
    std::vector<int> v;
    if (at < 0)
        return v;
    const bool similar = q[size_t(at)].why == Player::Similar;
    for (int i = at + 1; i < n && int(v.size()) < most && (similar || !round || q[size_t(i)].why != Player::Similar); ++i)
        v.push_back(i);
    for (int i = 0; round && i < at && int(v.size()) < most; ++i)
        if (q[size_t(i)].why == Player::Chosen)
            v.push_back(i);
    return v;
}

// The next songs lie behind the one that plays, and look out when a hand comes near.
void Peeks::arrange(float to, bool names)
{
    const float shown = edge_ + (1 - edge_) * out_;
    if (shown < .01f)
        return;
    const float s = on_.l_.s, edge = on_.source_.x + on_.source_.w, y = middle(on_.source_);
    const std::vector<int> all = next(to);
    float before = edge;
    for (int i = 0; i < int(all.size()); ++i) {
        const Player::Entry &e = on_.player_.queue()[size_t(all[size_t(i)])];
        const int64_t id = peekId + int64_t(e.id % 500);
        const float side = on_.source_.w - 2 * std::max(2 * s, on_.source_.w / 32) * float(i + 1), far = ease(std::clamp(shown * 1.25f - .125f * float(i), 0.f, 1.f));
        const bool held = on_.over_ == id;
        const float right = edge + step() * float(i + 1) * far - 2 * s * (1 - far) + (held ? std::min(step() * .4f, 9 * s) : 0);
        Want &c = on_.cover(id, e.key, right - side / 2, y, side, 0, ramp(0, .12f, shown));
        c.shade = std::clamp((before - right + side) / side, .001f, 1.f);
        c.over = -1 - i;
        c.drifts = true; // the approach already wakes the scene
        c.quick = on_.things_.has(id) ? 24 : 60;
        c.swell = 0;
        if (out_ > .5f) {
            on_.spot(c, Act::Peek, all[size_t(i)], "Play " + named(on_.player_.song(e.key)), {before, y - side / 2, std::max(1.f, right - before), side});
            on_.spots_.back().entry = e.id;
        }
        before = right;
        if (held && near() && names)
            on_.line(peekNameId + int64_t(e.id % 90), "Next: " + named(on_.player_.song(e.key)), plain(std::max(on_.l_.small, 12 * s), 500), on_.l_.note.x, middle(on_.l_.note), std::min(on_.l_.note.w * (on_.l_.beside ? 1.3f : 1), on_.l_.w - on_.l_.note.x - 8 * s)).quick = 12;
    }
}
