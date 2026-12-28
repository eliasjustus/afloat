#include "strand.h"
#include <algorithm>
#include <cmath>

namespace {

const char *const vertex = R"(#version 300 es
precision highp float;
uniform vec2 size;
uniform vec4 box;
uniform float s;
out vec2 uv;
void main()
{
    vec2 q = vec2(gl_VertexID & 1, gl_VertexID >> 1);
    uv = (box.xy - 6. * s + q * (box.zw + 12. * s)) / size;
    gl_Position = vec4(uv.x * 2. - 1., 1. - uv.y * 2., 0, 1);
}
)";

// The song as one length of cloth, folded by its cover and thick where it is loud. What was heard lies in the light, what is
// to come in the shade, and where the light ends the cloth is gathered into a crease. Nothing in it is straight.
// Pixels are the line's own, from the box's lower left corner upwards; W, H: how large it is.
const char *const both = R"glsl(
uniform sampler2D columns;
uniform vec4 box;
uniform float s, now, born, deep;
uniform vec2 hand;   // where, how much
uniform vec3 inkA, inkB, inkC;
#define W (box.z / s)
#define H (box.w / s)

float ends(float x) { return ease(x / (W * .06)) * ease((W - x) / (W * .06)); }
uniform sampler2D threads, memory; // how far up each thread runs and how it lies to the light; what was really heard
uniform float drawn, zoom, count, day, phase;
uniform vec3 press, paper; // on light water
// Beside a list it is small, and calmer: fewer threads, gentler folds, a clearer edge.
float small() { return 1. - smoothstep(64., 112., H); }
float lies(float u, float row) { return mix(texture(threads, vec2(u, row)).r, row, .45 * small()); }
float lensX() { return clamp(hand.x * W, 34., W - 34.); }
float lens(float x) { return hand.y * min(11., H * .13) * (1. - smoothstep(16., 58., abs(x - lensX()))); }
// The hand spreads the moments round it, the ends stay.
float moment(float x)
{
    float hx = hand.x * W, side = x < hx ? hx : W - hx, t = abs(x - hx) / max(side, 1.);
    return clamp((hx + (x < hx ? -1. : 1.) * side * (t * (1. - .93 * zoom) + .93 * zoom * t * t * t)) / W, 0., 1.);
}
float loud(float u)
{
    vec4 c = texture(columns, vec2(u, .5)), m = texture(memory, vec2(u, .5));
    return mix(mix(c.g, .10 + .85 * m.r, m.a), c.r * (1. + .60 * clamp(m.r - m.b, -.4, .4) * m.a), drawn);
}
// Where the light ends; at the song's two ends it stays whole.
float bend() { return clamp(now * W, 10., W - 10.); }
float gather(float x) { float d = (x - bend()) / 17.; return exp(-d * d); }
// There the threads are drawn together: they run up into the crease and come down out of it.
float drawnUp(float x, float q)
{
    float d = (x - bend()) / 13.;
    return -H * .075 * d * exp(-d * d) * 2.2 * q * (1. - q) * 4. * born;
}
// Under the hand the two halves part where the time stands: how the cloth is folded gives way to that.
vec3 parting(float u, float eye, vec3 b)
{
    float m = clamp(.5 * (lies(u, .5 - .5 / count) + lies(u, .5 + .5 / count)), .06, .94), to = clamp((b.y - b.z) / max(b.x + b.y, .1), .1, .9);
    return vec3(m, to, min(1., eye / 4.));
}
float parted(float q, vec3 m) { return mix(q, q < m.x ? q / m.x * m.y : m.y + (q - m.x) / (1. - m.x) * (1. - m.y), m.z); }
vec3 shape(float x) // how far it reaches up and down, and where its middle runs
{
    float u = moment(x), r = .0022, e = ends(x), g = gather(x), eye = lens(x);
    float v = clamp((loud(u) * 2. + loud(u - r) + loud(u + r)) / 4., 0., 1.1);
    v = .10 + .90 * pow(v, 1.55);
    vec2 crown = texture(threads, vec2(u, .5)).ba, h = v * crown * H * .42;
    h /= pow(1. + pow(h / (H * .43), vec2(5.)), vec2(.2)); // the box has a top
    h = mix(h, clamp(h * .80, vec2(H * .155), vec2(H * .36)), g); // seen in the quietest part too
    h *= (1. - .22 * eye / 11.) * mix(e, ease(min(x, W - x) / 18.), .8 * g) * born;
    float middle = H * (.036 * sin(u * 8.5 + phase) + .020 * sin(u * 21. + phase * 1.7)) * e * (1. - min(1., eye / 4.));
    return vec3(h, middle);
}
const float e = 2.2; // the light follows the broad shape
)glsl";

