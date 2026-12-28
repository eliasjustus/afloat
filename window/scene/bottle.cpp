// A message in a bottle: how a listener says something to whoever makes Afloat. The player sends it and says when a
// bottle is to come (feedback/ in Go); here it is seen, written and kept.
#include "bottle.h"
#include "ids.h"
#include <algorithm>
#include <cmath>
#include <QDateTime>
#include <QGuiApplication>
#include <QInputMethod>

using world::Box;
using world::ease;
using world::ramp;

namespace {

constexpr float crossing = 30, sunk = -.005f, upright = -1.5708f, opening = 2.5f, flight = 1.45f; // seconds
constexpr float weight = 6.5f; // how fast it falls, in its lengths: that sets how slowly it bobs
constexpr int longest = 10000; // as the inbox counts: in UTF-16
const QString couldNot = QStringLiteral("couldn't be played."), aSong = QStringLiteral("A song ") + couldNot;

QString kindOf(Bottle::Afloat::Kind k)
{
    return k == Bottle::Afloat::First ? "first" : k == Bottle::Afloat::Passing ? "passing" : k == Bottle::Afloat::Back ? "back" : "own";
}

float mix(float a, float b, float t) { return a + (b - a) * t; }
// The waves it rides on, long ones and short ones: how high the water is there in the bottle's lengths, and how it leans.
std::pair<float, float> swell(float x, double t)
{
    float up = 0, leans = 0;
    for (const auto &[length, high, begins] : {std::array{6.4f, .026f, 0.f}, {5.1f, .022f, 1.7f}, {2.9f, .011f, 4.1f}, {1.7f, .005f, 2.6f}}) {
        const float k = 6.2832f / length, at = float(std::fmod(std::sqrt(weight * k) * t, 6.283185307)) - k * x + begins; // long ones are faster
        up += high * std::sin(at);
        leans -= high * k * std::cos(at);
    }
    return {up, leans};
}
bool passed(float was, float is, float at) { return (was < at) != (is < at); }
bool meet(const Box &a, const Box &b) { return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h; }
int lineAt(const std::vector<std::pair<qsizetype, qsizetype>> &lines, int caret)
{
    int on = 0;
    while (on + 1 < int(lines.size()) && lines[size_t(on + 1)].first <= caret)
        ++on;
    return on;
}

Face byHand(float size) { return {Face::Serif, size, 400, true, .004}; }

} // namespace

Bottle::Bottle(Shared &s)
    : on_(s), player_(s.player_), world_(s.world_), l_(s.l_), time_(s.time_), still(s.still), inside_(s.inside_), down_(s.down_), px_(s.px_), py_(s.py_), over_(s.over_), place_(s.place_), source_(s.source_)
{
}

bool Bottle::Afloat::open() const { return phase == Comes || phase == Opens || phase == Writes || phase == Rolls; }

bool Bottle::Afloat::writable() const { return open() && phase != Rolls && kind != Back; }

bool Bottle::Afloat::covers() const { return phase == Leaves ? waited && t < .5f : phase == Comes ? t > .35f : open(); }

// Where the paper lies.
Box Bottle::page() const
{
    const float s = l_.s, room = roomBeside() ? 0 : std::min(190 * s, l_.h * .32f); // for the bottle above it
    Box b;
    b.w = std::min({600 * s, l_.beside ? l_.line.w + 10 * s : 1e9f, l_.w - 36 * s});
    b.h = std::clamp(l_.h - room - 60 * s, 220 * s, 390 * s);
    b.x = l_.beside ? l_.title.x + (l_.line.w - b.w) / 2 : (l_.w - b.w) / 2;
    b.y = std::max(room ? std::min(130 * s, room) : 60 * s, (l_.h - b.h - room) / 2 + room);
    return b;
}

bool Bottle::roomBeside() const { return l_.beside && l_.title.x - l_.art.x - l_.art.w >= 96 * l_.s; }

// Where it stands while its paper is out: in the water between the cover and the paper, or behind the paper's upper edge.
Bottle::Stands Bottle::stands(const Box &p) const
{
    const float s = l_.s;
    if (roomBeside()) {
        const float from = l_.art.x + l_.art.w, gap = p.x - from;
        return {from + gap * .5f, p.y + p.h * .66f, std::min(220 * s, gap * 1.6f)};
    }
    return {p.x + p.w * .5f, p.y - 22 * s, std::min(200 * s, (p.y - 88 * s) / .50f)};
}

// Where it goes when nobody holds it: the sign at the upper right.
Box Bottle::signAt() const
{
    const float side = 30 * l_.s;
    return {l_.gear.x - side - 6 * l_.s, l_.gear.y + l_.gear.h / 2 - side / 2, side, side};
}

// In from the left edge, underneath the cover, and out at the right above the song's names: how high its way is there.
float Bottle::course(float x) const
{
    const float over = l_.beside ? on_.head_.box.y - 34 * l_.s : l_.art.y + l_.art.h * .52f, from = l_.art.y + l_.art.h * (l_.beside ? .66f : .60f);
    return mix(from, over, ease(ramp(l_.art.x, l_.art.x + l_.art.w, x)));
}

