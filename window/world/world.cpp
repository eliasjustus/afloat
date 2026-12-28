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
const std::string apartText =
#include "shaders/apart.frag"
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

std::string World::fragment(const std::string &text, bool told) { return common + (told ? "#define TOLD\n" : "") + light + text; }

std::string World::open(int w, int h, Box cover)
{
    struct Part { Program &program; const char *vertex; std::string text; };
    for (const Part &p : {Part{folds_, flat, common + carried + foldsText}, {colour_, flat, common + carried + colourText}, {waves_, flat, common + wakeText},
                          {slopes_, flat, common + slopesText}, {smooth_, flat, common + smoothText}, {water_, vertex, fragment(waterText)}, {tells_, vertex, fragment("#define TELLS\n" + waterText)}, {apart_, flat, fragment(apartText)}})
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
    for (Program *p : {&folds_, &colour_, &waves_, &water_, &tells_, &slopes_, &smooth_, &apart_})
        p->drop();
    for (Sheet *s : {&bath_[0], &bath_[1], &colours_[0], &colours_[1], &wakes_[0], &wakes_[1], &leaning_, &smoothed_, &coarse_, &past_, &gap_})
        s->drop();
    drop(is_);
    drop(was_);
    for (GLuint *t : {&pastInk_, &gapInk_, &flow_, &quiet_, &prow_, &told_[0], &told_[1], &told_[2]}) {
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
    const float widthWas = float(std::max(w_, 1)), heightWas = float(std::max(h_, 1));
    w_ = std::max(w, 8);
    h_ = std::max(h, 8);
    const float wide = float(w_) / h_ / 1.791f;
    span_ = wide > 1.3f ? wide : 1;
    river_.source(art_, !hidden_);
    const float unit = river_.cover();
    river_.resize(w_, h_, {old.x * w_, old.y * h_, old.wide * w_, old.high * h_});
    for (Pluck &p : plucks_) { // they stay where the water stays
        p.x = (.5f + old.x + (p.x * unit / widthWas - .5f) * old.wide) * float(w_) / river_.cover();
        p.strand = (.5f + old.y + (p.strand * unit / heightWas - .5f) * old.high) * float(h_) / river_.cover();
    }
    glDeleteTextures(1, &flow_);
    flow_ = texture(lightKind, river_.allColumns, river_.allRows);
    smoothed_.make(lightKind, river_.allColumns * 5, river_.allRows * 5, {});
    lay(old);
    glDeleteTextures(1, &quiet_);
    const std::vector<uint8_t> none(size_t(quietColumns()) * quietRows, 0);
    quiet_ = texture({GL_R8, GL_RED, GL_UNSIGNED_BYTE}, quietColumns(), quietRows, none.data());
    upload();
    lean();
    glBindFramebuffer(GL_FRAMEBUFFER, 0);
}

// The pictures the river is kept in. The window shows the middle of them: around it lies what comes into view later.
void World::lay(const Sheet::Place &old)
{
    const auto high = [&](int across) { return int(std::clamp((long long)across * h_ / w_, 8LL, 4096LL)); }; // no card has to take more
    const Sheet::Place all{(old.x - .5f * old.wide + .5f) * .5f, (old.y - .5f * old.high + .5f) * .5f, old.wide, old.high};
    // In a wide and low window everything is small: finer than its own dots they needn't be.
    const int usual = detail_.sheets < .5f ? 480 : 800; // at the coarsest, where often the processor draws, each column is dear
    const int folds = std::min({across(usual) * 2, 8192, span_ > 1 ? int(1.4f * w_) : 8192}), slopes = folds * 3 / 4, colours = across(usual), wakes = across(560);
    const int gaps = detail_.sheets < 1 ? folds * 3 / 2 : slopes; // where the picture is coarse nothing more may be lost of it
    for (Sheet &s : bath_)
        if (!s.make(bathKind, folds, high(folds), all))
            fresh_ = true;
    leaning_.make(lightKind, slopes, high(slopes), {});
    for (const auto &[s, ink] : {std::pair{&past_, &pastInk_}, {&gap_, &gapInk_}}) {
        s->make(lightKind, gaps, high(gaps), {});
        glDeleteTextures(1, ink);
        *ink = texture(lightKind, s->w, s->h);
        glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT1, GL_TEXTURE_2D, *ink, 0);
        const GLenum both[] = {GL_COLOR_ATTACHMENT0, GL_COLOR_ATTACHMENT1};
        glDrawBuffers(2, both);
    }
    gaps_ = false;
    for (Sheet &s : colours_)
        s.make(lightKind, colours, high(colours), all);
    for (Sheet &s : wakes_)
        s.make(wakeKind, wakes, high(wakes), old);
    glDeleteTextures(3, told_);
    std::fill_n(told_, 3, 0);
    if (detail_.paint < 1) {
        coarse_.make(paintKind, std::max(8, int(w_ * detail_.paint)), std::max(8, int(h_ * detail_.paint)), {});
        for (GLenum i = 0; i < 3; ++i) {
            told_[i] = texture(i < 2 ? lightKind : wakeKind, coarse_.w, coarse_.h);
            glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT1 + i, GL_TEXTURE_2D, told_[i], 0);
        }
        const GLenum all[] = {GL_COLOR_ATTACHMENT0, GL_COLOR_ATTACHMENT1, GL_COLOR_ATTACHMENT2, GL_COLOR_ATTACHMENT3};
        glDrawBuffers(4, all);
    } else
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
        river_.source(a, !hidden_);
    }
}

