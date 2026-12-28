// The playlists run across the river. Each takes its colours from two of the
// small pictures already used for songs. The one in hand parts around them.
#include "ids.h"
#include "scene.h"
#include <algorithm>
#include <cmath>
#include <utility>

using world::ease;
using world::ramp;

namespace {
const char *const vertex = R"(#version 300 es
precision highp float;
uniform vec2 size;
uniform vec4 box; // left, middle, width, height
uniform vec4 how; // phase, time, unit, visibility
uniform vec4 layers; // first and second picture, opening, band or picture
out vec2 uv, at;
void main()
{
    bool band = layers.w < .5;
    at = vec2(float(gl_VertexID >> 1) / (band ? 48. : 1.), float(gl_VertexID & 1));
    float u = at.x, y = (at.y - .5) * box.w;
    if (band) {
        y *= .35 + .65 * smoothstep(0., .45, u);
        y += (13. * sin(u * 5.2 - how.y * .35 + how.x * .9) + 5. * sin(u * 11. - how.y * .5 + how.x))
             * how.z * smoothstep(.1, .5, u);
    }
    uv = (box.xy + vec2(u * box.z, y)) / size;
    gl_Position = vec4(uv.x * 2. - 1., 1. - uv.y * 2., 0, 1);
}
)";

const char *const fragment = R"glsl(
in vec2 uv, at;
out vec4 o;
uniform vec4 box, how, layers;
uniform vec2 ends; // where the names end, and where the song begins
uniform sampler2DArray pictures;
uniform sampler2D grain;

// A repeating field of smooth noise. One lookup per octave.
float ripple(vec2 p)
{
    vec2 f = fract(p);
    return textureLod(grain, (floor(p) + f * f * (3. - 2. * f) + .5) / 256., 0.).r;
}
float folds(vec2 p)
{
    return .50 * ripple(p) + .27 * ripple(p * 2.03 + 7.) + .14 * ripple(p * 4.1 + 3.) + .09 * ripple(p * 8.3 + 1.);
}
void main()
{
    vec2 p = uv * size;
    float T = how.y, s = how.z, seed = how.x * 3.7, open_ = layers.z;
    float seen = how.w * (1. - smoothstep(ends.y - 20. * s, ends.y, p.y));
    if (layers.w < .5) {
        float x = at.x * box.z / s, y = at.y;
        float a = folds(vec2(x * .0045 - T * .05, y * .9 + seed));
        float b = folds(vec2(x * .003 - T * .03 + 5., y * 1.1 + seed * 2.));
        vec2 q = vec2(x * .0042 - T * .06 + 2.2 * a, y * 2.3 + seed + 1.8 * b);
        float h = folds(q), dh = (folds(q + vec2(0, .115)) - folds(q - vec2(0, .115))) * 7.;
        float side = (folds(q + vec2(.03, 0)) - h) * 8.;
        vec2 u = vec2(.5 + .5 * sin(x * .006 + 5. * a + seed), clamp(.5 + (h - .5) * 2.4, .04, .96));
        vec3 c = layers.x < 0. ? mix(second.rgb, stock.rgb, .35 + .5 * h)
            : mix(textureLod(pictures, vec3(u, layers.x), 3.6).rgb, textureLod(pictures, vec3(u.yx, layers.y), 3.6).rgb,
                  smoothstep(.38, .62, b + (y - .5) * .35));
        float up = -dh + .4 * side;
        float m = .34 + .75 * smoothstep(-.9, 1.1, up) + .85 * exp(-(up - .62) * (up - .62) / .035) * smoothstep(.3, .6, h);
        c = clamp(lum(c) + (c - lum(c)) * 1.25, 0., 1.) * m * (1.08 + .2 * open_)
            + vec3(1., .96, .9) * exp(-(up - .66) * (up - .66) / .02) * .10;
        float ragged = (folds(vec2(x * .006 - T * .06, seed * 3.)) - .5) * .25;
        float k = 1. - smoothstep(.25, 1., abs(y - .5 + ragged) * 2.);
        o = vec4(c, .95) * k * seen * (.8 + .1 * open_) * smoothstep(ends.x, .60, at.x);
    } else {
        vec2 P = p / s, z = pow(abs(2. * at - 1.), vec2(3.2));
        float n = folds(P * .013 + vec2(-T * .06, seed)) * .9 + folds(P * .035 + vec2(seed, T * .08)) * .35;
        float k = smoothstep(0., .30, 1. - pow(z.x + z.y, 1. / 3.2) - (n - .46) * .42);
        vec2 flow_ = vec2(folds(P * .012 + vec2(-T * .3, seed)), folds(P * .012 + vec2(seed + 9., T * .25))) - .5;
        float deep = (1. - open_) * .5 + layers.y;
        vec2 q = at + (look(uv).lean * (4.5 + 26. * deep) + 7. * flow_) * s / box.z;
        float lod = max(0., log2(192. / box.z) - .3) + .36 + 4.2 * deep * deep;
        vec3 c = textureLod(pictures, vec3(q, layers.x), lod).rgb;
        o = vec4(c * (1. - .55 * deep), 1. - .5 * deep) * k * seen * ease(open_);
    }
}
)glsl";
} // namespace

