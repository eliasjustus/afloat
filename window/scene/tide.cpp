#include "tide.h"
#include <algorithm>
#include <cmath>

void Tide::advance(float dt, const Pull &p, const world::River &river)
{
    const float per = 1 / p.cover, long_ = p.length * per, dx = long_ / (cells - 1), hand = p.hand * per;
    if (const float k = cover_ * per; cover_ > 0 && k != 1) { // the cover grows or shrinks, the wave stays where it is
        for (Part &q : parts_)
            q.at *= k;
        for (float *x : {&to_, &start_})
            *x *= k;
    }
    cover_ = p.cover;
    if (p.on && !on_) {
        if (!there_ || lies_ != p.lies) {
            for (int i = 0; i < cells; ++i) { // calm water has no straight edge either
                const float s = i * dx, d = s - hand;
                parts_[i] = {p.from * per + (.07f * std::sin(s * 3.7f + p.from * .013f) + .035f * std::sin(s * 8.3f + p.from * .031f)) * (1 - std::exp(-d * d / .05f))};
            }
            to_ = start_ = p.from * per;
            toV_ = hang_ = quick_ = 0;
        }
        lies_ = p.lies;
        there_ = true;
    }
    if (!p.on && on_) {
        let_ = 0;
        for (int i = 0; i < cells && !lies_; ++i) // no two parts are let go alike
            parts_[i].v *= 1 + .45f * std::sin(i * dx * 5.3f + to_ * 9) + .30f * std::sin(i * dx * 11.9f + to_ * 23);
        hit_ = lies_ ? 0 : std::min(1.f, quick_ / .9f) * (.35f + .9f * loud_); // set down gently it only runs out
    }
    on_ = p.on;
    if (!there_)
        return;
    constexpr float step = 1 / 240.f;
    const auto part = [&](float &x, float to, float k) { x += (to - x) * (1 - std::exp(-step * k)); };
    std::array<float, cells> far, near, reach, flow;
    for (int i = 0; i < cells; ++i) {
        const float s = i * dx, d = s - hand;
        far[i] = std::abs(d);
        near[i] = std::exp(-d * d / .034f);
        reach[i] = std::exp(-d * d / (lies_ ? .9f : .62f));
        const float along = s * p.cover / river.cell, over = parts_[i].at * p.cover / river.cell; // what the river does there
        const int c = std::clamp(int((lies_ ? along : over) + .5f), 0, river.columns - 1), r = std::clamp(int((lies_ ? over : along) + .5f), 0, river.rows - 1);
        flow[i] = std::clamp((lies_ ? river.vy : river.vx)[size_t(r * river.columns + c)] * river.cover() * per, -1.f, 1.f);
    }
    const float c2 = std::pow(std::min(1.05f, .8f * dx / step), 2.f) / (dx * dx); // how fast one part tells the next
    due_ = std::min(due_ + dt, .1f);
    for (; due_ >= step; due_ -= step) {
        if (on_) { // the hand comes in steps of the screen: made even
            // Water can only be pushed so fast, and it has to get going: a hand far off is followed, not leapt to.
            constexpr float most = 1.45f, gain = 9;
            const float want = most * std::tanh((p.to * per - to_) * 24 / most);
            toV_ += std::clamp(want - toV_, -(want * toV_ > 0 && std::abs(want) > std::abs(toV_) ? gain : 40.f) * step, (want * toV_ > 0 && std::abs(want) > std::abs(toV_) ? gain : 40.f) * step);
            to_ += toV_ * step;
            part(loud_, p.loud, 12);
            quick_ = std::max(quick_ * std::exp(-step * 3.5f), std::abs(toV_));
            part(start_, to_, .20f);
            part(hang_, lies_ ? 0 : std::tanh(toV_ * 3) * .15f, std::abs(toV_) > .05f ? 4 : .4f);
        } else
            let_ += step;
        std::array<float, cells> a;
        for (int i = 0; i < cells; ++i) {
            const Part &q = parts_[i], &l = parts_[std::max(0, i - 1)], &r = parts_[std::min(cells - 1, i + 1)];
            float f = c2 * (l.at + r.at - 2 * q.at) + .04f / step * (l.v + r.v - 2 * q.v);
            if (on_) {
                const float rest = start_ + (to_ - start_) * (.30f + .70f * std::exp(-far[i] * far[i] / .55f)) - hang_ * (1 - std::exp(-far[i] * far[i] / .30f));
                // The hand pushes and can't hold back: quick water slips past it, slow water is caught.
                const float off = to_ - q.at, slip = q.v * q.v / (q.v * q.v + .30f), push = q.v * toV_ < 0 || std::abs(toV_) > std::abs(q.v) ? 45.f * std::min(1.f, toV_ * toV_ * 12) : 0;
                f += near[i] * ((lies_ ? 150.f : 90.f - 62.f * slip) * off + (lies_ ? 16.f : std::max(push, 13 * (1 - slip) * std::exp(-off * off / .006f))) * (toV_ - q.v));
                f += 9 * (rest - q.at) - (lies_ ? 4.2f : 3.6f - 2.4f * slip) * (1 - .6f * near[i]) * (q.v - .4f * flow[i]); // the rest comes after
            } else
                f -= (1.1f + 3 * std::min(1.f, let_)) * (q.v - .5f * flow[i]);
            a[i] = f;
        }
        const float high = lies_ ? .24f + .40f * loud_ : .34f + 1.20f * loud_ * loud_;
        for (int i = 0; i < cells; ++i) {
            Part &q = parts_[i];
            const float was = q.v, after = let_ - far[i] / 2.2f; // it breaks at the hand first
            q.v = std::clamp(q.v + a[i] * step, -1.9f, 1.9f);
            q.at += q.v * step;
            q.quick = std::max(q.quick * std::exp(-step * 2.6f), std::abs(q.v));
            const float slow = 1 / (1 + 2.6f * far[i]);
            if (on_) {
                part(q.strong, (lies_ ? .62f : 1.f) * reach[i], (lies_ ? 6 : 11) * slow);
                part(q.high, high * (.35f + .65f * reach[i]) * (.62f + .38f * std::min(1.f, q.quick * 1.2f)), 10 * slow);
                if (!lies_ && was * q.v < 0 && q.quick > .45f) { // where it turns round it tips over
                    q.crash = std::min(.8f, (q.quick - .45f) * .9f) * (.4f + .6f * loud_) * reach[i];
                    q.quick = 0;
                }
                part(q.crash, 0, 11);
            } else {
                if (after < .12f)
                    part(q.high, q.high * (1 + .5f * hit_), 9);
                else
                    part(q.high, 0, lies_ ? 5 : 2.6f + 4 * hit_);
                part(q.strong, 0, after < .14f ? .4f : lies_ ? 3.2f : 2.1f);
                q.crash = after > .08f && after < .24f ? hit_ * reach[i] : q.crash * std::exp(-step * 11);
            }
        }
    }
    prow_.lies = lies_;
    prow_.hand = p.hand;
    const int h = std::clamp(int(hand / dx + .5f), 0, cells - 1);
    prow_.at = parts_[h].at * p.cover;
    float most = 0;
    for (int i = 0; i < cells; ++i) {
        const Part &q = parts_[i];
        float *a = &prow_.v[size_t(i) * 4], *b = a + cells * 4;
        a[0] = q.at * p.cover;
        a[1] = q.strong;
        a[2] = q.v;
        a[3] = q.high;
        b[0] = q.crash;
        b[1] = std::min(1.f, std::abs(q.v) * .7f + .5f * q.crash);
        most = std::max({most, a[1], b[0]});
    }
    there_ = on_ || let_ < .6f || most > .008f;
}
