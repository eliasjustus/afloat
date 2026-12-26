#include "covers.h"
#include "../world/folds.h"
#include <cmath>

using world::noise;

namespace {

constexpr int side = 256;

template <class F> world::Cover made(F colour)
{
    world::Cover c;
    c.side = side;
    for (auto *v : {&c.r, &c.g, &c.b})
        v->resize(size_t(side) * side);
    for (int y = 0; y < side; ++y)
        for (int x = 0; x < side; ++x)
            colour(x, y, c.r[size_t(y) * side + x], c.g[size_t(y) * side + x], c.b[size_t(y) * side + x]);
    return c;
}

} // namespace

world::Cover evening()
{
    return made([](int x, int y, float &r, float &g, float &b) {
        const float u = float(x) / side, v = float(y) / side;
        const float p = noise(u * 2.1f + 3, v * 2.6f), q = noise(u * 2.4f, v * 2.2f + 9);
        const float broad = noise(u * 3 + 3.2f * p, v * 3 + 3.2f * q + 5), fine = noise(u * 9 + 4 * q, v * 6 + 4 * p);
        const float light = .06f + .94f * std::pow(.65f * broad + .35f * fine, 1.5f);
        const float warm = world::ramp(.45f, .75f, noise(u * 1.9f + 20, v * 1.9f + 2 * broad)); // the last of the sun in a blue sky
        r = light * (.20f + .85f * warm);
        g = light * (.42f + .02f * warm);
        b = light * (1.00f - .45f * warm);
    });
}

world::Cover plain(uint32_t seed)
{
    const float hue = float(seed % 360) / 57.3f, dx = float(seed % 91), dy = float(seed % 53);
    return made([=](int x, int y, float &r, float &g, float &b) {
        const float light = .14f + .46f * (.7f * noise(x / 90.f + dx, y / 90.f) + .3f * noise(x / 26.f, y / 70.f + dy));
        r = light * (1 + .28f * std::cos(hue));
        g = light * (1 + .28f * std::cos(hue - 2.1f));
        b = light * (1 + .28f * std::cos(hue + 2.1f));
    });
}