std::string Scene::openCurrents()
{
    if (auto wrong = silk_.make(vertex, world::World::fragment(fragment)); !wrong.empty())
        return wrong;
    std::array<unsigned char, 256 * 256> grain;
    for (size_t i = 0; i < grain.size(); ++i)
        grain[i] = static_cast<unsigned char>(255 * world::noise(float(i % 256), float(i / 256)));
    glGenTextures(1, &grain_);
    glBindTexture(GL_TEXTURE_2D, grain_);
    glTexImage2D(GL_TEXTURE_2D, 0, GL_R8, 256, 256, 0, GL_RED, GL_UNSIGNED_BYTE, grain.data());
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
    return {};
}

// Same bend as the vertex shader, for pictures and for a hand on the water.
float Scene::Current::centre(float x, float width, float time) const
{
    const float u = x / width;
    return y + (13 * std::sin(u * 5.2f - time * .35f + phase * .9f) + 5 * std::sin(u * 11 - time * .5f + phase))
        * side / 172 * ramp(.1f, .5f, u);
}

world::Box Scene::Current::picture(int k, float left, float width, float time) const
{
    const float unit = side / 172, size = (k % 2 ? 150 : 172) * unit, x = first + k * 128 * unit;
    const float mid = centre(x + size / 2 - left, width, time) + (k % 2 ? 10 : -6) * unit;
    return {x, mid - size / 2, size, size};
}

int64_t Scene::currentAtHand() const
{
    const float left = turn_.key.isEmpty() ? l_.rows.x : 0, width = l_.w - left;
    if (py_ < l_.rows.y || py_ > l_.rows.y + l_.rows.h || px_ < left || px_ > l_.w)
        return 0;
    float nearest = l_.h;
    int64_t id = 0;
    for (const Current &c : currents_) {
        if (c.seen < .3f)
            continue;
        const float local = px_ - left, y = c.centre(local, width, currentTime_);
        // The open covers extend beyond the narrow stream on either side.
        if (c.open > .5f && px_ >= c.first)
            for (int k = 0; k < int(c.paths.size()) && !c.paths[size_t(k)].isEmpty(); ++k) {
                if (holds(c.picture(k, left, width, currentTime_), px_, py_))
                    return c.id + Name;
            }
        const float distance = std::abs(y - py_);
        if (distance < nearest && distance <= std::max(21 * l_.s, (.27f + .23f * c.open) * c.side)) {
            nearest = distance;
            id = c.id + Name;
        }
    }
    return id;
}

