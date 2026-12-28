#include "things.h"
#include <algorithm>
#include <cmath>

namespace {

const char *const vertex = R"(#version 300 es
precision highp float;
uniform vec2 size;
layout(location = 0) in vec4 box;
layout(location = 1) in vec4 what;
layout(location = 2) in vec4 how;
layout(location = 3) in vec4 tint;
out vec2 uv, at;
flat out vec4 kind, state, ink_;
flat out vec2 px;

void main()
{
    vec2 q = vec2(gl_VertexID & 1, gl_VertexID >> 1);
    float top = 0., foot = 1.;
    if (what.w < .5) { // only as high as its ink, and as far beyond as water, waves and blur can carry that: see the word below
        float level = ceil(max(0., log2(112. / box.w) - .35) + log2(1. + 7.5 * pow(how.x, 1.5) * how.z));
        float far = level > 4. ? 1. : (6. * (.08 + 1.5 * how.x) + 4.5) / box.w + 1.5 * exp2(level) / 112.; // the smallest size has lines of its own
        top = max(0., what.y - far);
        foot = min(1., tint.w + far);
    }
    float grow = what.w > .5 ? .5 * how.x * box.w : 0.; // a sunk picture loses its edge beyond itself
    vec2 p = box.xy - grow + vec2(q.x, mix(top, foot, q.y)) * (box.zw + 2. * grow);
    // A glimpse of the next cover. Leave the water under the playing
    // picture clear even when it sinks, and shade only the narrow edge.
    if (what.w > .5 && what.y > 0. && q.x == 0.)
        p.x = box.x + max(0., what.y * box.z - 1.);
    uv = p / size;
    at = (p - box.xy) / box.zw;
    kind = what;
    state = how;
    ink_ = tint;
    px = box.zw;
    gl_Position = vec4(uv.x * 2. - 1., 1. - uv.y * 2., 0, 1);
}
)";

const char *const fragment = R"glsl(
in vec2 uv, at;
flat in vec4 kind;  // how much of its layer it takes, where another one lies over it (of a word: where its ink begins, and in ink_.a where it ends), the layer, 0 words 1 small picture 2 large 3 none
flat in vec4 state; // how deep, how much is seen, how large a pixel is, how far a hand lifts it
flat in vec4 ink_;
flat in vec2 px;
out vec4 o;
uniform sampler2DArray inks, smalls, larges;

void main()
{
    float deep = state.x;
    Look l = lookHere(uv);
    vec2 swell = wakedHere(uv);
    swell /= 1. + length(swell) * 1.4;
    vec4 d = inkHere(uv);
    vec3 t = sqrt(d.rgb / max(d.a, .002) + 1e-6);
    t /= max(max(t.r, t.g), max(t.b, .2));
    float over = clamp((l.light - l.soft) * 4., -1., 1.); // a fold that lies over it

    // The deeper, the less of it: nothing at the ground. What is left takes the light of the water.
    float seen = state.y * (1. - .97 * smoothstep(.06, 1., deep)) * (1. - smoothstep(.93, 1., deep)), blur = log2(1. + 7.5 * pow(deep, 1.5) * state.z);
    float glow = mix(1., .45 + 1.2 * l.light, min(1., deep * 1.4));

    if (kind.w < .5) { // bent by the fold above, coloured by the water between
        vec2 p = at + (l.lean * vec2(.5, 6.) * (.08 + 1.5 * deep) + swell * vec2(1.6, 4.5)) / px;
        float k = textureLod(inks, vec3(p.x * kind.x, p.y, kind.z), max(0., log2(112. / px.y) - .35) + blur).r * step(0., p.x) * step(p.x, 1.);
        vec3 wash = mix(vec3(1), t, min(1., d.a * 1.5) * .6 * smoothstep(0., .7, deep));
        seen *= 1. + over * .5 * min(1., deep * 2.5);
        k = pow(k, mix(1., .62, second.a)); // dark letters look thinner
        seen = pow(clamp(seen, 0., 1.), mix(1., .75, second.a));
        o = vec4(ink_.rgb * wash * glow * (1. - .42 * deep), 1. - .63 * deep) * k * clamp(seen, 0., 1.);
        return;
    }
    vec2 p = at + (l.lean * (.5 + 26. * deep) + swell * 7.) / px;
    vec2 e = abs(p - .5) * px;
    float r = .012 * px.x + 3.;
    vec2 q = e - .5 * px + r;
    float edge = length(max(q, 0.)) + min(max(q.x, q.y), 0.) - r, large = smoothstep(110., 260., px.x / state.z), soft = .75 + mix(6. * pow(deep, 1.5) * state.z, deep * .42 * px.x, large);
    float inside = 1. - smoothstep(-soft, soft * (.15 + .55 * deep), edge - deep * px.x * large * (.5 * over));
    vec3 P = vec3(clamp(p, .002, .998), kind.z), c;
    if (kind.w < 1.5)
        c = textureLod(smalls, P, max(0., log2(192. / px.x) - .3) + mix(blur, 3.4 * deep * deep, large)).rgb;
    else if (kind.w < 2.5)
        c = textureLod(larges, P, max(0., log2(732. / px.x) - .3) + 3.4 * deep * deep).rgb;
    else
        c = ink_.rgb * (.10 + .30 * noise(p * vec2(2.6, 3.4) + kind.z) + .10 * noise(p * vec2(4., 13.) + kind.z * 3.));
    c = mix(c, vec3(lum(c)) * (.4 + .6 * t), .35 * deep) * glow;
    if (kind.y > 0.)
        c *= 1. - .59 * step(kind.y, p.x) * exp(-(p.x - kind.y) * 24.);
    c *= ink_.a;
    float k = inside * seen;
    o = vec4(c * mix(1. - .42 * deep, 1. - .63 * deep, stock.a), 1. - .63 * deep) * k; // light water doesn't shine through on top of it
}
)glsl";

} // namespace