void World::hide(bool h)
{
    hidden_ = h;
    river_.source(art_, !h);
}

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
    is_.folds = texture({GL_R16F, GL_RED, GL_FLOAT, GL_MIRRORED_REPEAT, 5}, m.folds.w, m.folds.h, m.folds.light.data());
    is_.tone = texture({GL_RGB16F, GL_RGB, GL_FLOAT, GL_MIRRORED_REPEAT}, m.folds.toneW, m.folds.toneH, m.folds.tone.data());
    is_.rim = texture({GL_RGBA16F, GL_RGBA, GL_FLOAT, GL_REPEAT}, Rim::count, 1, m.rim.ink);
    is_.vivid = m.rim.vivid;
    is_.paper = m.paper;
    turned_ = was_.folds ? -.4 : 99;
    inlet_ = was_.folds ? 0 : 1;
}

void World::hear(const Music &m)
{
    music_ = m;
    pace_.nears(m.to, m.hard);
    if (m.drop && m.hard <= 0) // else a wave comes
        strum();
}

void World::strike(double in, float force)
{
    if (river_.all.empty() || seen_) // a paused river takes none
        return;
    const bool fine = force < 0;
    const float hard = std::abs(force);
    const int k = struck_[fine]++;
    const auto any = [&](int q) { const float a = std::sin(float(k % 1024 * 14 + (fine ? 7 : 0) + q) * 12.9898f) * 43758.547f; return a - std::floor(a); };
    // They part at the cover, now above it and now below: strokes of the bass near it, where they bend most, the others further out.
    const float unit = river_.cover(), wide = float(w_) / unit, high = float(h_) / unit, middle = art_.y + art_.h / 2;
    const float parts = river_.strand(art_.x, middle), room = k & 1 ? high - middle / unit : -middle / unit, off = fine ? .25f + .6f * any(1) : .06f + .38f * any(1);
    plucks_[size_t(plucked_++) % plucks_.size()] = {parts + room * off, wide * (fine ? .6f + .6f * any(2) : .52f + .25f * any(2)), -float(in), fine ? .7f * hard : .5f + .5f * hard, fine};
}

void World::strum()
{
    const float unit = river_.cover(), wide = float(w_) / unit, high = float(h_) / unit;
    for (int k = 0; k < 6; ++k)
        plucks_[size_t(plucked_++) % plucks_.size()] = {high * (.55f + .16f * float(k)), wide * .55f, -.05f * float(k), .9f, (k & 1) == 1};
}

