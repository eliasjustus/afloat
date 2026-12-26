#include "current.h"
#include <algorithm>
#include <cmath>
#include <cstring>

namespace world {
namespace {

float wave(float x) // like a sine, once from 0 to 1
{
    x -= std::floor(x + .5f);
    const float y = x * (8 - 16 * std::abs(x));
    return y * (.775f + .225f * std::abs(y));
}

double easeD(double t) { return ease(float(t)); }

} // namespace

float rimPlace(float x, float y)
{
    const float q = std::max({std::abs(x), std::abs(y), 1e-3f}), a = x / q * .5f, b = y / q * .5f;
    if (std::abs(a) > std::abs(b))
        return a > 0 ? b + .5f : 2.5f - b;
    return b > 0 ? 1.5f - a : 3.5f + a;
}

// ---- the pace ----

void Pace::advance(double dt, const Music &music, bool playing)
{
    if (playing) {
        lively_ = music.lively;
        beat_ = music.beat;
        if (music.drop)
            pour(.95);
        const double goal = .018 + .060 * lively_ + .075 * std::min(beat_ * .5, .5);
        speed_ += (goal - speed_) * (1 - std::exp(-dt / (goal > speed_ ? .55 : 1.1)));
        pool_ *= std::exp(-dt / .45);
        turn_ += (.35 + 1.3 * lively_) * dt;
    } else {
        const double coast = std::exp(-dt / 2.5);
        beat_ *= std::exp(-dt / .36);
        speed_ *= coast;
        lively_ *= coast;
        if (speed_ < .0008)
            speed_ = 0;
        const double moving = std::min(1., speed_ / .018);
        pool_ += (1 - moving - pool_) * (1 - std::exp(-dt / .9));
        swayed_ += dt * .7;
        gone_ += pool_ * .018 * .7 * std::cos(swayed_) * dt;
        turn_ += ((.35 + 1.3 * lively_) * moving + .3 * pool_) * dt;
    }
    gone_ += (speed_ + .085 * beat_) * dt;
    since_ += dt;
    if (surge_ > 0 && since_ > 7) {
        gone_ += surge_;
        surge_ = 0;
    }
}

void Pace::pour(double strength)
{
    gone_ += surge_;
    since_ = 0;
    ++pours_;
    strength_ = strength;
    surge_ = .16 + .26 * strength;
}

double Pace::run() const
{
    return std::max(speed_ + .085 * beat_, .024 * pool_) + (since_ < 1.9 ? .16 * (1 - since_ / 1.9) : 0);
}

double Pace::pouring() const
{
    return since_ < 2.6 ? strength_ * easeD(since_ / .10) * (1 - easeD((since_ - .9) / 1.7)) : 0;
}

// ---- the river ----

void River::resize(int w, int h, float span)
{
    const int columnsWere = columns, rowsWere = rows;
    const std::vector<float> xWas = vx, yWas = vy;
    const int across = int(96 * span);
    span_ = span;
    height_ = float(h);
    cell = float(w) / across;
    columns = across + 1;
    rows = int(std::ceil(h / cell)) + 1;
    for (auto *v : {&vx, &vy, &oldX_, &oldY_, &bedX, &bedY, &eddy_, &lines_, &swirl_, &split_, &press_, &next_, &form_})
        v->assign(size_t(columns) * rows, 0);
    if (columnsWere)
        for (int j = 0; j < rows; ++j)
            for (int i = 0; i < columns; ++i) {
                const int k = j * (rowsWere - 1) / (rows - 1) * columnsWere + i * (columnsWere - 1) / (columns - 1);
                vx[j * columns + i] = xWas[k];
                vy[j * columns + i] = yWas[k];
            }
    steps_ = 0;
}

void River::source(Box cover)
{
    art_ = cover;
    steps_ = 0;
}

// The folds bend the bed: broad and light ones push the water aside.
void River::bed(const Folds &f)
{
    for (int j = 0; j < rows; ++j)
        for (int i = 0; i < columns; ++i) {
            const float u = std::fabs(std::remainder((float(i) / columns * span_ + beyondX) / (1 + 2 * beyondX), 2.f)); // it goes on as its mirror image
            const int x = std::min(f.w - 1, int(u * f.w)), y = std::min(f.h - 1, int((float(j) / rows + beyondY) / (1 + 2 * beyondY) * f.h));
            form_[j * columns + i] = std::tanh((f.soft[size_t(y) * f.w + x] - f.mean) * 13);
        }
    blur(form_, columns, rows, 3, 3, 2);
}

void River::push(float x, float y, float vx, float vy)
{
    const auto most = [](float v) { return std::clamp(v, -1.2f, 1.2f); };
    hand_ = {x, y, most(vx), most(vy), 1};
}

void River::advance(float dt, const Pace &pace)
{
    time_ += dt;
    const float speed = float(pace.run());
    if (steps_++ % 6 == 0)
        bend(pace.turn(), float(pace.pool()));
    carry(dt, speed);
    stream(speed, pace);
    if (hand_.strength > .01f)
        drag(dt);
    if (prow_)
        sweep(dt);
    even();
}

// The bed: along the river, round the cover, in bends that wander. A pool turns in broad eddies instead.
void River::bend(double t, float pool)
{
    // t grows as long as the river runs.
    const auto phase = [&](double rate) { return float(std::remainder(rate * t, 1)); };
    const float p1 = phase(.0110), p2 = phase(.0163), p3 = phase(.0127), p4 = phase(.0211);
    const double s = time_ * .045;
    const float per = 1 / art_.w, c = cell * per, cx = art_.x + art_.w / 2, cy = art_.y + art_.h / 2;
    const auto bankAt = [&](int j) { const float b = j * cell / height_; return ease(std::min(b, 1 - b) / .34f); };
    if (pool > 0)
        for (int j = 0; j < rows; ++j)
            for (int i = 0; i < columns; ++i) {
                const float x = (i * cell - cx) * per, y = (j * cell - cy) * per;
                eddy_[j * columns + i] = .62f * ringNoise(x * 1.35f + s, y * 1.5f + 7 - .6 * s) + .20f * ringNoise(x * 3.1f - s, y * 3.3f + 31 + s);
            }
    for (int j = 0; j < rows; ++j) {
        const float bank = bankAt(j);
        for (int i = 0; i < columns; ++i) {
            const int k = j * columns + i;
            const float x = (i * cell - cx) * per, y = (j * cell - cy) * per, f = form_[k];
            const float kx = x + .11f * wave(.37f * y + .2f), ky = y + .11f * wave(.29f * x + .7f);
            const float sum = .15f * f + .100f * wave(.43f * kx + .16f * ky + .10f + .22f * f - p1)
                + .055f * wave(.71f * kx - .47f * ky + .62f - .30f * f - p2)
                + .034f * wave(.38f * kx + .97f * ky + .33f + .26f * f + p3)
                + .017f * wave(1.31f * kx + .62f * ky + .81f - .20f * f - p4);
            const float r = x * x + y * y, open = r > .36f ? 1 - .36f / r : 0;
            lines_[k] = bank * (y * (open - 1) + sum * open);
        }
    }
    const float d = 1 / (2 * c);
    const auto at = [&](const std::vector<float> &v, int i, int j) { return v[std::clamp(j, 0, rows - 1) * columns + std::clamp(i, 0, columns - 1)]; };
    for (int j = 0; j < rows; ++j) {
        const float bank = bankAt(j);
        for (int i = 0; i < columns; ++i) {
            float x = (at(lines_, i, j + 1) - at(lines_, i, j - 1)) * d + .50f + .62f * bank, y = -(at(lines_, i + 1, j) - at(lines_, i - 1, j)) * d;
            const float sx = (i * cell - cx) * per, sy = (j * cell - cy) * per;
            const float lee = (1 - ramp(.36f, 1.9f, sx * sx + sy * sy)) * ramp(-.1f, .45f, sx) * (1 - ramp(.36f, .62f, std::abs(sy)));
            x += .62f * lee;
            y += lee * .34f * (ringNoise(sx * 2.2f - t * .02, sy * 4 + t * .013) - .5f);
            const float q = std::hypot(x, y);
            if (q > 1.9f) {
                x *= 1.9f / q;
                y *= 1.9f / q;
            }
            if (pool > 0) {
                x += ((at(eddy_, i, j + 1) - at(eddy_, i, j - 1)) * d - x) * pool;
                y += (-(at(eddy_, i + 1, j) - at(eddy_, i - 1, j)) * d - y) * pool;
            }
            bedX[j * columns + i] = x;
            bedY[j * columns + i] = y;
        }
    }
}

// The water carries itself, is drawn back to its bed, and its eddies are kept from dying.
void River::carry(float dt, float speed)
{
    const int n = columns, m = rows;
    const float c = cell / art_.w, back = dt / c;
    for (int j = 1; j < m - 1; ++j)
        for (int i = 1; i < n - 1; ++i) {
            const int k = j * n + i;
            swirl_[k] = .5f * (vy[k + 1] - vy[k - 1] - vx[k + n] + vx[k - n]);
        }
    vx.swap(oldX_);
    vy.swap(oldY_);
    const float rate = 1 - std::exp(-dt * (.75f + .9f * calm)), curl = 8 * .0105f / c * dt * (1 - .85f * calm);
    for (int j = 0; j < m; ++j)
        for (int i = 0; i < n; ++i) {
            const int k = j * n + i;
            const float px = std::clamp(i - oldX_[k] * back, 0.f, n - 1.001f), py = std::clamp(j - oldY_[k] * back, 0.f, m - 1.001f);
            const int a = int(px), b = int(py), q = b * n + a;
            const float fx = px - a, fy = py - b;
            const auto mix = [&](const float *v) { return (v[q] + (v[q + 1] - v[q]) * fx) * (1 - fy) + (v[q + n] + (v[q + n + 1] - v[q + n]) * fx) * fy; };
            float x = mix(oldX_.data()), y = mix(oldY_.data());
            x += (bedX[k] * speed * 1.5f - x) * rate;
            y += (bedY[k] * speed * 1.5f - y) * rate;
            if (i && j && i < n - 1 && j < m - 1) {
                const float gx = std::abs(swirl_[k + 1]) - std::abs(swirl_[k - 1]), gy = std::abs(swirl_[k + n]) - std::abs(swirl_[k - n]);
                const float l = 1 / (std::sqrt(gx * gx + gy * gy) + .02f);
                x += gy * l * swirl_[k] * curl;
                y -= gx * l * swirl_[k] * curl;
            }
            vx[k] = x;
            vy[k] = y;
        }
}

// It streams out of the cover, here more and there less, and bursts out in tongues when much is poured.
void River::stream(float speed, const Pace &pace)
{
    constexpr float lean = .9f, wander = 2.5f; // how much it leans along the rim, and how fast that changes
    const float per = 1 / art_.w, c = cell * per, cx = art_.x + art_.w / 2, cy = art_.y + art_.h / 2;
    const float go = std::clamp(speed * 9, 0.f, 1.f) * (1 - .85f * float(pace.pool())), reach = std::max(.03f, 1.6f * c);
    const float beat = float(pace.beat()), pour = float(pace.pouring());
    const int pours = pace.pours() & 63;
    const int i0 = std::max(0, int((art_.x - reach * art_.w) / cell)), i1 = std::min(columns - 1, int((art_.x + art_.w * (1 + reach)) / cell) + 1);
    const int j0 = std::max(0, int((art_.y - reach * art_.w) / cell)), j1 = std::min(rows - 1, int((art_.y + art_.h + reach * art_.w) / cell) + 1);
    for (int j = j0; j <= j1; ++j)
        for (int i = i0; i <= i1; ++i) {
            const float x = (i * cell - cx) * per, y = (j * cell - cy) * per;
            const float dx = x - std::clamp(x, -.5f, .5f), dy = y - std::clamp(y, -.5f, .5f), far = std::hypot(dx, dy);
            if (far >= reach)
                continue;
            float nx = 0, ny = 0; // away from the cover
            if (far > 1e-4f) {
                nx = dx / far;
                ny = dy / far;
            } else if (std::abs(x) > std::abs(y)) {
                nx = x > 0 ? 1 : -1;
            } else {
                ny = y > 0 ? 1 : -1;
            }
            const float s = rimPlace(x, y), in = 1 - ramp(0, reach, far), corner = std::abs(s - std::floor(s) - .5f);
            const float tongue = ramp(.30f, .78f, noise(s * 2.3f + pours * 7.3f, pours * 3.1f) * .7f + ringNoise(s * 6.1f, pours * 5.7f + time_ * .4) * .3f);
            const float burst = (1 - .3f * calm) * (.10f + 1.05f * tongue) * (1 - .7f * ramp(.30f, .5f, corner));
            const float jet = ramp(.35f, .85f, ringNoise(s * 3.1f, time_ * .23 * wander) * (.65f + .25f * calm) + ringNoise(s * 8, time_ * .5 * wander + 5) * (.35f - .25f * calm));
            const float out = go * (.03f + .30f * (1 - .45f * calm) * jet * (1 + .7f * beat) + pour * burst);
            const float along = go * lean * (ringNoise(s * 5, time_ * .31 + 9) - .5f);
            const int k = j * columns + i;
            vx[k] += (bedX[k] * speed * 1.05f + nx * out - ny * along - vx[k]) * in;
            vy[k] += (bedY[k] * speed * 1.05f + ny * out + nx * along - vy[k]) * in;
        }
}

void River::drag(float dt)
{
    const float R = .11f * art_.w;
    for (int j = std::max(0, int((hand_.y - 2 * R) / cell)); j <= std::min(rows - 1, int((hand_.y + 2 * R) / cell)); ++j)
        for (int i = std::max(0, int((hand_.x - 2 * R) / cell)); i <= std::min(columns - 1, int((hand_.x + 2 * R) / cell)); ++i) {
            const float x = (i * cell - hand_.x) / R, y = (j * cell - hand_.y) / R;
            const float k = std::min(1.f, hand_.strength * std::exp(-(x * x + y * y) * 1.3f)) * (1 - std::exp(-dt * 14));
            const int q = j * columns + i;
            vx[q] += (hand_.vx - vx[q]) * k;
            vy[q] += (hand_.vy - vy[q]) * k;
        }
    hand_.strength *= std::exp(-dt / .10f);
}

// The wave takes along what it passes, and leaves it turning.
void River::sweep(float dt)
{
    const Prow &p = *prow_;
    const float wide = p.lies ? (columns - 1) * cell : (rows - 1) * cell, per = 1 / art_.w;
    for (int j = 1; j < rows - 1; ++j)
        for (int i = 1; i < columns - 1; ++i) {
            const float q = std::clamp((p.lies ? i : j) * cell / wide, 0.f, 1.f) * (Prow::cells - 1);
            const size_t a = std::min(size_t(q), size_t(Prow::cells - 2)) * 4;
            const auto at = [&](size_t k) { return p.v[a + k] + (p.v[a + 4 + k] - p.v[a + k]) * (q - std::floor(q)); };
            const float ox = std::abs(i * cell - art_.x - art_.w / 2) * per, oy = std::abs(j * cell - art_.y - art_.h / 2) * per;
            const float free = ease(std::clamp((std::max(ox, oy) - .50f) / .30f, 0.f, 1.f)); // at the cover it comes to rest, or it is combed there
            const float fast = 1.35f * std::tanh(at(2) / 1.35f), d = ((p.lies ? j : i) * cell - at(0)) * per * (fast < 0 ? -1 : 1); // before it: more than 0
            const float k = at(1) * std::min(1.f, .3f + at(3)) * std::min(1.f, std::abs(fast) * 2.5f) * std::exp(-d * d / (d > 0 ? .040f : .060f)) * (1 - std::exp(-dt * 26)) * free;
            if (k < .002f)
                continue;
            float &v = p.lies ? vy[size_t(j * columns + i)] : vx[size_t(j * columns + i)];
            const float s = (p.lies ? i : j) * cell * per, h = s - p.hand * per; // beside the hand not evenly, or it goes as one smooth bow
            const float uneven = (.26f * std::sin(s * 6.1f + p.at * per * 1.7f) + .16f * std::sin(s * 13.7f - p.at * per * 2.9f)) * (1 - std::exp(-h * h / .04f));
            v += (fast * (.95f + uneven) - v) * k;
        }
}

// Water can't be pressed together: what flows in somewhere has to flow out again. Only the cover gives.
void River::even()
{
    const int n = columns, m = rows;
    const float per = 1 / art_.w, cx = art_.x + art_.w / 2, cy = art_.y + art_.h / 2;
    for (int j = 1; j < m - 1; ++j)
        for (int i = 1; i < n - 1; ++i) {
            const int k = j * n + i;
            const float x = std::abs(i * cell - cx) * per, y = std::abs(j * cell - cy) * per;
            split_[k] = std::max(x, y) < .515f ? 0 : .5f * (vx[k + 1] - vx[k - 1] + vy[k + n] - vy[k - n]);
        }
    // A wave through the whole view presses on all of it at once, which the few rounds below would hardly notice.
    if (prow_)
        for (int r = 0; r < 60; ++r)
            for (int odd = 0; odd < 2; ++odd)
                for (int j = 1; j < m - 1; ++j) {
                    const float *__restrict s = split_.data() + j * n;
                    float *__restrict a = press_.data() + j * n;
                    for (int i = 1 + ((j + odd) & 1); i < n - 1; i += 2)
                        a[i] += 1.85f * ((a[i - 1] + a[i + 1] + a[i - n] + a[i + n] - s[i]) * .25f - a[i]);
                    a[0] = a[1];
                    a[n - 1] = a[n - 2];
                    if (j == 1)
                        std::memcpy(a - n, a, n * sizeof(float));
                    if (j == m - 2)
                        std::memcpy(a + n, a, n * sizeof(float));
                }
    for (int r = 0; r < 14; ++r) {
        for (int j = 1; j < m - 1; ++j) {
            const float *__restrict s = split_.data() + j * n, *__restrict a = press_.data() + j * n;
            float *__restrict t = next_.data() + j * n;
            for (int i = 1; i < n - 1; ++i)
                t[i] = (a[i - 1] + a[i + 1] + a[i - n] + a[i + n] - s[i]) * .25f;
            t[0] = t[1];
            t[n - 1] = t[n - 2];
        }
        std::memcpy(next_.data(), next_.data() + n, n * sizeof(float));
        std::memcpy(next_.data() + (m - 1) * n, next_.data() + (m - 2) * n, n * sizeof(float));
        press_.swap(next_);
    }
    for (int j = 1; j < m - 1; ++j)
        for (int i = 1; i < n - 1; ++i) {
            const int k = j * n + i;
            vx[k] -= .5f * (press_[k + 1] - press_[k - 1]);
            vy[k] -= .5f * (press_[k + n] - press_[k - n]);
        }
}

} // namespace world
