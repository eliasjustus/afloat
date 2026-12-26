#include "world.h"
#include <algorithm>
#include <chrono>
#include <cmath>

namespace world {
namespace {

const std::string common =
#include "shaders/common.glsl"
    ;
const std::string carried =
#include "shaders/carried.glsl"
    ;
const std::string light =
#include "shaders/light.glsl"
    ;
const std::string foldsText =
#include "shaders/folds.frag"
    ;
const std::string colourText =
#include "shaders/colour.frag"
    ;
const std::string wakeText =
#include "shaders/wake.frag"
    ;
const std::string slopesText =
#include "shaders/slopes.frag"
    ;
const std::string smoothText =
#include "shaders/smooth.frag"
    ;
const std::string waterText =
#include "shaders/water.frag"
    ;

// Into a sheet: its first row is the top one.
const char *const flat = R"(#version 300 es
out vec2 uv;
void main() { vec2 p = vec2((gl_VertexID << 1) & 2, gl_VertexID & 2); uv = p; gl_Position = vec4(p * 2. - 1., 0, 1); }
)";

constexpr double wave = 1 / 120.; // seconds from one step of the waves to the next

const Kind bathKind{GL_R16F, GL_RED, GL_HALF_FLOAT, GL_CLAMP_TO_EDGE, 5};
const Kind lightKind{GL_RGBA16F, GL_RGBA, GL_FLOAT};
const Kind wakeKind{GL_RG16F, GL_RG, GL_HALF_FLOAT};
const Kind paintKind{GL_RGBA8, GL_RGBA, GL_UNSIGNED_BYTE};

void bind(Program &p, int unit, const char *name, GLuint t)
{
    glActiveTexture(GL_TEXTURE0 + unit);
    glBindTexture(GL_TEXTURE_2D, t);
    glUniform1i(p[name], unit);
}

// Every part of a drawing that goes with the time comes round after this long.
float round(double seconds) { return float(std::fmod(seconds, 25600)); }

void plain() // nothing of what others left behind
{
    glDisable(GL_BLEND);
    glDisable(GL_DEPTH_TEST);
    glDisable(GL_STENCIL_TEST);
    glDisable(GL_SCISSOR_TEST);
    glDisable(GL_CULL_FACE);
    glColorMask(GL_TRUE, GL_TRUE, GL_TRUE, GL_TRUE);
}

} // namespace

const char *const World::vertex = R"(#version 300 es
out vec2 uv;
void main() { vec2 p = vec2((gl_VertexID << 1) & 2, gl_VertexID & 2); uv = vec2(p.x, 1. - p.y); gl_Position = vec4(p * 2. - 1., 0, 1); }
)";

std::string World::fragment(const std::string &text) { return common + light + text; }

std::string World::open(int w, int h, Box cover)
{
    struct Part { Program &program; const char *vertex; std::string text; };
    for (const Part &p : {Part{folds_, flat, common + carried + foldsText}, {colour_, flat, common + carried + colourText}, {waves_, flat, common + wakeText},
                          {slopes_, flat, common + slopesText}, {smooth_, flat, common + smoothText}, {water_, vertex, fragment(waterText)}})
        if (std::string wrong = p.program.make(p.vertex, p.text); !wrong.empty()) {
            close();
            return wrong;
        }
    glGenVertexArrays(1, &points_);
    bath = colour = wake = 0;
    fresh_ = true;
    begun_ = false;
    art_ = cover;
    fit(w, h, {});
    return {};
}

void World::close()
{
    if (coming_.valid())
        coming_.wait();
    coming_ = {};
    glUseProgram(0); // one in use would stay
    glBindVertexArray(0);
    for (Program *p : {&folds_, &colour_, &waves_, &water_, &slopes_, &smooth_})
        p->drop();
    for (Sheet *s : {&bath_[0], &bath_[1], &colours_[0], &colours_[1], &wakes_[0], &wakes_[1], &leaning_, &smoothed_, &coarse_})
        s->drop();
    drop(is_);
    drop(was_);
    for (GLuint *t : {&flow_, &quiet_, &prow_}) {
        glDeleteTextures(1, t);
        *t = 0;
    }
    glDeleteVertexArrays(1, &points_);
    points_ = 0;
}

