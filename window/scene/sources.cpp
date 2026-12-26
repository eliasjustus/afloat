// Where the music comes from: every source is a thread that runs into the song that plays, or into "Afloat" while
// nothing does. One that gives nothing hangs loose. Where there is no room for that it is a plain list (see Scene::setting).
#include "ids.h"
#include "scene.h"
#include <QDir>
#include <QLocale>
#include <algorithm>
#include <cmath>

using world::Box;
using world::ramp;

namespace {

const QString own = QStringLiteral("file"), cloud = QStringLiteral("soundcloud"), home = QStringLiteral("server"), other = QStringLiteral("+"); // as the player calls them, and what isn't one yet
QString brief(const QString &folder) // of a long one its end
{
#ifdef Q_OS_WIN
    const QString all = folder.simplified(); // nobody there knows ~
#else
    const QString mine = QDir::homePath(), all = (folder == mine || folder.startsWith(mine + '/') ? '~' + folder.mid(mine.size()) : folder).simplified();
#endif
    if (all.size() <= 48)
        return all;
    const QString end = all.right(46);
    return QChar(0x2026) + end.mid(std::max(qsizetype(0), end.indexOf(QDir::separator())));
}
// How it is called within a sentence, and where a server is.
QString inWords(const Player::Source &o) { return o.id == home ? "your home server" : o.name; }
QString lies(const QString &address) { return address.section("://", -1).section('/', 0, -1, QString::SectionSkipEmpty); }
// The usual folder with nothing in it: nobody has done anything wrong.
bool unfilled(const Player::Source &o) { return o.id == own && !o.chosen && o.songs == 0 && o.trouble == QLatin1String("There are no songs in it."); }
QString songs(int n) { return n == 0 ? QString("no songs yet") : n == 1 ? QString("1 song") : QLocale(QLocale::English).toString(n) + " songs"; }

} // namespace

// ---- what there is to say ----

const Player::Source *Scene::source(const QString &id) const
{
    if (id == other)
        return &another_;
    const auto &all = player_.sources();
    const auto o = std::find_if(all.begin(), all.end(), [&](const Player::Source &q) { return q.id == id; });
    return o == all.end() ? nullptr : &*o;
}

QString Scene::ofPage() const { return place_ == Place::Who ? cloud : place_ == Place::Folder ? own : place_ == Place::Server ? home : place_ == Place::Source ? which_ : place_ == Place::Another ? other : QString(); }

// The listener's own music is there whatever is wrong with its folder now: its songs stay.
bool Scene::gives(const Player::Source &o) { return o.on && !o.addOn.damaged && (o.id == own ? !o.folder.isEmpty() || o.songs > 0 : o.trouble.isEmpty() && (o.id != home || !o.server.address.isEmpty())); }

bool Scene::wants(const Player::Source &o) const { return (!gives(o) && !spare(o)) || (o.id == cloud && player_.account().ended) || (o.id == own && !o.trouble.isEmpty() && !unfilled(o)); }

bool Scene::faulty(const Player::Source &o, const Player::Account &a)
{
    if (o.missing || o.addOn.later || !o.on || unfilled(o))
        return false;
    return o.addOn.damaged || (o.id == cloud && a.ended) || (!o.trouble.isEmpty() && !o.trouble.startsWith("Fetching"));
}

QString Scene::state(const Player::Source &o) const
{
    const Player::Account &a = player_.account();
    if (o.id == other)
        return "from an address or a file";
    if (!o.addOn.busy.isEmpty())
        return o.addOn.busy == "adding" ? "adding…" : "removing…";
    if (o.missing)
        return !o.addOn.note.isEmpty() ? "not added, try again" : o.addOn.from.isEmpty() ? "not added" : "add";
    if (o.addOn.damaged)
        return "damaged";
    if (o.addOn.later)
        return "used after the next start";
    if (o.id == home && (o.server.trying || o.server.address.isEmpty()))
        return o.server.trying ? "connecting…" : "not connected";
    if (!o.on)
        return "off";
    if (o.id == cloud && (!a.step.isEmpty() || a.ended))
        return a.ended ? "sign in again" : "signing in…";
    if (!o.trouble.isEmpty() && !unfilled(o))
        return o.trouble.simplified();
    if (o.id == own)
        return o.folder.isEmpty() ? "no folder" : brief(o.folder) + ", " + songs(o.songs);
    if (o.id == home)
        return "on, " + called(lies(o.server.address));
    return o.id != cloud ? "on" : o.who.isEmpty() ? "on, sign in for your likes" : "on, " + called(o.who);
}