void Scene::arrangeCurrents()
{
    const auto last = std::move(currents_);
    currents_.clear();
    const float dt = float(std::min(.1, time_ - std::exchange(flowed_, time_)));
    currentTime_ = still ? 0 : float(time_);
    const int n = int(rows_.size());
    if (!n)
        return;
    const float s = l_.s, left = turn_.key.isEmpty() ? l_.rows.x : 0, width = l_.w - left;
    const float top = l_.rows.y, room = l_.rows.h, bottom = top + room;
    const float u = std::min({width / 1280, room / 490, 1.5f * s});
    const float pitch = std::max((room < 200 * s ? 35 : 44) * s, 70 * u), part = std::min(.65f * pitch, 44 * u);
    const float side = std::min({172 * std::max(u, .52f * s), room * .65f, 1.55f * (pitch + part)});
    const float margin = std::min(.45f * room, std::max(24 * s, .41f * side));
    const float focus = std::min(top + room * .48f, top + margin + std::clamp(float(scroll_), 0.f, 2.f) * pitch);
    const int in = std::clamp(int(std::lround(scroll_)), 0, n - 1);
    const auto centre = [&](float away) {
        return focus + away * pitch + std::copysign(part * ease(std::abs(away)), away);
    };
    const float x = left + std::max(18 * s, 70 * u), first = left + std::max(.39f * width, std::min(.58f * width, 310 * s));
    const float space = first - x - 12 * s;
    const float big = std::max(26 * s, 42 * u), small = std::max(18 * s, 27 * u), count = std::max(12 * s, 14 * u);
    const int reach = int(room / pitch) + 2;
    for (int i = std::max(0, in - reach); i < std::min(n, in + reach + 1); ++i) {
        const float away = float(i - scroll_), r = std::abs(away), y = centre(away);
        if (y <= top || y >= bottom)
            continue;
        const float near = std::exp(-2.4f * away * away);
        // The strip already reserves space below the names. Fade only the
        // last line as it leaves, especially on a short, wide window.
        const float seen = ramp(top, top + .75f * margin, y) * (1 - ramp(bottom - .55f * margin, bottom, y))
            * (still ? 1 : ramp(0, .56f, float(time_ - opened_) - .04f * r));
        const Row &row = rows_[size_t(i)];
        const auto was = std::find_if(last.begin(), last.end(), [&](const Current &c) { return c.id == row.id; });
        const float before = was == last.end() ? 0 : was->open, to = i == in ? 1 : 0;
        const float open = still ? to : before + (to - before) * toward(dt, 5);
        Current &c = currents_.emplace_back(Current{row.id, y, float(i % 251), seen, open, first, side});
        const Told t = told(i);
        const bool sign = row.n == signsIn;
        const Face face = serif(big);
        const float beside = 16 * s, whole = float(wide(t.title, face)) + 6;
        // Where a list is from takes room as well. Without enough of it that goes below the name, and in fewer words.
        const bool under = t.briefer.size() > 1 && whole + float(wide(t.briefer[0], plain(count))) + beside > space;
        const QString text = under ? fitting(t.briefer, plain(count), space) : t.briefer.value(0);
        const float many = sign || under ? 0 : float(wide(text, plain(count))) + beside;
        // Every name is written for the size it has beside the others. A long one then grows only as far as there is room,
        // so opening the current neither changes its spelling nor moves it or its count under the first cover. One that
        // is just too long is a little smaller instead of cut.
        const float broad = std::max(2 * big, (sign ? width - (x - left) - beside : space) - many), least = small / big, tight = .86f * least;
        const QString name = bothEnds(t.title, face, broad / tight);
        const float scale = std::min(least + (1 - least) * near, std::max(tight, broad / (float(wide(name, face)) + 6)));
        Want &w = line(row.id + Name, name, face, x, y - (under ? .62f * count : 0), broad / tight, scale, 0, seen * (.92f + .08f * near));
        w.quick = 120;
        w.swell = 0;
        if ((sign || over_ == w.id) && ink_[1] > .5f)
            tint(w, colour_);
        const float half = .5f * (pitch + part * near);
        spot(w, Act::Row, i, t.title + ", " + t.below, {left, y - half, width, 2 * half});
        if (sign)
            continue;
        Want &number = line(row.id + Below, text, plain(count), under ? x : x + w.w + 8 * s, under ? y + big * scale * .54f + .1f * count : y - big * scale * .23f, space, 1, 0, seen * .86f);
        number.quick = 120;
        number.swell = 0;

        // Only ask after a row has stayed in view. Bound even the search for
        // distinct pictures: the same file may appear thousands of times.
        const auto &keys = row.n < 0 ? player_.likes() : player_.lists()[size_t(row.n)].keys;
        const int places = std::min(7, int(std::ceil((l_.w - first) / (.75f * side))));
        const bool ask = seen > .3f && std::abs(aim_ - scroll_) < 1;
        const int want = open > .06f ? places : 2;
        int taken = 0;
        for (int k = 0; k < std::min<int>(keys.size(), 3 * want) && taken < want; ++k) {
            const QString path = player_.cover(keys[k], ask && k < want + 1);
            if (!path.isEmpty() && std::find(c.paths.begin(), c.paths.begin() + taken, path) == c.paths.begin() + taken)
                c.paths[size_t(taken++)] = path;
        }
    }
}