// One moment of it as a body in the water. pull: how hard it is being taken along, in its lengths a second a second. calm:
// how much less the waves are. It weighs as much as the water its lower part takes the place of. Lower down only its
// shoulders and neck push back, so it goes under softly and comes up quickly.
void Bottle::swims(float dt, float pull, float calm)
{
    const float unit = 200 * l_.s, rests = sunk + .03f * is_.lit, music = 1 + .5f * std::min(1.f, float(world_.pace().run()));
    const auto [up, leans] = swell(is_.x / unit, time_);
    const float was = is_.swell, much = music * (1 - calm);
    is_.swell = up * much;
    is_.slope = leans * much;
    const float lifts = std::clamp((is_.swell - was) / dt, -1.f, 1.f);
    const int parts = std::clamp(int(std::ceil(dt * 240)), 1, 24);
    const float d = std::min(dt, .1f) / float(parts);
    const float before = is_.water;
    for (int i = 0; i < parts; ++i) {
        const float deep = is_.high - is_.swell, past = is_.rises - lifts;
        float force = -weight;
        if (deep < .5f) {
            force = deep > rests ? weight * ((.5f - deep) / (.5f - rests) - 1) : weight * .9f * (rests - deep);
            force -= 1.15f * past + 2.1f * past * std::abs(past);
        }
        is_.rises = std::clamp(is_.rises + force * d, -5.f, 5.f);
        is_.high = std::clamp(is_.high + is_.rises * d, -.6f, 1.2f);
        // Its heavy end hangs down. Taken along by the water it holds, its neck stays behind, swings over and back.
        const float leansTo = upright + .07f - 1.1f * is_.slope - .40f * std::tanh(pull / 7), quick = 2.7f;
        is_.va += (-quick * quick * std::sin(is_.turn - leansTo) - 2 * (.13f + .22f * calm) * quick * is_.va) * d;
        is_.va = std::clamp(is_.va, -5.f, 5.f);
        is_.turn = std::clamp(is_.turn + is_.va * d, upright - 1.1f, upright + 1.1f);
    }
    is_.water = is_.high - is_.swell;
    const float past = is_.rises - lifts;
    if (is_.water < .5f)
        is_.stirs = std::max(is_.stirs, std::min(1.f, std::abs(past) * 1.5f + std::abs(is_.va) * .22f));
    is_.stirs -= is_.stirs * toward(dt, 1.3f);
    if (down_)
        return; // the hand makes the waves then
    if (before >= .5f && is_.water < .5f) // it falls in
        world_.drip(is_.x, is_.line, std::clamp(.25f + std::abs(past) * .22f, .3f, .8f)), is_.dripped = time_, is_.stirs = 1;
    else if (is_.water < .5f && passed(before, is_.water, rests) && past < 0 && time_ - is_.dripped > .4) // it presses waves away on its way down
        world_.drip(is_.x, is_.line - is_.swell * is_.along, std::clamp(std::abs(past) * .9f, .05f, .5f)), is_.dripped = time_;
}

void Bottle::floatBy(Afloat::Kind kind)
{
    on_.wake();
    is_.kind = kind;
    is_.phase = Afloat::Floats;
    is_.t = 0;
    is_.along = std::clamp(std::min(l_.w * .11f, l_.h * .195f), 105 * l_.s, 205 * l_.s);
    is_.water = sunk;
    is_.x = -.3f * is_.along;
    is_.line = course(is_.x);
    is_.y = is_.line - sunk * is_.along;
    is_.vx = l_.w / crossing * .6f;
    is_.vy = is_.va = is_.vl = is_.vline = is_.rises = is_.stirs = is_.pushed = 0;
    is_.high = sunk;
    is_.turn = upright + .2f;
    is_.seen = 1;
    is_.u = 0;
}

void Bottle::take(Afloat::Kind kind)
{
    on_.wake();
    look();
    const Player::Feedback &told = player_.feedback();
    if (is_.phase != Afloat::Floats) { // out of the sign
        const Box b = signAt();
        is_.x = b.x + b.w / 2;
        is_.y = b.y + b.h / 2;
        is_.along = b.w;
        is_.turn = -.6f;
        is_.water = is_.high = .64f; // it hangs over the water till it is there
        is_.line = is_.y + is_.high * is_.along;
        is_.vx = is_.vy = is_.va = is_.vl = is_.vline = is_.rises = is_.stirs = 0;
        is_.seen = 0;
        is_.kind = kind == Afloat::Own && told.lies ? Afloat::Back : kind;
    }
    if (is_.kind == Afloat::Back && told.answers.isEmpty()) // another window has opened it
        is_.kind = Afloat::Own;
    if (is_.kind == Afloat::Back)
        is_.answers = told.answers;
    player_.bottleClicked(kindOf(is_.kind));
    if (is_.phase == Afloat::Floats) { // the hand presses it down
        is_.rises -= .9f;
        is_.va += (px_ < is_.x ? .8f : -.8f);
    }
    is_.phase = Afloat::Comes;
    is_.t = is_.u = 0;
    is_.after.clear();
    is_.trouble.clear();
    is_.named = false;
    is_.filled.clear();
    if (is_.kind == Afloat::Wrong && !is_.going.isEmpty()) // what is on its way stands there
        is_.kind = Afloat::Own;
    if (is_.kind == Afloat::Wrong)
        fill(is_.text);
    if (const auto &tried = told.tried; tried.over && tried.text == is_.text) // it may have failed while no window was there
        is_.trouble = tried.why;
    is_.caret = int(is_.text.size());
    is_.waited = true;
    world_.drip(is_.x, is_.y, .5f);
}

// The paper goes back into it, and it to its sign. What was written stays.
void Bottle::stow()
{
    if (!is_.open() || is_.phase == Afloat::Rolls)
        return;
    on_.wake();
    settleComposed();
    if (is_.untouched()) // nobody has written that
        is_.text = is_.before;
    is_.filled.clear();
    is_.phase = Afloat::Rolls;
    is_.t = 0;
}