bool Scene::canConnect() const
{
    const Player::Source *o = source(cloud);
    return player_.isOpen() && player_.now().profile.isEmpty() && reading_.isEmpty() && (o ? o->on : player_.sources().empty());
}

// What leaves the computer.
QString Scene::goesTo() const
{
    QStringList to;
    for (const Player::Source &o : player_.sources())
        if (o.asked)
            to << called(inWords(o));
    if (to.isEmpty())
        return player_.sources().empty() ? "" : "What you search for stays on this computer.";
    const QString last = to.takeLast();
    return "What you search for goes to " + (to.isEmpty() ? last : to.join(", ") + " and " + last) + ".";
}

bool Scene::lacks() const
{
    return std::any_of(player_.sources().begin(), player_.sources().end(), [](const Player::Source &o) { return o.missing && o.addOn.can; });
}

// Before one is added it is said what that does: a program comes, and what one searches for goes there.
QString Scene::toAdd() const
{
    const Player::Source *const page = place_ == Place::Source ? source(which_) : nullptr;
    QStringList names, from, notes, lost;
    for (const Player::Source &o : player_.sources())
        if (o.missing && o.addOn.can && o.addOn.busy.isEmpty() && (!page || o.id == page->id)) {
            if (!o.addOn.note.isEmpty()) {
                notes << o.addOn.note.simplified();
                continue;
            }
            if (o.addOn.from.isEmpty()) {
                lost << called(o.name);
                continue;
            }
            names << called(o.name);
            if (!from.contains(called(o.addOn.from)))
                from << called(o.addOn.from);
        }
    if (!lost.isEmpty())
        notes << "This Afloat doesn't know where " + lost.join(" and ") + " can be fetched. A file of one can be added under Another source.";
    if (!names.isEmpty())
        notes << "Add " + names.join(" and ") + " for songs from there. " + (names.size() > 1 ? "They are" : "It is") + " fetched from " + from.join(" and ") + ", and what you search for then goes there too." + (page && page->id == cloud ? " You don't need an account." : "");
    return notes.join(' ');
}

QString Scene::looksIn() const
{
    QStringList in{"your music"};
    for (const Player::Source &o : player_.sources())
        if (o.asked)
            in << called(inWords(o));
    if (in.size() > 3)
        return QString("Search your music and %1 sources").arg(in.size() - 1);
    const QString last = in.takeLast();
    return "Search " + (in.isEmpty() ? last : in.join(", ") + " or " + last);
}

QString Scene::aboutSource() const
{
    const Player::Source *o = source(ofPage());
    if (!o)
        return "This source is gone.";
    const Player::Source::AddOn &a = o->addOn;
    if (!a.busy.isEmpty())
        return (a.busy == "adding" ? "Adding " : "Removing ") + called(o->name) + "…";
    if (leaves_) {
        const Player::Account &in = player_.account();
        const QString goes = o->id != cloud ? "What it kept here for itself goes, too. " : !in.name.isEmpty() || in.ended ? "You are signed out here, and the likes, playlists and mixes that only your sign-in showed go from here. " : "";
        return "Remove " + called(o->name) + " from Afloat? " + goes + "Its songs stay in your lists, and play from another source if one has them.";
    }
    if (o->missing)
        return toAdd();
    if (!a.note.isEmpty())
        return a.note.simplified();
    if (a.damaged)
        return "The program of " + called(o->name) + " is damaged, so nothing can be asked there." + (a.can ? " Add it again: what it kept here stays." : " Add it again from its file or address, or remove it.");
    if (a.later)
        return called(o->name) + " is here, and is used once Afloat is started again.";
    if (place_ == Place::Folder) {
        if (player_.offer().busy)
            return "Adding them…";
        if (asks())
            return player_.offer().text;
        if (!(typed_ + composing_).trimmed().isEmpty())
            return "Your music will then be what is in that folder. The files stay where they are.";
        const QString trouble = o->trouble.isEmpty() || unfilled(*o) ? "" : o->trouble + " ";
        return o->folder.isEmpty() ? "There is no music folder on this computer yet. Choose one." : !trouble.isEmpty() ? trouble + "The folder is " + brief(o->folder) + ", " + songs(o->songs) + "." : "Your music is what is in " + brief(o->folder) + ": " + songs(o->songs) + ". The files stay where they are.";
    }
    if (!o->on)
        return called(o->name) + " is turned off: nothing is asked there. Its songs stay in your lists, and play from another source if one has them.";
    if (!o->trouble.isEmpty())
        return o->trouble;
    const Player::Source::Tool &t = o->tool;
    const QString now = t.version.isEmpty() ? "" : t.kept && !t.ours ? " Now your own runs, version " + t.version + "." : " Now version " + t.version + " runs.";
    return (o->asked ? "Just type: what you search for goes to " + called(o->name) + ", and songs play from there." : QString("Songs play from there.")) + (t.name.isEmpty() ? "" : t.kept ? " That needs the program " + t.name + ", which Afloat fetches from github.com and keeps up to date." + now : " That needs the program " + t.name + ", which you keep up to date yourself." + now);
}