void World::resize(int w, int h) { fit(w, h, {}); }

void World::resize(int w, int h, Box old) { fit(w, h, {old.x / w, old.y / h, old.w / w, old.h / h}); }

void World::fit(int w, int h, const Sheet::Place &old)
{
    plain();
    w_ = std::max(w, 8);
    h_ = std::max(h, 8);
    const float wide = float(w_) / h_ / 1.791f;
    span_ = wide > 1.3f ? wide : 1;
    river_.resize(w_, h_, span_);
    river_.source(art_);
    if (is_.folds)
        river_.bed(ground_);
    glDeleteTextures(1, &flow_);
    flow_ = texture(lightKind, river_.columns, river_.rows);
    smoothed_.make(lightKind, river_.columns * 4, river_.rows * 4, {});
    lay(old);
    glDeleteTextures(1, &quiet_);
    const std::vector<uint8_t> none(size_t(quietColumns()) * quietRows, 0);
    quiet_ = texture({GL_R8, GL_RED, GL_UNSIGNED_BYTE}, quietColumns(), quietRows, none.data());
    upload();
    lean();
    glBindFramebuffer(GL_FRAMEBUFFER, 0);
}

// The pictures the river is kept in.
void World::lay(const Sheet::Place &old)
{
    const auto high = [&](int across) { return int(std::clamp((long long)across * h_ / w_, 8LL, 4096LL)); }; // no card has to take more
    const int folds = std::min(across(480) * 2, 8192), slopes = folds * 3 / 4, colours = across(480), wakes = across(560);
    for (Sheet &s : bath_)
        if (!s.make(bathKind, folds, high(folds), old))
            fresh_ = true;
    leaning_.make(lightKind, slopes, high(slopes), {});
    for (Sheet &s : colours_)
        s.make(lightKind, colours, high(colours), old);
    for (Sheet &s : wakes_)
        s.make(wakeKind, wakes, high(wakes), old);
    if (detail_.paint < 1)
        coarse_.make(paintKind, std::max(8, int(w_ * detail_.paint)), std::max(8, int(h_ * detail_.paint)), {});
    else
        coarse_.drop();
}

void World::detail(const Detail &d)
{
    if (d == detail_)
        return;
    detail_ = d;
    if (!points_) // not open yet
        return;
    plain();
    glBindVertexArray(points_);
    lay({});
    lean();
    glBindFramebuffer(GL_FRAMEBUFFER, 0);
}

void World::place(Box a)
{
    moved_ += std::hypot(a.x - art_.x, a.y - art_.y);
    if (std::abs(a.x - art_.x) + std::abs(a.y - art_.y) + std::abs(a.w - art_.w) > .2f) {
        art_ = a;
        river_.source(a);
    }
}

void World::hide(bool h) { hidden_ = h; }

void World::bring(std::shared_ptr<const Cover> cover)
{
    wanted_ = false;
    if (coming_.valid() && coming_.wait_for(std::chrono::seconds(0)) != std::future_status::ready)
        next_ = std::move(cover); // songs skipped quickly: only the last one counts
    else
        begin(std::move(cover));
}

void World::begin(std::shared_ptr<const Cover> cover)
{
    next_ = nullptr;
    coming_ = std::async(std::launch::async, [cover] { return Made{foldsOf(*cover, 1024, 640), rimOf(*cover), paperOf(*cover)}; });
}

void World::turn() { wanted_ = true; }

void World::finish()
{
    wanted_ = true;
    if (next_) {
        coming_.wait();
        begin(next_);
    }
    if (coming_.valid())
        take();
}

void World::drop(Source &s)
{
    for (GLuint t : {s.folds, s.tone, s.rim})
        glDeleteTextures(1, &t);
    s = {};
}