// Letters that an input method still composes are the listener's words too. It is to let go of them here, or it would say
// them again later, wherever one is by then.
void Bottle::settleComposed()
{
    if (!is_.composing.isEmpty()) // settle on the paper in view: another window's words mustn't go along unseen
        add(std::exchange(is_.composing, {}));
    if (place_ == Place::Home) // else the next page has begun already
        on_.drop();
}

// What another window has written is what stands here, too. What couldn't be saved is tried again.
void Bottle::look()
{
    looked_ = time_;
    const auto news = draft_.news();
    const bool safe = draft_.safe();
    if (news) {
        if (safe && *news != is_.own())
            replace(*news);
        else if (!safe && !news->isEmpty() && *news != is_.own())
            replace(*news + "\n\n" + is_.own());
        if (safe)
            is_.typed = draft_.since();
        arrived();
        on_.wake();
    }
    if (!safe)
        draft_.keep(is_.own());
}

void Bottle::replace(const QString &own)
{
    if (is_.untouched())
        return fill(own);
    is_.text = own;
    is_.caret = int(own.size());
}

// It begins with what happened, below what was written already.
void Bottle::fill(const QString &before)
{
    is_.before = is_.text = before;
    is_.filled.clear();
    if (const QString all = (before.trimmed().isEmpty() ? QString() : before + "\n\n") + aSong + "\n"; all.size() <= longest)
        is_.text = is_.filled = all;
    is_.caret = int(is_.text.size());
}

void Bottle::edited()
{
    is_.typed = QDateTime::currentMSecsSinceEpoch();
    is_.since = time_;
    is_.trouble.clear();
    draft_.keep(is_.own());
}

void Bottle::ends()
{
    stow();
    look();
}

void Bottle::send()
{
    settleComposed();
    if (!is_.writable() || !is_.going.isEmpty() || is_.text.trimmed().isEmpty())
        return;
    if (!player_.isOpen()) {
        is_.trouble = "Not sent. Afloat isn't running. Your words stay here.";
        return;
    }
    is_.trouble.clear();
    is_.after.clear(); // of one before it
    is_.filled.clear(); // now it is the listener's
    is_.typed = QDateTime::currentMSecsSinceEpoch(); // the same words may have arrived before
    draft_.keep(is_.text);
    is_.going = is_.text;
    player_.sendNote(is_.text);
}

// What was on its way is over: went is what has arrived, or why it hasn't.
void Bottle::noteOver(const QString &went, const QString &why)
{
    is_.going.clear();
    is_.its.clear();
    is_.after.clear();
    const bool arrived = why.isEmpty(), whole = arrived && is_.own() == went, read = is_.writable(), stays = !whole || is_.untouched();
    if (whole) {
        replace({});
        draft_.keep({});
    }
    is_.trouble = !arrived ? why : whole ? QString() : QString("Sent. What you have written since is still here.");
    if (read && !whole)
        return; // the paper says so
    if (read && !stays)
        stow();
    if (const QString word = arrived ? QString("On its way") : why; is_.open())
        is_.after = word; // now it would be read by nobody
    else
        on_.say(word);
}

// The player has said how things are. Only it knows how a try ended, and it says so of each by its ID.
void Bottle::told()
{
    const Player::Feedback &told = player_.feedback();
    const auto &tried = told.tried;
    on_.wake();
    const bool met = std::exchange(is_.met, true);
    if (met && told.failed > is_.failed)
        is_.failedAt = time_;
    is_.failed = told.failed;
    if (!tried.id.isEmpty() && !tried.over) {
        is_.going = tried.text;
        is_.its = tried.id;
    } else if (!tried.id.isEmpty() && tried.id != is_.told) {
        is_.told = tried.id;
        if (!is_.going.isEmpty() && (is_.its.isEmpty() || is_.its == tried.id))
            noteOver(tried.text, tried.why);
    }
    arrived();
}

// What stands here may have arrived and nobody here has heard of it: no window was there, or its player ended before it could
// say so. The same words typed since are others.
void Bottle::arrived()
{
    const auto &went = player_.feedback().went;
    if (went.text.isEmpty() || went.text != is_.own() || went.at < is_.typed)
        return;
    if (is_.going == went.text)
        return noteOver(went.text, {});
    replace({});
    draft_.keep({});
}

// The line to the player is gone, or another one is there and has told all.
void Bottle::lost(bool gone)
{
    const auto &tried = player_.feedback().tried;
    if (gone)
        is_.met = false; // it counts anew
    else if (!is_.going.isEmpty() && (tried.id.isEmpty() || tried.over)) // it is another player, which knows nothing of it
        noteOver({}, "Nobody can say whether that was sent. Your words are kept.");
}

void Bottle::advance(double dt)
{
    drift(dt);
    pose();
}

void Bottle::paint() { glass_.paint(world_, bottle_, on_.colour_, l_.s, time_); }

void Bottle::paintPaper() { glass_.paint(world_, sheet_, on_.colour_, l_.s); }