// ---- the home server ----

// One that nobody has: nothing is wrong with it.
bool Scene::spare(const Player::Source &o) { return o.id == other || o.addOn.later || (o.missing && o.addOn.note.isEmpty()) || (o.id == home && o.server.address.isEmpty()); }

const Player::Source::Server *Scene::server() const
{
    const Player::Source *o = source(home);
    return o ? &o->server : nullptr;
}

// What is written next belongs to it. Nothing of what was entered before is lost, but the password.
void Scene::enters(int which)
{
    entering_ = which;
    entered_.password.clear();
    drop();
    typed_ = which == 1 ? entered_.address : which == 2 ? entered_.name : QString();
    offered_ = -1;
    typedAt_ = time_;
    wake();
}

void Scene::goOn()
{
    const QString text = entering_ == 3 ? typed_ : typed_.trimmed();
    if (text.isEmpty() || connecting() || !player_.isOpen())
        return;
    if (entering_ < 2) {
        entered_.address = text;
        enters(2);
    } else if (entering_ == 2) {
        entered_.name = text;
        enters(3);
    } else {
        enters(0);
        entered_.password = text; // till it is known whether the listener has to be asked
        player_.connectServer(entered_.address, entered_.name, text, false);
    }
}

void Scene::serverChanged(bool tried)
{
    turned_ = time_;
    offered_ = -1;
    if (!tried)
        return;
    const Player::Source::Server &now = *server();
    if (!now.plain)
        entered_.password.clear();
    if (now.note.isEmpty() && !now.address.isEmpty())
        entered_ = {}, say("Your home server is connected");
    else if (!now.note.isEmpty() && place_ != Place::Server) // there it stands
        say(now.note);
}

QString Scene::aboutServer() const
{
    const Player::Source *o = source(home);
    if (!o)
        return "This source is gone.";
    const Player::Source::Server &s = o->server;
    const QString at = called(lies(s.address)), to = called(lies(entered_.address));
    if (s.trying)
        return "Looking for your server…";
    if (entering_ == 2)
        return "Type your name on " + to + ".";
    if (entering_ == 3)
        return "Type your password on " + to + ". Afloat makes a key for this server from it. The password itself is neither sent nor kept.";
    if (entering_ == 1 || !(typed_ + composing_).trimmed().isEmpty())
        return "The address of your server, as you open it in a browser. Your name there and your password come next.";
    if (!s.note.isEmpty())
        return s.note + (s.address.isEmpty() ? "" : " Until then " + at + " stays connected.");
    if (s.address.isEmpty())
        return "Have a music server of your own, such as Navidrome? Type its address above, and its songs, likes and playlists come here.";
    if (!o->on)
        return "Your home server is turned off: nothing is asked there. Its songs stay in your lists, and play from another source if one has them.";
    if (!o->trouble.isEmpty())
        return o->trouble + " Your server is " + at + (o->who.isEmpty() ? "." : ", where you are " + called(o->who) + ".");
    return "Connected to " + at + (o->who.isEmpty() ? "" : " as " + called(o->who)) + (s.address.startsWith("http:") ? ", without encryption" : "") + ". Its songs, likes and playlists are here too, and Afloat changes nothing there.";
}

