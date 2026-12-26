#include "print.h"
#include <algorithm>
#include <cmath>
#include <cstdint>
#include <numeric>
#include <vector>

namespace {

constexpr int side = 64, cells = side * side;
float unit(float x) { return std::clamp(x, 0.f, 1.f); }
float ramp(float a, float b, float x)
{
    const float u = unit((x - a) / (b - a));
    return u * u * (3 - 2 * u);
}
int byte(float v) { return std::clamp(int(std::lround(v * 255)), 0, 255); }

} // namespace

Print::Print(const world::Cover &c)
{
    if (c.side < 1)
        return;
    measure(c);
    read(c);
}

double Print::hue() const { return colour < .014 ? (density < .28 ? .596 : .087) : std::max(0., double(pigment.hsvHueF())); }
double Print::strength() const { return colour < .014 ? .2 : std::clamp(.42 + colour * 2.9, .35, .94); }

QColor Print::heard() const
{
    const double h = hue() + .03;
    return QColor::fromHsvF(float(h - std::floor(h)), float(std::min(.54, strength() * .62)), 1);
}

void Print::measure(const world::Cover &cover)
{
    std::array<double, grid> above{};
    double sum = 0, cx = 0, cy = 0, red = 0, green = 0, blue = 0;
    density = colour = 0;
    for (int y = 0; y < grid; ++y)
        for (int x = 0; x < grid; ++x) {
            const size_t at = size_t((2 * y + 1) * cover.side / (2 * grid)) * size_t(cover.side) + size_t((2 * x + 1) * cover.side / (2 * grid));
            const int r = byte(cover.r[at]), g = byte(cover.g[at]), b = byte(cover.b[at]);
            const double light = (r + g + b) / 765., full = (std::max({r, g, b}) - std::min({r, g, b})) / 255.;
            const double weight = std::max(.00002, std::pow(full, 2.4)) * (.45 + light);
            red += r * weight;
            green += g * weight;
            blue += b * weight;
            sum += weight;
            cx += x * weight;
            cy += y * weight;
            density += light;
            colour += full;
            if (x && y)
                relief[size_t(x)] += (.60 * (std::abs(light - above[size_t(x) - 1]) + std::abs(light - above[size_t(x)])) + .40 * light) / grid;
            above[size_t(x)] = light;
        }
    density /= grid * grid;
    colour /= grid * grid;
    phase = (cx * 10 + cy * 6) / (sum * grid) + colour * 10;
    relief[0] = relief[1];
    const double mean = std::accumulate(relief.begin(), relief.end(), 0.) / grid;
    for (double &v : relief)
        v = std::clamp((v - mean) * 1.8, -1., 1.);
    if (colour < .014) {
        pigment = density < .3 ? QColor(0x47, 0x44, 0x50) : QColor(0x4b, 0x40, 0x3c);
        ink = density < .3 ? QColor(0xec, 0xeb, 0xec) : QColor(0xef, 0xde, 0xcb);
        return;
    }
    const double most = std::max({red, green, blue});
    const auto dye = [&](double power, int scale, int least) {
        const auto v = [&](double c) { return qRound(std::pow(c / most, power) * scale + least); };
        return QColor(v(red), v(green), v(blue));
    };
    pigment = dye(1.43, 96, 9);
    ink = dye(1, 99, 154);
}