// Where the threads run is the same all the way up a column of pixels: it is worked out once for each, a row for a thread.
// How it leans, how it lies to the light, its height in whole pixels and what is over: half a float is too coarse for both at once.
const char *const columnText = R"glsl(
uniform float left; // the first column, in pixels
out vec4 o;
void main()
{
    float x = (floor(gl_FragCoord.x) + left + .5 - box.x) / s, j = floor(gl_FragCoord.y);
    float eye = lens(x);
    vec3 a = shape(x - e), b = shape(x), c_ = shape(x + e);
    float u = moment(x), u0 = moment(x - e), u2 = moment(x + e), g0 = lens(x - e), g2 = lens(x + e);
    vec3 m0 = parting(u0, g0, a), m1 = parting(u, eye, b), m2 = parting(u2, g2, c_);
    float row = (j + .5) / count, side = j < count * .5 ? -1. : 1.;
    vec4 q = texture(threads, vec2(u, row));
    q.r = parted(lies(u, row), m1);
    float Y = b.z + mix(-b.y, b.x, q.r) + side * eye + drawnUp(x, q.r) * (1. - m1.z);
    float q0 = parted(lies(u0, row), m0), q2 = parted(lies(u2, row), m2);
    float Y0 = a.z + mix(-a.y, a.x, q0) + side * g0 + drawnUp(x - e, q0) * (1. - m0.z), Y2 = c_.z + mix(-c_.y, c_.x, q2) + side * g2 + drawnUp(x + e, q2) * (1. - m2.z);
    float slope = (Y2 - Y0) / (2. * e), face = .5 + .5 * slope / sqrt(.45 + slope * slope); // the light comes from the upper left
    o = vec4(slope, clamp(q.g * .66 + face * .30 + .22 * (q.r - .5), 0., 1.), floor(Y), fract(Y));
}
)glsl";