void Bottle::drift(double seconds)
{
    const float dt = float(seconds);
    const Player::Feedback &told = player_.feedback();
    if (time_ - looked_ > .5)
        look();
    // One that is due comes as soon as the song's page is there and nobody is busy with something else on it.
    if (!told.due.isEmpty() && is_.phase == Afloat::Away && place_ == Place::Home && !on_.turn_.key.isEmpty() && time_ > is_.rests) {
        const Afloat::Kind kind = told.due == "back" ? Afloat::Back : told.due == "first" ? Afloat::First : Afloat::Passing;
        is_.rests = time_ + 60; // the player has heard of it by then
        if (still) { // nothing moves: the sign shows it
            is_.arrived = time_;
            player_.bottleFloated(told.due);
        } else
            floatBy(kind);
    }
    if (place_ != Place::Home) { // never over a list
        if (is_.phase == Afloat::Floats)
            is_.phase = Afloat::Leaves, is_.t = is_.air = 0, is_.waited = false, is_.rests = time_ + 20; // it is still due
        stow();
    }
    is_.lit += ((over_ == bottleId ? 1 : 0) - is_.lit) * toward(dt, 9);
    is_.glows += ((time_ - is_.arrived < 4 ? 1 : 0) - is_.glows) * toward(dt, 4);
    if (is_.phase == Afloat::Away)
        return;
    is_.t += dt;
    // A hand that goes over its neck takes it along, one that rests there holds it.
    const float handed = inside_ ? 1 : 0, hx = std::clamp((px_ - is_.handX) / dt / is_.along, -12.f, 12.f);
    is_.handX = px_;
    if (handed > 0 && !still && dt > 0 && std::abs(px_ - is_.x) < .16f * is_.along && py_ > is_.y - .55f * is_.along && py_ < is_.line && is_.water < .5f)
        is_.va += (std::clamp(hx, -3.f, 3.f) - is_.va) * toward(dt, 5);
    const Box p = page();
    switch (is_.phase) {
    case Afloat::Away:
        break;
    case Afloat::Floats: {
        if (still) { // nothing moves: it lies in the sign
            is_.phase = Afloat::Away;
            is_.arrived = time_;
            player_.bottleFloated(kindOf(is_.kind));
            return;
        }
        // The river has it: it goes the way the water goes there, also where a hand drives that, and on the whole to the right.
        const world::River &river = world_.river();
        float flowX = 0, flowY = 0;
        if (river.columns > 0 && river.rows > 0) {
            const int i = std::clamp(int(is_.x / river.cell), 0, river.columns - 1), j = std::clamp(int(is_.line / river.cell), 0, river.rows - 1);
            flowX = river.vx[size_t(j * river.columns + i)] * river.cover();
            flowY = river.vy[size_t(j * river.columns + i)] * river.cover();
        }
        const bool beneath = is_.x > source_.x + is_.along * .2f && is_.x < source_.x + source_.w - is_.along * .2f; // nobody sees it there
        is_.pushed += ((down_ && !beneath && std::hypot(px_ - is_.x, py_ - is_.line) < 1.6f * is_.along ? 1 : 0) - is_.pushed) * toward(dt, down_ ? 12 : 1.2f);
        const float near = inside_ && !down_ ? 1 - ramp(.7f, 1.7f, std::hypot(px_ - is_.x, py_ - is_.y) / is_.along) : 0; // it waits a little for a hand
        const float goes = l_.w / crossing * (beneath ? 1.9f : .52f) * (1 + 2 * ramp(crossing, 2 * crossing, is_.t)), most = goes * mix(1.1f, 6, is_.pushed);
        const auto some = [](float v, float most) { return most * std::tanh(v / most); };
        const float toX = (goes + some(flowX, most)) * (1 - .8f * near);
        const float toY = ((course(is_.x) - is_.line) * .8f + (course(is_.x + 8) - course(is_.x)) / 8 * is_.vx + some(flowY, most * .5f)) * (1 - .8f * near);
        const float wasX = is_.vx, drag = 1.7f;
        is_.vx += (toX - is_.vx) * toward(dt, drag);
        is_.vline += (toY - is_.vline) * toward(dt, drag);
        is_.x = std::max(-.3f * is_.along, is_.x + is_.vx * dt);
        is_.line += is_.vline * dt;
        if (dt > 0)
            swims(dt, (is_.vx - wasX) / dt / is_.along * 5, 0);
        is_.y = is_.line - is_.high * is_.along;
        if (time_ - is_.dripped > 1.6 && !down_) { // it leaves small waves
            is_.dripped = time_;
            world_.drip(is_.x, is_.line, .09f);
        }
        if (is_.x > l_.w + is_.along * .3f) {
            player_.bottleFloated(kindOf(is_.kind));
            if (is_.kind == Afloat::Back) // nobody opened it
                is_.arrived = time_;
            is_.phase = Afloat::Away;
            is_.kind = Afloat::First;
        }
        break;
    }
    case Afloat::Comes:
    case Afloat::Opens:
    case Afloat::Writes:
    case Afloat::Rolls: {
        const float quick = still ? 200 : 4.6f, wasX = is_.vx, wasU = is_.u;
        const Stands at = stands(p);
        spring(is_.x, is_.vx, at.x, quick, dt);
        spring(is_.along, is_.vl, at.along, quick, dt);
        spring(is_.line, is_.vline, at.line, quick, dt);
        const bool there = std::hypot(is_.x - at.x, is_.line - at.line) < .3f * is_.along;
        if (still) {
            is_.high = is_.water = sunk;
            is_.turn = upright + .10f;
            is_.rises = is_.va = is_.swell = is_.slope = is_.stirs = 0;
        } else if (dt > 0 && (is_.high - is_.swell < .5f || there)) // out of the sign it falls in where it will stand
            swims(dt, (is_.vx - wasX) / dt / is_.along, is_.phase == Afloat::Comes ? .2f : .5f);
        else
            spring(is_.turn, is_.va, upright + .25f * std::tanh(is_.vx / is_.along / 3), 5, dt);
        is_.y = is_.line - is_.high * is_.along;
        is_.seen += (1 - is_.seen) * toward(dt, still ? 200 : 8);
        if (is_.phase == Afloat::Comes && (still || (is_.t > .95f && there && is_.water < .3f && is_.water > -.24f && is_.rises > -.3f) || is_.t > 3))
            is_.phase = Afloat::Opens;
        if (is_.phase == Afloat::Opens && (is_.u += still ? 9 : dt) >= opening) {
            is_.u = opening;
            is_.phase = Afloat::Writes;
            is_.since = time_;
        }
        if (is_.phase == Afloat::Rolls && (is_.u -= still ? 9 : dt * (place_ == Place::Home ? 1.15f : 4)) <= 0) { // out of the way of whoever has gone on
            is_.u = 0;
            is_.phase = Afloat::Leaves;
            is_.t = is_.air = 0;
        }
        // What is done to it is felt: the stopper springs off, the paper goes, comes back, and the stopper is pressed in.
        if (!still && is_.phase != Afloat::Rolls && passed(wasU, is_.u, .18f))
            is_.rises -= .42f, is_.va += .55f;
        if (!still && is_.phase != Afloat::Rolls && passed(wasU, is_.u, 1.05f))
            is_.rises += .30f, is_.va -= .35f;
        if (!still && is_.phase == Afloat::Rolls && passed(wasU, is_.u, .95f))
            is_.rises -= .45f, is_.va -= .4f;
        if (!still && is_.phase == Afloat::Rolls && passed(wasU, is_.u, .12f))
            is_.rises -= .5f;
        break;
    }
    case Afloat::Leaves: {
        const Box b = signAt();
        if (!still && is_.air <= 0 && is_.water < .5f) { // drawn up, the water holding on to it, until it is out
            is_.rises += (3.2f + 9 * is_.t) * dt;
            is_.rises -= is_.rises * toward(dt, 1.1f);
            is_.high += is_.rises * dt;
            is_.water = is_.high - is_.swell;
            is_.va += (-7 * (is_.turn - upright) - 2 * is_.va) * dt;
            is_.turn += is_.va * dt;
            is_.stirs = std::max(is_.stirs, .5f);
            is_.y = is_.line - is_.high * is_.along;
            is_.vy = -is_.rises * is_.along;
            break;
        }
        if (is_.air <= 0) {
            is_.vx = is_.vl = 0;
            world_.drip(is_.x, is_.line, !is_.after.isEmpty() ? .6f : .4f); // the water closes
        }
        is_.air += std::max(dt, 1e-4f);
        const float q = still ? 200 : 1.6f + 3.2f * ramp(0, 1, is_.air);
        spring(is_.x, is_.vx, b.x + b.w / 2, q, dt);
        spring(is_.y, is_.vy, b.y + b.h / 2, q * 1.1f, dt);
        spring(is_.along, is_.vl, b.w, q, dt);
        spring(is_.turn, is_.va, -.6f, q, dt);
        is_.water += (1.1f - is_.water) * toward(dt, still ? 200 : 4);
        if (still || is_.air > flight) {
            is_.seen -= is_.seen * toward(dt, still ? 200 : 9);
            if (is_.seen < .03f) {
                is_.phase = Afloat::Away;
                is_.arrived = time_;
                if (!is_.after.isEmpty())
                    on_.say(std::exchange(is_.after, {}));
                world_.drip(b.x + b.w / 2, b.y + b.h / 2, .2f);
            }
        }
        break;
    }
    }
}