void World::take()
{
    Made m = coming_.get();
    wanted_ = false;
    drop(was_);
    was_ = is_;
    std::vector<float> v(m.folds.light.size() * 2);
    for (size_t i = 0; i < m.folds.light.size(); ++i) {
        v[2 * i] = m.folds.light[i];
        v[2 * i + 1] = m.folds.soft[i];
    }
    is_.folds = texture({GL_RG16F, GL_RG, GL_FLOAT, GL_MIRRORED_REPEAT, 5}, m.folds.w, m.folds.h, v.data());
    is_.tone = texture({GL_RGB16F, GL_RGB, GL_FLOAT, GL_MIRRORED_REPEAT}, m.folds.toneW, m.folds.toneH, m.folds.tone.data());
    is_.rim = texture({GL_RGBA16F, GL_RGBA, GL_FLOAT, GL_REPEAT}, Rim::count, 1, m.rim.ink);
    is_.vivid = m.rim.vivid;
    is_.paper = m.paper;
    ground_ = std::move(m.folds);
    turned_ = was_.folds ? -.4 : 99;
    inlet_ = was_.folds ? 0 : 1;
    river_.bed(ground_);
}

void World::hear(const Music &m)
{
    const bool drop = music_.drop || m.drop; // until it was used
    music_ = m;
    music_.drop = drop;
}

void World::pour(float strength) { pace_.pour(strength); }

void World::stroke(float x0, float y0, float x1, float y1, float press)
{
    hand_ = {x0, y0, x1, y1, press};
    alive_ = 5;
}

void World::drip(float x, float y, float press)
{
    drop_ = {x, y, press};
    alive_ = 5;
}

void World::push(float x, float y, float vx, float vy)
{
    const float per = .5f / art_.w;
    river_.push(x, y, vx * per, vy * per);
}

void World::lamp(float x, float y, float lit) { lamp_ = {x, y, lit}; }

void World::answers(float waves, float light)
{
    answerWaves_ = waves;
    answerLight_ = light;
}

void World::leak(Box b, float much, GLuint pictures, int layer, const Colour &c) { leak_ = {b, much, pictures, layer, c}; }

// How light the river is now, between one cover and the next.
void World::dawn(double dt)
{
    const auto part = [](float &x, float to, float k) { x += (to - x) * k; };
    part(lit_, lights_ ? 1 : 0, 1 - std::exp(-float(dt) * 3));
    if (std::abs(lit_ - (lights_ ? 1 : 0)) < .002f)
        lit_ = lights_ ? 1 : 0;
    const float k = was_.folds ? ease(float(turned_ / 1.1)) : 1; // sooner than the folds: in between nothing reads well
    const Paper &to = is_.paper, &from = was_.folds ? was_.paper : is_.paper, &a = from.on ? from : to, &b = to.on ? to : from;
    const auto mix = [k](float x, float y) { return x + (y - x) * k; };
    day_.much = lit_ * mix(from.on, to.on);
    day_.dark = lit_ * mix(from.on && from.darkInk, to.on && to.darkInk);
    for (size_t i = 0; i < 3; ++i) {
        day_.stock[i] = mix(a.stock[i], b.stock[i]);
        day_.second[i] = mix(a.second[i], b.second[i]);
        day_.ink[i] = mix(a.ink[i], b.ink[i]);
        day_.accent[i] = mix(a.accent[i], b.accent[i]);
    }
}

void World::quiet(const std::vector<uint8_t> &map)
{
    if (map.size() != size_t(quietColumns()) * quietRows)
        return;
    glActiveTexture(GL_TEXTURE0);
    glBindTexture(GL_TEXTURE_2D, quiet_);
    glPixelStorei(GL_UNPACK_ALIGNMENT, 1);
    glTexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, quietColumns(), quietRows, GL_RED, GL_UNSIGNED_BYTE, map.data());
    glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
}