void World::pour() { pace_.pour(); }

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
    const float per = .5f / river_.cover();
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
    seen_ = !playing;
    pace_.advance(dt, music_, playing);
    pace_.hold(dt, playing);
    for (Pluck &p : plucks_)
        p.since += float(dt);
    inlet_ = std::min(1., inlet_ + dt * .8 * (1.02 - inlet_));
    if (was_.folds && (turned_ += dt * .55) > 4)
        drop(was_);
    dawn(dt);
    due_ += dt;
    for (;;) {
        if (part_ == 0)
            parts_ = (pulled_.on || pace_.waves()) && detail_.sheets >= 1 ? 3 : 1;
        if (due_ + 1e-10 < detail_.each / parts_)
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
        if (next_)
            begin(next_);
        else {
            take();
            stands_ = false;
            rested_ = 1;
        }
    }
    turned_ = 99;
    inlet_ = 1;
    plucks_.fill({});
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
        seen_ = true; // whether it plays or not
        pace_.pour();
        for (int i = 0; i < int(std::lround(5.5 / detail_.each)); ++i) {
            pace_.advance(detail_.each, {}, true);
            step();
        }
    }
    gaps_ = false;
    glBindFramebuffer(GL_FRAMEBUFFER, 0);
}

// One stirring: the river goes on, and folds and colours with it. Fast water in small parts, or its threads break.
void World::step(int part, int of)
{
    const bool before = begun_ && !fresh_;
    if (before)
        seen(false);
    // The picture has gone on with the current shown till now: folds and colours go that way first, then the current changes.
    const auto on = [&] {
        part ? river_.show(1.f / float(of - part)) : river_.advance(float(detail_.each), pace_, of);
        upload();
    };
    if (fresh_)
        on();
    moving_ = hidden_ ? 1 : std::clamp(moved_ / art_.w * 220 * of - .15f, 0.f, 1.f);
    moved_ = 0;
    const int parts = (pace_.run() > .16 ? 4 : 2) / of + (of > 1), stains = of > 1 ? 1 : 2;
    if (is_.folds) {
        for (int k = 0; k < parts; ++k)
            stir(detail_.each / of / parts);
        lean();
        for (int k = 0; k < stains; ++k)
            stain(detail_.each / of / stains);
    }
    on();
    if ((gaps_ = before))
        seen(true);
}

// The picture as it is just before a stirring; and, after it, how that was another one than there is now.
void World::seen(bool after)
{
    (after ? gap_ : past_).aim();
    Program &p = apart_;
    use(p);
    bind(p, 0, "bath", bath_[bath].picture);
    bind(p, 1, "slopes", leaning_.picture);
    bind(p, 2, "colour", colours_[colour].picture);
    bind(p, 3, "flow", smoothed_.picture);
    if (after) {
        bind(p, 14, "past", past_.picture);
        bind(p, 15, "pastInk", pastInk_);
    }
    glUniform1f(p["after"], after);
    glUniform1f(p["since_"], after ? 0 : float(detail_.each / parts_));
    draw();
}

void World::tide(const Prow *t)
{
    river_.sweep(t);
    pulled_.on = t && detail_.sheets >= .5f; // where a computer can do no more the current alone goes along
    if (!pulled_.on)
        return;
    alive_ = std::max(alive_, 4.);
    const float wide = t->wide > 0 ? t->wide : art_.w;
    pulled_ = {true, t->lies, t->at / wide, t->hand, wide};
    std::array<float, Prow::cells * 8> v = t->v;
    for (size_t i = 0; i < Prow::cells; ++i)
        v[i * 4] = (v[i * 4] - t->at) / wide; // from the hand, in covers: half a float is too coarse for pixels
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
    const bool full = &p == &folds_ || &p == &colour_ || &p == &slopes_ || &p == &apart_ || &p == &smooth_;
    const Box a = full ? inRiver(art_) : art_;
    glUniform4f(p["art"], a.x + a.w / 2, a.y + a.h / 2, a.w, a.h);
    glUniform2f(p["size"], float(full ? 2 * w_ : w_), float(full ? 2 * h_ : h_));
    glUniform1f(p["windowed"], full ? 0 : 1);
    glUniform1f(p["gone"], float(std::fmod(river_.way(), 25600.)));
    glUniform1f(p["below"], float(std::fmod(river_.way() * River::below, 25600.)));
    glUniform1f(p["measure"], river_.cover());
    glUniform1f(p["span"], span_);
    glUniform1f(p["coarse"], std::round(-std::log2(detail_.sheets)));
}