// What the paper's lines come to in this room: where each begins.
std::vector<std::pair<qsizetype, qsizetype>> Bottle::written(const QString &text, float size, float room)
{
    static thread_local struct { QString text; float size = 0, room = 0; std::vector<std::pair<qsizetype, qsizetype>> all; } last; // a long text is measured once, not in every picture
    if (!last.all.empty() && last.text == text && last.size == size && last.room == room)
        return last.all;
    std::vector<std::pair<qsizetype, qsizetype>> all;
    qsizetype from = 0;
    while (true) {
        const qsizetype end = text.indexOf('\n', from), stop = end < 0 ? text.size() : end;
        for (qsizetype at = from; at < stop || at == from;) {
            const QString rest = text.mid(at, stop - at);
            constexpr qsizetype near = 400; // more than a line holds: a long paragraph isn't measured whole for each of its lines
            qsizetype n = broken(rest.left(near), byHand(size), room);
            if (n >= near)
                n = broken(rest, byHand(size), room);
            n = rest.isEmpty() ? 0 : std::max<qsizetype>(1, n);
            if (n < rest.size() && rest[n].isLowSurrogate())
                ++n;
            all.push_back({at, n});
            at += n;
            if (!n)
                break;
        }
        if (end < 0) {
            last = {text, size, room, all};
            return all;
        }
        from = end + 1;
    }
}