void World::advance(double dt, bool playing)
{
    plain();
    glBindVertexArray(points_);
    if (coming_.valid() && (next_ || wanted_) && coming_.wait_for(std::chrono::seconds(0)) == std::future_status::ready)
        next_ ? begin(next_) : take();
    time_ += dt;
    pace_.advance(dt, music_, playing);
    music_.drop = false;
    inlet_ = std::min(1., inlet_ + dt * .8 * (1.02 - inlet_));
    if (was_.folds && (turned_ += dt * .55) > 4)
        drop(was_);
    dawn(dt);
    due_ += dt;
    for (;;) {
        if (part_ == 0)
            parts_ = pulled_.on && detail_.sheets >= 1 ? 3 : 1;
        if (due_ < detail_.each / parts_)
            break;
        due_ -= detail_.each / parts_;
        if (due_ > .5) // it slept
            due_ = 0;
        step(part_, parts_);
        part_ = (part_ + 1) % parts_;
    }
    roam_ += ((pulled_.on ? 1 : 0) - roam_) * (1 - std::exp(-float(dt) * (pulled_.on ? 8 : .9f)));
    if (roam_ < .01f && !pulled_.on)
        roam_ = 0;
    if (answerWaves_ > 0 && alive_ > 0) {
        alive_ -= dt;
        wavesDue_ = std::min(wavesDue_ + dt, .06);
        const int n = int(wavesDue_ / wave);
        for (int k = 0; k < n; ++k)
            swell(k, n);
        wavesDue_ -= n * wave;
        if (n)
            hand_.press = drop_.press = 0;
    }
    glBindFramebuffer(GL_FRAMEBUFFER, 0); // whoever paints without one of their own must not paint into the river
}

void World::stand(double dt)
{
    plain();
    glBindVertexArray(points_);
    if (coming_.valid() && (next_ || wanted_) && coming_.wait_for(std::chrono::seconds(0)) == std::future_status::ready) {
        next_ ? begin(next_) : take();
        stands_ = next_ != nullptr;
        rested_ = 1;
    }
    turned_ = 99;
    inlet_ = 1;
    drop(was_);
    lit_ = lights_;
    dawn(0);
    due_ = alive_ = 0;
    if (moved_ > .5f || fresh_) { // a hand may still be pulling at the view
        moved_ = 0;
        stands_ = false;
        rested_ = 0;
    }
    rested_ += dt;
    if (!stands_ && rested_ > .2) {
        stands_ = true;
        pace_.pour(.62);
        for (int i = 0; i < int(std::lround(5.5 / detail_.each)); ++i) {
            pace_.advance(detail_.each, {}, true);
            step();
        }
    }
    glBindFramebuffer(GL_FRAMEBUFFER, 0);
}

// One stirring: the river goes on, and folds and colours with it. Fast water in small parts, or its threads break.
void World::step(int part, int of)
{
    // A wave turns the water quickly. The picture has gone on with the current shown till now: folds and colours go that way
    // first and in smaller parts, or it jumps at every stirring.
    const auto on = [&] {
        river_.advance(float(detail_.each), pace_);
        upload();
    };
    if (of == 1)
        on();
    moving_ = hidden_ ? 1 : std::clamp(moved_ / art_.w * 220 * of - .15f, 0.f, 1.f);
    moved_ = 0;
    const int parts = (pace_.pouring() > .04 ? int(3 + 4 * std::min(1., pace_.pouring() * 1.6)) : 2) / of + (of > 1), stains = of > 1 ? 1 : 2;
    if (is_.folds) {
        for (int k = 0; k < parts; ++k)
            stir(detail_.each / of / parts);
        lean();
        for (int k = 0; k < stains; ++k)
            stain(detail_.each / of / stains);
    }
    if (of > 1 && part == of - 1)
        on();
}

void World::tide(const Prow *t)
{
    river_.sweep(t);
    pulled_.on = t && detail_.sheets >= .5f; // where a computer can do no more the current alone goes along
    if (!pulled_.on)
        return;
    alive_ = std::max(alive_, 4.);
    pulled_ = {true, t->lies, t->at / art_.w, t->hand};
    std::array<float, Prow::cells * 8> v = t->v;
    for (size_t i = 0; i < Prow::cells; ++i)
        v[i * 4] = (v[i * 4] - t->at) / art_.w; // from the hand, in covers: half a float is too coarse for pixels
    glActiveTexture(GL_TEXTURE0);
    if (prow_) {
        glBindTexture(GL_TEXTURE_2D, prow_);
        glTexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, Prow::cells, 2, GL_RGBA, GL_FLOAT, v.data());
    } else
        prow_ = texture({GL_RGBA16F, GL_RGBA, GL_FLOAT}, Prow::cells, 2, v.data());
}

