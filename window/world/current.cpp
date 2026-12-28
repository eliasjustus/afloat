#include "current.h"
#include "folds.h"
#include <algorithm>
#include <cmath>
#include <utility>

namespace world {
namespace {

float wave(float x) // like a sine, once from 0 to 1
{
    x -= std::floor(x + .5f);
    const float y = x * (8 - 16 * std::abs(x));
    return y * (.775f + .225f * std::abs(y));
}

} // namespace

// ---- the pace ----

void Pace::advance(double dt, const Music &music, bool playing)
{
    flow_ += ((words_ ? .55 : 1.) - flow_) * (1 - std::exp(-dt * 3));
    since_ += dt;
    if (playing) {
        const double goal = .020 + .095 * music.lively;
        speed_ += (goal - speed_) * (1 - std::exp(-dt / (goal > speed_ ? .55 : 1.1)));
        pool_ *= std::exp(-dt / .45);
    } else {
        speed_ *= std::exp(-dt / 1.7);
        if (speed_ < .0008)
            speed_ = 0;
        pool_ += (1 - std::min(1., speed_ / .018) - pool_) * (1 - std::exp(-dt / .9));
    }
}

double Pace::run() const
{
    return flow_ * (std::max(speed_, .024 * pool_) + .16 * std::max(0., 1 - since_ / 1.9) + .30 * surge_);
}

void Pace::nears(double to, float hard)
{
    silent_ = 0;
    if (broke_) // a wave that is there runs out, wherever the listener has gone in the song
        return;
    const double off = to - to_;
    to_ = hard > 0 && hard_ > 0 && std::abs(off) < .25 ? to_ + off * .15 : to; // what is heard comes in small steps
    hard_ = hard;
}

void Pace::hold(double dt, bool playing)
{
    silent_ += dt;
    if (broke_ || (playing && silent_ < .12)) // while a song loads nothing comes nearer
        to_ -= dt;
    playing = playing && silent_ < .5;
    const auto rise = [&](double from, double full) { const double x = std::clamp((from - to_) / (from - full), 0., 1.); return float(x * x * (3 - 2 * x)); };
    const bool comes = near() && (playing || broke_) && (to_ > 0 || waves_);
    // As slowly as it can where the listener comes into the middle of it, or leaves it.
    const auto go = [&](float &v, float goal) { v += std::clamp(goal - v, -float(dt) / .8f, float(dt) / .9f); };
    if (!broke_) {
        go(held_, comes ? hard_ * rise(5.2, 1.6) : 0);
        go(back_, comes ? hard_ * rise(3.4, 1.4) : 0);
    }
    waves_ = comes && (waves_ || (to_ < .75 && held_ > .2f));
    surge_ *= float(std::exp(-dt / 2.6));
    if (waves_ && !broke_ && to_ < lead) {
        broke_ = true;
        crest_ = held_;
        surge_ = std::max(surge_, held_);
    }
    if (broke_) { // the water it comes to still draws back
        held_ *= float(std::exp(-dt / .45));
        back_ *= float(std::exp(-dt / .25));
        if (to_ < lead - .35)
            crest_ *= float(std::exp(-dt / .9));
        if (to_ < -2) { // it has left the window, or run out in a wide one
            waves_ = broke_ = false;
            held_ = back_ = hard_ = crest_ = 0;
        }
    }
}

// ---- the river ----


namespace {

constexpr float grid = 30.8f;  // cells to a cover
constexpr float fast = 2.28f;  // how fast it comes in, for the pace's own speed
constexpr float waves = 1.6f;  // covers a second: how fast a wave runs, and so how deep it is

inline Reading between(float x, float y, int n, int m)
{
    x = std::clamp(x, 0.f, float(n) - 1.001f);
    y = std::clamp(y, 0.f, float(m) - 1.001f);
    const int a = int(x), b = int(y);
    return {b * n + a, x - float(a), y - float(b)};
}
inline float mixed(const float *v, const Reading &r, int n)
{
    v += r.at;
    return (v[0] + (v[1] - v[0]) * r.x) * (1 - r.y) + (v[n] + (v[n + 1] - v[n]) * r.x) * r.y;
}

} // namespace

void River::size(int w, int h, int across, Box old)
{
    const float wWas = float(w_), hWas = float(h_), cellWas = cell;
    w_ = w;
    h_ = h;
    unit_ = std::min(.69f * float(h), .64f * float(w));
    cell = float(w) / float(across);
    columns = across + 1;
    rows = int(std::ceil(float(h) / cell)) + 1;
    const int n = 2 * across + 1, m = int(std::ceil(2 * float(h) / cell)) + 1;
    const int nWas = allColumns, mWas = allRows;
    const std::vector<float> u = u_, v = v_, level = level_;
    allColumns = n;
    allRows = m;
    u_.assign(size_t(n + 1) * m, runs_);
    v_.assign(size_t(n) * (m + 1), 0);
    level_.assign(size_t(n) * m, rest_);
    end_.clear();
    eddies_.clear();
    if (nWas) { // the water stays where the view that was is in this one
        const auto x = [&](float i) { return ((i * cell - w * .5f - old.x) / old.w + .5f) * wWas / cellWas; };
        const auto y = [&](float j) { return ((j * cell - h * .5f - old.y) / old.h + .5f) * hWas / cellWas; };
        for (int j = 0; j <= m; ++j)
            for (int i = 0; i <= n; ++i) {
                if (j < m)
                    u_[size_t(j * (n + 1) + i)] = mixed(u.data(), between(x(float(i) - .5f) + .5f, y(float(j)), nWas + 1, mWas), nWas + 1);
                if (i < n)
                    v_[size_t(j * n + i)] = mixed(v.data(), between(x(float(i)), y(float(j) - .5f) + .5f, nWas, mWas + 1), nWas);
                if (i < n && j < m)
                    level_[size_t(j * n + i)] = mixed(level.data(), between(x(float(i)), y(float(j)), nWas, mWas), nWas);
            }
    }
    to_.assign(size_t(n) * m * 4, 0);
    all = to_;
    vx.assign(size_t(columns) * rows, 0);
    vy = vx;
}

void River::resize(int w, int h, Box old)
{
    // A window that is hardly more than a line gets coarser ones, and none gets more of them than its processor time allows.
    const float unit = std::min(.69f * float(h), .64f * float(w)), least = std::max({unit / grid, float(w) / 400, float(h) / 250, std::sqrt(float(w) * float(h) / 4250)});
    size(w, h, std::max(2, 2 * int(std::lround(float(w) / least / 2))), old.w > 0 ? old : Box{0, 0, float(w), float(h)});
    if (art_.w > 0) {
        wall();
        look();
        show(1);
    }
}

void River::source(Box cover, bool there)
{
    if (cover.x == art_.x && cover.y == art_.y && cover.w == art_.w && cover.h == art_.h && there == there_)
        return;
    settled_ = settled_ && (there_ || !there); // where one comes up the river has long gone round it, or it would roll up there
    art_ = cover;
    there_ = there;
    if (columns)
        wall();
}

// Water that turns: round tells at the cells' corners how much runs round there. None of it is pressed together.
void River::turn(const std::vector<float> &round, float much)
{
    const int n = allColumns, m = allRows;
    much *= unit_ / cell;
    for (int j = 0; j < m; ++j)
        for (int i = 0; i <= n; ++i)
            u_[size_t(j * (n + 1) + i)] += much * (round[size_t((j + 1) * (n + 1) + i)] - round[size_t(j * (n + 1) + i)]);
    for (int j = 0; j <= m; ++j)
        for (int i = 0; i < n; ++i)
            v_[size_t(j * n + i)] -= much * (round[size_t(j * (n + 1) + i + 1)] - round[size_t(j * (n + 1) + i)]);
}

void River::push(float x, float y, float vx, float vy)
{
    const auto most = [](float v) { return std::clamp(v, -1.2f, 1.2f); };
    hand_ = {x, y, most(vx), most(vy), 1};
}

void River::advance(float dt, const Pace &pace, int parts)
{
    time_ += dt;
    const float pool = float(pace.pool()), was = runs_;
    comes_ = fast * float(pace.run()) * (1 - pool);
    runs_ = comes_ * (1 - pace.held()) - .20f * pace.back();
    rest_ = 1 - .36f * pace.held();
    crest_ = .5f * pace.crest();
    way_ += runs_ * dt;
    late_ += dt;
    const bool pushed = prow_ || hand_.strength > .01f || crest_ > .01f || std::abs(runs_ - was) > .001f || art_.x + art_.w / 2 != was_[0] || art_.y + art_.h / 2 != was_[1];
    if (settled_ && !pushed && late_ < .19f && late_ * quick_ * unit_ < .4f * cell) { // so still, it is enough to look now and then
        runs_ = was;
        show(1.f / float(parts));
        return;
    }
    const float each = dt;
    dt = std::exchange(late_, 0.f);
    if (!settled_)
        settle();
    else { // a slope pushes all of it at once; but what slows, slows everywhere by the same share, or it would roll up behind the cover
        constexpr float least = .03f;
        const float share = std::min(1.f, std::max(runs_, least) / std::max(was, least)), more = runs_ - share * was;
        for (size_t k = 0; k < u_.size(); ++k)
            u_[k] = u_[k] * share + more * uFree_[k];
        for (float &a : v_)
            a *= share;
    }
    carry(dt);
    slope(dt, pool);
    // A cover on its way takes the water along that it lies in.
    const std::array<float, 2> at{art_.x + art_.w / 2, art_.y + art_.h / 2};
    for (size_t k : {0, 1})
        goes_[k] = lay_ && there_ ? std::clamp((at[k] - was_[k]) / (unit_ * dt), -.8f, .8f) : 0;
    was_ = at;
    lay_ = there_;
    stirred_ = std::max(stirred_ * std::exp(-dt / 1.4f), std::min(1.f, 2 * std::hypot(goes_[0], goes_[1])));
    if (hand_.strength > .01f)
        drag(dt);
    if (prow_)
        sweep(dt);
    fall(each);
    look();
    show(1.f / float(parts));
}

void River::show(float part)
{
    for (size_t k = 0; k < all.size(); ++k)
        all[k] += (to_[k] - all[k]) * part;
    // The window's middle is the river's.
    const float up = float(h_) * .5f / cell;
    const int left = columns / 2, n = allColumns;
    for (int j = 0; j < rows; ++j) {
        const Reading r = between(float(left), float(j) + up, n, allRows);
        for (int i = 0; i < columns; ++i) {
            const float *a = all.data() + size_t(r.at + i) * 4, *b = a + size_t(n) * 4;
            vx[size_t(j * columns + i)] = a[2] + (b[2] - a[2]) * r.y;
            vy[size_t(j * columns + i)] = a[3] + (b[3] - a[3]) * r.y;
        }
    }
}

// How much of every face between two cells the cover leaves free, and how near the river's ends are.
void River::wall()
{
    const int n = allColumns, m = allRows;
    const float c = cell / unit_, wide = .5f * art_.w / cell, high = .5f * art_.h / cell, x0 = (art_.x + w_ * .5f) / cell + wide, y0 = (art_.y + h_ * .5f) / cell + high;
    const auto part = [&](float x, float y) { return there_ ? std::clamp(std::max(std::abs(x - x0) - wide, std::abs(y - y0) - high) + .5f, 0.f, 1.f) : 1; };
    uFree_.resize(size_t(n + 1) * m);
    vFree_.resize(size_t(n) * (m + 1));
    for (int j = 0; j < m; ++j)
        for (int i = 0; i <= n; ++i)
            uFree_[size_t(j * (n + 1) + i)] = part(float(i) - .5f, float(j));
    for (int j = 0; j <= m; ++j)
        for (int i = 0; i < n; ++i)
            vFree_[size_t(j * n + i)] = part(float(i), float(j) - .5f);
    held_.resize(size_t(n) * m);
    for (int j = 0; j < m; ++j)
        for (int i = 0; i < n; ++i)
            held_[size_t(j * n + i)] = 1 - open(float(i) * cell - w_ * .5f, float(j) * cell - h_ * .5f, .35f);
    if (!end_.empty())
        return;
    end_.resize(size_t(n) * m);
    for (int j = 0; j < m; ++j)
        for (int i = 0; i < n; ++i)
            end_[size_t(j * n + i)] = 1 - ramp(0, .45f, float(std::min({i, n - 1 - i, j, m - 1 - j})) * c);
}

// Before it is first seen it has long been running: a coarser one goes ahead, which costs next to nothing.
void River::settle()
{
    settled_ = true;
    const float usual = .3f, now = runs_;
    River r;
    r.calm = calm;
    r.way_ = way_;
    r.art_ = art_;
    r.there_ = there_;
    r.runs_ = usual;
    r.rest_ = rest_;
    const Box view{0, 0, float(w_), float(h_)};
    r.size(w_, h_, std::max(2, 2 * int(columns * .12f)), view);
    r.wall();
    for (int k = 0; k < (there_ ? 100 : 1); ++k) {
        r.carry(.1f);
        r.slope(.1f, 0);
        r.fall(.1f);
    }
    r.size(w_, h_, columns - 1, view);
    u_ = r.u_;
    v_ = r.v_;
    level_ = r.level_;
    runs_ = usual;
    for (int k = 0; k < 8; ++k) {
        carry(.05f);
        slope(.05f, 0);
        fall(.05f);
    }
    runs_ = now;
    for (auto *p : {&u_, &v_}) // a slow river goes the same ways
        for (float &a : *p)
            a *= now / usual;
    for (float &a : level_)
        a = rest_ + (a - rest_) * now * now / usual / usual;
}

// It carries itself.
void River::carry(float dt)
{
    const int n = allColumns, m = allRows, nu = n + 1;
    const float k = dt * unit_ / cell;
    uWas_ = u_;
    vWas_ = v_;
    // There and back again: what that loses is given back, or its eddies would die.
    const float sharp = .5f * (1 - .6f * std::max(0.f, calm - .5f));
    const auto one = [&](const std::vector<float> &from, std::vector<float> &to, int w, int h, float ox, float oy) {
        const size_t all_ = from.size();
        mid_.resize(all_);
        from_.resize(all_);
        far_.resize(all_);
        const auto at = [&](float x, float y) {
            return std::pair{mixed(uWas_.data(), between(x + .5f, y, nu, m), nu), mixed(vWas_.data(), between(x, y + .5f, n, m + 1), n)};
        };
        for (int j = 0; j < h; ++j)
            for (int i = 0; i < w; ++i) { // how far it came, in cells
                const size_t q = size_t(j * w + i);
                const float x = float(i) + ox, y = float(j) + oy;
                const auto [a, b] = at(x, y);
                const auto [c, d] = at(x - .5f * k * a, y - .5f * k * b);
                far_[q] = {k * c, k * d};
                from_[q] = between(float(i) - k * c, float(j) - k * d, w, h);
                mid_[q] = mixed(from.data(), from_[q], w);
            }
        for (int j = 0; j < h; ++j)
            for (int i = 0; i < w; ++i) {
                const size_t q = size_t(j * w + i);
                const float back = mixed(mid_.data(), between(float(i) + far_[q][0], float(j) + far_[q][1], w, h), w), *f = from.data() + from_[q].at;
                const float lo = std::min(std::min(f[0], f[1]), std::min(f[w], f[w + 1])), hi = std::max(std::max(f[0], f[1]), std::max(f[w], f[w + 1]));
                to[q] = std::clamp(mid_[q] + sharp * (from[q] - back), lo, hi);
            }
    };
    one(uWas_, u_, nu, m, -.5f, 0);
    one(vWas_, v_, n, m + 1, 0, -.5f);
    // Beside the cover it is held, and follows its edges. It would come off at the corners else, and roll up there.
    for (int j = 0; j < m; ++j) {
        const float *__restrict a = held_.data() + j * n, *__restrict b = uWas_.data() + j * nu, *__restrict c = vWas_.data() + j * n;
        float *__restrict u = u_.data() + j * nu, *__restrict v = v_.data() + j * n;
        for (int i = 0; i < n; ++i) {
            u[i] += (b[i] - u[i]) * a[i];
            v[i] += (c[i] - v[i]) * a[i];
        }
    }
}

// Broad ones, which go slowly over into others: a pool's own, and those of an uneven bed, which the river takes along.
void River::eddy(float pool)
{
    const int n = allColumns, m = allRows;
    const double s = time_ * .045, along = way_ * .95;
    const float per = 1 / unit_, reach = .08f + .4f * (1 - pool); // near the cover a rough bed would have the water turn back
    eddies_.resize(size_t(n + 1) * (m + 1));
    for (int j = 0; j <= m; ++j)
        for (int i = 0; i <= n; ++i) {
            const float X = (float(i) - .5f) * cell - w_ * .5f, Y = (float(j) - .5f) * cell - h_ * .5f, y = Y * per;
            const double x = X * per - along;
            eddies_[size_t(j * (n + 1) + i)] = open(X, Y, reach) * (.62f * ringNoise(x * 1.35f + s, y * 1.5f + 7 - .6 * s) + .20f * ringNoise(x * 3.1f - s, y * 3.3f + 31 + s));
        }
}

// Its bed: what runs faster or slower than its slope has it, or turns, comes to that by and by. At its ends it is the same
// wide river as ever, and there it comes in, wandering a little.
void River::slope(float dt, float pool)
{
    const int n = allColumns, m = allRows;
    const float usual = dt * (.03f + .30f * std::abs(runs_) + 1.1f * pool + (goes_[0] == 0 && goes_[1] == 0 ? 2.5f * stirred_ : 0)), quick = dt * 1.2f, much = 2.2f * std::abs(runs_) + .1f;
    const auto slow = [&](float a, float to) { return a + (to - a) * std::min(1.f, usual + quick * std::max(0.f, std::abs(a) - much)); };
    for (float &a : u_)
        a = slow(a, runs_);
    for (float &a : v_)
        a = slow(a, 0);
    if (eddies_.empty() || steps_++ % 3 == 0)
        eddy(pool);
    turn(eddies_, usual * .0145f * pool + dt * .4f * runs_ * runs_); // without them its threads would lie as if combed
    const float edge = dt * 9, all_ = std::min(1.f, dt * .9f), sway = runs_ * (.35f - .3f * calm);
    const auto phase = [&](double rate) { return float(std::remainder(way_ * rate, 1)); };
    const float p2 = phase(.13), p3 = phase(.29), from = float(w_) * .5f - .10f * unit_;
    for (int j = 0; j < m; ++j) {
        const float y = float(j) * cell / unit_, in = sway * (wave(p2 + y * .11f) + .5f * wave(p3 - y * .23f));
        float *__restrict u = u_.data() + j * (n + 1), *__restrict v = v_.data() + j * n, *__restrict h = level_.data() + j * n;
        const float *__restrict e = end_.data() + j * n;
        for (int i = 0; i < n; ++i) {
            const float w = std::min(1.f, e[i] * edge);
            u[i] += (runs_ - u[i]) * w;
            v[i] += ((i < n / 4 ? in : 0) - v[i]) * w;
            h[i] += (rest_ - h[i]) * std::max(w, all_);
        }
        if (crest_ > .01f) // a wave comes in at the window's left
            for (int i = 0; i < n && float(i) * cell < from + Pace::bend(y - .5f * float(h_) / unit_) * unit_; ++i) {
                h[i] += (1 + crest_ - h[i]) * std::min(1.f, dt * 17);
                u[i] += (runs_ + waves * crest_ - u[i]) * std::min(1.f, dt * 17);
            }
    }
}

// The water runs from where it stands high to where it stands low, and what comes to a place raises it there: so it finds
// its way round the cover, and so waves run.
void River::fall(float dt)
{
    const int n = allColumns, m = allRows, nu = n + 1;
    const float c = cell / unit_;
    const int parts = std::max(1, int(std::ceil(dt * waves * 2.4f / c)));
    const float s = dt / float(parts), down = s * waves * waves / c, soft = .30f * waves, per = s / c, under = below * runs_ + goes_[0], aside = goes_[1];
    const float most = 3.2f, least = .11f / per; // in so few steps quick or high water would run away without these
    over_.assign(size_t(nu) + size_t(n) * 2, 0);
    for (int k = 0; k < parts; ++k) {
        for (int j = 0; j < m; ++j) {
            float *__restrict u = u_.data() + j * nu, *__restrict v = v_.data() + j * n;
            const float *__restrict h = level_.data() + j * n, *__restrict a = h - n, *__restrict f = uFree_.data() + j * nu, *__restrict g = vFree_.data() + j * n;
            for (int i = 1; i < n; ++i)
                u[i] = under + (u[i] - down * (h[i] - h[i - 1]) - under) * f[i];
            if (j)
                for (int i = 0; i < n; ++i)
                    v[i] = aside + (v[i] - down * (h[i] - a[i]) - aside) * g[i];
        }
        float *__restrict across = over_.data(), *__restrict in = across + nu, *__restrict out = in + n;
        for (int j = 0; j < m; ++j) {
            const float *__restrict u = u_.data() + j * nu, *__restrict v = v_.data() + (j + 1) * n, *__restrict f = uFree_.data() + j * nu, *__restrict g = vFree_.data() + (j + 1) * n;
            float *__restrict h = level_.data() + j * n;
            const float *__restrict b = h + (j + 1 < m ? n : 0);
            if (!j)
                for (int i = 0; i < n; ++i)
                    in[i] = v_[size_t(i)] * h[i];
            across[0] = u[0] * h[0];
            across[n] = u[n] * h[n - 1];
            for (int i = 1; i < n; ++i)
                across[i] = .5f * u[i] * std::min(most, h[i - 1] + h[i]) + std::min(least, std::max(.5f * std::abs(u[i]), soft)) * f[i] * (h[i - 1] - h[i]);
            for (int i = 0; i < n; ++i)
                out[i] = .5f * v[i] * std::min(most, h[i] + b[i]) + std::min(least, std::max(.5f * std::abs(v[i]), soft)) * g[i] * (h[i] - b[i]);
            for (int i = 0; i < n; ++i)
                h[i] = std::min(3.f, std::max(.2f, h[i] + per * (across[i] - across[i + 1] + in[i] - out[i])));
            std::swap(in, out);
        }
    }
}

// What folds, colours and words go by: all of it in the cells' middles.
void River::look()
{
    const int n = allColumns, m = allRows;
    float most = 0;
    for (int j = 0; j < m; ++j) {
        const float *__restrict u = u_.data() + j * (n + 1), *__restrict v = v_.data() + j * n, *__restrict h = level_.data() + j * n;
        float *__restrict t = to_.data() + size_t(j) * n * 4;
        for (int i = 0; i < n; ++i) {
            t[4 * i] = h[i] - 1;
            t[4 * i + 2] = .5f * (u[i] + u[i + 1]);
            t[4 * i + 3] = .5f * (v[i] + v[i + n]);
            most = std::max(most, std::max(std::abs(t[4 * i + 2]), std::abs(t[4 * i + 3])));
        }
    }
    quick_ = most;
    const float per = .5f * cell / unit_ / runs();
    for (int j = 1; j < m; ++j) {
        float *t = to_.data() + size_t(j) * n * 4;
        const float *__restrict above = t - 4 * n;
        for (int i = 0; i < 4 * n; i += 4)
            t[i + 1] = above[i + 1] + per * (above[i + 2] + t[i + 2]);
    }
}

float River::strand(float x, float y) const
{
    const int i = std::clamp(int((x + w_ * .5f) / cell + .5f), 0, allColumns - 1), j = std::clamp(int((y + h_ * .5f) / cell + .5f), 0, allRows - 1);
    return all[(size_t(j) * allColumns + i) * 4 + 1];
}

// 0 at the cover, 1 away from it. In the window's pixels.
float River::open(float x, float y, float reach) const
{
    if (!there_)
        return 1;
    const float dx = std::max({art_.x - x, x - art_.x - art_.w, 0.f}), dy = std::max({art_.y - y, y - art_.y - art_.h, 0.f});
    return 1 - std::exp(-std::hypot(dx, dy) / unit_ / reach);
}

void River::drag(float dt)
{
    const int n = allColumns;
    const float R = .11f * art_.w, x0 = hand_.x + w_ * .5f, y0 = hand_.y + h_ * .5f;
    const auto k = [&](float i, float j) {
        const float x = (i * cell - x0) / R, y = (j * cell - y0) / R;
        return std::min(1.f, hand_.strength * std::exp(-(x * x + y * y) * 1.3f)) * (1 - std::exp(-dt * 14));
    };
    for (int j = std::max(0, int((y0 - 2 * R) / cell)); j <= std::min(allRows - 1, int((y0 + 2 * R) / cell)); ++j)
        for (int i = std::max(0, int((x0 - 2 * R) / cell)); i <= std::min(n - 1, int((x0 + 2 * R) / cell)); ++i) {
            float &a = u_[size_t(j * (n + 1) + i)], &b = v_[size_t(j * n + i)]; // it goes with the hand, whatever the river does there
            a += (hand_.vx - a) * k(float(i) - .5f, float(j));
            b += (hand_.vy - b) * k(float(i), float(j) - .5f);
        }
    hand_.strength *= std::exp(-dt / .10f);
}

// The wave takes along what it passes, and leaves it turning.
void River::sweep(float dt)
{
    const Prow &p = *prow_;
    const float wide = float(p.lies ? w_ : h_), own = 1 / art_.w, unit = p.wide > 0 ? p.wide : art_.w, per = 1 / unit;
    for (int j = 1; j < allRows - 1; ++j)
        for (int i = 1; i < allColumns - 1; ++i) {
            const float X = (float(i) - (p.lies ? 0 : .5f)) * cell - w_ * .5f, Y = (float(j) - (p.lies ? .5f : 0)) * cell - h_ * .5f;
            const float q = std::clamp((p.lies ? X : Y) / wide, 0.f, 1.f) * (Prow::cells - 1);
            const size_t a = std::min(size_t(q), size_t(Prow::cells - 2)) * 4;
            const auto at = [&](size_t k) { return p.v[a + k] + (p.v[a + 4 + k] - p.v[a + k]) * (q - float(a / 4)); };
            const float ox = std::abs(X - art_.x - art_.w / 2) * own, oy = std::abs(Y - art_.y - art_.h / 2) * own;
            const float free = ease(std::clamp((std::max(ox, oy) - .50f) / .30f, 0.f, 1.f)); // at the cover it comes to rest, or it is combed there
            const float fast_ = 1.35f * std::tanh(at(2) / 1.35f), d = ((p.lies ? Y : X) - at(0)) * per * (fast_ < 0 ? -1 : 1); // before it: more than 0
            const float k = at(1) * std::min(1.f, .3f + at(3)) * std::min(1.f, std::abs(fast_) * 2.5f) * std::exp(-d * d / (d > 0 ? .040f : .060f)) * (1 - std::exp(-dt * 60)) * free;
            if (k < .002f)
                continue;
            float &v = p.lies ? v_[size_t(j * allColumns + i)] : u_[size_t(j * (allColumns + 1) + i)];
            const float s = (p.lies ? X : Y) * per, h = s - p.hand * per; // beside the hand not evenly, or it goes as one smooth bow
            const float uneven = (.26f * std::sin(s * 6.1f + p.at * per * 1.7f) + .16f * std::sin(s * 13.7f - p.at * per * 2.9f)) * (1 - std::exp(-h * h / .04f));
            v += (fast_ * (.95f + uneven) * unit / unit_ - v) * k;
        }
}

} // namespace world