void Bottle::arrange()
{
    const float s = l_.s;
    // The sign. Its words go once somebody has sent one: then the bottle says it all.
    if (place_ == Place::Home) {
        const Box b = signAt();
        const bool speaks = !player_.feedback().arrived, waits = player_.feedback().lies, wanted = is_.phase == Afloat::Away || is_.phase == Afloat::Floats || (is_.phase == Afloat::Leaves && is_.air > flight);
        const float seen = std::max({on_.here() ? .8f : 0.f, is_.glows, waits ? 1.f : 0.f}), y = b.y + b.h / 2;
        const QString text = "Message in a bottle";
        const Face face = plain(13 * s);
        const float w = float(wide(text, face)), x = b.x - w - 5 * s;
        const bool room = x > l_.search.x + l_.search.w + 16 * s;
        const bool lit = over_ == bottleSignId;
        Want &g = on_.sign(bottleSignId, waits || !is_.text.isEmpty() ? signs::Letter : signs::Bottle, b.x + b.w / 2, y, 25 * s, wanted ? seen : 0);
        if (waits || is_.glows > .02f) {
            const float k = std::max(waits ? 1.f : 0.f, is_.glows);
            g.r = mix(g.r, on_.colour_[0], k);
            g.g = mix(g.g, on_.colour_[1], k);
            g.b = mix(g.b, on_.colour_[2], k);
        }
        const bool tells = room && (speaks || lit || waits);
        if (tells)
            on_.line(bottleSignId + 1, waits ? "Something came back" : text, face, waits ? b.x - float(wide("Something came back", face)) - 5 * s : x, y, 1000, 1, 0, seen).quick = 20;
        if (wanted)
            on_.spot(g, Act::Bottle, 0, waits ? "Something came back to you" : text, tells ? Box{x - 6 * s, b.y - 4 * s, b.x + b.w - x + 8 * s, b.h + 8 * s} : b);
    }
    if (is_.phase == Afloat::Floats)
        on_.spots_.push_back({bottleId, Act::Bottle, 1, 0, {is_.x - is_.along * .22f, is_.y - is_.along * .54f, is_.along * .44f, is_.along * (.60f + is_.water)}, "A bottle floats by. Open it"});
    if (!is_.covers())
        return;
    // Its paper lies where the song's names were: they go down as long.
    const Box p = page(), all{p.x - 24 * s, p.y - 150 * s, p.w + 48 * s, p.h + 174 * s};
    const auto goes = [&](int64_t id, const Box &b) {
        if (id == coverId + on_.songs_ % 90)
            return !roomBeside(); // the bottle needs its water
        if ((id >= bottleSignId && id <= bottleId + 6) || (id >= searchId && id < outId) || id == typedId + 5)
            return false;
        return l_.beside ? b.x + b.w > l_.title.x - 30 * s : b.y + b.h > l_.art.y + l_.art.h || meet(b, all);
    };
    std::erase_if(on_.wants_, [&](const Want &w) { return goes(w.id, {w.x, w.y - 1, w.w, 2}); });
    std::erase_if(on_.spots_, [&](const Spot &q) { return q.act != Act::Bottle && goes(q.id, q.box); });
    if (is_.phase == Afloat::Writes || is_.phase == Afloat::Opens || is_.phase == Afloat::Rolls)
        arrangePage(p);
}

