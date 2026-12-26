#include "crest.h"
#include <algorithm>
#include <cmath>

namespace {

constexpr double pi = 3.14159265358979323846;

double unit(double x) { return std::clamp(x, 0., 1.); }
double smooth(double x)
{
    x = unit(x);
    return x * x * (3 - 2 * x);
}
double mix(double x, double y, double t) { return x + (y - x) * t; }

std::vector<float> even(std::vector<float> a, double wide)
{
    const double step = 1. - std::exp(-1. / std::max(1., double(a.size() - 1) * wide));
    for (int pass = 0; pass < 2; ++pass) {
        for (size_t i = 1; i < a.size(); ++i)
            a[i] = float(mix(a[i - 1], a[i], step));
        for (size_t i = a.size() - 1; i > 0; --i)
            a[i - 1] = float(mix(a[i], a[i - 1], step));
    }
    return a;
}

// The part of a phase that goes along the line and the part of one thread are worked out apart and joined here.
struct Turn {
    double s = 0, c = 1;
    static Turn at(double phase) { return {std::sin(phase), std::cos(phase)}; }
    double sinWith(Turn o) const { return s * o.c + c * o.s; }
    double cosWith(Turn o) const { return c * o.c - s * o.s; }
};
struct Course {
    std::array<Turn, 8> pitch;
    double k, bridge, crossed;
};

} // namespace

void Crest::take(const Print &p)
{
    next_ = std::make_unique<Next>(Next{p, {}});
    let(false);
}

void Crest::hear(std::vector<float> v)
{
    // What sticks out is as high as nearly the loudest; one that is even all along says nothing.
    if (v.size() < 12)
        v.clear();
    else {
        std::vector<float> s = v;
        std::sort(s.begin(), s.end());
        if (s.back() <= .00001f || s.back() - s.front() < s.back() * .002f)
            v.clear();
        else
            for (float &x : v)
                x = std::min(1.16f, x / std::max(s[size_t(double(s.size() - 1) * .94)], .12f * s.back()));
    }
    if (next_) {
        next_->signal = std::move(v);
        return;
    }
    signal_ = std::move(v);
    grown_ = 0;
    laid_ = false;
}

void Crest::point(bool over, double fraction)
{
    if (scrub_.held || (!over && !over_))
        return;
    over_ = over;
    if (over)
        spot_ = unit(fraction);
    moving_ = true;
}

double Crest::drag(QPointF at, QRectF line, double length, double scale)
{
    fall_ = 0;
    const double wide = std::max(1., line.width()), x = at.x() - line.x();
    if (!scrub_.held) {
        scrub_ = {};
        scrub_.fromY = at.y();
        scrub_.held = true;
    }
    Scrub &s = scrub_;
    s.depth = smooth(((s.fromY - at.y()) / scale - 10) / std::clamp(line.height() / scale * 1.03, 70., 114.));
    const double finest = std::clamp(length * 1000 / (100. * wide / scale), 15., 512.); // in a long set one still finds a moment
    const double next = std::pow(15., s.depth) * std::pow(finest / 15., smooth((s.depth - .5) * 2.));
    if (!s.fine && s.depth < .006)
        s.value = unit(x / wide);
    else { // lifting alone doesn't move what lies under it
        s.value = unit(s.value + (at.x() - s.lastX) / (std::sqrt(next * s.gear) * wide));
        s.fine = true;
    }
    s.lastX = at.x();
    s.gear = next;
    spot_ = s.value;
    over_ = true;
    hand_ = 1;
    moving_ = true;
    return s.value;
}

void Crest::let(bool lands)
{
    scrub_.held = over_ = false;
    fall_ = lands && scrub_.depth > .015 ? 1 : 0;
    if (!lands) {
        scrub_ = {};
        hand_ = 0;
    }
    moving_ = true;
}

void Crest::advance(double dt)
{
    if (next_ && (shown_ -= dt / .16) <= 0) {
        shown_ = 0;
        ++songs_;
        print_ = next_->of;
        signal_ = std::move(next_->signal);
        next_.reset();
        grown_ = 1;
        laid_ = false;
    } else if (!next_ && shown_ < 1)
        shown_ = std::min(1., shown_ + dt / .3);
    grown_ = std::min(1., grown_ + dt / .6);
    if (!moving_)
        return;
    hand_ = unit(hand_ + dt / (engaged() ? .168 : -.157));
    fall_ = unit(fall_ - dt / .281);
    moving_ = hand_ != engaged() || fall_ > 0;
}

const Crest::Shape &Crest::shape()
{
    if (!laid_)
        lay();
    return shape_;
}