const char *const fragment = R"glsl(
in vec2 uv;
out vec4 o;
uniform highp sampler2D runs; // what columnText worked out
uniform float left;
vec3 waterInk()
{
    vec4 d = inked(uv);
    vec3 t = sqrt(d.rgb / max(d.a, .002) + 1e-6);
    return t / max(max(t.r, t.g), max(t.b, .2));
}
void main()
{
    vec2 p = vec2((uv.x * size.x - box.x) / s, (box.y + box.w - uv.y * size.y) / s);
    float y = p.y - H * .5, px = 1. / s, eye = lens(p.x);
    vec3 b = shape(p.x);
    float u = moment(p.x);
    // The crease runs down the cloth in a bend.
    float high = clamp((y - b.z) / max(y > b.z ? b.x + eye : b.y + eye, 1.), -1.2, 1.2);
    float d = p.x - bend() - min(6., H * .06) * sin(high * 2.5), over = max(smoothstep(.7, -.7, d), smoothstep(.985, 1., now)); // over is over
    float little = small(), space = (b.x + b.y) / (count - 1.) * (1. - .30 * little), half_ = count * .5;
    // The cover's second colour comes and goes along the song.
    vec3 inkL = mix(inkA, inkC, .5 + .5 * sin(u * 9. + phase * 2.3));
    vec3 ivory = mix(vec3(1., .965, .90), inkL, .12), cold = mix(mix(vec3(lum(inkB)), inkB, .8), inkL, .30);
    float ink_ = 0., body = 0., bodyL = 0., lastY = 0., lastL = .4;
    vec3 thread = vec3(0);
    if (y < b.x + b.z + eye + 3. && y > b.z - b.y - eye - 3.)
    for (float j = 0.; j < count; j++) {
        vec4 run = texelFetch(runs, ivec2(int(gl_FragCoord.x) - int(left), int(j)), 0);
        float slope = run.x, l = run.y, Y = run.z + run.w;
        if (j > 0. && y > lastY - .5 && y <= Y + .5) {
            body = j == half_ ? 1. - smoothstep(0., 2.5, eye) : 1.;
            bodyL = mix(lastL, l, clamp((y - lastY) / max(Y - lastY, .3), 0., 1.));
        }
        float edge = max(step(j, .5), step(count - 1.5, j)), odd = mod(j, 2.);
        float room = max(edge, odd > .5 ? smoothstep(1.7, 3.0, space) : mod(j, 4.) > 1. ? smoothstep(.8, 1.6, space) : 1.);
        float wide_ = mix(.60 + .30 * edge, .50 + .90 * l * l + .30 * edge, over);
        float line = clamp((wide_ * .5 - abs(y - Y) / sqrt(1. + slope * slope)) / px + .5, 0., 1.) * min(1., wide_ * s + .2) * room;
        if (line > ink_) {
            ink_ = line;
            vec3 lit = inkL * (.46 + .80 * l), dim = cold * (.22 + .46 * l + (.26 + .22 * little) * edge) * (1. + .40 * little);
            if (day > 0.) {
                lit = mix(lit, press * mix(.42, .80, l), day);
                dim = mix(dim, mix(press, paper, .34 - .16 * edge), day);
            }
            thread = mix(dim, lit, over);
        }
        lastY = Y; lastL = l;
    }
    // The cloth between the threads.
    vec3 shade = waterInk() * mix(cold, vec3(1.), .5) * (.03 + .05 * little + .30 * bodyL * bodyL), light = inkL * (.05 + .20 * bodyL + .56 * bodyL * bodyL);
    if (day > 0.) {
        shade = mix(shade, mix(paper, press, .22 - .12 * bodyL), day);
        light = mix(light, mix(press * .78, mix(press, paper, .62), bodyL * bodyL), day);
    }
    // The crease: the last of the light on its back, its shadow behind it.
    float rim = clamp(1. - high * high, 0., 1.), broad = (.55 + 1.35 * rim) * (1. + .15 * little);
    float back = exp(-pow((d + broad) / broad, 2.)) * (.55 + .45 * rim), swell = d < 0. ? exp(d / 13.) : 0., behind = d > 0. ? exp(-d / 8.) : 0.;
    float pleat = sin((abs(d) - 1.) * (.62 + .10 * high)) * exp(-abs(d) / 15.) * smoothstep(1., 4., abs(d));
    shade *= (1. - .62 * behind * mix(1., .35, day)) * (1. + .7 * pleat * mix(1., .2, day));
    light = mix(light, mix(ivory, mix(press, paper, .75), day), swell * swell * .34) * (1. - .42 * pleat * mix(1., .4, day));
    thread = mix(thread, mix(ivory, press * .5, day), swell * .50 * over) * (1. - .45 * behind * mix(1., .2, day));
    vec4 c = vec4(mix(shade, light, over), 1.) * body * mix(mix(.62, .54, day), .90, over);
    c = mix(c, vec4(thread, 1.), ink_);
    float cloth = max(body, ink_);
    c = mix(c, vec4(mix(ivory * 1.05, vec3(1.), day), 1.), back * cloth);
    if (day > 0.) c = mix(c, vec4(press * .55, 1.), day * exp(-pow((d - 1.2) / 1.0, 2.)) * cloth);
    c += vec4(mix(ivory, inkL, .4), .3) * exp(-abs(d) / 7.) * smoothstep(1.25, .6, abs(high)) * .16 * (1. - cloth) * (1. - day) * (1. - smoothstep(0., 3., eye));
    // Calm water under the time.
    float under = hand.y * .50 * (1. - cloth) * (1. - smoothstep(eye - 1.5, eye + 1., abs(y))) * smoothstep(1., 4., eye);
    c += vec4(mix(vec3(0), paper, day), 1.) * under * (1. - c.a);
    o = c * smoothstep(.4, 3., b.x + b.y) * (1. - smoothstep(0., 1., deep)) * smoothstep(0., .25, born) * smoothstep(-1., 2., p.y) * smoothstep(H + 1., H - 2., p.y);
}
)glsl";

} // namespace