// The hand it was drawn with: from the lines, rings and scratches of a small copy.
void Print::read(const world::Cover &cover)
{
    std::array<float, cells> field{};
    float sum = 0, square = 0, chroma = 0, shadow = 0, white = 0, lightX = .5f, momentsX = 0;
    for (int i = 0; i < cells; ++i) {
        const int x = i % side, y = i / side, x0 = x * cover.side / side, x1 = std::max(x0 + 1, (x + 1) * cover.side / side), y0 = y * cover.side / side, y1 = std::max(y0 + 1, (y + 1) * cover.side / side);
        float r = 0, g = 0, b = 0;
        for (int v = y0; v < y1; ++v)
            for (int u = x0; u < x1; ++u) {
                const size_t at = size_t(v) * size_t(cover.side) + size_t(u);
                r += cover.r[at];
                g += cover.g[at];
                b += cover.b[at];
            }
        const float n = float((x1 - x0) * (y1 - y0));
        r /= n;
        g /= n;
        b /= n;
        chroma += (std::max({r, g, b}) - std::min({r, g, b})) / cells;
        const float light = .25f * r + .61f * g + .14f * b;
        field[size_t(i)] = light;
        shadow += (light < .14f) / float(cells);
        white += (light > .76f) / float(cells);
        sum += light;
        square += light * light;
        momentsX += (float(x) + .5f) * light * light;
    }
    const float exposure = sum / cells, contrast = std::sqrt(std::max(0.f, square / cells - exposure * exposure));
    if (square > .01f)
        lightX = unit(momentsX / (side * square));

    float xx = 0, xy = 0, yy = 0, edges = 0, radial = 0, grit = 0, gridX = 0, gridY = 0, weight = 0, midX = 0, midY = 0, inertia = 0;
    for (int y = 1; y < side - 1; ++y)
        for (int x = 1; x < side - 1; ++x) {
            const size_t i = size_t(y * side + x);
            const float u = float(x) + .5f - side / 2, v = float(y) + .5f - side / 2;
            const float dx = field[i + 1] - field[i - 1], dy = field[i + side] - field[i - side];
            xx += dx * dx;
            xy += dx * dy;
            yy += dy * dy;
            grit += std::abs((field[i + 1] + field[i - 1] + field[i + side] + field[i - side]) * .25f - field[i]);
            const float energy = dx * dx + dy * dy, a = dx * dx - dy * dy, b = 2 * dx * dy, scale = 1 / std::max(.0001f, energy);
            edges += std::sqrt(energy);
            gridX += (a * a - b * b) * scale; // upright and lying lines help each other here, others don't
            gridY += 2 * a * b * scale;
            const float value = exposure < .5f ? field[i] : 1 - field[i], mark = value * value;
            weight += mark;
            midX += u * mark;
            midY += v * mark;
            inertia += (u * u + v * v) * mark;
            radial += std::abs(u * dx + v * dy) / std::sqrt(u * u + v * v);
        }
    constexpr float count = (side - 2) * (side - 2);
    const float detail = edges / count, fleck = grit / count;
    radial /= std::max(.01f, edges);
    const float direction = unit(std::sqrt((xx - yy) * (xx - yy) + 4 * xy * xy) / std::max(.001f, xx + yy)), axis = .5f * std::atan2(2 * xy, xx - yy);
    const float order = unit(std::sqrt(gridX * gridX + gridY * gridY) / std::max(.001f, xx + yy));
    float alone = 0;
    if (weight > 1) {
        const float away = (midX * midX + midY * midY) / weight, radius = std::sqrt(std::max(0.f, (inertia - away) / weight)) / side;
        alone = (1 - ramp(.16f, .29f, radius)) * ramp(.68f, .88f, std::max(shadow, white));
    }
    const float graphite = ramp(.135f, .21f, detail) * (1 - ramp(.045f, .18f, chroma)) * ramp(.04f, .28f, white) * (1 - ramp(.10f, .40f, order));
    const float range = std::max(.18f, 3 * contrast);
    for (float &v : field)
        v = unit((v - exposure) / range + .49f);
    const float rough = fleck / std::max(.054f, contrast), scored = ramp(.15f, .29f, rough) * ramp(.45f, .80f, detail / std::max(.065f, contrast));
    const float orbit = ramp(.66f, .733f, radial) * ramp(.02f, .063f, detail) * (1 - .67f * ramp(.105f, .20f, detail));
    const float facets = scored * (1 - orbit) * (1 - .90f * graphite);
    const float inked = std::max(scored, ramp(.065f, .158f, detail) * (.49f + .51f * ramp(.085f, .28f, rough)));
    const float air = (1 - ramp(.055f, .134f, detail)) * (1 - orbit) * (1 - facets) * (1 - .88f * alone);

    const float trust = ramp(.024f, .115f, contrast);
    if (trust <= 0)
        return;
    std::array<float, side - 1> across{}, down{};
    std::array<float, side> mass{};
    for (int y = 0; y < side; ++y)
        for (int x = 0; x < side; ++x) {
            const size_t i = size_t(y * side + x);
            mass[size_t(x)] += field[i] - .49f;
            if (x + 1 < side)
                across[size_t(x)] += std::abs(field[i + 1] - field[i]);
            if (y + 1 < side)
                down[size_t(y)] += std::abs(field[i + side] - field[i]);
        }
    struct Result { float score = 0, period = 0; };
    const auto regular = [](const std::array<float, side - 1> &lines) -> Result { // narrow ridges that come back evenly
        const float mean = std::accumulate(lines.begin(), lines.end(), 0.f) / float(lines.size());
        float energy = 0;
        for (float v : lines)
            energy += (v - mean) * (v - mean);
        if (mean < .001f || energy < .001f)
            return {};
        const float deviation = std::sqrt(energy / float(lines.size())), gate = mean + .7f * deviation;
        int peaks = 0;
        bool inside = false;
        for (float v : lines) {
            peaks += v > gate && !inside;
            inside = v > gate;
        }
        if (peaks < 3)
            return {};
        float best = 0, period = 0;
        for (size_t lag = 3; lag <= 20; ++lag) {
            float alike = 0;
            for (size_t i = 0; i + lag < lines.size(); ++i)
                alike += (lines[i] - mean) * (lines[i + lag] - mean);
            if (alike / energy > best) {
                best = alike / energy;
                period = float(lag) / side;
            }
        }
        return {ramp(.68f, 1.65f, deviation / mean) * ramp(.18f, .67f, best) * ramp(2, 4, float(peaks)), period};
    };
    const Result x = regular(across), y = regular(down);
    lattice = trust * std::sqrt(x.score * y.score) * (.78f + .22f * order);
    ruling = trust * std::max(x.score, y.score) * (1 - .78f * lattice);
    period = x.score >= y.score ? x.period : y.period;
    calm = trust * air * (1 - lattice) * (1 - ruling);
    const float arc = ramp(.676f, .767f, radial) * ramp(.024f, .079f, detail) * (1 - .67f * order);
    curved = trust * std::max({orbit, arc, .81f * alone}) * (1 - .84f * lattice);
    const float nib = ramp(.25f, .80f, inked) * (.66f + .34f * direction);
    etched = trust * std::max(nib, .87f * graphite) * (1 - .81f * curved) * (1 - .74f * lattice) * (1 - .57f * calm);
    bias = trust * std::clamp((lightX - .5f) * 2.8f, -.7f, .7f);
    slant = trust * std::sin(2 * axis) * direction;
    float mean = 0;
    for (int i = 0; i < bands; ++i) {
        const size_t a = size_t(2 * i);
        const float seam = across[a ? a - 1 : 0] + across[a] + across[std::min<size_t>(side - 2, a + 1)];
        profile[size_t(i)] = (.72f * (mass[a] + mass[a + 1]) + .58f * seam) / side;
        mean += profile[size_t(i)] / bands;
    }
    for (float &v : profile)
        v = trust * std::clamp((v - mean) * 2.4f, -1.f, 1.f);
}
