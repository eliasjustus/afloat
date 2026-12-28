// Playlists of the listener's own: into which one a song goes, what a new one is called, and changing one where it lies.
#include "ids.h"
#include "scene.h"
#include <QScopedValueRollback>
#include <algorithm>
#include <cmath>

namespace {

constexpr double settles = .9; // seconds after the last key, and a song that keys move lies where it is
constexpr double unheard = 1.2; // letters meant for a name that is gone are nothing to search for

QStringList folded(const QString &text) { return text.toLower().split(' ', Qt::SkipEmptyParts); }

} // namespace

const Player::List *Scene::ownList() const
{
    const Player::List *l = place_ == Place::Inside ? player_.list(list_) : nullptr;
    return l && l->own ? l : nullptr;
}

// ---- into which one ----

// Songs are given to a playlist: which one is asked on a page of its own. Without any a new one is made.
void Scene::give(const QStringList &songs, const QString &name)
{
    if (place_ == Place::Into)
        return leaveInto();
    layDown();
    Given g{songs, name, stands(), came_, aside_, before_, typed_, aim_, songs.isEmpty()};
    if (types() && place_ != Place::Search && place_ != Place::Inside) // one writes something else there
        g.from.place = before_;
    go(Place::Into);
    if (place_ != Place::Into)
        return;
    given_ = g;
    typedAt_ = time_;
    openRows();
    aim_ = scroll_ = 0;
}

// The song that is meant: the one in hand, or where none is the one that plays.
void Scene::giveThis()
{
    if (place_ == Place::Into)
        return leaveInto();
    const Row *r = songInHand();
    const size_t i = size_t(aim_ + .5);
    if (!r && place_ == Place::Search && i < rows_.size() && !rows_[i].list.isEmpty() && rows_[i].list != "+")
        return say("Open the list first, to put it or a song of it into a playlist");
    const QString key = r ? r->key : player_.playing();
    if (key.isEmpty()) // what is written next isn't a playlist's name
        return say("No song plays, and none is in hand");
    give({key});
}

const Scene::Row *Scene::songInHand() const
{
    const size_t i = size_t(aim_ + .5);
    const bool songs = place_ == Place::Likes || place_ == Place::Inside || place_ == Place::Search || place_ == Place::Next;
    return songs && i < rows_.size() && rows_[i].list.isEmpty() ? &rows_[i] : nullptr;
}

void Scene::giveAll()
{
    if (place_ == Place::Into)
        return leaveInto();
    const bool lists = place_ == Place::Likes || place_ == Place::Inside || place_ == Place::Next;
    if (!lists || keys().isEmpty())
        return say("There is no list here to put into a playlist");
    const QString from = place_ == Place::Next ? player_.from() : filled().name;
    give(keys(), from.isEmpty() ? "New playlist" : from.left(300).simplified());
}

// First the likeliest: of those with all the letters written the one called so, else one that begins so, else the one that was
// changed last. A new one comes right behind it, where it is seen in every window, or before it where that is likelier.
void Scene::layInto()
{
    const QString text = typed_.simplified().toLower();
    const QStringList words = folded(text);
    const auto &lists = player_.lists();
    std::vector<int> all;
    for (size_t i = 0; i < lists.size() && !given_.opens; ++i) {
        const QString name = lists[i].title.toLower();
        if (lists[i].own && std::all_of(words.begin(), words.end(), [&](const QString &w) { return name.contains(w); }))
            all.push_back(int(i));
    }
    const auto near = [&](int i) {
        const QString name = lists[size_t(i)].title.simplified().toLower();
        return text.isEmpty() || name == text ? 0 : name.startsWith(text) ? 1 : 2;
    };
    std::stable_sort(all.begin(), all.end(), [&](int a, int b) { return std::pair(near(a), -lists[size_t(a)].since) < std::pair(near(b), -lists[size_t(b)].since); });
    for (const int i : all)
        rows_.push_back({rowOf(Place::Into, lists[size_t(i)].id, 0), lists[size_t(i)].keys.value(0), i, lists[size_t(i)].id});
    const bool likely = !all.empty() && near(all[0]) < 2 && (given_.name.isEmpty() || !text.isEmpty());
    rows_.insert(rows_.begin() + likely, {rowOf(Place::Into, QString("+"), 0), given_.songs.value(0), makes, "+"});
}

Scene::Told Scene::toldInto(const Row &r) const
{
    const auto songs = [](qsizetype n) { return n == 1 ? QString("1 song") : QString::number(n) + " songs"; };
    if (r.n == makes) {
        const QString text = typed_.simplified();
        if (given_.opens)
            return {text.isEmpty() ? "New playlist" : text.left(300), text.isEmpty() ? "Write its name, or give it one later" : "Enter makes it"};
        const qsizetype many = given_.songs.size();
        const QString name = text.isEmpty() ? given_.name : text.left(300);
        return {name.isEmpty() ? "New playlist" : name, (name.isEmpty() || name == "New playlist" ? QString() : QString("New playlist  ·  ")) + (many == 1 ? "with this song" : "with " + songs(many))};
    }
    if (size_t(r.n) >= player_.lists().size())
        return {};
    const Player::List &l = player_.lists()[size_t(r.n)];
    const bool there = given_.songs.size() == 1 && l.keys.contains(given_.songs[0]);
    return {l.title.left(300).simplified(), songs(l.keys.size()) + (there ? "  ·  this one is in it" : "")};
}