void Scene::paintCurrents()
{
    world_.share(silk_);
    glActiveTexture(GL_TEXTURE8);
    glBindTexture(GL_TEXTURE_2D_ARRAY, things_.pictures.texture(false));
    glUniform1i(silk_["pictures"], 8);
    glActiveTexture(GL_TEXTURE9);
    glBindTexture(GL_TEXTURE_2D, grain_);
    glUniform1i(silk_["grain"], 9);
    glEnable(GL_BLEND);
    glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
    const float left = turn_.key.isEmpty() ? l_.rows.x : 0, width = l_.w - left;
    for (int pass = 0; pass < 2; ++pass)
        for (const Current &c : currents_) {
            if (c.seen < .01f || (pass && c.open < .01f))
                continue;
            const float s = c.side / 172;
            glUniform2f(silk_["ends"], (c.first - left) / width - .12f, l_.rows.y + l_.rows.h);
            if (!pass) {
                const auto a = things_.pictures.find(c.paths[0], false), b = things_.pictures.find(c.paths[1], false);
                const int one = a.layer >= 0 ? a.layer : b.layer;
                glUniform4f(silk_["box"], left, c.y, width, (86 + 90 * c.open) * s);
                glUniform4f(silk_["how"], c.phase, currentTime_, s, c.seen);
                glUniform4f(silk_["layers"], float(one), float(b.layer >= 0 ? b.layer : one), c.open, 0);
                glDrawArrays(GL_TRIANGLE_STRIP, 0, 98);
                continue;
            }
            for (int k = int(c.paths.size()) - 1; k >= 0; --k) {
                if (c.paths[size_t(k)].isEmpty())
                    continue;
                const auto picture = things_.pictures.find(c.paths[size_t(k)], false);
                if (picture.layer < 0)
                    continue;
                const auto box = c.picture(k, left, width, currentTime_);
                const float opened = 1 - std::pow(1 - c.open, 1 - .08f * k);
                const float seen = still ? 1 : ramp(0, 10, float(picture.since));
                glUniform4f(silk_["box"], box.x, middle(box), box.w, box.h);
                glUniform4f(silk_["how"], c.phase * 2 + k, currentTime_, s, c.seen * seen);
                glUniform4f(silk_["layers"], float(picture.layer), k * .012f, opened, 1);
                glDrawArrays(GL_TRIANGLE_STRIP, 0, 4);
            }
        }
    glDisable(GL_BLEND);
}