std::string Strand::open()
{
    if (std::string wrong = program_.make(vertex, world::World::fragment(std::string(both) + fragment)); !wrong.empty())
        return wrong;
    if (std::string wrong = column_.make(world::World::vertex, world::World::fragment(std::string(both) + columnText)); !wrong.empty())
        return wrong;
    glGenVertexArrays(1, &points_);
    laid_ = -1;
    heard.fresh = true;
    return {};
}

void Strand::close()
{
    heard.save();
    glUseProgram(0);
    program_.drop();
    column_.drop();
    runs_.drop();
    for (GLuint *t : {&columns_, &threads_, &memory_}) {
        glDeleteTextures(1, t);
        *t = 0;
    }
    glDeleteVertexArrays(1, &points_);
    points_ = 0;
}

void Strand::remember()
{
    const std::vector<float> v = heard.told();
    heard.fresh = false;
    glActiveTexture(GL_TEXTURE8);
    if (memory_) {
        glBindTexture(GL_TEXTURE_2D, memory_);
        glTexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, Heard::moments, 1, GL_RGBA, GL_FLOAT, v.data());
    } else
        memory_ = world::texture({GL_RGBA16F, GL_RGBA, GL_FLOAT}, Heard::moments, 1, v.data());
}

void Strand::lay(Crest &c)
{
    const Crest::Shape &r = c.shape();
    if (r.number == laid_)
        return;
    laid_ = r.number;
    constexpr int across = Crest::across;
    const Print &p = c.print();
    // Songs that are loud all along: their own differences are drawn larger.
    std::vector<float> sorted = r.loud;
    std::sort(sorted.begin(), sorted.end());
    const double lo = sorted[sorted.size() / 14], hi = sorted[sorted.size() * 24 / 25], span = std::max(.10, hi - lo);
    const double least = *std::min_element(p.relief.begin(), p.relief.end()), most = std::max(least + 1e-6, *std::max_element(p.relief.begin(), p.relief.end()));
    std::vector<float> v;
    loud_.clear();
    for (size_t i = 0; i < across; ++i) {
        const double at = double(i) / (across - 1) * (Print::grid - 1);
        const size_t k = std::min<size_t>(size_t(at), Print::grid - 2);
        const double own = (std::lerp(p.relief[k], p.relief[k + 1], at - double(k)) - least) / (most - least); // the cover's own height
        const double body = r.sounds ? .25 * r.loud[i] + .75 * (.12 + .88 * std::clamp((r.loud[i] - lo) / span, -.1, 1.05)) : .30 + .55 * own;
        loud_.push_back(float(std::clamp((body - .12) / .88, 0., 1.)));
        v.insert(v.end(), {float(body), float(.36 + .16 * own), 0, 1}); // the second: nobody knows yet how loud it is
    }
    glActiveTexture(GL_TEXTURE8);
    glDeleteTextures(1, &columns_);
    columns_ = world::texture({GL_RGBA16F, GL_RGBA, GL_FLOAT}, across, 1, v.data());
    phase_ = float(std::fmod(p.phase, 6.2831853));
    // The threads as this cover folds them: how far up each runs, and how much of it is turned to us.
    constexpr int N = threads;
    std::vector<float> f(size_t(across) * N * 4, 0);
    for (int i = 0; i < across; ++i) {
        std::array<double, N> y;
        const auto fold = [&](double k) {
            const double q = k * (r.layers - 1);
            const int j = std::min(int(q), r.layers - 2);
            return -std::lerp(double(r.folds[size_t(j * across + i)]), double(r.folds[size_t((j + 1) * across + i)]), q - j);
        };
        const double low = fold(1), high = fold(0), all = high - low;
        double before = 0;
        const auto peak = [&](double q) { const double a = 1 - std::abs(std::sin(q)); return a * a; }; // summits, no two songs' alike
        const double u = double(i) / (across - 1), bent = u + .013 * std::sin(u * 41 + p.phase), crown = .80 + (.34 * peak(bent * 17 + p.phase) + .20 * peak(bent * 39 + p.phase * 3) + .08 * peak(bent * 90)) * (1 - .5 * p.calm);
        const double bent2 = u + .017 * std::sin(u * 33 + p.phase * 2), under = .80 + (.30 * peak(bent2 * 13 + p.phase * 4) + .22 * peak(bent2 * 31 + p.phase * 5) + .08 * peak(bent2 * 77)) * (1 - .5 * p.calm);
        for (int j = 0; j < N; ++j) {
            const double even = double(j) / (N - 1), own = all > 1 ? (fold(1 - even) - low) / all : even;
            const double live = 1 - .55 * p.calm, fine = 1 + .9 * p.etched + .5 * p.lattice, wide = 1 - .35 * p.curved;
            const double roll = live * (.150 * std::sin(even * 4.2 + u * 15 * wide + p.phase) + .085 * std::sin(even * 7.5 - u * 34 * fine * wide + p.phase * 1.7) + .040 * std::sin(even * 11 + u * 83 * fine + p.phase * 2.3));
            y[size_t(j)] = before = std::max(before + (j ? .12 / N : 0), even + (1.5 * (own - even) + roll) * std::pow(std::sin(3.14159 * even), .8));
        }
        for (int j = 0; j < N; ++j) {
            const double gap = (y[size_t(std::min(j + 1, N - 1))] - y[size_t(std::max(j - 1, 0))]) / before * (N - 1) / (j == 0 || j == N - 1 ? 1 : 2);
            float *q = &f[(size_t(j) * size_t(across) + size_t(i)) * 4];
            q[0] = float(y[size_t(j)] / before);
            q[1] = float(std::clamp((gap - .30) / 1.55, 0., 1.));
            q[2] = float(crown);
            q[3] = float(under); // and on its lower side
        }
    }
    glDeleteTextures(1, &threads_);
    threads_ = world::texture({GL_RGBA16F, GL_RGBA, GL_FLOAT}, across, N, f.data());
    const auto rgb = [](QColor q) { return std::array<float, 3>{q.redF(), q.greenF(), q.blueF()}; };
    const double hue = p.hue();
    heardInk_ = rgb(QColor::fromHsvF(float(hue - std::floor(hue)), float(p.strength() * .72), 1));
    const double other = hue + .085 * (1 - .79 * std::max({p.calm, p.lattice, p.curved, p.etched}));
    otherInk_ = rgb(QColor::fromHsvF(float(other - std::floor(other)), float(p.strength() * .76), 1));
    waitInk_ = rgb(p.ink);
}