void currentAt(const world::River &r, float x, float y, float &vx, float &vy)
{
    const int i = std::clamp(int(x / r.cell + .5f), 0, r.columns - 1), j = std::clamp(int(y / r.cell + .5f), 0, r.rows - 1);
    const size_t k = size_t(j) * r.columns + i;
    vx = r.vx[k] * r.cover();
    vy = r.vy[k] * r.cover();
}

std::string Things::open()
{
    if (std::string wrong = program_.make(vertex, world::World::fragment(fragment)); !wrong.empty())
        return wrong;
    glGenVertexArrays(1, &points_);
    glBindVertexArray(points_);
    glGenBuffers(1, &buffer_);
    glBindBuffer(GL_ARRAY_BUFFER, buffer_);
    for (GLuint i = 0; i < 4; ++i) {
        glEnableVertexAttribArray(i);
        glVertexAttribPointer(i, 4, GL_FLOAT, GL_FALSE, 16 * sizeof(float), reinterpret_cast<const void *>(size_t(i) * 4 * sizeof(float)));
        glVertexAttribDivisor(i, 1);
    }
    glBindVertexArray(0);
    inks.open();
    pictures.open();
    return {};
}

void Things::close()
{
    glUseProgram(0);
    glBindVertexArray(0);
    program_.drop();
    told_.drop();
    toldFails_ = false;
    glDeleteBuffers(1, &buffer_);
    glDeleteVertexArrays(1, &points_);
    buffer_ = points_ = 0;
    inks.close();
    pictures.close();
    all_.clear();
}

void Things::advance(double seconds, const Wants &wants, const world::River &river, float near, float unit)
{
    const float dt = float(seconds);
    near_ = near;
    unit_ = unit;
    time_ += seconds;
    inks.picture();
    pictures.take();
    for (auto &[id, t] : all_) {
        t.wanted = false;
        if (t.kind == Want::Word)
            inks.hold(t.ink.layer);
    }
    for (const Want &w : wants) {
        auto [i, fresh] = all_.try_emplace(w.id);
        Thing &t = i->second;
        static_cast<Want &>(t) = w;
        t.wanted = true;
        t.aspect = w.w / std::max(1.f, w.h);
        if (!fresh)
            continue;
        t.born = time_; // up the river, a little deeper down
        t.X = w.x - 46 * near;
        t.Y = w.y + 10 * near;
        t.S = w.h;
        if (w.quick > 100) {
            t.X = w.x;
            t.Y = w.y;
            t.D = w.deep;
            t.V = w.show;
        }
    }

    for (auto i = all_.begin(); i != all_.end();) {
        Thing &t = i->second;
        if (still) {
            if (!t.wanted) {
                i = all_.erase(i);
                continue;
            }
            t.L = t.lit ? 1 : 0;
            t.B = t.shine;
            t.S = t.h;
            t.X = t.x;
            t.Y = t.y;
            t.vx = t.vy = t.vs = 0;
            t.D = t.deep * (1 - t.rise * t.L);
            t.V = t.show;
            ++i;
            continue;
        }
        t.L += ((t.lit ? 1 : 0) - t.L) * toward(dt, t.lit ? 1 / .07f : 1 / .22f);
        t.B += (t.shine - t.B) * toward(dt, 5);
        if (t.wanted) {
            const float grown = t.h * (1 + t.swell * t.L);
            if (t.quick > 100) {
                t.X = t.x;
                t.Y = t.y;
                t.S = grown;
                t.vx = t.vy = t.vs = 0;
            } else {
                spring(t.X, t.vx, t.x - (t.kind == Want::Picture ? .5f * (grown - t.h) * t.aspect : 0), t.quick, dt);
                spring(t.Y, t.vy, t.y, t.quick, dt);
                spring(t.S, t.vs, grown, t.quick, dt);
            }
            if (time_ - t.born > t.wait) {
                const float deep = t.deep * (1 - t.rise * t.L), hurry = std::max(1.f, t.quick / 14);
                t.D += (deep - t.D) * (t.quick > 100 ? 1 : toward(dt, (deep < t.D ? 6.5f : 3.2f) * hurry));
                t.V += (t.show - t.V) * (t.quick > 100 ? 1 : toward(dt, (t.show > t.V ? 7 : 5) * hurry));
            }
        } else {
            // Large ones go down slowly and are carried further.
            const bool large = t.kind == Want::Picture && t.S > 200 * near;
            const float far = large ? 2.6f : 1.6f, slow = large ? .55f : 1;
            float cx = 0, cy = 0;
            currentAt(river, t.X + t.S * t.aspect / 2, t.Y, cx, cy);
            t.vx += (cx * far + 26 * near - t.vx) * toward(dt, 3);
            t.vy += (cy * far - t.vy) * toward(dt, 3);
            t.X += t.vx * dt;
            t.Y += t.vy * dt;
            t.D += (1 - t.D) * toward(dt, 4.2f * slow);
            t.V -= t.V * toward(dt, t.leaves > 0 ? t.leaves : (t.quick > 100 ? 30 : 4) * slow);
            if (t.V < .012f) {
                i = all_.erase(i);
                continue;
            }
        }
        ++i;
    }
}