std::vector<Scene::Offer> Scene::serverOffers() const
{
    const Player::Source *o = source(home);
    if (!o)
        return {};
    const Player::Source::Server &s = o->server;
    if (s.trying)
        return {{Act::CallOff, "Cancel"}};
    if (const bool some = !(typed_ + composing_).trimmed().isEmpty(); entering_ || some) {
        std::vector<Offer> all{{Act::CallOff, "Cancel"}};
        if (some)
            all.insert(all.begin(), {Act::GoOn, entering_ == 3 ? "Connect" : "Go on"});
        return all;
    }
    if (!s.note.isEmpty()) // what may do harm lies where nothing lay before
        return s.plain && !entered_.password.isEmpty() ? std::vector<Offer>{{Act::CallOff, "Cancel"}, {Act::Yes, "Connect without encryption"}} : std::vector<Offer>{{Act::Again, "Try again"}, {Act::CallOff, "Cancel"}};
    if (s.address.isEmpty())
        return {};
    std::vector<Offer> all{{o->on ? Act::TurnOff : Act::TurnOn, o->on ? "Turn off" : "Turn on"}, {Act::Leave, "Disconnect"}};
    if (!o->trouble.isEmpty() && o->on) {
        all.insert(all.begin(), {Act::Again, "Connect again"});
        if (l_.rows.h < 330 * l_.s) // there is no room for all of them
            all.erase(all.begin() + 1);
    }
    return all;
}

// ---- one that isn't there by name ----

QString Scene::aboutOthers() const
{
    const Player::More &m = player_.others();
    if (m.busy)
        return "Adding it…";
    if (!m.asks.isEmpty())
        // Its name comes last: it is somebody else's words, and could make another sentence of these.
        return "This source isn't from Afloat's makers. It is a program: once added, it can do on this computer whatever you can, and what you search for goes to it. Add it only if you trust its maker. It calls itself: " + called(m.asks);
    if (!m.note.isEmpty() && (typed_ + composing_).trimmed().isEmpty())
        return m.note.simplified();
    return "Give the address or the file of a source that somebody made for Afloat. It is a program that can do on this computer whatever you can, and what you search for goes there too. Add only what you trust.";
}

void Scene::othersChanged(const Player::More &was)
{
    const Player::More &now = player_.others();
    turned_ = time_;
    offered_ = -1;
    wake();
    if (was.can != now.can && (place_ == Place::Home || place_ == Place::Sources))
        openRows();
    if (place_ == Place::Another && was.busy && !now.busy && now.asks.isEmpty()) {
        if (now.note.isEmpty())
            back();
        else
            typed_.clear(), drop(); // why it was in vain stands there
    }
}

void Scene::openSource(const QString &id)
{
    const Player::Source *o = source(id);
    if (id == other)
        return go(Place::Another);
    if (o && o->missing && !o->addOn.busy.isEmpty())
        return;
    if (o && o->missing && streams()) // what that means stands beside it
        return player_.addSource(id);
    if (o && (o->missing || o->addOn.damaged)) {
        if (place_ == Place::Source && which_ != id)
            offered_ = -1, leaves_ = false, opened_ = turned_ = time_;
        which_ = id;
        return go(Place::Source);
    }
    if (id != own && id != cloud && id != home) {
        if (place_ == Place::Source && which_ != id) // from one page to the next
            offered_ = -1, leaves_ = false, opened_ = turned_ = time_;
        which_ = id;
    }
    go(id == own ? Place::Folder : id == home ? Place::Server : id == cloud ? Place::Who : Place::Source);
}