void Scene::putInto(const Row &r)
{
    if (!player_.isOpen()) // what was written stays till it is back
        return;
    const QStringList songs = given_.songs;
    const bool opens = given_.opens;
    if (r.n == makes) {
        const QString text = typed_.simplified();
        opensNext_ = opens;
        player_.makeList(text.isEmpty() && given_.name != "New playlist" ? given_.name : text, songs);
    } else if (size_t(r.n) < player_.lists().size()) {
        lastInto_ = {player_.lists()[size_t(r.n)].id, songs};
        player_.putIn(lastInto_.first, songs);
    }
    // The song goes down with the current; where one was the river goes on.
    if (const auto t = things_.all().find(r.id); !still && !songs.isEmpty() && t != things_.all().end()) {
        const Thing &c = t->second;
        flying_.push_back({flyingId + ++flown_ % 900, songs[0], c.X + c.S / 2, c.Y, c.S, time_, true});
        things_.start(flying_.back().id, {c.X, c.Y, c.S, 0, 1});
    }
    if (!opens)
        leaveInto();
}

// Back to where one was, with what was looked for there.
void Scene::leaveInto()
{
    if (place_ != Place::Into)
        return;
    const Given g = given_;
    const QScopedValueRollback way(returns_, true);
    if (g.from.place == Place::Inside) {
        const QString list = player_.nowCalled(g.from.list);
        go(player_.list(list) ? Place::Inside : Place::Mine, true, player_.list(list) ? list : QString());
    } else
        go(g.from.place);
    if (place_ == Place::Search) {
        typed_ = g.typed;
        if (player_.found().text == typed_ && player_.found().done)
            searched_ = typed_;
        else
            player_.find(typed_);
        openRows();
    }
    if (place_ == g.from.place) {
        looked_ = g.from.looked;
        came_ = g.came;
        aside_ = g.aside;
    }
    before_ = g.before;
    first_ = g.from.first;
    from_ = g.from.from;
    way_ = 0;
    aim_ = scroll_ = std::clamp(g.aim, 0., std::max(0., double(rows_.size()) - 1));
    given_ = {};
}

// What became of a change, and how it is taken back.
void Scene::changed(const Player::Change &c)
{
    if (std::exchange(opensNext_, false) && !c.id.isEmpty() && player_.list(c.id)) {
        came_.clear();
        go(Place::Inside, false, c.id);
        given_ = {};
        if (c.text.isEmpty())
            return;
    }
    if (place_ == Place::Inside && !player_.changing()) {
        ownChanged();
        openRows();
    }
    if (c.text.isEmpty())
        return;
    say(c.text);
    offers_ = c.undo ? Act::Undo : c.there ? Act::Twice : Act::None;
}

// ---- changing one ----

void Scene::change()
{
    const Player::List *l = ownList();
    if (!l) {
        if (place_ == Place::Likes || place_ == Place::Inside)
            elsewhere();
        return;
    }
    if (changing_)
        return done(true);
    layDown();
    changing_ = true;
    called_ = typed_ = l->title;
    typedAt_ = time_;
    drop();
}

// keeps: it is called now what stands there.
void Scene::done(bool keeps)
{
    if (!changing_)
        return;
    keeps ? layDown() : putBack();
    const QString name = typed_.simplified();
    changing_ = false;
    if (keeps && !name.isEmpty() && name != called_)
        player_.renameList(list_, name);
    typed_.clear();
    drop();
}

// Its lists are told anew: one that was changed may go by another ID, and one that was deleted is gone.
void Scene::ownChanged()
{
    if (place_ != Place::Inside)
        return;
    if (const QString now = player_.nowCalled(list_); !player_.list(list_) && now != list_) {
        kept_[memory()] = aim_;
        list_ = now;
        kept_[memory()] = aim_;
    }
    const Player::List *l = player_.list(list_);
    if (changing_ && !l) { // what is still being written was its name
        changing_ = carry_.on = false;
        typed_.clear();
        drop();
        goneAt_ = time_;
    }
    if (l && changing_ && l->title != called_) {
        if (typed_ == called_)
            typed_ = l->title;
        called_ = l->title;
    }
    if (l && carry_.on && !player_.changing() && l->keys != carry_.keys) {
        carry_.on = false;
        say("This list has changed. The song wasn't moved");
    }
}

bool Scene::unheardOf() const { return time_ - goneAt_ < unheard; }

void Scene::discard()
{
    if (!ownList() || !player_.isOpen())
        return;
    putBack();
    changing_ = false;
    typed_.clear();
    drop();
    player_.discard(list_);
}