void Things::start(int64_t id, const From &f)
{
    Thing &t = all_[id];
    t = {};
    t.X = f.left;
    t.Y = f.middle;
    t.S = f.height;
    t.D = f.deep;
    t.V = f.show;
    t.born = time_;
}

bool Things::moves() const
{
    return std::any_of(all_.begin(), all_.end(), [&](const auto &i) {
        const Thing &t = i.second;
        return t.wanted && !t.drifts && t.V > .2f && std::hypot(t.vx, t.vy, t.vs) > 30 * near_;
    });
}

void Things::settle()
{
    for (auto &[id, t] : all_) {
        t.X = t.x;
        t.Y = t.y;
        t.S = t.h;
        t.vx = t.vy = t.vs = 0;
    }
}

void Things::paint(world::World &world, int from, int to)
{
    std::vector<Thing *> order;
    for (auto &[id, t] : all_)
        if (t.V >= .01f && t.over >= from && t.over < to)
            order.push_back(&t);
    std::stable_sort(order.begin(), order.end(), [](const Thing *a, const Thing *b) { return a->over < b->over; });

    rows_.clear();
    for (const Thing *t : order) {
        const float wide = t->S * t->aspect;
        float part = 1, layer = 0, kind = 0, seen = t->V, shade = t->shade, last = t->B;
        if (t->kind == Want::Word) {
            if (t->ink.layer < 0)
                continue;
            part = t->ink.w / Inks::width;
            layer = float(t->ink.layer);
            shade = t->ink.top;
            last = t->ink.foot;
        } else {
            const bool sharp = t->edge > 0 && t->S > t->edge;
            const Pictures::Lies large = sharp ? pictures.find(t->path, true) : Pictures::Lies{}, small = large.layer < 0 ? pictures.find(t->path, false) : Pictures::Lies{};
            // Till a picture is there, and under it while it comes up, lies a still, dark one.
            if (large.layer < 0 && (small.layer < 0 || (small.since < 12 && !still)))
                rows_.insert(rows_.end(), {t->X, t->Y - t->S / 2, wide, t->S, 1, t->shade, float(t->seed % 97), 3, t->D, t->V, unit_, t->L, .7f + .3f * float(t->seed >> 24) / 255, .7f + .3f * float(t->seed >> 16 & 255) / 255, .7f + .3f * float(t->seed >> 8 & 255) / 255, t->B});
            if (large.layer >= 0) {
                kind = 2;
                layer = float(large.layer);
            } else if (small.layer >= 0) {
                kind = 1;
                layer = float(small.layer);
                seen *= still ? 1 : std::min(1.f, (small.since + 2) / 14.f);
            } else
                continue;
        }
        rows_.insert(rows_.end(), {t->X, t->Y - t->S / 2, wide, t->S, part, shade, layer, kind, t->D, seen, unit_, t->L, t->r, t->g, t->b, last});
    }
    if (rows_.empty())
        return;
    glBindVertexArray(points_);
    glBindBuffer(GL_ARRAY_BUFFER, buffer_);
    glBufferData(GL_ARRAY_BUFFER, GLsizeiptr(rows_.size() * sizeof(float)), rows_.data(), GL_STREAM_DRAW);
    // Where the water is painted coarsely it has told what it is like: each pixel looks there and works nothing out again.
    const bool told = world.tells() && !toldFails_ && (told_.id() || !(toldFails_ = !told_.make(vertex, world::World::fragment(fragment, true)).empty()));
    world::Program &program = told ? told_ : program_;
    told ? world.shareTold(program) : world.share(program);
    int unit = 8;
    for (const auto &[name, texture] : {std::pair{"inks", inks.texture()}, {"smalls", pictures.texture(false)}, {"larges", pictures.texture(true)}}) {
        glActiveTexture(GLenum(GL_TEXTURE0 + unit));
        glBindTexture(GL_TEXTURE_2D_ARRAY, texture);
        glUniform1i(program[name], unit++);
    }
    glEnable(GL_BLEND);
    glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
    glDrawArraysInstanced(GL_TRIANGLE_STRIP, 0, 4, GLsizei(rows_.size() / 16));
    glDisable(GL_BLEND);
    glBindVertexArray(0);
}