void World::use(Program &p)
{
    glUseProgram(p.id());
    glUniform4f(p["art"], art_.x + art_.w / 2, art_.y + art_.h / 2, art_.w, art_.h);
    glUniform2f(p["size"], float(w_), float(h_));
    glUniform1f(p["span"], span_);
    glUniform1f(p["coarse"], std::round(-std::log2(detail_.sheets)));
}

void World::draw() { glDrawArrays(GL_TRIANGLES, 0, 3); }

void World::upload()
{
    const size_t n = river_.vx.size();
    rows_.resize(n * 4);
    for (size_t i = 0; i < n; ++i) {
        rows_[4 * i] = river_.bedX[i];
        rows_[4 * i + 1] = river_.bedY[i];
        rows_[4 * i + 2] = river_.vx[i];
        rows_[4 * i + 3] = river_.vy[i];
    }
    glActiveTexture(GL_TEXTURE0);
    glBindTexture(GL_TEXTURE_2D, flow_);
    glTexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, river_.columns, river_.rows, GL_RGBA, GL_FLOAT, rows_.data());
    smoothed_.aim();
    use(smooth_);
    bind(smooth_, 0, "flow", flow_);
    draw();
}

void World::lean()
{
    leaning_.aim();
    use(slopes_);
    bind(slopes_, 0, "bath", bath_[bath].picture);
    draw();
}

void World::stir(double dt)
{
    Program &p = folds_;
    const Sheet &to = bath_[bath ^ 1];
    to.aim();
    use(p);
    bind(p, 0, "was", bath_[bath].picture);
    bind(p, 1, "flow", smoothed_.picture);
    bind(p, 2, "plate", is_.folds);
    const double rate = pace_.run() * 1.5 + pace_.pouring() * .45;
    fed_ += rate * dt;
    stirred_ += dt;
    glUniform1f(p["dt"], float(dt));
    glUniform1f(p["time"], round(stirred_));
    glUniform2f(p["fed"], float(std::fmod(fed_ * .8, 2 * M_PI / 3)), float(std::fmod(fed_ * .8, 2 / (.35 * (1 - .4 * river_.calm)))));
    glUniform1f(p["rate"], float(rate));
    glUniform1f(p["run"], float(pace_.run()));
    glUniform1f(p["pool"], float(pace_.pool()));
    glUniform1f(p["pour"], float(pace_.pouring()));
    bank_ = std::fmod(bank_ + (pace_.path() - path_) * 1.05 * art_.w / w_ * span_ / 1.4, 2);
    path_ = pace_.path();
    glUniform2f(p["bank_"], float(bank_), float(.05 * std::sin(path_ * 1.05) * art_.w / h_ / 1.6));
    glUniform1f(p["fresh"], fresh_);
    glUniform1f(p["calm"], river_.calm);
    glUniform1f(p["moving"], moving_);
    glUniform1f(p["closed"], hidden_);
    draw();
    bath ^= 1;
    fresh_ = false;
    glActiveTexture(GL_TEXTURE0);
    glBindTexture(GL_TEXTURE_2D, to.picture);
    glGenerateMipmap(GL_TEXTURE_2D);
}

void World::stain(double dt)
{
    Program &p = colour_;
    colours_[colour ^ 1].aim();
    use(p);
    bind(p, 0, "was", colours_[colour].picture);
    bind(p, 1, "flow", smoothed_.picture);
    bind(p, 2, "rim", is_.rim);
    bind(p, 3, "rimWas", was_.rim ? was_.rim : is_.rim);
    glUniform1f(p["dt"], float(dt));
    glUniform1f(p["time"], round(time_));
    glUniform1f(p["begun"], !begun_ && !hidden_);
    begun_ = !hidden_;
    glUniform1f(p["moving"], hidden_ ? 0 : moving_);
    glUniform1f(p["closed"], hidden_);
    glUniform1f(p["run"], hidden_ ? 0 : float(pace_.run()));
    glUniform1f(p["pour"], float(pace_.pouring()));
    glUniform1f(p["pool"], float(pace_.pool()));
    glUniform1f(p["inlet"], float(inlet_));
    glUniform1f(p["reach"], std::max(.012f, 1.6f * w_ / (480 * span_ * detail_.sheets) / art_.w));
    glUniform1f(p["wide"], (++stains_ & 1 ? 2.f : 5.f) * detail_.sheets);
    glUniform4f(p["leakAt"], leak_.box.x + leak_.box.w / 2, leak_.box.y + leak_.box.h / 2, std::max(1.f, leak_.box.w / 2), std::max(1.f, leak_.box.h / 2));
    glUniform4f(p["leakInk"], leak_.colour[0], leak_.colour[1], leak_.colour[2], leak_.much);
    glUniform1f(p["leakLayer"], leak_.pictures ? float(leak_.layer) : -1.f);
    glActiveTexture(GL_TEXTURE4);
    glBindTexture(GL_TEXTURE_2D_ARRAY, leak_.pictures);
    glUniform1i(p["leakFrom"], 4);
    draw();
    colour ^= 1;
}

