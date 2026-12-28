// A finger on the screen. Unlike a pointer it is nowhere before it comes and after it goes, and it can't turn a wheel:
// so it presses when it goes, if it has stayed where it came, and takes the list along if it moves. Where there is only
// water it stirs it, as a pointer does whose button is held.
#include "ids.h"
#include "scene.h"
#include <algorithm>
#include <optional>

namespace {

constexpr float strays = 11;          // so far a finger that only presses may move
constexpr double carries = .3;        // seconds: so much further a list goes that was let go in full swing
constexpr double rests = .08;         // seconds without a movement, and it was no swing

} // namespace

bool Scene::byRows(float x, float y) const
{
    if ((place_ == Place::Mine || drifting_) && !turn_.key.isEmpty())
        return y < l_.rows.y + l_.rows.h;
    return holds({l_.rows.x - 30 * l_.s, l_.rows.y - 60 * l_.s, l_.w, l_.h}, x, y);
}

// Whether a finger there moves the rows, as a wheel does.
bool Scene::alongRows(float x, float y) const
{
    if (starting() || rows_.size() < 2 || (place_ == Place::Keys && chartOf(l_, int(rows_.size())).over <= 0)) // all are there
        return false;
    return streams() || (!atHome() && byRows(x, y));
}

// How far apart two rows are where the finger is: those further from the one in hand lie closer.
float Scene::apart() const
{
    const int n = int(rows_.size());
    if (!n) // they have gone from under it
        return 30 * l_.s;
    if (place_ == Place::Keys)
        return std::max(1.f, chartOf(l_, n).over / float(n - 1));
    const int in = std::clamp(int(std::lround(scroll_)), 0, n - 1);
    const auto high = [&](int i) -> std::optional<float> {
        if (i < 0 || i >= n)
            return {};
        const auto t = things_.all().find(rows_[size_t(i)].id + Name);
        return t == things_.all().end() || !t->second.wanted ? std::nullopt : std::optional(t->second.y);
    };
    float sum = 0;
    int of = 0;
    for (const int side : {-1, 1})
        if (const auto near = high(in), far = high(in + 2 * side); near && far)
            sum += std::abs(*far - *near), of += 2;
    return std::max(of ? sum / float(of) : 0, 30 * l_.s);
}

void Scene::finger(Finger what, float x, float y, double at)
{
    Touch &f = finger_;
    const auto there = [&] { // what lies under it
        const auto s = std::find_if(spots_.begin(), spots_.end(), [&](const Spot &q) { return q.id == over_; });
        return over_ && s != spots_.end() ? *s : Spot{};
    };
    if (what == Finger::Comes) {
        const bool rolls = std::abs(aim_ - scroll_) > .6;
        point(x, y);
        reach();
        f = {true, false, false, false, false, there(), x, y, y, at, 0, time_};
        if (onLine_ || (!over_ && !alongRows(x, y)) || f.on.act == Act::Volume || f.on.act == Act::Grip) { // these go where it goes
            f.pulls = true;
            press();
        } else if (rolls && alongRows(x, y)) { // it holds the list, and means nothing that flies by
            aim_ = scroll_;
            wheeled_ = time_;
            f.stops = true;
        }
        return;
    }
    if (!f.there)
        return;
    if (what == Finger::Moves) {
        if (f.pulls)
            return point(x, y);
        if (!f.far && std::hypot(x - f.x, y - f.y) > strays * l_.s) {
            f.far = true;
            f.slides = alongRows(f.x, f.y) && std::abs(y - f.y) > .6f * std::abs(x - f.x);
            f.last = y;
            f.at = at;
            if (f.slides)
                leave(); // no row lights up under it
            else
                down_ = true; // from now on it only stirs
        }
        if (!f.slides)
            return point(x, y);
        const double rows = (f.last - y) / apart(), passed = std::max(at - f.at, .001);
        f.speed += (rows / passed - f.speed) * (1 - std::exp(-passed / .04));
        f.last = y;
        f.at = at;
        slide(rows);
        return;
    }
    const Touch was = std::exchange(f, {});
    if (what == Finger::Lost) { // the desktop took it: nothing is meant by it
        if (std::exchange(seeking_, false))
            crest_.let(false);
        held_ = Act::None;
        down_ = away_ = false;
        if (carry_.by == Carry::Hand)
            putBack();
    } else if (was.pulls) {
        point(x, y);
        release();
    } else if (was.far && !was.slides) {
        down_ = false;
    } else if (was.slides) {
        if (at - was.at < rests)
            slide(was.speed * carries);
    } else if (!was.far && !was.stops) {
        point(x, y);
        reach();
        const Spot now = there();
        const bool offer = over_ >= whoId && over_ < whoId + 8; // these change places, and one word can answer two questions
        if (now.id == was.on.id && now.act == was.on.act && (!offer || (now.n == was.on.n && now.name == was.on.name && turned_ <= was.since)))
            press(); // else something else has come there meanwhile
        release();
    }
    leave();
}

void Scene::slide(double rows)
{
    wake();
    moved_ = wheeled_ = time_;
    aim_ = std::clamp(aim_ + rows, 0., std::max(0., double(rows_.size()) - 1));
}