void Strand::advance(double dt, Crest &c, const State &s)
{
    sinks_ = c.songs() != songs_;
    if (sinks_ && (born_ -= s.still ? 1 : dt / .22) <= 0) { // the last song goes down, then this one comes up
        songs_ = c.songs();
        born_ = 0;
        at_ = s.at;
        heard.turn(s.song);
        sinks_ = false;
    }
    if (!sinks_)
        s_ = s;
    else { // that one stays as it was
        s_.box = s.box;
        s_.scale = s.scale;
        s_.deep = s.deep;
        s_.still = s.still;
    }
    // A jump is a quick run, not a cut; the hand has it at once.
    at_ = s_.still || c.held() || std::abs(s_.at - at_) < .0015 ? s_.at : at_ + (s_.at - at_) * (1 - std::exp(-dt * 13));
    hand_ = world::ease(float(c.hand()));
    spot_ = float(c.spot());
    zoom_ = world::ease(float(1 - c.finer()));
    if (!sinks_) {
        lay(c);
        sound_ = c.shape().sounds ? world::ease(float(c.grown())) : 0;
        if (heard.fresh)
            remember();
        born_ = s.still ? 1 : std::min(1., born_ + dt / .7);
    }
    if (shows())
        run();
}

// What both drawings are told.
void Strand::tell(world::Program &p)
{
    const auto put = [&](int unit, const char *name, GLuint t) {
        glActiveTexture(GL_TEXTURE0 + GLenum(unit));
        glBindTexture(GL_TEXTURE_2D, t);
        glUniform1i(p[name], unit);
    };
    put(8, "columns", columns_);
    put(9, "threads", threads_);
    put(10, "memory", memory_);
    const world::Box &b = s_.box;
    glUniform4f(p["box"], b.x, b.y, b.w, b.h);
    const std::pair<const char *, float> all[] = {{"s", s_.scale}, {"now", float(at_)}, {"born", float(born_)}, {"deep", s_.deep}, {"day", s_.day}, {"drawn", sound_}, {"zoom", zoom_}, {"count", float(threads)}, {"phase", phase_}, {"left", left_}};
    for (const auto &[n, v] : all)
        glUniform1f(p[n], v);
    glUniform2f(p["hand"], spot_, hand_);
}