// What stands on the paper. A line is there once the paper is unrolled that far.
void Bottle::arrangePage(const Box &p)
{
    const float s = l_.s, edge = 34 * s, x = p.x + edge, room = p.w - 2 * edge, bottom = p.y + sheet_.h - sheet_.roll;
    const std::array<float, 3> dark = on_.ink_, press = on_.colour_;
    const bool writes = is_.phase == Afloat::Writes, flat = sheet_.w > p.w * .98f;
    const auto put = [&](int id, const QString &text, Face face, float left, float y, float widest, float show, bool pressed = false) -> Want & {
        Want &w = on_.line(bottleId + id, text, face, left, y, widest, 1, 0, flat && y + face.size * .3f < bottom ? show : 0);
        w.quick = 200;
        w.over = 9;
        w.swell = pressed ? .05f : 0;
        const auto &c = pressed ? press : dark;
        w.r = c[0], w.g = c[1], w.b = c[2];
        return w;
    };
    const auto offers = [&](int id, const QString &text, float size, float left, float y, int n) {
        const Face face{Face::Serif, size, 600, false, .01};
        Want &w = put(id, text, face, left, y, room, 1, true);
        if (writes)
            on_.spot(w, Act::Bottle, n, text, {left - 10 * s, y - 19 * s, float(wide(text, face)) + 20 * s, 38 * s});
        return left + float(wide(text, face)) + 34 * s;
    };
    const bool back = is_.kind == Afloat::Back;
    // What goes along is never cut short: it takes the lines it needs, upwards.
    const Player::Feedback &told = player_.feedback();
    const bool alone = !is_.going.isEmpty() && !player_.isOpen(), saved = draft_.safe();
    const QString trouble = alone ? QString("Afloat isn't running, so nobody can say yet whether that was sent. Your words stay here.") : is_.trouble;
    const QString goes = !trouble.isEmpty() ? trouble : !saved ? QString("This can't be saved on your computer. It is gone when you close this window.") : "Goes along: Afloat " + told.version + ", " + told.system + ". Nothing else.";
    const bool loud = !trouble.isEmpty() || !saved;
    const Face fine = plain(12.5f * s, loud ? 600 : 400);
    std::vector<QString> print;
    for (QString rest = goes; !back && !rest.isEmpty() && print.size() < 3;) {
        print.push_back(rest.left(std::max<qsizetype>(1, broken(rest, fine, room))));
        rest = rest.mid(print.back().size());
    }
    const float last = p.y + p.h - 94 * s, small = last - float(std::max<size_t>(print.size(), 1) - 1) * 17 * s;
    const float foot = p.y + p.h - 58 * s, size = 20 * s, high = 29 * s;
    float y = p.y + 46 * s;
    const QString asks = back ? "You asked for this." : is_.kind == Afloat::Wrong ? "What went wrong?" : "We'd love your feedback";
    const float large = std::min(27 * s, room / 12.5f);
    if (back || y + 24 * s + large * .5f + 2 * high <= small) {
        put(10, asks, {Face::Serif, large, 500, false, .015}, x, y, room, 1);
        y += 24 * s + large * .5f;
    } else // in a very low window what is written needs the room
        y -= 14 * s;
    if (!back) { // straight out what the bottle is for, as far as there is room beside what is written
        int n = 0;
        for (QString rest : {is_.kind == Afloat::Wrong ? QString("This bottle brings your words to us, the makers of Afloat.") : QString("This bottle brings it to us, the makers of Afloat."),
                             is_.kind == Afloat::Wrong ? QString() : QString("What's missing, or what bothers you?")})
        {
            std::vector<QString> parts; // a sentence is there whole or not at all
            for (; !rest.isEmpty(); rest = rest.mid(parts.back().size()))
                parts.push_back(rest.left(std::max<qsizetype>(1, broken(rest, plain(14.5f * s), room))));
            if (n + int(parts.size()) > 3 || y + float(parts.size()) * 21 * s + 22 * s + 2 * high > small)
                break;
            for (const QString &part : parts) {
                put(7 + n++, part.trimmed(), plain(14.5f * s), x, y, room, .85f);
                y += 21 * s;
            }
        }
        y += n ? 8 * s : 0;
    }
    if (back) {
        QString rest = "“" + is_.answers.simplified() + "”";
        const int most = std::clamp(int((foot - 60 * s - y) / high), 1, 9);
        for (int i = 0; i < most && !rest.isEmpty(); ++i, y += high) {
            const QString part = i + 1 == most ? rest : rest.left(std::max<qsizetype>(1, broken(rest, byHand(size), room))); // what is too long ends in dots
            rest = rest.mid(part.size());
            put(20 + i, part, byHand(size), x, y + 12 * s, room, .85f);
        }
        put(12, "It's in this version. Thank you.", plain(15 * s, 500), x, y + 30 * s, room, 1);
        offers(17, "Write another", 18 * s, offers(16, "Close", 18 * s, x, foot, 11), foot, 13);
        return;
    }
    // The song's name is offered beside the others, or above what goes along; not where it would cover what is written.
    const QString add = "Add the song's name";
    const Face little = plain(12.5f * s, 600);
    const float its = float(wide(add, little));
    bool adds = is_.kind == Afloat::Wrong && !is_.named && !told.name.isEmpty();
    const bool above = adds && wide("Send it on", {Face::Serif, 20 * s, 600, false, .01}) + wide("Not now", {Face::Serif, 18 * s, 600, false, .01}) + 68 * s + its >= room;
    adds = adds && !(above && small - 38 * s - y < 2 * high);
    const QString text = is_.text.left(is_.caret) + is_.composing + is_.text.mid(is_.caret);
    const auto lines = written(text, size, room);
    const int caret = is_.caret + int(is_.composing.size()), most = std::max(1, int((small - (adds && above ? 24 * s : 0) - 14 * s - y) / high));
    const int on = lineAt(lines, caret);
    const int from = std::clamp(on - most + 1, 0, std::max(0, int(lines.size()) - most));
    for (int i = from; i < std::min(int(lines.size()), from + most); ++i) {
        const auto [at, n] = lines[size_t(i)];
        const float middle = y + 12 * s + float(i - from) * high;
        if (n)
            put(20 + i - from, text.mid(at, n), byHand(size), x, middle, room + 20 * s, .95f);
        if (i == on && writes) {
            // A space at the end has a width too.
            const QString before = text.mid(at, caret - at);
            const float to = x + float(wide(before + "|", byHand(size)) - wide("|", byHand(size)));
            is_.at = {to, middle - 12 * s, std::max(1.f, 1.5f * s), 24 * s};
            if (std::fmod(time_ - is_.since, 1.06) < .6) {
                Want &w = on_.bar(bottleId + 13, to, middle - 12 * s, std::max(1.f, 1.5f * s), 24 * s);
                w.quick = 200;
                w.over = 9;
                w.r = press[0], w.g = press[1], w.b = press[2];
            }
        }
    }
    for (int i = 0; i < int(print.size()); ++i)
        put(i ? -20 - i : 14, print[size_t(i)].trimmed(), fine, x, small + float(i) * 17 * s, room, loud ? 1 : .72f);
    float next = x;
    if (!is_.going.isEmpty()) {
        const Face face{Face::Serif, 20 * s, 600, false, .01};
        if (!alone) {
            put(19, "Sending…", face, x, foot, room, .8f);
            next += float(wide("Sending…", face)) + 34 * s;
        }
    } else if (!(is_.text + is_.composing).trimmed().isEmpty())
        next = offers(16, "Send it on", 20 * s, x, foot, 10);
    offers(17, "Not now", 18 * s, next, foot, 11);
    if (adds) {
        const float left = above ? x : x + room - its, high_ = above ? small - 24 * s : foot;
        Want &w = put(15, add, little, left, high_, room, 1, true);
        if (writes)
            on_.spot(w, Act::Bottle, 14, add, {left - 8 * s, high_ - 14 * s, its + 16 * s, 28 * s});
    }
}