void Crest::lay()
{
    laid_ = true;
    ++shape_.number;
    constexpr int n = across - 1;
    constexpr double height = 119;
    const double phase = print_.phase, quiet = print_.calm, woven = std::max(double(print_.lattice), .72 * print_.ruling), etch = .82 * print_.etched, arc = .92 * print_.curved;
    const int layers = shape_.layers = qRound(height * (.217 - .080 * quiet));
    shape_.sounds = !signal_.empty();
    shape_.loud.assign(across, 0);
    shape_.folds.resize(size_t(across * layers));
    const double period = std::max(.052, double(print_.period));
    const auto wave = Turn::at;
    std::array<Course, 31> courses;
    for (int j = 0; j < layers; ++j) {
        const double k = double(j) / (layers - 1);
        courses[size_t(j)] = {{wave(1.6 * k), wave(-2.7 * k), wave(2 * k), wave(-3 * k), wave(4 * k), wave(4 * k), wave((k - .38) * 5.3), wave(-2 * k)}, k, std::sin(pi * k), std::cos(pi * k * 3)};
    }
    std::vector<float> loud(size_t(n + 1)), peak(size_t(n + 1));
    for (int i = 0; i <= n; ++i) {
        const double u = double(i) / n;
        const double ramp = std::pow(std::max(0., std::sin(pi * u)), .49), at = u * (Print::grid - 1), plate = u * (Print::bands - 1);
        const size_t base = size_t(at), band = size_t(plate);
        const double ridge = mix(print_.relief[base], print_.relief[std::min<size_t>(base + 1, Print::grid - 1)], at - double(base));
        const double impression = mix(print_.profile[band], print_.profile[std::min<size_t>(band + 1, Print::bands - 1)], plate - double(band));
        const double crosses = std::sin(2 * pi * u / period), beats = std::cos(2 * pi * u / period);
        const std::array<Turn, 7> field{wave(13 * u + phase), wave(27 * u + phase * .38), wave(38 * u), wave(60 * u - phase), wave(163 * u), wave(244 * u + phase), wave(5 * u + phase)};
        const double off = (u - .5 - .13 * print_.bias) * 2, bowl = arc > .001 ? std::sqrt(std::max(0., 1 - off * off)) : 0;
        for (int j = 0; j < layers; ++j) {
            const Course &course = courses[size_t(j)];
            const auto &pitch = course.pitch;
            const double k = course.k;
            const double folds = .047 * field[0].sinWith(pitch[0]) + .031 * field[1].sinWith(pitch[1]) + .031 * field[2].sinWith(pitch[2]) + .017 * field[3].cosWith(pitch[3])
                               + .008 * field[4].cosWith(pitch[4]) + .007 * field[5].sinWith(pitch[5]);
            const double bridge = .063 * field[6].sinWith(pitch[6]) * course.bridge;
            double d = (k - .54) * .544 + folds + bridge - (.16 - .07 * k) * ridge;
            if (quiet > .001)
                d = mix(d, (k - .53) * .26 + .055 * (u - .5 + print_.bias) + .037 * impression + .013 * field[6].sinWith(pitch[7]), quiet);
            if (etch > .001) {
                const double fibre = (k - .48) * (.36 + .36 * std::abs(impression) + .15 * ridge), nib = impression * (.16 - .10 * k) + (u - .5) * print_.slant * (k - .5) * .25;
                d = mix(d, fibre + nib + .42 * folds, etch);
            }
            if (arc > .001)
                d = mix(d, (k - .48) * (.23 + .35 * bowl) + (.16 * bowl - .09) + .052 * impression + .23 * bridge, arc);
            if (woven > .001)
                d = mix(d, (k - .54) * (.49 + .19 * beats) + .061 * impression + .046 * crosses * course.crossed, woven);
            shape_.folds[size_t(j * across + i)] = float(height * (std::clamp(.594 + ramp * d, .145, .953) - .573));
        }
        if (signal_.empty())
            continue;
        const int length = int(signal_.size()), centre = qRound(u * (length - 1)), radius = std::max(1, length / (2 * n));
        const int first = std::max(0, centre - radius), last = std::min(length - 1, centre + radius);
        double square = 0;
        float &high = peak[size_t(i)];
        for (int j = first; j <= last; ++j) {
            high = std::max(high, signal_[size_t(j)]);
            square += double(signal_[size_t(j)] * signal_[size_t(j)]);
        }
        loud[size_t(i)] = float(std::pow(.66 * std::sqrt(square / (last - first + 1)) + .34 * high, .784));
    }
    if (signal_.empty())
        return;
    const auto body = even(loud, .0073), quick = even(loud, .0021), edge = even(peak, .00155);
    for (size_t i = 0; i <= size_t(n); ++i)
        shape_.loud[i] = float(std::clamp(.50 * body[i] + .37 * quick[i] + .13 * loud[i] + .39 * (edge[i] - quick[i]), 0., 1.06));
}
