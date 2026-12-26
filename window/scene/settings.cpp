// What can be set hangs on threads from what it changes, in the song's own view: tied is on, loose is off. They are
// seen only while the settings are open. Where there is no room for that it is a plain list (see Scene::setting).
#include "ids.h"
#include "scene.h"
#include <algorithm>
#include <cmath>

using world::Box;
using world::ramp;

namespace {

constexpr int seven = 7; // what one can set something on
constexpr int64_t optionId = 20000;
Face slanted(float size) { return {Face::Serif, size, 400, true, .01f}; }
float right(const Box &b) { return b.x + b.w; }

} // namespace

// ---- what can be set ----

bool Scene::inSong() const { return place_ == Place::Settings && !turn_.key.isEmpty() && l_.threads; }

Layout Scene::lays(float w, float h) const
{
    const Layout l = layoutOf(w, h, place_ == Place::Home || place_ == Place::Settings || starts(w, h));
    Layout is = place_ != Place::Settings || (l.threads && !turn_.key.isEmpty()) ? l : layoutOf(w, h, false);
    if (const float s = is.s, down = 30 * s; raised_ && !is.folded && place_ != Place::Home && !starts(w, h) && is.rows.h - down >= 330 * s) {
        is.raised = is.wideSearch = true;
        is.search.y = 12 * s;
        is.search.h = 60 * s;
        is.rows.y += down;
        is.rows.h -= down;
        is.bends = is.bends && h - is.rows.y > (206 + 380 + 190) * is.k;
    }
    return is;
}

// All that can be set, in the order it is listed; what a setting is called, how it is and what changes it is said here.
const std::array<Scene::Setting, Scene::Settings_> &Scene::table()
{
    using S = const Scene;
    static const std::array<Setting, Settings_> all{{
        {.at = On::Search, .name = "Sources", .opens = Place::Sources, .value = [](S &s) {
             const auto &all = s.player_.sources();
             return !s.player_.account().step.isEmpty() ? "signing in…" : s.player_.account().ended ? "sign in again" : QString("%1 of %2 on").arg(std::count_if(all.begin(), all.end(), gives)).arg(all.size() - size_t(std::count_if(all.begin(), all.end(), spare)));
         }, .here = [](S &s) { return QString(!s.player_.account().step.isEmpty() ? "Sources: signing in…" : s.player_.account().ended ? "Sources: sign in again" : "Sources"); }},
        {.at = On::Search, .name = "Curved lists", .is = [](S &s) { return int(s.bends); }, .to = [](Scene &s, int to) { s.bends = to, emit s.chosen(); }},
        {.at = On::Title, .name = "Tidy titles", .is = [](S &s) { return int(s.player_.now().titles); }, .to = [](Scene &s, int to) { s.player_.setTitles(to); }},
        {.at = On::Title, .name = "Live lyrics", .is = [](S &s) { return int(s.player_.now().sung); }, .to = [](Scene &s, int to) { s.player_.setSung(to); },
         .value = [](S &s) { return QString(s.player_.now().sung ? "on, from lrclib.net" : "off (from lrclib.net)"); }, // what leaves the computer
         .here = [](S &) { return QString("Live lyrics, from lrclib.net"); }},
        {.at = On::Cover, .name = "How the river runs", .is = [](S &s) { return s.still ? 0 : s.calm > .75f ? 1 : s.calm > .25f ? 2 : 3; }, .to = [](Scene &s, int to) {
             s.still = to == 0; // nothing at all moves then
             if (to)
                 s.world_.calm(s.calm = to == 1 ? 1 : to == 2 ? .5f : 0);
             emit s.chosen();
         }, .ways = {"nothing moves", "slow", "usual", "lively"}},
        {.at = On::Cover, .name = "When you drag the river", .is = [](S &s) { return s.hand == Light ? 0 : s.hand == Wake ? 1 : 2; }, .to = [](Scene &s, int to) { s.hand = to == 0 ? Light : to == 1 ? Wake : Along, emit s.chosen(); }, .ways = {"lights up", "stirs", "comes along"}},
        {.at = On::Cover, .name = "Light river on light covers", .is = [](S &s) { return int(s.light); }, .to = [](Scene &s, int to) { s.light = to, emit s.chosen(); }},
        {.at = On::Volume, .name = "Equaliser", .opens = Place::Sound, .value = [](S &s) { return s.player_.now().sound; }, .here = [](S &s) { return "Equaliser: " + s.player_.now().sound.simplified(); }},
        {.at = On::Volume, .name = "Every song equally loud", .is = [](S &s) { return int(s.player_.now().even); }, .to = [](Scene &s, int to) { s.player_.setEven(to); }, .here = [](S &) { return QString("All equally loud"); }},
        {.at = On::Line, .name = "Similar songs after the last one", .is = [](S &s) { return int(s.player_.now().autoplay); }, .to = [](Scene &s, int to) { s.player_.setAutoplay(to); }, .here = [](S &) { return QString("Then similar songs"); }},
        {.at = On::Sign, .name = "Start at login", .is = [](S &s) { return int(s.player_.now().starts == "on"); }, .to = [](Scene &s, int to) { s.player_.setStarts(to); }},
        {.at = On::Sign, .name = "Keyboard shortcuts", .opens = Place::Keys, .value = [](S &) { return QString("show"); }},
        {.at = On::Nothing, .name = "Afloat", .opens = Place::Self, .value = [](S &s) {
             const Player::Self &self = s.player_.self();
             return !self.ready.isEmpty() ? self.ready + " is ready" : self.version.isEmpty() ? "built from source" : self.version;
         }, .here = [](S &s) { return (s.player_.self().version.isEmpty() ? "Afloat, " : "Afloat ") + s.settingValue(Self); }},
    }};
    return all;
}