// Where bottle and paper are in this moment.
void Bottle::pose()
{
    const float s = l_.s, u = is_.u;
    bottle_ = {};
    sheet_ = {};
    if (is_.phase == Afloat::Away)
        return;
    bottle_.x = is_.x;
    bottle_.y = is_.y;
    bottle_.turn = is_.turn;
    bottle_.along = is_.along;
    bottle_.seen = is_.seen;
    bottle_.lit = is_.lit;
    bottle_.water = is_.water;
    bottle_.slope = is_.slope;
    bottle_.stirs = is_.stirs;
    bottle_.cork = ease(ramp(0, .55f, u));
    bottle_.slides = ease(ramp(.35f, 1.05f, u));
    const float lift = ease(ramp(1.0f, 1.75f, u)), unrolls = ease(ramp(1.65f, opening, u));
    if (u <= 1.f)
        return;
    bottle_.paper = false;
    const Box p = page();
    const float c = std::cos(is_.turn), n = std::sin(is_.turn), out = Glass::outside * is_.along, thick = Glass::thick * is_.along;
    sheet_.roll = mix(thick, 25 * s, lift);
    sheet_.turn = is_.turn * (1 - lift);
    sheet_.w = mix(Glass::rolled * is_.along, p.w, lift);
    sheet_.h = mix(sheet_.roll, p.h, unrolls);
    const float x = is_.x + c * out, y = is_.y + n * out; // its middle, and from there up to its edge
    sheet_.x = mix(x + n * sheet_.roll / 2, p.x + p.w / 2, lift);
    sheet_.y = mix(y - c * sheet_.roll / 2, p.y, lift);
    sheet_.seen = 1;
}

void Bottle::act(int n)
{
    switch (n) {
    case 0:
        if (is_.open())
            return stow();
        if (is_.phase == Afloat::Away)
            take(Afloat::Own);
        else if (is_.phase == Afloat::Floats)
            take(is_.kind);
        break;
    case 1:
        take(is_.kind);
        break;
    case 2:
        is_.failedAt = -99;
        if (!is_.open())
            take(Afloat::Wrong);
        break;
    case 10:
        send();
        break;
    case 11:
        stow();
        break;
    case 13:
        is_.kind = Afloat::Own;
        break;
    case 14: // into the text, where it can be taken out again
        if (const QString name = player_.feedback().name; !name.isEmpty()) {
            settleComposed();
            is_.named = true;
            if (const qsizetype at = is_.text.lastIndexOf(aSong); at >= 0 && is_.text.size() - aSong.size() + name.size() + 1 + couldNot.size() <= longest) {
                is_.text.replace(at, aSong.size(), name + " " + couldNot);
                is_.caret = int(is_.text.size());
                edited();
            } else
                add(name);
        }
        break;
    }
    is_.since = time_;
}

// While the paper is open what is typed stands on it.
bool Bottle::write(const QString &text)
{
    if (!takes())
        return false;
    if (is_.writable() && !text.isEmpty()) {
        look();
        add(text);
    }
    return true;
}

void Bottle::add(const QString &text)
{
    QString s = text;
    s.replace("\r\n", "\n").replace('\r', '\n').replace('\t', ' ');
    s.removeIf([](QChar c) { return c.category() == QChar::Other_Control && c != '\n'; });
    const int room = std::max(0, longest - int(is_.text.size()));
    const bool less = s.size() > room;
    s.truncate(less && room > 0 && s[room - 1].isHighSurrogate() ? room - 1 : room);
    is_.composing.clear();
    is_.text.insert(is_.caret, s);
    is_.caret += int(s.size());
    edited();
    if (less)
        is_.trouble = "There is room for 10,000 characters. The rest was left out.";
    on_.wake();
}

bool Bottle::composing(const QString &text)
{
    if (!takes())
        return false;
    if (is_.writable())
        is_.composing = text;
    on_.wake();
    return true;
}

bool Bottle::key(int k, const QString &text)
{
    if (!takes())
        return false;
    is_.since = time_;
    const auto left = [&](int from) { return from > 1 && is_.text[from - 1].isLowSurrogate() ? from - 2 : std::max(0, from - 1); };
    const auto right = [&](int from) { return std::min(int(is_.text.size()), from + (from < is_.text.size() && is_.text[from].isHighSurrogate() ? 2 : 1)); };
    if (k == Qt::Key_Escape) {
        stow();
        return true;
    }
    if (!is_.writable()) {
        if (k == Qt::Key_Return || k == Qt::Key_Enter)
            stow();
        return true;
    }
    look();
    switch (k) {
    case Qt::Key_Return:
    case Qt::Key_Enter:
        return write("\n");
    case Qt::Key_Backspace:
        if (const int to = left(is_.caret); to < is_.caret) {
            is_.text.remove(to, is_.caret - to);
            is_.caret = to;
            edited();
        }
        return true;
    case Qt::Key_Delete:
        is_.text.remove(is_.caret, right(is_.caret) - is_.caret);
        edited();
        return true;
    case Qt::Key_Left:
        is_.caret = left(is_.caret);
        return true;
    case Qt::Key_Right:
        is_.caret = right(is_.caret);
        return true;
    case Qt::Key_Up:
    case Qt::Key_Down:
    case Qt::Key_Home:
    case Qt::Key_End: {
        // The caret moves in the draft. What is still being composed moves with it.
        const auto lines = written(is_.text, 20 * l_.s, page().w - 68 * l_.s);
        const int on = lineAt(lines, is_.caret);
        const int column = is_.caret - int(lines[size_t(on)].first), to = std::clamp(on + (k == Qt::Key_Up ? -1 : k == Qt::Key_Down ? 1 : 0), 0, int(lines.size()) - 1);
        const auto [at, n] = lines[size_t(to)];
        const int end = int(at + n) - (to + 1 < int(lines.size()) && lines[size_t(to) + 1].first == at + n ? 1 : 0); // else it stands on the next line
        is_.caret = k == Qt::Key_Home ? int(at) : k == Qt::Key_End ? end : std::min(int(at) + column, end);
        if (is_.caret > 0 && is_.text[is_.caret - 1].isHighSurrogate())
            --is_.caret;
        return true;
    }
    }
    if (!text.isEmpty() && text[0].isPrint())
        write(text);
    return true;
}