void Scene::elsewhere()
{
    say(place_ == Place::Likes ? "Your likes aren't a playlist." : "This list isn't one of your own.");
    offers_ = Act::GiveAll;
}

void Scene::takeOut(int at)
{
    if (!ownList())
        return elsewhere();
    layDown();
    if (at < 0 || size_t(at) >= rows_.size() || !player_.isOpen()) // what isn't done isn't shown
        return;
    player_.takeOut(list_, at, rows_[size_t(at)].key);
    rows_.erase(rows_.begin() + at); // at once: the next press means the next song
    aim_ = std::clamp(aim_, 0., std::max(0., double(rows_.size()) - 1));
}

// A song is taken up: by the hand that holds it, by keys, or by a press, till it is laid down where one is then.
void Scene::pickUp(int at, Carry::By by)
{
    const Player::List *l = ownList();
    if (!l)
        return elsewhere();
    if (at < 0 || size_t(at) >= rows_.size() || rows_.size() < 2 || carry_.on)
        return;
    carry_ = {true, by, at, at, keys(), py_, py_, time_}; // as it is shown: what was changed just now isn't told yet
    if (by != Carry::Hand)
        aim_ = at;
}

// Where it would lie now.
void Scene::carryTo(int to)
{
    to = std::clamp(to, 0, int(rows_.size()) - 1);
    if (!carry_.on || to == carry_.at)
        return;
    const auto a = rows_.begin() + std::min(carry_.at, to), b = rows_.begin() + std::max(carry_.at, to) + 1;
    to > carry_.at ? std::rotate(a, a + 1, b) : std::rotate(a, b - 1, b);
    carry_.at = to;
    carry_.moved = time_;
    if (carry_.by != Carry::Hand)
        emit spoken(QString("%1 of %2").arg(to + 1).arg(rows_.size()));
}

void Scene::carryOn(double dt)
{
    if (!carry_.on)
        return;
    if (carry_.by != Carry::Hand) {
        carryTo(int(std::lround(aim_)));
        if (carry_.by == Carry::Keys && time_ - carry_.last > settles)
            layDown();
        return;
    }
    // It lies under the hand, and the others make room. At the edges they go on.
    carry_.y = py_;
    const float s = l_.s, top = l_.rows.y + 70 * s, low = l_.h - 80 * s;
    const double past = py_ < top ? (py_ - top) / (60 * s) : py_ > low ? (py_ - low) / (60 * s) : 0;
    if (std::abs(py_ - carry_.y0) > 8 * s)
        carry_.pulled = true;
    if (!carry_.pulled)
        return;
    wheeled_ = time_;
    aim_ = std::clamp(aim_ + std::clamp(past, -2.5, 2.5) * 6 * dt, 0., double(rows_.size()) - 1);
    int best = carry_.at;
    float least = 1e9f;
    const int in = int(std::lround(scroll_));
    for (int i = std::max(0, in - 14); i < std::min(int(rows_.size()), in + 15); ++i)
        if (const float far = std::abs(dive_.focus + ladder_.at(i - scroll_) - carry_.y); far < least)
            least = far, best = i;
    carryTo(best);
}

// The hand lets go. Without a pull it was a press: then the song stays taken up.
void Scene::letCarried()
{
    if (!carry_.on || carry_.by != Carry::Hand)
        return;
    if (carry_.pulled)
        return layDown();
    carry_.by = Carry::Press;
    aim_ = carry_.at;
    say("Move along the list, and press where it belongs");
}

void Scene::layDown()
{
    if (!carry_.on)
        return;
    if (!player_.isOpen())
        return putBack();
    const Carry c = carry_;
    carry_ = {};
    const double at = c.at;
    if (c.at != c.from) {
        player_.shift(list_, c.from, rows_[size_t(c.at)].key, c.at);
        if (c.by == Carry::Hand)
            return;
        aim_ = at;
    } else if (c.by == Carry::Press)
        said_.clear();
}

// As if nothing had been taken up.
void Scene::putBack()
{
    if (!carry_.on)
        return;
    const int from = carry_.from;
    const bool hand_ = carry_.by == Carry::Hand;
    carryTo(from);
    carry_ = {};
    said_.clear();
    if (!hand_)
        aim_ = from;
}

// Beside its name: a pen, and while it is changed what ends that and what deletes it. x: where one would play it.
void Scene::arrangeOwn(float x, float y, float step, float half, const QString &name)
{
    const float s = l_.s, size = (l_.narrow ? 18 : 23) * s;
    const auto at = [&](int64_t id, signs::Sign what, Act act, float where, const QString &says) -> Want & {
        Want &w = sign(id, what, where, y, size, quiet);
        w.quick = 40;
        spot(w, act, 0, says, {where - half, y - half, 2 * half, 2 * half});
        return w;
    };
    if (changing_) {
        Want &w = at(doneId, signs::Done, Act::Change, x - step, "Done");
        tint(w, colour_);
        w.show = 1;
        at(binId, signs::Bin, Act::Discard, x + step, "Delete " + name);
    } else
        at(penId, signs::Pen, Act::Change, x - step, "Change " + name);
}