std::vector<int> Scene::settings() const
{
    std::vector<int> v;
    for (int n = 0; n < Settings_; ++n)
        if ((n != Login || !player_.now().starts.isEmpty()))
            v.push_back(n);
    return v;
}

void Scene::openSettings() { go(place_ == Place::Settings ? Place::Home : Place::Settings); } // open, they close

QString Scene::settingValue(int n) const
{
    const Setting &s = table()[size_t(n)];
    return s.value ? s.value(*this) : s.ways.isEmpty() ? QString(s.is(*this) ? "on" : "off") : s.ways[s.is(*this)];
}

void Scene::set(int n, int to)
{
    const Setting &s = table()[size_t(n)];
    if (!s.to || to == s.is(*this))
        return;
    ties_.changed(n);
    s.to(*this, to);
}

// A press on what a setting is called: what comes next, or where it is told.
void Scene::change(int n)
{
    rest_ = false; // back leads here
    const Setting &s = table()[size_t(n)];
    if (!s.to)
        return go(s.opens);
    set(n, (s.is(*this) + 1) % std::max(2, int(s.ways.size())));
}

// ---- Afloat itself ----

std::vector<int> Scene::selfLines() const
{
    std::vector<int> v{Version};
    if (!player_.self().keeps.isEmpty())
        v.push_back(Keep);
    if (!player_.self().from.isEmpty() && !player_.self().also.isEmpty())
        v.push_back(Also);
    if (!player_.self().ready.isEmpty()) // below what one may be about to press
        v.push_back(Renew);
    v.push_back(Licence);
    if (player_.self().goes)
        v.push_back(Remove);
    return v;
}

QString Scene::selfName(int n) const
{
    switch (n) {
    case Version: return "Version";
    case Keep: return player_.self().from.isEmpty() ? "Source updates" : "Updates";
    case Also: return "For sources";
    case Renew: return "Restart with " + player_.self().ready;
    case Remove: return "Remove Afloat";
    default: return "Licence";
    }
}

