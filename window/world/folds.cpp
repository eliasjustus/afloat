#include "folds.h"
#include <algorithm>
#include <cmath>
#include <cstdint>
#include <thread>

namespace world {
namespace {

float unit(float x) { return x < 0 ? 0 : x > 1 ? 1 : x; }
float light(float r, float g, float b) { return .25f * r + .63f * g + .12f * b; }

// A square picture of one value, read between its points.
struct Grey {
    int n = 0;
    std::vector<float> v;

    float at(float a, float b) const
    {
        const float x = unit(a) * (n - 1.001f), y = unit(b) * (n - 1.001f);
        const int i = int(x), j = int(y);
        const float fx = x - i, fy = y - j, *p = v.data() + j * n + i;
        return (p[0] + (p[1] - p[0]) * fx) * (1 - fy) + (p[n] + (p[n + 1] - p[n]) * fx) * fy;
    }
};

struct Spread {
    double mean;
    float width;
};

Spread spreadOf(const std::vector<float> &v)
{
    double sum = 0, squares = 0;
    for (float x : v) {
        sum += x;
        squares += x * x;
    }
    const double mean = sum / v.size();
    return {mean, float(std::sqrt(std::max(0., squares / v.size() - mean * mean)))};
}

template <class F> void eachRow(int h, F f)
{
    constexpr int threads = 4;
    std::vector<std::thread> at;
    for (int k = 0; k < threads; ++k)
        at.emplace_back([=] {
            for (int y = h * k / threads; y < h * (k + 1) / threads; ++y)
                f(y);
        });
    for (auto &t : at)
        t.join();
}

float hash(int x, int y)
{
    uint32_t h = uint32_t(x) * 374761393u + uint32_t(y) * 668265263u;
    h = (h ^ (h >> 13)) * 1274126177u;
    return float((h ^ (h >> 16)) & 0xffffff) / 16777216.f;
}

void blurRows(const std::vector<float> &from, std::vector<float> &to, int w, int h, float r)
{
    std::vector<double> sum(w + 1, 0);
    for (int y = 0; y < h; ++y) {
        for (int x = 0; x < w; ++x)
            sum[x + 1] = sum[x] + from[y * w + x];
        const auto until = [&](float p) {
            p = std::clamp(p, 0.f, float(w));
            const int i = std::min(int(p), w - 1);
            return sum[i] + (sum[i + 1] - sum[i]) * (p - i);
        };
        for (int x = 0; x < w; ++x) {
            const float a = std::max(0.f, x + .5f - r), b = std::min(float(w), x + .5f + r);
            to[y * w + x] = (until(b) - until(a)) / (b - a);
        }
    }
}

void blurColumns(const std::vector<float> &from, std::vector<float> &to, int w, int h, float r)
{
    std::vector<double> sum(size_t(h + 1) * w, 0);
    for (int y = 0; y < h; ++y)
        for (int x = 0; x < w; ++x)
            sum[(y + 1) * w + x] = sum[y * w + x] + from[y * w + x];
    for (int y = 0; y < h; ++y) {
        const float a = std::max(0.f, y + .5f - r), b = std::min(float(h), y + .5f + r);
        const int i = std::min(int(a), h - 1), j = std::min(int(b), h - 1);
        const float fa = a - i, fb = b - j;
        for (int x = 0; x < w; ++x) {
            const double p = sum[i * w + x] + (sum[(i + 1) * w + x] - sum[i * w + x]) * fa;
            const double q = sum[j * w + x] + (sum[(j + 1) * w + x] - sum[j * w + x]) * fb;
            to[y * w + x] = (q - p) / (b - a);
        }
    }
}

} // namespace

float noise(float x, float y)
{
    const float fx = std::floor(x), fy = std::floor(y);
    const int i = int(fx), j = int(fy);
    float u = x - fx, v = y - fy;
    u = u * u * (3 - 2 * u);
    v = v * v * (3 - 2 * v);
    const float a = hash(i, j), b = hash(i + 1, j), c = hash(i, j + 1), d = hash(i + 1, j + 1);
    return (a + (b - a) * u) * (1 - v) + (c + (d - c) * u) * v;
}

float ringNoise(double x, double y)
{
    const double fx = std::floor(x), fy = std::floor(y);
    const int i = int((long long)fx & 255), j = int((long long)fy & 255), k = (i + 1) & 255, l = (j + 1) & 255;
    const float u = ease(float(x - fx)), v = ease(float(y - fy));
    const float a = hash(i, j), b = hash(k, j), c = hash(i, l), d = hash(k, l);
    return (a + (b - a) * u) * (1 - v) + (c + (d - c) * u) * v;
}

// A soft blur that costs the same whatever its width.
void blur(std::vector<float> &v, int w, int h, float rx, float ry, int times)
{
    std::vector<float> t(v.size());
    for (int k = 0; k < times; ++k) {
        if (rx > 0) {
            blurRows(v, t, w, h, rx);
            v.swap(t);
        }
        if (ry > 0) {
            blurColumns(v, t, w, h, ry);
            v.swap(t);
        }
    }
}

Folds foldsOf(const Cover &cover, int w, int h)
{
    // Where the cover lies in a usual window: the folds are laid out round it.
    constexpr float artX = .07f, artY = .155f, artW = .385f, artH = .69f;
    constexpr int N = 320;
    Grey fine{N, std::vector<float>(N * N)};
    for (int y = 0; y < N; ++y)
        for (int x = 0; x < N; ++x) {
            const int i = (y * cover.side / N) * cover.side + x * cover.side / N;
            fine.v[y * N + x] = light(cover.r[i], cover.g[i], cover.b[i]);
        }
    blur(fine.v, N, N, .9f, .9f, 1);

    // A flat or nearly empty cover has too little to fold: it borrows from a pattern of its own making.
    Spread spread = spreadOf(fine.v);
    Grey broad = fine;
    blur(broad.v, N, N, 34, 34, 2);
    const float lend = 1 - unit(spreadOf(broad.v).width / .055f);
    if (lend > 0) {
        const float mean = float(spread.mean), seed = float(spread.mean * 97 + spread.width * 31);
        for (int y = 0; y < N; ++y)
            for (int x = 0; x < N; ++x) {
                const float u = x / float(N), v = y / float(N);
                const float pattern = 2.4f * (noise(u * 2.7f + seed, v * 3.3f) - .5f) + 1.1f * (noise(u * 7 + 9, v * 9 + seed) - .5f);
                float &p = fine.v[y * N + x];
                p = mean + (p - mean) * (1 - .55f * lend) + lend * .55f * std::max(spread.width, .16f) * pattern;
            }
    }
    Grey thread = fine, strand = fine, mass = fine;
    blur(thread.v, N, N, 13, 0, 1);
    blur(strand.v, N, N, 56, 0, 1);
    blur(mass.v, N, N, 30, 30, 3);
    spread = spreadOf(fine.v);

    // Which way the cover leans, and how much there is in it.
    float dx = 0, dy = 0, lean = 0;
    for (int y = 1; y < 32; ++y)
        for (int x = 1; x < 32; ++x) {
            const float v = thread.at(x / 31.f, y / 31.f);
            dx += std::abs(v - thread.at((x - 1) / 31.f, y / 31.f));
            dy += std::abs(v - thread.at(x / 31.f, (y - 1) / 31.f));
            lean += v * (x - y);
        }
    const float angle = lean < 0 ? -.48f : .48f, span = std::max(.07f, spread.width), mean = float(spread.mean);
    const float texture = unit(std::min(dx, dy) * 255 / (span * 255 * 26)), bend = .62f + .38f * texture;

    Folds out;
    out.w = w;
    out.h = h;
    out.light.resize(size_t(w) * h);
    eachRow(h, [&](int y) {
        const float b = (y + .5f) / h * (1 + 2 * beyondY) - beyondY, t = (b - (artY + artH / 2)) / artH;
        for (int x = 0; x < w; ++x) {
            const float a = (x + .5f) / w * (1 + 2 * beyondX) - beyondX, s = (a - (artX + artW / 2)) / artW;
            float u = .10f + .73f * a + angle * .65f * (b - .5f), v = .08f + .83f * b - angle * .72f * (a - .5f);
            const float base = mass.at(u, v), fold = std::tanh((base - mean) / span * 1.25f) * bend;
            u += .150f * fold;
            v += .150f * fold;
            u = .5f + .49f * std::tanh(2.4f * (u - .5f));
            v = .5f + .49f * std::tanh(2.5f * (v - .5f));
            const float near = unit(.45f + .40f * t + .10f * s + .18f * fold);
            const float wide = strand.at(u, v), thin = thread.at(u, v);
            const float rx = unit(.82f - v * .75f + .19f * u), ry = unit(.1f + .76f * u + .19f * (v - .5f)); // read across
            const float cross = thread.at(rx, ry);
            const float rake = (thin - thread.at(u, v - .007f)) / span, air = (cross - strand.at(rx, ry)) / span, face = (thin - wide) / span;
            const float ink = wide * .40f + base * .24f + thin * .22f + cross * .14f, value = (ink - mean) / span;
            const float grain = (fine.at(rx, ry) - fine.at(rx + .007f, ry + .003f)) / span;
            const float focus = unit(.77f * near + .18f * value + .14f * fold + .18f);
            // Long threads along the fold, seen from the side: what makes it metal and not cloud.
            const float ju = .24f + .53f * a + .12f * b + .05f * fold;
            const float jv = .5f + 1.23f * (b - .53f) - angle * .59f * (a - .5f) + .115f * fold;
            const float k = jv - std::floor(jv), kv = 2 * std::abs(k - .5f);
            const float tooth = (thread.at(ju, kv) - thread.at(ju, kv + .0045f)) / span;
            float l = 38 + 20 * value + 14 * face + 12 * air + 10 * fold + (2.5f + 12 * focus * texture) * rake
                + focus * texture * (10 * grain + 17 * air) + focus * 15 * std::tanh(2.2f * tooth);
            l = std::clamp(l, 4.f, 112.f) * (.66f + .52f * near);
            out.light[size_t(y) * w + x] = std::clamp(l, 2.f, 150.f) / 255;
        }
    });
    const float px = w / 1902.f / (1 + 2 * beyondX); // a usual window's pixel
    blur(out.light, w, h, .8f * px, .8f * px, 1);
    out.soft = out.light;
    blur(out.soft, w, h, 10 * px, 10 * px, 3);
    double sum = 0;
    for (float v : out.light)
        sum += v;
    out.mean = float(sum / out.light.size());

    Grey colour[3];
    const std::vector<float> *from[] = {&cover.r, &cover.g, &cover.b};
    for (int k = 0; k < 3; ++k) {
        colour[k] = {64, std::vector<float>(64 * 64)};
        for (int y = 0; y < 64; ++y)
            for (int x = 0; x < 64; ++x) {
                float t = 0;
                for (int j = 0; j < 4; ++j)
                    for (int i = 0; i < 4; ++i)
                        t += (*from[k])[((y * 4 + j) * cover.side / 256) * cover.side + (x * 4 + i) * cover.side / 256];
                colour[k].v[y * 64 + x] = t / 16;
            }
        blur(colour[k].v, 64, 64, 6, 6, 2);
    }
    out.tone.resize(size_t(out.toneW) * out.toneH * 3);
    for (int y = 0; y < out.toneH; ++y)
        for (int x = 0; x < out.toneW; ++x) {
            const float a = (x + .5f) / out.toneW * (1 + 2 * beyondX) - beyondX, b = (y + .5f) / out.toneH * (1 + 2 * beyondY) - beyondY;
            float u = .10f + .73f * a + angle * .65f * (b - .5f), v = .08f + .83f * b - angle * .72f * (a - .5f);
            const float fold = std::tanh((mass.at(u, v) - mean) / span * 1.25f) * bend;
            u = .5f + .49f * std::tanh(2.4f * (u + .15f * fold - .5f));
            v = .5f + .49f * std::tanh(2.5f * (v + .15f * fold - .5f));
            const float r = colour[0].at(u, v) + .04f, g = colour[1].at(u, v) + .04f, bl = colour[2].at(u, v) + .04f, l = light(r, g, bl);
            float *o = &out.tone[(y * out.toneW + x) * 3];
            o[0] = std::min(r / l, 2.5f);
            o[1] = std::min(g / l, 2.5f);
            o[2] = std::min(bl / l, 2.5f);
        }
    return out;
}

Rim rimOf(const Cover &c)
{
    const auto patch = [&](float u, float v, float *o) { // the mean of a few points around a place
        const int x = std::clamp(int(u * 64), 0, 63) * c.side / 64 + c.side / 128, y = std::clamp(int(v * 64), 0, 63) * c.side / 64 + c.side / 128;
        float r = 0, g = 0, b = 0;
        for (int j = -2; j <= 2; ++j)
            for (int i = -2; i <= 2; ++i) {
                const int k = std::clamp(y + j, 0, c.side - 1) * c.side + std::clamp(x + i, 0, c.side - 1);
                r += c.r[k];
                g += c.g[k];
                b += c.b[k];
            }
        o[0] = r / 25;
        o[1] = g / 25;
        o[2] = b / 25;
    };
    struct Ink {
        float r = 0, g = 0, b = 0;
        float full() const { return std::max({r, g, b}) - std::min({r, g, b}); }
    };
    // What lies at that place of the rim, from it inwards. Coloured parts count more, and with keen almost they alone.
    const auto from = [&](int i, int steps, float step, bool keen) {
        Ink c;
        float all = 0;
        for (int o = -6; o <= 6; ++o) {
            const float s = 4.f * i / Rim::count + o * .028f + 4, q = s - 4 * std::floor(s / 4), f = q - std::floor(q);
            float x, y;
            switch (int(q) & 3) {
            case 0: x = 1; y = f; break;
            case 1: x = 1 - f; y = 1; break;
            case 2: x = 0; y = 1 - f; break;
            default: x = f; y = 0;
            }
            for (int in = 0; in < steps; ++in) {
                const float k = 1 - step * (in + .6f);
                float p[3];
                patch((x - .5f) * k + .5f, (y - .5f) * k + .5f, p);
                const float top = std::max({p[0], p[1], p[2]}), colour = top - std::min({p[0], p[1], p[2]});
                const float w = (keen ? .0004f + colour * colour * colour : .015f + colour * colour * 1.6f + .05f * top) * std::exp(-o * o * .07f) * (1 - .6f * in / steps);
                c.r += p[0] * w;
                c.g += p[1] * w;
                c.b += p[2] * w;
                all += w;
            }
        }
        c.r /= all;
        c.g /= all;
        c.b /= all;
        return c;
    };
    Rim out;
    Ink rim[Rim::count];
    float full[Rim::count], most = 0, sum = 0;
    for (int i = 0; i < Rim::count; ++i) {
        rim[i] = from(i, 5, .05f, false);
        most = std::max(most, rim[i].full());
    }
    // A white or black border round something coloured: the colour comes from further in.
    if (const float bare = 1 - ramp(.08f, .20f, most); bare > 0) {
        most = 0;
        for (int i = 0; i < Rim::count; ++i) {
            const Ink in = from(i, 18, .05f, true);
            const float much = bare * ramp(.12f, .35f, in.full());
            rim[i].r += (in.r - rim[i].r) * much;
            rim[i].g += (in.g - rim[i].g) * much;
            rim[i].b += (in.b - rim[i].b) * much;
            most = std::max(most, rim[i].full());
        }
    }
    for (int i = 0; i < Rim::count; ++i) {
        auto [r, g, b] = rim[i];
        full[i] = rim[i].full();
        sum += full[i] / Rim::count;
        const float grey = .3f * r + .6f * g + .1f * b;
        r = grey + (r - grey) * 1.35f;
        g = grey + (g - grey) * 1.35f;
        b = grey + (b - grey) * 1.35f;
        const float k = 1 + (.92f / std::max({r, g, b, .2f}) - 1) * .6f;
        const auto linear = [&](float v) { v = std::clamp(v * k, 0.f, 1.f); return v * v; };
        out.ink[i][0] = linear(r);
        out.ink[i][1] = linear(g);
        out.ink[i][2] = linear(b);
    }
    for (int i = 0; i < Rim::count; ++i)
        out.ink[i][3] = most < .10f ? .8f : .30f + .70f * ramp(.10f, .75f, full[i] / most);
    out.vivid = ramp(.05f, .30f, .5f * (most + sum));
    return out;
}

} // namespace world