void World::draw() { glDrawArrays(GL_TRIANGLES, 0, 3); }

void World::upload()
{
    glActiveTexture(GL_TEXTURE0);
    glBindTexture(GL_TEXTURE_2D, flow_);
    glTexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, river_.allColumns, river_.allRows, GL_RGBA, GL_FLOAT, river_.all.data());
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
    bind(slopes_, 1, "flow", smoothed_.picture);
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
    stirred_ += dt;
    glUniform1f(p["dt"], float(dt));
    glUniform1f(p["time"], round(stirred_));
    glUniform1f(p["run"], float(pace_.run()));
    glUniform1f(p["pool"], float(pace_.pool()));
    glUniform1f(p["fresh"], fresh_);
    glUniform1f(p["comes"], std::max(river_.comes(), .001f));
    glUniform1f(p["seen"], seen_);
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
    glUniform1f(p["comes"], std::max(river_.comes(), .001f));
    glUniform1f(p["front"], was_.folds && turned_ > 0 ? float(.2 + turned_ * .55) : 0.f);
    glUniform1f(p["pool"], float(pace_.pool()));
    glUniform1f(p["inlet"], float(inlet_));
    glUniform1f(p["wide"], (++stains_ & 1 ? 2.f : 5.f) * detail_.sheets);
    glUniform4f(p["leakAt"], inRiver(leak_.box).x + leak_.box.w / 2, inRiver(leak_.box).y + leak_.box.h / 2, std::max(1.f, leak_.box.w / 2), std::max(1.f, leak_.box.h / 2));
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
    glUniform1f(p["heap"], std::max(pulled_.wide, 1.f));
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
    bind(p, 14, "apart", gap_.picture);
    bind(p, 15, "apartInk", gapInk_);
    glUniform1f(p["rest_"], gaps_ ? std::clamp(float(1 - due_ * parts_ / detail_.each), 0.f, 1.f) : 0.f);
    glUniform1f(p["change"], ease(float(turned_ / 2.4)));
    glUniform1f(p["vivid"], is_.vivid);
    glUniform4f(p["stock"], day_.stock[0], day_.stock[1], day_.stock[2], day_.much);
    glUniform4f(p["second"], day_.second[0], day_.second[1], day_.second[2], day_.dark);
    glUniform1f(p["vividWas"], was_.folds ? was_.vivid : is_.vivid);
    glUniform2f(p["answer"], alive_ > 0 ? (answerWaves_ + (1 - answerWaves_) * roam_) * detail_.sheets : 0, answerLight_);
    std::array<float, 32> strings;
    int n = 0;
    const float now = detail_.sheets >= .5f ? float(1 - pace_.held()) * (1 - std::min(1.f, 2 * float(pace_.crest()))) * (1 - river_.stirred()) : 0;
    for (const Pluck &q : plucks_)
        if (const float hard = q.since > 0 ? now * q.hard * (.6f * std::exp(-q.since / .1f) + .7f * std::exp(-q.since / .7f)) * (1 - std::exp(-120 * q.since)) - .05f : 0; hard > 0)
            for (const float a : {q.strand, q.x, 1.4f * q.since, q.fine ? -hard : hard})
                strings[size_t(n++)] = a;
    glUniform1i(p["plucks"], n / 4);
    if (n)
        glUniform4fv(p["pluck"], n / 4, strings.data());
    glUniform1f(p["riverRuns"], river_.runs());
    glUniform1f(p["roam"], roam_);
    glUniform4f(p["lamp"], lamp_.x, lamp_.y, lamp_.lit, 0);
}

void World::shareTold(Program &p)
{
    share(p);
    bind(p, 0, "told", told_[0]);
    bind(p, 1, "toldInk", told_[1]);
    bind(p, 2, "toldWaves", told_[2]);
}

void World::paint()
{
    plain();
    glBindVertexArray(points_);
    share(coarse_.picture ? tells_ : water_);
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