// a, b and c
QString Scene::joined(const QStringList &all)
{
    return all.size() < 2 ? all.join("") : all.first(all.size() - 1).join(", ") + " and " + all.last();
}

QString Scene::selfValue(int n) const
{
    const Player::Self &self = player_.self();
    switch (n) {
    case Version: return self.line;
    case Keep: // what leaves the computer
        if (!self.from.isEmpty())
            return self.keeps == "on" ? "on, asks " + self.from + " daily" : "off (asks " + self.from + " daily)";
        [[fallthrough]];
    case Also: { // all of them by name
        if (self.also.isEmpty())
            return self.keeps;
        return self.keeps == "on" ? "asks " + joined(self.also) : "off (" + joined(self.also) + ")";
    }
    case Renew: return "or next time";
    case Remove: {
        const auto &all = player_.sources();
        const bool added = std::any_of(all.begin(), all.end(), [](const Player::Source &o) { return o.addOn.here; });
        return removing() ? "press again" : added ? "nothing else goes" : "your data stays";
    }
    default: return "GPL 3, without warranty";
    }
}

void Scene::selfPressed(int n)
{
    if (n == Keep)
        player_.setKeeps(player_.self().keeps != "on");
    else if (n == Renew && (!starter || !starter("restart")))
        say("Afloat can't restart itself here. Close it and open it again.");
    else if (n == Remove && !removing())
        removes_ = time_;
    else if (n == Remove && (!starter || !starter("remove")))
        say("Afloat can't remove itself here.");
}

// ---- threads ----

int64_t Scene::settingInHand() const
{
    if (!inSong() && !streams() && !starting())
        return 0;
    if (starting() && !chosen_ && !isRow(over_))
        return 0;
    if (over_ >= optionId && over_ < optionId + Settings_ * ways_)
        for (const Row &r : rows_)
            if (r.n == (over_ - optionId) / ways_)
                return r.id / 8;
    const size_t i = size_t(aim_ + .5);
    return isRow(over_) ? over_ / 8 : !inside_ && i < rows_.size() ? rows_[i].id / 8 : 0;
}

// Where a thing lets a thread out; nth: which of its own.
Ties::Hold Scene::holdOf(On thing, int nth) const
{
    const float s = l_.s;
    switch (thing) {
    case On::Search: return {l_.search.x + (l_.wideSearch ? 17 * s : l_.search.w / 2) + (nth - .5f) * 6 * s, middle(l_.search) + 13 * s, -.15f, 1};
    case On::Cover: return {right(source_) + 3 * s, source_.y + source_.h * (.60f + .16f * nth), 1, 0};
    case On::Title: { // above its end, however many lines it has
        const auto t = things_.all().find(verseId);
        const float x = t == things_.all().end() ? l_.title.x + l_.title.w * .6f : t->second.X + t->second.S * t->second.aspect;
        return {x - (4 + 5 * nth) * s, head_.lines > 1 ? head_.box.y + 2 * s : middle(head_.box) - 12 * s, .25f, -1};
    }
    case On::Line: return {right(line_) - 3 * s, middle(line_), 1, 0};
    case On::Volume: return {right(l_.rail) + 6 * s, middle(l_.rail) + (nth - .5f) * 7 * s, 1, 0};
    default: return {l_.gear.x + l_.gear.w / 2 + (nth - .5f) * 8 * s, l_.gear.y + l_.gear.h - 7 * s, .2f, 1};
    }
}

// ---- where it lies ----