void Scene::sourcesChanged(const std::vector<Player::Source> &was)
{
    wake();
    const auto &all = player_.sources();
    for (size_t i = 0; i < all.size(); ++i)
        for (const Player::Source &w : was)
            if (w.id == all[i].id) {
                if (gives(w) != gives(all[i]))
                    ties_.changed(streams_ + int(i));
                if (w.id == home && w.server.trying != all[i].server.trying)
                    serverChanged(w.server.trying);
                if (w.addOn.busy != all[i].addOn.busy || w.missing != all[i].missing)
                    turned_ = time_, offered_ = -1;
                if (place_ == Place::Folder && w.id == own && w.folder != all[i].folder) // the one that was typed
                    typed_.clear();
            }
    if (place_ == Place::Home || place_ == Place::Sources || place_ == Place::Mine)
        openRows();
    if (place_ == Place::Search)
        searchable(was);
    // Its page is another one now, or none.
    const QString page = place_ == Place::Who || place_ == Place::Source ? ofPage() : QString();
    if (page.isEmpty())
        return;
    const Player::Source *o = source(page);
    const auto w = std::find_if(was.begin(), was.end(), [&](const Player::Source &q) { return q.id == page; });
    if (!o || (o->missing && w != was.end() && !w->missing))
        back();
    else if (place_ == Place::Source && page == cloud && !o->missing && !o->addOn.damaged && o->addOn.busy.isEmpty()) {
        go(Place::Who);
    }
}

// ---- where it lies ----

bool Scene::starts(float w, float h) const
{
    if (!turn_.key.isEmpty() || place_ != Place::Sources || player_.sources().empty())
        return false;
    const Layout l = layoutOf(w, h, true);
    return l.art.h >= 130 * l.s && (l.beside ? l.title.x - l.art.x : l.title.w) >= 230 * l.s;
}

bool Scene::streams() const
{
    return starts(l_.w, l_.h) || (place_ == Place::Sources && !turn_.key.isEmpty() && !l_.folded && l_.rows.h >= 300 * l_.s && l_.rows.w >= 330 * l_.s);
}