void World::swell(int k, int n)
{
    Program &p = waves_;
    wakes_[wake ^ 1].aim();
    use(p);
    bind(p, 0, "was", wakes_[wake].picture);
    bind(p, 1, "flow", smoothed_.picture);
    const float a = float(k) / n, b = float(k + 1) / n, dx = hand_.bx - hand_.ax, dy = hand_.by - hand_.ay;
    glUniform4f(p["hand"], hand_.ax + dx * a, hand_.ay + dy * a, hand_.ax + dx * b, hand_.ay + dy * b);
    const float less = 1 - (1 - answerWaves_) * roam_; // these are seen as much as ever
    glUniform1f(p["press"], hand_.press * less);
    glUniform3f(p["drop"], drop_.x, drop_.y, k ? 0 : drop_.press * less);
    glUniform1f(p["dt"], float(wave));
    glUniform1f(p["stiff"], (.23f + .10f * roam_) * detail_.sheets * detail_.sheets);
    glUniform1f(p["roam"], roam_);
    bind(p, 2, "prow", prow_);
    glUniform4f(p["pulled"], pulled_.on, pulled_.lies, pulled_.at, pulled_.hand);
    glUniform1f(p["time"], round(time_));
    draw();
    wake ^= 1;
}

void World::share(Program &p)
{
    use(p);
    bind(p, 0, "bath", bath_[bath].picture);
    bind(p, 1, "slopes", leaning_.picture);
    bind(p, 2, "colour", colours_[colour].picture);
    bind(p, 3, "flow", smoothed_.picture);
    bind(p, 4, "tone", is_.tone);
    bind(p, 5, "toneWas", was_.tone ? was_.tone : is_.tone);
    bind(p, 6, "quiet", quiet_);
    bind(p, 7, "wake", wakes_[wake].picture);
    glUniform1f(p["since_"], float(due_));
    glUniform1f(p["change"], ease(float(turned_ / 2.4)));
    glUniform1f(p["vivid"], is_.vivid);
    glUniform4f(p["stock"], day_.stock[0], day_.stock[1], day_.stock[2], day_.much);
    glUniform4f(p["second"], day_.second[0], day_.second[1], day_.second[2], day_.dark);
    glUniform1f(p["vividWas"], was_.folds ? was_.vivid : is_.vivid);
    glUniform2f(p["answer"], alive_ > 0 ? (answerWaves_ + (1 - answerWaves_) * roam_) * detail_.sheets : 0, answerLight_);
    glUniform1f(p["roam"], roam_);
    glUniform4f(p["lamp"], lamp_.x, lamp_.y, lamp_.lit, 0);
}

void World::paint()
{
    plain();
    glBindVertexArray(points_);
    share(water_);
    if (!coarse_.picture) {
        draw();
        return;
    }
    GLint into = 0, at[4];
    glGetIntegerv(GL_DRAW_FRAMEBUFFER_BINDING, &into);
    glGetIntegerv(GL_VIEWPORT, at);
    coarse_.aim();
    draw();
    glBindFramebuffer(GL_DRAW_FRAMEBUFFER, into);
    glBlitFramebuffer(0, 0, coarse_.w, coarse_.h, at[0], at[1], at[0] + at[2], at[1] + at[3], GL_COLOR_BUFFER_BIT, GL_LINEAR);
    glBindFramebuffer(GL_FRAMEBUFFER, into);
    glViewport(at[0], at[1], at[2], at[3]);
}

} // namespace world