void Scene::arrangeSettings()
{
    const float s = l_.s, x = l_.title.x, to = right(l_.line), wide_ = to - x, least = 30 * s;
    // Above the title, below what lies at the top; where a title of two lines leaves no room, its own go below the song.
    const float top = l_.gear.y + l_.gear.h + 22 * s, under = l_.note.y + l_.note.h + 24 * s, end = l_.h - 30 * s, over = head_.box.y;
    const float three = (over - 26 * s - top) / 3;
    const bool above = three >= least;
    const float up = std::min(50 * s, above ? three : over - 14 * s - top), down = std::min(60 * s, (end - under) / 3);
    const float size = std::min({24 * s, up * .5f, down * .5f, wide_ * .0325f});

    std::array<int, seven> nth{};
    std::array<float, 4> ends{}; // of what lies at the left below the song
    for (int i = 0; i < int(rows_.size()); ++i) {
        const Row &r = rows_[size_t(i)];
        const Setting &set = table()[size_t(r.n)];
        const On thing = set.at;
        const int k = nth[size_t(thing)]++;
        const bool lit = r.id / 8 == settingInHand(), onOff = set.to && set.ways.isEmpty(), loose = onOff && !set.is(*this);
        Ties::Hold from = holdOf(thing, k);
        const float high = thing == On::Cover || thing == On::Volume || thing == On::Line || thing == On::Nothing || (thing == On::Title && !above) ? down : std::min(up, 44 * s); // clear of the line at the top
        // Its line, and where it begins or ends.
        bool leads = true; // it begins at x; else it ends there
        float at = x, y = 0, room = wide_ * .5f;
        Ties::Hold hold;
        switch (thing) {
        case On::Search:
            at = x + 74 * s;
            y = top + float(k) * up;
            room = wide_ * .55f - 74 * s;
            break;
        case On::Sign:
            leads = false;
            at = to;
            y = top + float(k) * up;
            room = wide_ * .42f;
            break;
        case On::Title:
            if (!above) { // one after the other
                y = under + 3 * down;
                at = k ? ends[3] + 40 * s : x;
                room = to - at;
                break;
            }
            leads = from.x - x < wide_ * .45f; // after a short one, before the end of a long one
            at = leads ? from.x + 60 * s : from.x - 70 * s;
            y = over - 26 * s - float(1 - k) * up;
            room = leads ? to - at : at - x;
            break;
        case On::Cover:
            y = under + float(k) * down;
            from.y = std::min(y + size * .8f, source_.y + source_.h - (12 + 14 * float(2 - k)) * s); // it runs below the words
            room = wide_;
            break;
        case On::Nothing: // Afloat itself, in the corner
            leads = false;
            at = to;
            y = under + 3 * down;
            room = to - (above ? x : ends[3]) - 34 * s;
            break;
        default: // beside the wide ones of the cover, in the room they leave
            leads = false;
            at = to;
            y = under + float(k + (thing == On::Line ? 2 : 0)) * down;
            room = to - ends[size_t(k + (thing == On::Line ? 2 : 0))] - 34 * s;
        }
        if (!set.ways.isEmpty()) {
            ends[size_t(k)] = arrangeWays(i, at, y, size, room, high, from);
            continue;
        }
        const QString value = settingValue(r.n), text = set.here ? set.here(*this) : set.name;
        const float long_ = float(wide(text, serif(size))) + 2, scale = std::clamp(room / long_, .8f, 1.f), w_ = std::min(long_ * scale, room), left = leads ? at : at - w_;
        Want &w = line(r.id + Name, text, serif(size), left, y, w_ < long_ * scale ? room / scale : 1000 * s, scale, loose ? .2f : 0, loose ? .8f : 1);
        w.swell = .03f;
        w.wait = still ? 0 : std::max(0.f, .25f - float(time_ - opened_));
        if (lit)
            w.r = colour_[0], w.g = colour_[1], w.b = colour_[2];
        spot(w, Act::Row, i, set.name + ", " + value, {left - 14 * s, y - high / 2, w_ + 28 * s, high});
        if (leads)
            ends[size_t(thing == On::Title ? 3 : k)] = left + w_;
        if (lit && onOff) {
            const QString what = loose ? "off" : "on";
            const Face face = slanted(size * .68f);
            line(r.id + Below, what, face, leads ? left : left + w_ - float(wide(what, face)), y + size * .92f, 1000, 1, 0, .8f).quick = 22;
        }
        if (thing == On::Title && !above) // round the song, and up from below
            hold = {left + (k ? w_ * .5f : -11 * s), k ? y + size * .7f : y, -1, k ? .1f : 0, k ? left + w_ * .5f - x + 120 * s : 70 * s};
        else
            hold = leads ? Ties::Hold{left - 11 * s, y, -1, 0} : Ties::Hold{left + w_ + 11 * s, y, 1, 0};
        Ties::Hold out = thing == On::Title && !above ? Ties::Hold{x - 8 * s, middle(head_.box) + float(k) * 6 * s, k ? -.2f : -1, k ? 1 : .1f, k ? y - middle(head_.box) : 90 * s} : from;
        if (loose) { // it lies in the water
            const float t = still ? 0 : float(time_), side = leads ? -1 : 1, far = leads ? std::min(105 * s, (x - right(source_)) * .62f) : std::min(42 * s, l_.w - 12 * s - hold.x);
            out = {hold.x + side * (far + 6 * s * std::sin(t * .6f + float(r.n))), y + (leads ? 30 : 24) * s + 5 * s * std::sin(t * .8f + float(r.n) * 2), -side * .5f, .5f};
            if (thing == On::Title && !above && k)
                hold = {left - 11 * s, y, -1, 0}, out.x = hold.x - 26 * s;
        }
        if (thing != On::Nothing)
            ties_.tie(r.n, out, hold, lit, loose);
    }
}