void Scene::arrangeSources()
{
    const int n = int(rows_.size());
    const bool start = turn_.key.isEmpty(), leads = start; // the names begin at the left and their threads leave them to the right
    const float s = l_.s;
    // What one searches for goes: below the title, or below them all.
    const QString adds = toAdd(), text = start || adds.isEmpty() ? goesTo() : goesTo() + ' ' + adds;
    const float small = std::clamp(l_.h / 50, 14 * s, 21 * s), across = 1.45f * small;
    float x, room, top, end, mid;
    if (start) {
        x = l_.beside ? l_.art.x : l_.title.x;
        room = (l_.beside ? l_.title.x - x : l_.title.w) * .52f;
        top = l_.gear.y + l_.gear.h + 8 * s;
        end = l_.beside ? l_.h - 20 * s : head_.box.y - 10 * s;
        mid = l_.beside ? middle(head_.box) : (top + end) / 2;
        const float at = middle(l_.artist) + std::min(74 * s, .07f * l_.h), wide_ = std::min(l_.title.w, l_.w - l_.title.x - 12 * s), to = broad(text, small, l_.title.x, at, wide_, across);
        spots_.push_back({noteId, Act::None, 0, 0, {l_.title.x, at - across / 2, wide_, to - at}, text}); // for whoever hears it
        if (!adds.isEmpty()) {
            const float next = to + .5f * across;
            const int most = std::clamp(int((l_.h - 8 * s - next) / across), 1, 6);
            spots_.push_back({addsId, Act::None, 0, 0, {l_.title.x, next - across / 2, wide_, broad(adds, small, l_.title.x, next, wide_, across, most, addsId) - next}, adds});
        }
    } else {
        x = l_.rows.x + std::min(.17f * l_.rows.w, 130 * s);
        room = l_.rows.x + l_.rows.w - x;
        int lines = 1;
        for (QString rest = text; lines < 7; ++lines) {
            const qsizetype at = broken(rest, plain(small), room);
            if (at >= rest.size())
                break;
            rest = rest.mid(at);
        }
        top = l_.rows.y + 8 * s;
        end = l_.h - 14 * s - float(lines) * across - .6f * small;
        mid = middle(l_.art);
    }
    const float pitch = std::clamp((end - top) / float(std::max(1, n)), 56 * s, 146 * s), high = pitch * float(n), over = high - end + top;
    const float first = pitch / 2 + (over > 0 ? top - std::clamp(float(scroll_) * pitch - (end - top - pitch) / 2, 0.f, over) : std::clamp(mid - high / 2, top, end - high));
    if (!start) {
        const float at = std::min(first + high - pitch / 2, end) + .6f * small + across / 2, to = broad(text, small, x, at, room, across, 7);
        spots_.push_back({noteId, Act::None, 0, 0, {x, at - across / 2, room, to - at}, text});
    }

    const float size = std::min({32 * s, pitch * .35f, room * .15f}), less = std::max(size * .66f, 12.5f * s);
    const float word = l_.title.x + float(wide(head_.text, {Face::Serif, head_.size, 500, false, .035f}));
    for (int i = 0; i < n; ++i) {
        const Row &r = rows_[size_t(i)];
        const Player::Source *o = source(r.key);
        const float y = first + float(i) * pitch, show = over > 0 ? std::min(ramp(top - .1f * pitch, top + .45f * pitch, y), 1 - ramp(end - .45f * pitch, end + .1f * pitch, y)) : 1;
        if (!o || show <= .01f)
            continue;
        const bool loose = !gives(*o), lit = r.id / 8 == settingInHand();
        const float above = y - .36f * size, below = y + .36f * size + .62f * less, wait = still ? 0 : std::max(0.f, .25f - float(time_ - opened_));
        QString how = state(*o);
        if (o->id == own && how.startsWith(brief(o->folder))) // of a long path its end
            for (qsizetype at; float(wide(how, plain(less))) > room && (at = how.indexOf(QDir::separator(), 2)) > 0 && at < brief(o->folder).size();)
                how = QChar(0x2026) + how.mid(at);
        const QString name = o->name.simplified();
        const float long_ = float(wide(name, serif(size))) + 2, scale = std::clamp(room / long_, .8f, 1.f);
        Want &w = line(r.id + Name, name, serif(size), x, above, long_ * scale > room ? room / scale : 1000 * s, scale, 0, show * (loose ? .72f : 1)); // quieter, but not deeper: what lies deep is blurred, and this is to be read and pressed
        w.swell = .03f;
        w.wait = wait;
        if (lit)
            w.r = colour_[0], w.g = colour_[1], w.b = colour_[2];
        const float how_ = float(wide(how, plain(less))) + 2, tighter = std::clamp(room / how_, .85f, 1.f), far = std::min(room, std::max(long_ * scale, how_ * tighter));
        if (show > .5f)
            spot(w, Act::Row, i, name + ", " + how, {x - 14 * s, y - pitch / 2, far + 28 * s, pitch});
        Want &under = line(r.id + Below, how, plain(less), x, below, room / tighter, tighter, 0, show * quiet);
        under.wait = wait;
        if (wants(*o) || (o->missing && o->addOn.busy.isEmpty())) // that is one press away
            under.r = colour_[0], under.g = colour_[1], under.b = colour_[2], under.show = show;

        const float k = float(i) - float(n - 1) / 2, side = leads ? 1 : -1, y_ = above + 3 * s;
        Ties::Hold to{leads ? x + far + 14 * s : x - 14 * s, y_, side, 0}, from;
        if (loose) { // it lies in the water
            const float t = still ? 0 : float(std::fmod(time_, 10000)), out = std::min(84 * s, start ? 84 * s : (x - source_.x - source_.w) * .6f);
            from = {to.x + side * (out + 6 * s * std::sin(t * .6f + float(i))), to.y + 26 * s + 5 * s * std::sin(t * .8f + float(i) * 2), -side * .5f, .5f};
        } else if (!start)
            from = {source_.x + source_.w + 3 * s, middle(source_) + k * std::min(40 * s, .7f * source_.h / float(n)), 1, 0};
        else if (l_.beside)
            from = {l_.title.x - 14 * s, middle(head_.box) + k * std::min(9 * s, 44 * s / float(n)), -1, 0};
        else { // round those below it, and into the word from its other side
            from = {word + 8 * s, middle(head_.box) - k * std::min(5 * s, 24 * s / float(n)), 1, 0, 50 * s};
            to.far = std::max(40 * s, l_.title.x + l_.title.w - to.x) * (1.25f - .5f * float(i) / float(std::max(1, n - 1)));
        }
        ties_.tie(streams_ + i, from, to, lit ? 1 : .3f, loose, show);
    }
}
