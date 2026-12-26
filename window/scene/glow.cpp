#include "glow.h"
#include "ids.h"
#include <algorithm>
#include <cmath>

using world::Box;
using world::ramp;

void Glow::holds(float dt, const Box &b)
{
    what_ = handId;
    much_ += (1 - much_) * float(toward(double(dt), 1 / .30));
    on_.world_.leak(b, much_, 0, -1, on_.colour_);
}

void Glow::holds(float dt, const Thing *t)
{
    if (t && t->id != what_) {
        what_ = t->id;
        much_ = 0;
    }
    much_ += ((t ? 1 : 0) - much_) * float(toward(double(dt), t ? 1 / .30 : 1 / .06));
    if (!t)
        return on_.world_.leak({}, 0, 0, -1, {});
    const bool picture = t->kind == Want::Picture;
    const float wide = t->S * t->aspect, high = t->kind == Want::Word ? (t->letters > 0 ? t->letters : t->S * .4f) * t->S / t->h : t->S;
    const Pictures::Lies p = picture ? on_.things_.pictures.find(t->path, false) : Pictures::Lies{};
    if (picture && p.layer < 0)
        return on_.world_.leak({}, 0, 0, -1, {});
    const float grow = picture ? .30f * wide : 9 * on_.l_.s;
    on_.world_.leak({t->X - grow, t->Y - high / 2 - grow, wide + 2 * grow, high + 2 * grow}, much_ * (picture ? .9f : .55f), p.layer < 0 ? 0 : on_.things_.pictures.texture(false), p.layer, on_.colour_);
}

void Glow::calms(const Box &line, float deep)
{
    const int n = on_.world_.quietColumns(), rows = world::World::quietRows;
    const float cw = on_.l_.w / float(n), ch = on_.l_.h / float(rows), k = on_.l_.k;
    calm_.assign(size_t(n) * rows, 0);
    const auto lay = [&](const Box &b, float much, float soft) {
        if (much < .03f)
            return;
        for (int j = std::max(0, int((b.y - soft) / ch)); j <= std::min(rows - 1, int((b.y + b.h + soft) / ch)); ++j)
            for (int i = std::max(0, int((b.x - soft) / cw)); i <= std::min(n - 1, int((b.x + b.w + soft) / cw)); ++i) {
                const float x = (float(i) + .5f) * cw, y = (float(j) + .5f) * ch;
                const float dx = std::max({0.f, b.x - x, x - b.x - b.w}), dy = std::max({0.f, b.y - y, y - b.y - b.h});
                float &m = calm_[size_t(j) * n + i];
                m = std::max(m, much * (1 - ramp(0, soft, std::hypot(dx, dy))));
            }
    };
    for (const auto &[id, t] : on_.things_.all())
        if (t.kind == Want::Word) {
            const float high = (t.letters > 0 ? t.letters : t.S * .42f) * t.S / t.h;
            lay({t.X, t.Y - high / 2, t.S * t.aspect, high}, t.V * (1 - t.D) * (.80f + .15f * t.L), (64 + 20 * t.L) * k);
        }
    if (deep < .9f)
        lay(line, .9f * (1 - deep), 66 * k);
    std::vector<uint8_t> map(calm_.size());
    std::transform(calm_.begin(), calm_.end(), map.begin(), [](float v) { return uint8_t(v * 255); });
    on_.world_.quiet(map);
}