// One with all its ways beside each other; the thread goes to the one that holds. Says where they end.
float Scene::arrangeWays(int i, float x, float y, float size, float room, float high, const Ties::Hold &from)
{
    const Row &r = rows_[size_t(i)];
    const Setting &set = table()[size_t(r.n)];
    const QStringList &all = set.ways;
    const int is = set.is(*this);
    const QString lead = r.n == Runs ? "River" : "Dragged, it";
    const float s = l_.s, gap = size * 1.15f, before = float(wide(lead, slanted(size * .9f))) + gap * .7f;
    float sum = before - gap;
    for (const QString &t : all)
        sum += float(wide(t, serif(size))) + gap;
    const float k = std::min(1.f, room / sum);
    const bool lit = r.id / 8 == settingInHand();
    Want &l = line(r.id + Name, lead, slanted(size * .9f), x, y, 1000, k, 0, .72f);
    l.wait = still ? 0 : std::max(0.f, .25f - float(time_ - opened_));
    spot(l, Act::Row, i, set.name + ", " + all[is], {x - 14 * s, y - high / 2, before * k + 14 * s - gap * .5f * k, high});
    if (lit)
        l.r = colour_[0], l.g = colour_[1], l.b = colour_[2];
    float at = x + before * k;
    for (int o = 0; o < all.size(); ++o) {
        const bool holds = o == is;
        const float w_ = float(wide(all[o], serif(size))) * k;
        Want &w = line(optionId + r.n * ways_ + o, all[o], serif(size), at, y, 1000, k, holds ? 0 : .18f, holds ? 1 : .8f);
        w.swell = .05f;
        w.wait = still ? 0 : std::max(0.f, .25f - float(time_ - opened_));
        if (holds)
            w.r = colour_[0], w.g = colour_[1], w.b = colour_[2];
        spot(w, Act::Way, r.n * ways_ + o, set.name + ": " + all[o] + (holds ? ", chosen" : ""), {at - gap * .5f * k, y - high / 2, w_ + gap * k, high});
        if (holds) {
            const float below = y + size * .82f, drop = below - from.y; // it comes down beside the words, not through them
            const Ties::Hold out = drop > size * .5f ? Ties::Hold{from.x, from.y, .3f, 1.1f, drop} : from;
            ties_.tie(r.n, out, {at + w_ * .5f, below, -1, .05f, at + w_ * .5f - x + 140 * s}, lit ? 1 : .2f);
        }
        at += w_ + gap * k;
    }
    return at - gap * k;
}
