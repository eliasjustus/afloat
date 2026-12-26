#include "paper.h"
#include <algorithm>
#include <cmath>

namespace world {
namespace {

struct Lab { float l = 0, a = 0, b = 0; };

float linear(float s) { return s <= .04045f ? s / 12.92f : std::pow((s + .055f) / 1.055f, 2.4f); }

Lab labOf(float r_, float g_, float b_)
{
    const float r = linear(r_), g = linear(g_), b = linear(b_);
    const float l = std::cbrt(.4122214708f * r + .5363325363f * g + .0514459929f * b);
    const float m = std::cbrt(.2119034982f * r + .6806995451f * g + .1073969566f * b);
    const float s = std::cbrt(.0883024619f * r + .2817188376f * g + .6299787005f * b);
    return {.2104542553f * l + .7936177850f * m - .0040720468f * s, 1.9779984951f * l - 2.4285922050f * m + .4505937099f * s, .0259040371f * l + .7827717662f * m - .8086757660f * s};
}

bool rgbOf(Lab c, Colour &out)
{
    const float l = c.l + .3963377774f * c.a + .2158037573f * c.b, m = c.l - .1055613458f * c.a - .0638541728f * c.b, s = c.l - .0894841775f * c.a - 1.2914855480f * c.b;
    const float L = l * l * l, M = m * m * m, S = s * s * s;
    const float v[3] = {4.0767416621f * L - 3.3077115913f * M + .2309699292f * S, -1.2684380046f * L + 2.6097574011f * M - .3413193965f * S, -.0041960863f * L - .7034186147f * M + 1.7076147010f * S};
    bool inside = true;
    for (size_t i = 0; i < 3; ++i) {
        inside &= v[i] > -.002f && v[i] < 1.002f;
        const float x = std::clamp(v[i], 0.f, 1.f);
        out[i] = std::clamp(x <= .0031308f ? 12.92f * x : 1.055f * std::pow(x, 1 / 2.4f) - .055f, 0.f, 1.f);
    }
    return inside;
}

// The same hue at another lightness, as strong as a screen can show it.
Colour inkOf(Lab c)
{
    Colour out;
    if (rgbOf(c, out))
        return out;
    float in = 0, past = 1;
    for (int i = 0; i < 9; ++i) {
        const float k = (in + past) / 2;
        (rgbOf({c.l, c.a * k, c.b * k}, out) ? in : past) = k;
    }
    rgbOf({c.l, c.a * in, c.b * in}, out);
    return out;
}

// The same paint with less light on it. Kept as strong as it was, it would be a colour the cover has nowhere.
Lab shade(Lab c, float l)
{
    if (l < c.l && c.l > 0) {
        const float k = std::max(l, 0.f) / c.l;
        c.a *= k;
        c.b *= k;
    }
    c.l = l;
    return c;
}

float luminance(const Colour &c) { return .2126f * linear(c[0]) + .7152f * linear(c[1]) + .0722f * linear(c[2]); }
float far(Lab p, Lab q)
{
    const float l = .8f * (p.l - q.l), a = 1.9f * (p.a - q.a), b = 1.9f * (p.b - q.b);
    return l * l + a * a + b * b;
}
float chroma(Lab c) { return std::hypot(c.a, c.b); }

} // namespace

float contrast(const Colour &a, const Colour &b)
{
    const float x = luminance(a) + .05f, y = luminance(b) + .05f;
    return x > y ? x / y : y / x;
}

Paper paperOf(const Cover &cover)
{
    Paper d;
    constexpr int N = 32, K = 7;
    if (cover.side < N)
        return d;
    struct Mark { Lab c; float weight = 0; };
    std::array<Mark, N * N> marks;
    for (int y = 0; y < N; ++y)
        for (int x = 0; x < N; ++x) {
            const int x0 = x * cover.side / N, x1 = (x + 1) * cover.side / N, y0 = y * cover.side / N, y1 = (y + 1) * cover.side / N;
            float r = 0, g = 0, b = 0;
            for (int v = y0; v < y1; ++v)
                for (int u = x0; u < x1; ++u) {
                    const size_t at = size_t(v) * size_t(cover.side) + size_t(u);
                    r += cover.r[at];
                    g += cover.g[at];
                    b += cover.b[at];
                }
            const float n = float((x1 - x0) * (y1 - y0));
            const int rim = std::min({x, y, N - 1 - x, N - 1 - y}); // what touches the edge is what the river continues
            marks[size_t(y * N + x)] = {labOf(r / n, g / n, b / n), rim < 2 ? 2.2f : rim < 5 ? 1.4f : 1.f};
        }

    // Its colours in seven families, always from the same start: the farthest mark next.
    struct Family { Lab c; float weight = 0; };
    std::array<Family, K> families;
    families[0].c = marks[0].c;
    for (size_t k = 1; k < K; ++k) {
        float best = -1;
        for (const Mark &m : marks) {
            float near = 9;
            for (size_t j = 0; j < k; ++j)
                near = std::min(near, far(m.c, families[j].c));
            if (near > best) {
                best = near;
                families[k].c = m.c;
            }
        }
    }
    for (int turn = 0; turn < 9; ++turn) {
        std::array<Family, K> sum;
        for (const Mark &m : marks) {
            size_t at = 0;
            for (size_t k = 1; k < K; ++k)
                if (far(m.c, families[k].c) < far(m.c, families[at].c))
                    at = k;
            sum[at].c.l += m.c.l * m.weight;
            sum[at].c.a += m.c.a * m.weight;
            sum[at].c.b += m.c.b * m.weight;
            sum[at].weight += m.weight;
        }
        for (size_t k = 0; k < K; ++k) {
            const float w = families[k].weight = sum[k].weight;
            if (w > 0)
                families[k].c = {sum[k].c.l / w, sum[k].c.a / w, sum[k].c.b / w};
        }
    }
    float all = 0;
    for (Family &f : families) { // its middle may lie between two colours and be neither: the mark nearest to it counts
        all += f.weight;
        float best = 9;
        Lab at = f.c;
        for (const Mark &m : marks)
            if (const float v = far(m.c, f.c); v < best) {
                best = v;
                at = m.c;
            }
        f.c = at;
    }

    // The most common colour. A clear one wins narrowly over a grey one.
    const auto worth = [&](const Family &f) { return f.weight / all * (.72f + std::min(.75f, 4.2f * chroma(f.c))); };
    const Lab main = std::max_element(families.begin(), families.end(), [&](const Family &a, const Family &b) { return worth(a) < worth(b); })->c;
    if (main.l < .47f)
        return d;
    // Nor is a night scene bright for the white thing a flash has caught.
    float night = 0, total = 0, rimNight = 0, rim = 0;
    for (int i = 0; i < N * N; ++i) {
        const Mark &m = marks[size_t(i)];
        const float dark = std::clamp((.50f - m.c.l) / .12f, 0.f, 1.f);
        night += m.weight * dark;
        total += m.weight;
        if (std::min({i % N, i / N, N - 1 - i % N, N - 1 - i / N}) < 3) {
            rimNight += dark;
            ++rim;
        }
    }
    if (std::max(night / total, .8f * rimNight / rim) > .27f + .30f * std::min(1.f, chroma(main) / .09f) + .25f * std::max(0.f, .80f - main.l))
        return d;

    // A step below the cover's own light, so that it stays the brightest thing.
    Lab paper = shade(main, std::min(main.l, .915f) - .025f);
    float bright = 0;
    for (const Family &f : families)
        bright += f.c.l * f.weight / all;
    const auto level = [](Lab c) { return luminance(inkOf(c)); };
    constexpr float dark = .135f, light = .33f; // between the two inks neither is comfortable to read
    if (const float y = level(paper); y > dark && y < light) {
        const bool up = y > (bright > .62f ? .17f : bright < .50f ? .28f : .215f); // with the rest of the cover
        for (int i = 0; i < 40 && (up ? level(paper) < light : level(paper) > dark); ++i)
            paper = shade(paper, paper.l + (up ? .006f : -.006f));
    }
    d.stock = inkOf(paper);
    d.darkInk = level(paper) >= light * .98f;

    // The other colour: common enough to be recognised, never of a lightness that would break the reading.
    Lab other = paper;
    float good = 0;
    for (const Family &f : families) {
        const float share = f.weight / all, apart = std::sqrt(far(f.c, main));
        if (share < .035f || apart < .06f)
            continue;
        if (const float v = std::sqrt(share) * (.15f + std::min(1.f, 6 * chroma(f.c))) * std::min(1.f, apart * 3); v > good) {
            good = v;
            other = f.c;
        }
    }
    d.second = inkOf(shade(other, d.darkInk ? std::clamp(other.l, paper.l - .10f, paper.l + .03f) : std::clamp(other.l, paper.l - .12f, paper.l + .04f)));

    // Words are the paper's own shade, nearly black. A grey paper takes the hue of the darkest thing on the cover.
    const auto heavy = [&](const Family &f) { return f.c.l + (f.weight < .01f * all ? .3f : 0); };
    Lab word = chroma(main) > .03f ? main : std::min_element(families.begin(), families.end(), [&](const Family &a, const Family &b) { return heavy(a) < heavy(b); })->c;
    word.l = .235f;
    if (const float c = chroma(word); c > .05f) {
        word.a *= .05f / c;
        word.b *= .05f / c;
    }
    for (int i = 0; i < 30 && contrast(inkOf(word), d.stock) < 7.4f && word.l > .08f; ++i)
        word.l -= .006f;
    d.ink = inkOf(word);

    // What is on: the clearest colour that isn't the paper's. What is deep already comes first: a yellow darkened till it
    // stands out is no longer that yellow.
    Lab lively = word;
    float clear = .02f;
    for (const Family &f : families) {
        if (f.weight < .012f * all)
            continue;
        if (const float v = chroma(f.c) * (.35f + std::min(1.f, 2.4f * std::sqrt(far(f.c, main)))) * (1 - .9f * std::clamp((f.c.l - .60f) / .22f, 0.f, 1.f)); v > clear) {
            clear = v;
            lively = f.c;
        }
    }
    if (.5f * chroma(main) > clear && chroma(main) > .04f) { // a strong paper's own depth is clearer than any near black
        lively = main;
        lively.l = .44f;
    }
    lively.l = std::min(lively.l, .52f);
    for (int i = 0; i < 60 && contrast(inkOf(lively), d.stock) < 4.6f; ++i)
        lively.l -= .008f;
    d.accent = inkOf(lively);
    d.on = true;
    return d;
}

} // namespace world