// Works out where the threads run now.
void Strand::run()
{
    const world::Box &b = s_.box;
    left_ = std::floor(b.x - 6 * s_.scale) - 1;
    const int wide = std::max(1, int(std::ceil(b.w + 12 * s_.scale)) + 3);
    if (!runs_.picture || runs_.w < wide || runs_.w > 2 * wide) {
        runs_.drop();
        runs_.make({GL_RGBA16F, GL_RGBA, GL_FLOAT}, wide, threads, {});
    }
    glDisable(GL_BLEND);
    glBindVertexArray(points_);
    glUseProgram(column_.id());
    tell(column_);
    glBindFramebuffer(GL_FRAMEBUFFER, runs_.into);
    glViewport(0, 0, wide, threads);
    glDrawArrays(GL_TRIANGLES, 0, 3);
    glBindFramebuffer(GL_FRAMEBUFFER, 0); // the caller's to set again, as after the river's
    glBindVertexArray(0);
}

float Strand::loudAt(double u) const
{
    return loud_.empty() ? .4f : loud_[size_t(std::clamp(u, 0., 1.) * double(loud_.size() - 1))];
}

void Strand::paint(world::World &world)
{
    if (!shows() || !runs_.picture)
        return;
    world::Program &p = program_;
    glBindVertexArray(points_);
    world.share(p);
    tell(p);
    glActiveTexture(GL_TEXTURE11);
    glBindTexture(GL_TEXTURE_2D, runs_.picture);
    glUniform1i(p["runs"], 11);
    glUniform3fv(p["inkA"], 1, heardInk_.data());
    glUniform3fv(p["inkC"], 1, otherInk_.data());
    glUniform3fv(p["inkB"], 1, waitInk_.data());
    glUniform3fv(p["press"], 1, s_.ink.data());
    glUniform3fv(p["paper"], 1, s_.paper.data());
    glEnable(GL_BLEND);
    glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
    glDrawArrays(GL_TRIANGLE_STRIP, 0, 4);
    glDisable(GL_BLEND);
    glBindVertexArray(0);
}
