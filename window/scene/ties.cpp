#include "ties.h"
#include <algorithm>
#include <cmath>

using world::ramp;

void Ties::tie(int key, const Hold &from, const Hold &to, float lit, bool loose, float show)
{
    const float usual = std::hypot(to.x - from.x, to.y - from.y) * .42f;
    Tied &t = tied_[key];
    t.aims = {from.x, from.y, from.dx, from.dy, from.far > 0 ? from.far : usual, to.x, to.y, to.dx, to.dy, to.far > 0 ? to.far : usual};
    t.to = {lit, show, loose};
    t.used = true;
}

void Ties::swim(Tied &t, double changed, float dt)
{
    const bool fresh = t.since < 0 || t.show <= 0;
    if (fresh)
        t.since = on_.time_;
    const float e = on_.still ? 0 : std::exp(-dt * 9);
    const double since = on_.time_ - changed;
    for (size_t i = 0; i < t.aims.size(); ++i)
        if (fresh || on_.still) {
            t.at[i] = t.aims[i];
            t.v[i] = 0;
        } else {
            const float quick = since < 1.2 ? 8.5f : 15, off = t.at[i] - t.aims[i], q = (t.v[i] + quick * off) * dt, less = std::exp(-quick * dt);
            t.v[i] = (t.v[i] - quick * q) * less;
            t.at[i] = t.aims[i] + (off + q) * less;
        }
    t.lit = t.to.lit + (t.lit - t.to.lit) * e;
    t.loose = float(t.to.loose) + (t.loose - float(t.to.loose)) * e;
    t.show = t.to.show + (t.show - t.to.show) * (fresh ? 0 : e);
    if (since > .46 && since < .52 && t.told != changed) {
        t.told = changed;
        on_.world_.drip(t.at[0], t.at[1], .5f);
    }
    t.pulse = since < .55 && !t.to.loose && !on_.still ? 1 - float(since / .5) : -9; // on its way to what is another now
}

void Ties::advance(float dt, const std::array<float, 3> &lit, const std::array<float, 3> &other)
{
    std::vector<Threads::Thread> all;
    const float s = on_.l_.s;
    for (auto i = tied_.begin(); i != tied_.end();) {
        Tied &t = i->second;
        const auto changed = changed_.find(i->first);
        if (t.used)
            swim(t, changed == changed_.end() ? -99 : changed->second, dt);
        else
            t.show = on_.still ? 0 : t.show - dt * 5;
        if (t.show <= .01f && !t.used) {
            i = tied_.erase(i);
            continue;
        }
        const auto &a = t.at;
        const auto in = [&](float x) { return std::clamp(x, 5 * s, on_.l_.w - 5 * s); };
        const float grown = on_.still ? 1 : std::clamp(float(on_.time_ - t.since) / .45f, 0.f, 1.f);
        all.push_back({{a[0], a[1], in(a[0] + a[2] * a[4]), a[1] + a[3] * a[4], in(a[5] + a[7] * a[9]), a[6] + a[8] * a[9], a[5], a[6]}, t.lit, t.pulse, t.show, float(i->first) * 1.37f, -t.loose, t.used ? grown : std::min(grown, t.show)});
        t.used = false;
        ++i;
    }
    const world::World::Day &day = on_.world_.day();
    const float dark = ramp(.35f, .65f, day.dark), pale = ramp(.35f, .65f, day.much) * (1 - ramp(0, .35f, day.dark)); // light water, light words
    std::array<float, 3> ink = day.accent;
    for (size_t i = 0; pale > 0 && i < 3; ++i)
        ink[i] = on_.colour_[i] + (on_.ink_[i] - on_.colour_[i]) * .45f;
    threads_.advance(on_.still ? 0 : dt, std::move(all), {lit, other, ink, s, dark - pale});
}

int Ties::loose() const
{
    return int(std::count_if(tied_.begin(), tied_.end(), [](const auto &t) { return t.second.loose > .5f; }));
}
