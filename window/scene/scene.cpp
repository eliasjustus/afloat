#include "scene.h"
#include "covers.h"
#include "ids.h"
#include <QElapsedTimer>
#include <QRandomGenerator>
#include <QRegularExpression>
#include <QScopedValueRollback>
#include <QUrl>
#include <algorithm>
#include <cmath>
#include <map>

using world::Box;
using world::ease;
using world::ramp;

static int64_t rowOf(Place place, size_t what) { return rowId + int64_t(qHashMulti(0, int(place), quint64(what)) & ((size_t(1) << 40) - 1)) * 8; }
int64_t rowOf(Place place, const QString &what, int again) { return rowOf(place, qHashMulti(0, what, again)); }

namespace {

constexpr double restAfter = 45, restIn = 25; // seconds: a pool nobody looks at stands still then

std::array<float, 3> lightOf(const Print &p)
{
    const QColor c = p.heard();
    return {float(c.redF()), float(c.greenF()), float(c.blueF())};
}

} // namespace

Scene::Scene(Player &player) : Shared(player)
{
    connect(&player, &Player::opened, this, [this] {
        gone_.clear();
        player_.hear(true);
        songChanged();
        searched_.clear(); // whoever was asked has gone
        turn_.words = turn_.asked = false;
        if (place_ == Place::Search)
            player_.find(typed_);
        if (place_ == Place::Words)
            player_.askForWords();
        if (const Player::List *l = place_ == Place::Inside ? player_.list(list_) : nullptr; l && l == &player_.openedList().list && !player_.openedList().done)
            player_.openList(list_, l->title);
        openRows();
    });
    connect(&player, &Player::queueChanged, this, [this] {
        songChanged();
        if (place_ == Place::Next)
            openRows();
    });
    connect(&player, &Player::peopleChanged, this, [this] {
        if (place_ == Place::Who)
            openRows();
    });
    connect(&player, &Player::songsChanged, this, [this] { wake(); });
    connect(&player, &Player::nowChanged, this, [this, was = false, could = false, note = QString()]() mutable {
        wake();
        const Player::Now &now = player_.now();
        if ((now.playing || now.waiting) && !was)
            world_.pour();
        was = now.playing || now.waiting;
        if (now.note != note && !now.note.isEmpty())
            say(now.note);
        note = now.note;
        if (place_ == Place::Settings && rows_.size() != settings().size()) // another player is there
            openRows();
        if (const bool may = canConnect(); may != could) {
            could = may;
            if (place_ == Place::Mine)
                openRows();
        }
    });
    connect(&player, &Player::selfChanged, this, [this] {
        wake();
        if (place_ == Place::Self)
            openRows();
    });
    connect(&player, &Player::sourcesChanged, this, [this, was = std::vector<Player::Source>()]() mutable { sourcesChanged(std::exchange(was, player_.sources())); });
    another_.id = "+";
    another_.name = "Another source";
    connect(&player, &Player::othersChanged, this, [this, was = Player::More()]() mutable { othersChanged(std::exchange(was, player_.others())); });
    connect(&player, &Player::readsChanged, this, &Scene::wake);
    connect(&player, &Player::likesChanged, this, [this, had = qsizetype(0)]() mutable {
        const qsizetype more = player_.likes().size() - had; // one alone is liked by hand
        had += more;
        if (waits() && more > 1) // the lists can take minutes
            place_ == Place::Who ? brings() : go(Place::Likes);
        if (place_ == Place::Likes || place_ == Place::Mine)
            openRows();
    });
    connect(&player, &Player::listsChanged, this, [this] {
        ownChanged();
        const size_t at = size_t(aim_ + .5);
        const int64_t in = place_ == Place::Into && at < rows_.size() ? rows_[at].id : 0;
        if (place_ == Place::Mine || (place_ == Place::Inside && !player_.changing()) || place_ == Place::Into) // while something is changed, what is shown is ahead
            openRows();
        for (size_t i = 0; in && i < rows_.size(); ++i) // what is in hand goes nowhere else because another window changed one
            if (rows_[i].id == in)
                aim_ = scroll_ = double(i);
    });
    connect(&player, &Player::changed, this, &Scene::changed);
    connect(&player, &Player::listOpened, this, [this] {
        if (place_ == Place::Inside)
            openRows();
    });
    connect(&player, &Player::foundChanged, this, [this] {
        if (place_ != Place::Search)
            return;
        openRows();
        const Player::Found &f = player_.found();
        const auto &all = player_.sources();
        const bool asks = std::any_of(all.begin(), all.end(), [](const Player::Source &o) { return o.asked; }); // else whoever turned them off knows
        if (f.text == typed_ && f.done && !f.note.isEmpty() && !rows_.empty() && asks)
            say(f.note);
    });
    connect(&player, &Player::wordsChanged, this, [this] {
        drift_.reset();
        sung_.changed();
        wake();
        if (place_ == Place::Words) {
            openRows();
            scroll_ = aim_ = lineNow();
        }
    });
    connect(&player, &Player::profileRead, this, [this](const QString &text, bool well) {
        if (well && waits())
            player_.likes().isEmpty() ? go(Place::Mine) : place_ == Place::Who ? brings() : go(Place::Likes);
        reading_.clear();
        if (place_ == Place::Who)
            openRows();
        say(text);
    });
    connect(&player, &Player::accountChanged, this, &Scene::accountChanged);
    connect(&player, &Player::feedbackChanged, this, [this] { bottle_.told(); });
    connect(&player, &Player::opened, this, [this] { bottle_.lost(false); });
    connect(&player, &Player::offerChanged, this, &Scene::offerChanged);
    connect(&player, &Player::said, this, &Scene::say);
    connect(&player, &Player::coverCame, this, [this] { wake(); });
    connect(&player, &Player::heard, this, [this](float low, float middle, float high) {
        ear_.hear(low, middle, high);
        world::Music m = ear_.take();
        m.to = player_.drop().to;
        m.hard = player_.drop().hard;
        world_.hear(m);
        if (const Player::Now &now = player_.now(); now.playing && now.length > 0)
            strand_.heard.hear(player_.playing().toStdString(), player_.position() / now.length, low, middle, high);
    });
    connect(&player, &Player::struck, this, [this](double in, float hard) { world_.strike(in, hard); });
    connect(&player, &Player::closed, this, [this](const QString &why) {
        const QString now = why.isEmpty() ? "The player has gone" : why;
        reading_.clear(); // whoever read has gone
        bottle_.lost(true);
        if (now != gone_) // it is tried again and again
            wake();
        gone_ = now;
    });
}

// Somebody waits for the profile that was asked for: nothing else has been written since.
bool Scene::waits() const
{
    return looks() && !reading_.isEmpty() && readingFor_ == typed_;
}

std::string Scene::open(int w, int h, const std::function<void(double)> &runs)
{
    l_ = layoutOf(float(w), float(h), true, scale);
    source_ = l_.art;
    source_.x = springX();
    line_ = l_.line;
    if (place_ == Place::Home) // the player may have said what there is before there was a size
        openRows();
    std::string wrong = world_.open(w, h, source_);
    if (wrong.empty())
        wrong = things_.open();
    if (wrong.empty())
        wrong = strand_.open();
    if (wrong.empty())
        wrong = ties_.open();
    if (wrong.empty())
        wrong = bottle_.open();
    if (wrong.empty())
        wrong = openCurrents();
    if (wrong.empty())
        wrong = drift_.open();
    if (!wrong.empty())
        return wrong;
    world_.calm(calm);
    world_.bring(std::make_shared<world::Cover>(evening()));
    world_.finish();
    QElapsedTimer clock;
    for (int i = 1; i <= 150; ++i) { // it has been running
        world_.advance(1 / 30., true);
        if (runs && i % 10 == 0) {
            glFinish();
            if (i > 10) // the first ones also make things ready on the card
                runs(clock.nsecsElapsed() * 1e-9 * 3);
            clock.start();
        }
    }
    return {};
}

void Scene::close()
{
    drift_.close();
    silk_.drop();
    glDeleteTextures(1, &grain_);
    grain_ = 0;
    currents_.clear();
    strand_.close();
    bottle_.close();
    ties_.close();
    things_.close();
    world_.close();
}

// Without a song the river comes from outside the view.
float Scene::springX() const { return turn_.key.isEmpty() ? -l_.art.w * 1.06f : l_.art.x; }

void Scene::resize(int w, int h)
{
    l_ = lays(float(w), float(h));
    if (drifting_) {
        drifting_ = drift_.prepare(scale, 0);
        l_ = lays(float(w), float(h));
    }
    source_ = l_.art;
    source_.x = springX();
    line_ = l_.line;
    head_ = {}; // the scale alone may be another
    vx_ = vy_ = vs_ = 0;
    world_.resize(w, h);
    world_.place(source_);
    if (place_ == Place::Home) // there may be room for the sources now, or none any more
        openRows();
    arrange();
    things_.advance(0, wants_, world_.river(), l_.k, l_.s);
    things_.settle();
}

void Scene::wake()
{
    idle_ = 0;
    emit woke();
}

// ---- where one is ----

QString Scene::memory() const { return QString::number(int(place_)) + (place_ == Place::Inside ? list_ : QString()); }

void Scene::openRows()
{
    wake();
    if (carry_.on && place_ == Place::Inside) // the song in the hand stays where it is held
        return;
    // What comes or goes elsewhere moves nothing under who looks at it.
    const size_t at = size_t(std::max(0., aim_ + .5));
    const bool stays = at < rows_.size() && (place_ == Place::Likes || place_ == Place::Inside || place_ == Place::Next || place_ == Place::Search);
    const int64_t hand = stays && aim_ > .5 ? rows_[at].id : 0;
    rows_.clear();
    const auto songs = [&](const QStringList &keys) {
        QHash<QString, int> times;
        rows_.reserve(size_t(keys.size()));
        for (const QString &key : keys)
            rows_.push_back({rowOf(place_, key, times[key]++), key, int(rows_.size())});
    };
    const auto &lists = player_.lists();
    if (place_ == Place::Mine || place_ == Place::Likes) {
        std::map<QString, int> many;
        for (const QString &key : player_.likes())
            ++many[key.section(':', 0, 0)];
        likedAt_.clear();
        for (const auto &[id, n] : many)
            likedAt_.push_back(id);
        std::stable_sort(likedAt_.begin(), likedAt_.end(), [&](const QString &a, const QString &b) { return many[a] > many[b]; });
    }
    switch (place_) {
    case Place::Home:
        if (starting() && l_.w > 0) // how many depends on the room
            rows_ = origins();
        break;
    case Place::Sources:
        for (const Player::Source &o : player_.sources())
            rows_.push_back({rowOf(Place::Sources, o.id, 0), o.id, int(rows_.size())});
        if (player_.others().can)
            rows_.push_back({rowOf(Place::Sources, another_.id, 0), another_.id, int(rows_.size())});
        break;
    case Place::Another:
    case Place::Folder:
    case Place::Source:
    case Place::Server:
        break;
    case Place::Likes:
        songs(player_.likes());
        break;
    case Place::Search:
        if (asking_) // the question stands there
            break;
        songs(player_.found().keys);
        for (Row &r : rows_)
            if (const Player::Set *l = player_.foundList(r.key))
                r.list = l->id;
        if (!rows_.empty() && player_.found().done && player_.found().text == typed_ && !later_ && lacks() && !addable().empty())
            rows_.push_back({rowOf(place_, QString("+"), 0), {}, int(rows_.size()), "+"});
        break;
    case Place::Into:
        layInto();
        break;
    case Place::Who: // while one writes on, those found last stay
        if (const QString &of = player_.people().text; !waits() && !typed_.isEmpty() && !of.isEmpty() && (of.startsWith(typed_) || typed_.startsWith(of)))
            for (const Player::Person &p : player_.people().all)
                rows_.push_back({rowOf(place_, p.key, 0), p.key, int(rows_.size())});
        break;
    case Place::Inside:
        if (const Player::List *l = player_.list(list_))
            songs(l->keys);
        else
            return go(Place::Mine);
        break;
    case Place::Mine: {
        if (!player_.likes().isEmpty())
            rows_.push_back({rowOf(place_, QString(), 0), {}, -1});
        for (size_t i = 0; i < lists.size(); ++i)
            rows_.push_back({rowOf(place_, lists[i].id, 0), {}, int(i)});
        if (!rows_.empty() && canConnect()) // else it is offered in the middle
            rows_.push_back({rowOf(place_, QString(" "), 0), {}, signsIn});
        break;
    }
    case Place::Next:
        for (const Player::Entry &e : player_.queue())
            rows_.push_back({rowOf(place_, e.id), e.key, int(rows_.size())});
        break;
    case Place::Words:
        wheeled_ = -99;
        for (size_t i = 0; player_.words().key == turn_.key && i < player_.words().lines.size(); ++i)
            rows_.push_back({rowOf(place_, i), player_.words().key, int(i)});
        break;
    case Place::Settings:
        for (int n : settings())
            rows_.push_back({rowOf(place_, size_t(n)), {}, n});
        break;
    case Place::Sound:
        for (int i = 0; i < player_.sounds().size(); ++i)
            rows_.push_back({rowOf(place_, size_t(i)), {}, i});
        break;
    case Place::Self:
        for (int n : selfLines())
            rows_.push_back({rowOf(place_, size_t(n)), {}, n});
        break;
    case Place::Keys:
        for (int i = 0; i < int(keyLines().size()); ++i)
            rows_.push_back({rowOf(place_, size_t(i)), {}, i});
        break;
    }
    if (const auto r = std::find_if(rows_.begin(), rows_.end(), [&](const Row &q) { return q.id == hand; }); hand && r != rows_.end()) {
        const double by = double(r - rows_.begin()) - double(at);
        aim_ += by;
        scroll_ += by;
    }
    if (due_ >= 0 && !rows_.empty()) // they have come
        aim_ = scroll_ = std::min(std::exchange(due_, -1), double(rows_.size()) - 1);
    if (place_ == Place::Next && std::exchange(rejoins_, false))
        aim_ = scroll_ = std::max(0, player_.at());
    aim_ = std::clamp(aim_, 0., std::max(0., double(rows_.size()) - 1));
    headRows();
    if (eased_ = 0; stays)
        hold();
}

Scene::Step Scene::stands() const
{
    const Player::List *l = place_ == Place::Inside ? player_.list(list_) : nullptr;
    return {place_, list_, l ? l->title : QString(), looked_, first_, from_, way_};
}

void Scene::go(Place to, bool keep, const QString &list)
{
    if (to == place_ && to != Place::Inside)
        return;
    done(true);
    layDown();
    if (to != Place::Home)
        bottle_.stow(); // the paper belongs to the song's page
    kept_[memory()] = due_ >= 0 ? due_ : aim_;
    due_ = -1;
    const bool aside = to == Place::Search || to == Place::Who || to == Place::Keys;
    if (place_ == Place::Inside && aside && !returns_)
        aside_.push_back({stands(), came_});
    Aside back{};
    if (to == Place::Inside && keep && list.isEmpty() && !aside_.empty()) {
        back = std::move(aside_.back());
        aside_.pop_back();
        list_ = back.list.list;
        if (!player_.list(list_))
            player_.openList(list_, back.list.title);
    } else if (!list.isEmpty())
        list_ = list;
    if (to != Place::Inside && !aside)
        aside_.clear();
    if (const Place last = types() ? before_ : place_; to == Place::Keys && last != to) // back from a search it is still known
        from_ = last;
    // From one source's page to the next one's: all lead back to where the first was opened.
    const auto page = [](Place p) { return p == Place::Who || p == Place::Source || p == Place::Folder || p == Place::Server || p == Place::Another; };
    if (const Place last = types() ? before_ : place_; (to == Place::Who || to == Place::Source) && !page(last))
        via_ = last;
    if (asks() && !player_.offer().busy && to != place_) // to leave it is a no
        player_.takeLists(false);
    if (asksOther() && !player_.others().busy && to != place_)
        player_.addOtherYes(false);
    leaves_ = false;
    const bool writes = to == Place::Search || to == Place::Who || to == Place::Folder || to == Place::Server || to == Place::Another || to == Place::Into;
    if (writes && !types())
        before_ = page(to) && page(place_) ? via_ : place_;
    came_ = std::move(back.came);
    if (to != Place::Inside)
        looked_.clear();
    else if (!back.list.list.isEmpty()) {
        looked_ = back.list.looked;
        first_ = back.list.first;
    }
    if (!writes || types()) {
        typed_.clear();
        drop();
    }
    searched_.clear();
    pastes(0);
    entering_ = 0;
    names_ = chosen_ = asking_ = false;
    raised_ = turn_.key.isEmpty() && to != Place::Home && to != Place::Sources;
    if (place_ == Place::Server && !connecting()) // nothing of it stays here
        entered_ = {};
    way_ = 0;
    if (std::exchange(drifting_, false) || place_ == Place::Mine || to == Place::Mine)
        head_ = {}; // the same title has a different width in the strip
    place_ = to;
    opened_ = moved_ = time_;
    aim_ = 1e9;
    if (to == Place::Words)
        player_.askForWords();
    openRows();
    if (place_ != to) // the list is gone
        return;
    aim_ = to == Place::Next ? std::max(0, player_.at()) : to == Place::Sound ? std::max(0, int(player_.sounds().indexOf(player_.now().sound))) : writes || !keep ? 0 : kept_.value(memory());
    if (to == Place::Inside && rows_.empty())
        due_ = aim_;
    aim_ = std::clamp(aim_, 0., std::max(0., double(rows_.size()) - 1));
    if (to == Place::Words)
        aim_ = lineNow();
    scroll_ = aim_;
}

// The line that is sung, and on the way to the next one shortly before it.
double Scene::lineNow() const
{
    const auto &lines = player_.words().lines;
    if (lines.empty() || lines[0].at < 0)
        return aim_;
    const double now = player_.position();
    size_t i = 0;
    while (i + 1 < lines.size() && lines[i + 1].at <= now)
        ++i;
    if (i + 1 == lines.size())
        return double(i);
    if (still)
        return double(i);
    const double glide = std::clamp(.6 * (lines[i + 1].at - lines[i].at), .2, .8);
    return double(i) + ease(float((now + glide - lines[i + 1].at) / glide));
}

void Scene::artist()
{
    const Player::Song song = player_.song(turn_.key);
    if (song.by.isEmpty() || (place_ == Place::Inside && list_ == song.by))
        return;
    const QString text = place_ == Place::Search ? typed_ : QString();
    if (types() && text.isEmpty()) // nothing was looked for: it is as if one were still there
        go(before_);
    const Place first = before_;
    std::vector<Step> came = came_;
    came.push_back(stands());
    player_.openList(song.by, song.artist);
    go(Place::Inside, false, song.by);
    if (text.isEmpty()) {
        came_ = std::move(came);
        looked_.clear();
    } else {
        looked_ = text;
        first_ = first;
    }
}

void Scene::out()
{
    const QScopedValueRollback way(returns_, true);
    if (!came_.empty()) {
        std::vector<Step> came = came_;
        const Step to = came.back();
        came.pop_back();
        if (to.place != Place::Inside)
            go(to.place);
        else {
            player_.openList(to.list, to.title);
            go(Place::Inside, true, to.list);
            looked_ = to.looked;
            first_ = to.first;
            came_ = std::move(came);
        }
        from_ = to.from;
        way_ = to.way;
        return;
    }
    if (looked_.isEmpty())
        return go(Place::Mine);
    const QString text = looked_;
    go(Place::Search);
    before_ = first_;
    typed_ = text; // what was found is still there
    if (player_.found().text == text && player_.found().done)
        searched_ = text;
    openRows();
    aim_ = scroll_ = std::clamp(kept_.value(memory()), 0., std::max(0., double(rows_.size()) - 1));
}

Scene::Filled Scene::filled() const
{
    if (place_ == Place::Likes)
        return {"Likes", "likes"};
    const Player::List *l = place_ == Place::Inside ? player_.list(list_) : nullptr;
    const auto &found = player_.found().lists;
    return l ? Filled{l->title, l->id} : place_ == Place::Search && found.size() == 1 ? Filled{found[0].title, found[0].id} : Filled{};
}

void Scene::rejoin()
{
    if (!player_.left())
        return;
    rejoins_ = place_ == Place::Next;
    fromRow_ = 0;
    player_.back();
}

void Scene::say(const QString &text)
{
    said_ = text.simplified();
    saidAt_ = time_;
    offers_ = Act::None;
    emit spoken(said_);
    ++sayings_;
    wake();
}

// ---- the song that plays, and the river's turn to it ----

void Scene::songChanged()
{
    wake();
    const QString key = player_.playing();
    if (key == turn_.key)
        return;
    if (std::exchange(seeking_, false))
        crest_.let(false);
    const bool first = turn_.key.isEmpty();
    ++songs_;
    drift_.reset();
    turn_ = {key, time_};
    turn_.flown = false;
    landing_ = time_;
    const bool asked = time_ - fromAt_ < 6;
    fromAt_ = -99;
    if (place_ == Place::Home || (place_ == Place::Words && key.isEmpty()))
        openRows();
    if (key.isEmpty())
        return;
    // Its cover swims to its place from the row it lay in, or comes up the river.
    const int side = asked ? fromSide_ : 1;
    Things::From from{l_.art.x - side * l_.art.w * 1.05f + l_.art.w * .22f, l_.art.y + l_.art.h * .62f, l_.art.w * .55f, .95f, 0};
    if (first) { // nothing comes out of it before it lies there
        source_ = l_.art;
        vx_ = vy_ = vs_ = 0;
        dry_ = 9;
        from = {source_.x, source_.y + source_.h / 2, source_.w, .9f, 0};
    }
    if (const auto t = things_.all().find(asked ? fromRow_ : 0); t != things_.all().end())
        from = {t->second.X, t->second.Y, t->second.S, .05f, 1};
    things_.start(coverId + songs_ % 90, from);
    if (asked && fromRow_ >= peekId && fromRow_ < peekNameId) // it was this one that lay there, and no copy of it
        things_.start(fromRow_, {from.left, from.middle, from.height, 1, 0});
    peeks_.leave();
    shaped_ = Unknown;
    if (place_ == Place::Words) {
        player_.askForWords();
        openRows();
    }
    if (place_ == Place::Next) {
        hold();
        if (asked) // else it stays where it is looked at
            aim_ = std::max(0, player_.at());
    }
}

void Scene::turnRiver()
{
    if (turn_.key.isEmpty())
        return;
    if (!turn_.flown) {
        const auto t = things_.all().find(coverId + songs_ % 90);
        const bool close = t != things_.all().end() && std::hypot(t->second.X - source_.x, t->second.Y - source_.y - source_.h / 2) < source_.w * .22f && t->second.S > source_.w * .6f;
        if (close || time_ - turn_.since > 1.6) {
            turn_.flown = true;
            world_.pour();
            world_.drip(source_.x + source_.w / 2, source_.y + source_.h / 2, .5f);
        }
    }
    if (turn_.turned && !turn_.late)
        return;
    const QString path = player_.cover(turn_.key);
    if (!path.isEmpty())
        things_.pictures.find(path, true);
    if (const auto c = things_.pictures.cover(path); c && (!turn_.brought || turn_.late)) {
        world_.bring(c);
        printLine(*c);
        turn_.brought = true;
        turn_.late = turn_.turned = false;
    } else if (!turn_.brought && (things_.pictures.failed(path) || time_ - turn_.since > 2.5)) {
        const auto stands = std::make_shared<world::Cover>(plain(uint32_t(qHash(turn_.key, 0))));
        world_.bring(stands);
        printLine(*stands);
        turn_.brought = true;
        turn_.late = true; // it may still come
    }
    if (turn_.brought && turn_.flown && !turn_.turned) {
        world_.turn();
        turn_.turned = true;
        dry_ = std::min(dry_, .9);
    }
}

void Scene::printLine(const world::Cover &c)
{
    crest_.take(Print(c));
    shaped_ = Unknown;
}

// The line is folded by the cover, and as thick as the song is loud once that is known.
void Scene::shapeLine()
{
    if (turn_.key.isEmpty() || shaped_ == BySound)
        return;
    if (!turn_.asked && time_ - turn_.since > .4) { // not of every one that is skipped
        turn_.asked = true;
        player_.askForWave(turn_.key);
    }
    if (shaped_ == Unknown && !turn_.brought && time_ - turn_.since > .3) { // nothing of the last song stands there for long
        crest_.hear({});
        strand_.heard.turn(turn_.key.toStdString());
        shaped_ = Hushed;
    }
    const Player::Wave &w = player_.wave();
    const bool answered = w.key == turn_.key;
    if (answered && !w.levels.empty()) {
        crest_.hear(w.levels);
        shaped_ = BySound;
    }
}

// ---- the hand and the keys ----

void Scene::point(float x, float y)
{
    if (!inside_) {
        lx_ = x;
        ly_ = y;
    }
    if (!inside_ || std::hypot(x - px_, y - py_) > .5f) {
        moved_ = time_;
        byKeys_ = false;
    }
    wake();
    way_ = 0;
    inside_ = true;
    px_ = x;
    py_ = y;
    chosen_ = false;
    if (std::hypot(px_ - ax_, py_ - ay_) > 8 * l_.s) // it stirs the river, wherever it ends
        away_ = false;
    if (held_ == Act::Volume)
        volume(int(std::lround((px_ - l_.rail.x) / l_.rail.w * float(most_))));
    if (seeking_)
        pulled();
    if (carry_.on && carry_.by == Carry::Hand && std::abs(py_ - carry_.y0) > 8 * l_.s)
        carry_.pulled = true;
}

void Scene::reach()
{
    over_ = 0;
    onLine_ = false;
    if (inside_) {
        const int64_t current = place_ == Place::Mine ? currentAtHand() : 0;
        float best = 1e12f;
        for (const Spot &s : spots_) {
            if (s.act == Act::None) // that is only read: water to the hand
                continue;
            const auto t = things_.all().find(s.id);
            const bool seen = (drifting_ && s.act == Act::Row) || (t != things_.all().end() && t->second.V > .3f);
            const bool there = place_ == Place::Mine && s.act == Act::Row ? current == s.id : holds(s.box, px_, py_);
            if (const float much = s.box.w * s.box.h; seen && there && much < best) {
                best = much;
                over_ = s.id;
            }
        }
        for (const Spot &q : spots_) // it isn't among the things
            if (q.id == bottleId && holds(q.box, px_, py_) && !holds({source_.x, source_.y, source_.w, source_.h}, px_, py_))
                over_ = bottleId;
        onLine_ = !over_ && !turn_.key.isEmpty() && player_.now().length > 0 && lineDeep_ < .3f && holds({line_.x - 6, line_.y - 4 * l_.s, line_.w + 12, line_.h + 8 * l_.s}, px_, py_);
    }
}

double Scene::pulled() { return crest_.drag({px_, py_}, {line_.x, line_.y, line_.w, line_.h}, player_.now().length, l_.s); }

void Scene::leave()
{
    inside_ = false;
    lx_ = -1;
}

void Scene::press()
{
    wake();
    reach();
    down_ = true;
    moved_ = time_;
    world_.drip(px_, py_, onLine_ ? .18f : .55f); // there it raises a wave
    const auto s = std::find_if(spots_.begin(), spots_.end(), [&](const Spot &q) { return q.id == over_; });
    // The second press of a double click was for what lay there before: it takes nothing that a page offers, which
    // can't always be undone, no source, and not the way back from what the first one opened.
    const bool twice = time_ - pressed_ < .6 && std::hypot(px_ - hx_, py_ - hy_) < 12 * l_.s;
    if (over_) { // else there was nothing to press
        pressed_ = time_;
        hx_ = px_;
        hy_ = py_;
    }
    if (twice && hitCurrent_ && opened_ > time_ - .6)
        return; // the new page may have even its play-all sign here
    if (twice && ((over_ >= whoId && over_ < whoId + 8) || (over_ == outId && hit_ != outId) || (isRow(over_) && (place_ == Place::Sources || opened_ > time_ - .6))))
        return;
    if (over_ >= whoId && over_ < whoId + 8 && time_ - turned_ < .6) // it was another thing when the hand set out
        return;
    hitCurrent_ = place_ == Place::Mine && isRow(over_);
    hit_ = over_;
    if (over_ && s != spots_.end()) {
        held_ = s->act;
        const Spot copy = *s;
        act(copy);
    } else if (onLine_) {
        seeking_ = true;
        pulled();
    } else if (inSong()) {
        away_ = true;
        ax_ = px_;
        ay_ = py_;
    }
}

void Scene::release()
{
    down_ = false;
    held_ = Act::None;
    letCarried();
    if (std::exchange(away_, false) && inSong())
        go(Place::Home);
    if (seeking_) {
        player_.seek(pulled() * player_.now().length);
        crest_.let(true);
    }
    seeking_ = false;
}

void Scene::button(bool down)
{
    if (down_ && !down)
        release();
}

void Scene::wheel(double notches)
{
    wake();
    const double before = std::exchange(short_, 0) * (time_ - wheeled_ < 1 ? 1 : 0);
    moved_ = time_;
    if (!drifting_ || !inside_ || byRows(px_, py_))
        wheeled_ = time_;
    if (starting()) // there is nothing to move along, and nothing is to be heard
        return;
    if (!streams() && (atHome() || (inside_ && !byRows(px_, py_)))) {
        const int much = int(std::lround((before + notches) * 4));
        short_ = before + notches - much / 4.;
        volume(player_.now().volume - much);
        return;
    }
    spin_ = spin_ * std::exp(-(time_ - spun_) / .30) + std::abs(notches); // one turned fast carries further
    spun_ = time_;
    const double far = std::min(60., 1 + std::pow(std::max(0., spin_ - 2.2) / 2.4, 2.4));
    const Chart keys = place_ == Place::Keys ? chartOf(l_, int(rows_.size())) : Chart{};
    if (place_ == Place::Keys && keys.over <= 0) // all are there
        return;
    const double lines = keys.over > 0 ? keys.apart * double(rows_.size() - 1) / keys.over : 1; // so many in hand pass by while one goes by
    aim_ += notches * far * lines; // a click is one row; what tells of less than one adds up, and settles in advance()
    aim_ = std::abs(notches) < 1 ? aim_ + before : std::round(aim_);
    aim_ = std::clamp(aim_, 0., std::max(0., double(rows_.size()) - 1));
}

QStringList Scene::pointed() const
{
    const bool songs = place_ == Place::Next || place_ == Place::Search || place_ == Place::Inside || place_ == Place::Likes;
    qsizetype at = -1;
    if (!byKeys_ && inside_ && over_) {
        const auto s = std::find_if(spots_.begin(), spots_.end(), [&](const Spot &q) { return q.id == over_; });
        if (s != spots_.end() && s->act == Act::Forth) {
            const int next = player_.at() + 1;
            return next > 0 && size_t(next) < player_.queue().size() ? QStringList{player_.queue()[size_t(next)].key} : QStringList();
        }
        if (s != spots_.end() && s->act == Act::Row)
            at = std::find_if(rows_.begin(), rows_.end(), [&](const Row &q) { return q.id == over_ / 8 * 8; }) - rows_.begin();
    } else if (offered_ < 0 && !asksMore())
        at = qsizetype(aim_ + .5);
    QStringList keys;
    const auto song = [&](qsizetype i) { return i >= 0 && size_t(i) < rows_.size() && rows_[size_t(i)].list.isEmpty() ? rows_[size_t(i)].key : QString(); };
    if (!songs || changing_ || carry_.on || song(at).isEmpty()) // while a list is changed a press plays nothing
        return keys;
    for (const int d : {0, 1, 2, -1})
        if (const QString k = song(at + d); !k.isEmpty())
            keys << k;
    return keys;
}

void Scene::by(int rows)
{
    byKeys_ = true;
    wheeled_ = time_;
    short_ = 0;
    enteredAt_ = -9;
    if (starting() && !rows_.empty() && !std::exchange(chosen_, true)) { // the first one, or the last
        const double end = double(rows_.size()) - 1;
        aim_ = rows == -1 ? end : std::clamp(rows - 1., 0., end); // the key Home: the first one
        inside_ = false;
        return;
    }
    if (place_ == Place::Home && rows_.empty()) {
        volume(player_.now().volume - rows * 4);
        return;
    }
    offered_ = std::clamp(offered_ + rows, -1, int(offers().size()) - 1);
    aim_ = std::clamp(std::round(aim_) + rows, 0., std::max(0., double(rows_.size()) - 1));
    inside_ = false; // the row in hand is the one of the keys now
}

// Up to what is safe for ears; there it stops, and says how it goes further.
void Scene::volume(int to)
{
    const Player::Now &now = player_.now();
    if (to > 100 && !now.louder && now.volume == 100)
        warned_ = time_;
    if (to = std::clamp(to, 0, now.louder ? 127 : 100); to != now.volume)
        player_.setVolume(to);
}

void Scene::seekBy(double seconds)
{
    if (!turn_.key.isEmpty() && player_.now().length > 0)
        player_.seek(std::clamp(player_.position() + seconds, 0., player_.now().length));
}

void Scene::back()
{
    if (place_ == Place::Into)
        return leaveInto();
    if (carry_.on)
        return putBack();
    if (changing_)
        return done(false);
    if (place_ == Place::Who && names_) { // to the page itself
        leaveNames();
        return openRows();
    }
    if (place_ == Place::Search && asking_ && !player_.found().keys.isEmpty()) {
        asking_ = false;
        return openRows();
    }
    if (place_ == Place::Sources && rest_)
        return go(Place::Home);
    place_ == Place::Inside ? out() : go(place_ == Place::Who ? via_ : types() ? before_ : place_ == Place::Source ? via_ : place_ == Place::Sound || place_ == Place::Sources || place_ == Place::Self ? Place::Settings : place_ == Place::Likes ? Place::Mine : place_ == Place::Keys ? from_ : Place::Home);
}

void Scene::step(int way)
{
    fromRow_ = 0;
    if (const auto s = std::find_if(spots_.begin(), spots_.end(), [](const Spot &q) { return q.act == Act::Peek; }); way > 0 && s != spots_.end())
        fromRow_ = s->id;
    fromSide_ = way;
    fromAt_ = time_;
    if (way < 0 && player_.position() > 3)
        world_.pour();
    way < 0 ? player_.previous() : player_.next();
}

bool Scene::key(int k, const QString &text, bool again)
{
    if (again && (k == Qt::Key_Return || k == Qt::Key_Enter) && !(noteTakes() && afloat().writable())) { // held, it answers and opens nothing more, however late the first repeat comes
        enteredAt_ = time_;
        return true;
    }
    wake();
    moved_ = time_;
    if (bottle_.key(k, text))
        return true;
    // Tab alone still visits the pages directly. Enter on the song first puts
    // the three names in hand, where Tab moves between them and Enter follows.
    if (place_ == Place::Home && !warns() && !turn_.key.isEmpty()) {
        const auto first = std::find_if(spots_.begin(), spots_.end(), [](const Spot &q) { return q.id == wayId; });
        if (first != spots_.end()) {
            if (way_ && (k == Qt::Key_Tab || k == Qt::Key_Backtab)) {
                way_ = wayId + (way_ - wayId + (k == Qt::Key_Tab ? 1 : 2)) % 3;
                return true;
            }
            if (k == Qt::Key_Return || k == Qt::Key_Enter) {
                if (const Spot *q = inHand(); way_ && q)
                    act(*q);
                else
                    way_ = wayId;
                return true;
            }
        }
        way_ = 0;
    }
    if (place_ == Place::Inside && k == Qt::Key_Delete)
        return takeOut(int(aim_ + .5)), true;
    if (k == Qt::Key_F2)
        return change(), true;
    const bool holds = k == Qt::Key_Shift || k == Qt::Key_Control || k == Qt::Key_Alt || k == Qt::Key_AltGr || k == Qt::Key_Meta; // Shift is let go and pressed again between two steps
    if (carry_.on && carry_.by == Carry::Keys && k != Qt::Key_Escape && !holds) { // whatever comes next, it lies there
        layDown();
        if (k == Qt::Key_Return || k == Qt::Key_Enter) // that was meant
            return true;
    }
    const bool search = types();
    switch (k) {
    case Qt::Key_Escape:
        if (place_ == Place::Server && (entering_ || !(typed_ + composing_).isEmpty())) // whoever writes on writes to this page, not into a search
            act({0, Act::CallOff});
        else
            back();
        return true;
    case Qt::Key_Left:
    case Qt::Key_Right:
        step(k == Qt::Key_Left ? -1 : 1);
        return true;
    case Qt::Key_Up:
        by(-1);
        return true;
    case Qt::Key_Down:
        by(1);
        return true;
    case Qt::Key_PageUp:
        by(-8);
        return true;
    case Qt::Key_PageDown:
        by(8);
        return true;
    case Qt::Key_Home:
    case Qt::Key_End:
        if (place_ != Place::Home || !rows_.empty())
            by(k == Qt::Key_Home ? -int(rows_.size()) : int(rows_.size()));
        else
            seekBy(k == Qt::Key_Home ? -1e9 : 1e9);
        return true;
    case Qt::Key_Tab:
    case Qt::Key_Backtab: {
        if ((place_ == Place::Folder || place_ == Place::Another) && !(typed_ + composing_).isEmpty()) // elsewhere it completes a path; the rest of one is nothing to search for
            return true;
        if (place_ == Place::Server && (entering_ || !(typed_ + composing_).isEmpty())) { // from one to the next, as in other forms
            if (k == Qt::Key_Tab && entering_ < 3)
                goOn();
            else if (k == Qt::Key_Backtab && entering_ > 1)
                enters(entering_ - 1);
            return true;
        }
        static constexpr Place round[] = {Place::Home, Place::Mine, Place::Next, Place::Words, Place::Settings};
        Place now = search && !changing_ ? before_ : place_;
        if (now == Place::Who || now == Place::Source)
            now = via_;
        if (now == Place::Inside || now == Place::Likes)
            now = Place::Mine;
        if (now == Place::Sound || now == Place::Keys || now == Place::Sources || now == Place::Self)
            now = Place::Settings;
        const auto i = std::find(std::begin(round), std::end(round), now) - std::begin(round);
        go(round[(i + (k == Qt::Key_Tab ? 1 : 4)) % 5]);
        return true;
    }
    case Qt::Key_Return:
    case Qt::Key_Enter:
        if (place_ == Place::Home && warns())
            act({offerId + 2, Act::Louder});
        else if (const auto all = offers(); std::exchange(enteredAt_, time_) > time_ - .6 && asksMore()) // one that is held is no yes
            return true;
        else if (offered_ >= 0 && size_t(offered_) < all.size())
            act({whoId + offered_, all[size_t(offered_)].act, all[size_t(offered_)].n});
        else if (asks() || leaves_ || asksOther() || asksMore()) // yes isn't said by the way
            offered_ = offers().empty() ? -1 : 0;
        else if (place_ == Place::Folder)
            act({0, Act::Take});
        else if (carry_.on)
            layDown();
        else if (changing_) {
            if (player_.isOpen()) // else what is written stays till it is back
                done(true);
        } else if (place_ == Place::Server || place_ == Place::Another)
            act({0, Act::GoOn});
        else if (place_ == Place::Who) {
            if (pasting_) {
                act({0, Act::Pasted});
                return true;
            }
            if (waits() || typed_.trimmed().isEmpty())
                return true;
            if (searched_ != typed_ || (player_.people().text == typed_ && rows_.empty())) // no need to wait till the hand rests
                player_.searchPeople(searched_ = typed_);
            else if (player_.people().text == typed_ && !rows_.empty())
                choose(int(aim_ + .5));
        } else if (starting()) {
            if (const size_t i = size_t(aim_ + .5); chosen_ && i < rows_.size())
                act({rows_[i].id, Act::Row, int(i)});
        } else if ((canConnect() || lacks()) && rows_.empty() && place_ == Place::Mine)
            canConnect() ? go(Place::Who) : openAll();
        else if (const Player::Found &f = player_.found(); search && !f.profile.isEmpty() && f.text == typed_) {
            reading_ = f.profile;
            readingFor_ = typed_;
            player_.readProfile(typed_.contains("://") ? typed_ : "https://" + typed_);
        } else if (const size_t i = size_t(aim_ + .5); i < rows_.size())
            act({rows_[i].id, Act::Row, int(i)});
        else if (place_ == Place::Search && searched_ != typed_ && !typed_.trimmed().isEmpty())
            player_.search(searched_ = typed_);
        return true;
    case Qt::Key_Backspace:
        if (!search) {
            if (place_ == Place::Home)
                return false;
            back();
            return true;
        }
        if (place_ == Place::Server && entering_ > 1 && typed_.isEmpty()) {
            enters(entering_ - 1);
            return true;
        }
        typed_.chop(!typed_.isEmpty() && typed_.back().isLowSurrogate() ? 2 : 1);
        typed_.isEmpty() && place_ == Place::Search ? go(before_) : look();
        return true;
    default:
        break;
    }
    if (text == " " && !search) {
        player_.toggle();
        return true;
    }
    if (text.isEmpty() || !text[0].isPrint())
        return false;
    if (text == "/" && !search) {
        go(Place::Mine);
        return true;
    }
    if (text == "?" && !search) {
        place_ == Place::Keys ? back() : go(Place::Keys);
        return true;
    }
    if ((text == "+" || text == "=" || text == "-") && !search) {
        volume(player_.now().volume + (text == "-" ? -4 : 4));
        return true;
    }
    write(text);
    return true;
}

bool Scene::shortcut(int k, int held)
{
    held &= ~int(Qt::KeypadModifier);
    if (held == Qt::ControlModifier && (k == Qt::Key_Return || k == Qt::Key_Enter) && noteTakes()) {
        bottle_.send();
        wake();
        return true;
    }
    if (noteTakes() && (held == Qt::ShiftModifier || (held == Qt::ControlModifier && (k == Qt::Key_A || k == Qt::Key_S || k == Qt::Key_R))))
        return false;
    if (!noteTakes() && held == Qt::ShiftModifier && (k == Qt::Key_Up || k == Qt::Key_Down) && (place_ == Place::Inside || place_ == Place::Likes)) {
        wake();
        moved_ = time_;
        const int at = int(aim_ + .5), to = std::clamp(at + (k == Qt::Key_Up ? -1 : 1), 0, std::max(0, int(rows_.size()) - 1));
        if (!carry_.on)
            pickUp(at, Carry::Keys);
        if (!carry_.on || to == at)
            return true;
        by(to - at);
        carry_.last = time_;
        return true;
    }
    const auto turn = [&](Place to) { go(place_ == to ? Place::Home : to); };
    const bool side = k == Qt::Key_Left || k == Qt::Key_Right;
    if (held == Qt::ShiftModifier && side)
        seekBy(k == Qt::Key_Left ? -5 : 5);
    else if (held == Qt::ControlModifier && side)
        step(k == Qt::Key_Left ? -1 : 1);
    else if (held == Qt::ControlModifier && k == Qt::Key_S)
        act({0, Act::Shuffle});
    else if (held == Qt::ControlModifier && k == Qt::Key_R)
        act({0, Act::Repeat});
    else if (held == Qt::ControlModifier && k == Qt::Key_A) {
        player_.setAutoplay(!player_.now().autoplay);
        say(player_.now().autoplay ? "Ends with the queue" : "Goes on with more like it");
    } else if (held == Qt::ControlModifier && k == Qt::Key_F) {
        if (place_ != Place::Search)
            go(Place::Mine);
    } else if (held == Qt::ControlModifier && k == Qt::Key_O)
        act({0, Act::File});
    else if (held == Qt::ControlModifier && k == Qt::Key_Comma)
        openSettings();
    else if (!noteTakes() && held == Qt::ControlModifier && k == Qt::Key_L)
        giveThis();
    else if (!noteTakes() && held == int(Qt::ControlModifier | Qt::ShiftModifier) && k == Qt::Key_L)
        giveAll();
    else if (!noteTakes() && held == Qt::ControlModifier && k == Qt::Key_N)
        give({});
    else if (!noteTakes() && held == Qt::ControlModifier && k == Qt::Key_Z) {
        if (const QString was = changing_ ? called_ : QString(); (changing_ || place_ == Place::Into) && typed_ != was) { // what is written first
            typed_ = was;
            drop();
            look();
        } else
            act({0, Act::Undo});
    }
    else if (held == Qt::AltModifier && k == Qt::Key_L)
        turn(Place::Words);
    else if (held == Qt::AltModifier && k == Qt::Key_Left)
        rejoin();
    else if (held == Qt::AltModifier && k == Qt::Key_Down)
        go(Place::Next);
    else if (held == Qt::AltModifier && k == Qt::Key_Up)
        go(Place::Home);
    else
        return false;
    wake();
    moved_ = time_;
    return true;
}

const std::vector<Scene::KeyLine> &Scene::keyLines()
{
    static const std::vector<KeyLine> all{
        {"Space", "Play or pause"},
        {"←  →", "The song before, the next song"},
        {"Shift ←  →", "Five seconds back or on"},
        {"Home  End", "Start or end of the song"},
        {"+  −", "Louder, quieter"},
        {"any letter", "Look for a song"},
        {"hold the button", "Stir the water"},
        {"/", "Playlists"},
        {"↑  ↓", "Along a list, or volume"},
        {"Enter", "Play or open what is in hand"},
        {"Tab  Esc", "To the next place, back"},
        {"Ctrl L", "Put a song into a playlist"},
        {"Ctrl Shift L", "Put a whole list into one"},
        {"F2  Ctrl N", "Change a playlist, make one"},
        {"Shift ↑  ↓  Del", "Move, take out a song"},
        {"Ctrl Z", "Take back a change to one"},
        {"Alt L", "Lyrics"},
        {"Alt ↓", "Up next"},
        {"Alt ↑  Alt ←", "The song, the list you left"},
        {"Ctrl S  Ctrl R", "Shuffle, repeat"},
        {"Ctrl A", "Keep playing similar songs"},
        {"Ctrl O", "Lyrics from an .lrc file"},
        {"F11  Ctrl ,", "The whole screen, settings"},
        {"?  Ctrl Q", "These keys, quit Afloat"},
    };
    return all;
}

void Scene::write(const QString &text)
{
    if (bottle_.write(text))
        return;
    QString s = (text.size() > 1 ? text.trimmed() : text).section(QRegularExpression("[\r\n]"), 0, 0, QString::SectionSkipEmpty).left(pasting_ ? 8000 : place_ == Place::Folder || place_ == Place::Another ? 4000 : 300);
    s.removeIf([](QChar c) { return c.category() == QChar::Other_Control; });
    if (s.isEmpty())
        return;
    if ((place_ == Place::Server && connecting()) || asks() || asksOther()) // nobody waits for it
        return;
    leaves_ = false;
    if (!types() && unheardOf())
        return;
    if (!types())
        go(Place::Search);
    moved_ = time_;
    typed_ += s;
    look();
}

// What an input method says: what it has settled, and what it still composes.
void Scene::input(const QString &settled, const QString &composed)
{
    const auto s = method_.says(settled, composed, time_);
    if (!s)
        return;
    if (s->trimmed().isEmpty() && !s->isEmpty() && !types() && !noteTakes()) // a wide space is one too
        key(Qt::Key_Space, " ");
    else
        write(*s);
    composing(composed);
    method_.composes(composed);
}

// Its page is left: nothing of what is composed belongs to the next one.
void Scene::drop()
{
    composing_.clear();
    method_.turn();
}

void Scene::composing(const QString &text)
{
    if (bottle_.composing(text))
        return;
    if (text.isEmpty() && composing_.isEmpty())
        return;
    if ((place_ == Place::Server && connecting()) || asks() || asksOther())
        return;
    if (!types() && unheardOf())
        return;
    if (!types())
        go(Place::Search);
    wake();
    composing_ = text;
    if (composing_.isEmpty() && typed_.isEmpty() && place_ == Place::Search)
        go(before_);
}

void Scene::look()
{
    typedAt_ = time_;
    offered_ = -1;
    asking_ = false;
    if (place_ == Place::Into) { // here only: a name is nobody's business
        openRows();
        aim_ = scroll_ = 0;
    }
    if (!looks())
        return;
    if (place_ == Place::Who)
        openRows();
    else
        player_.find(typed_);
    aim_ = scroll_ = 0;
}

// What is typed or pasted next is a value of a sign-in: which one, or none any more.
void Scene::pastes(int which)
{
    if (which || pasting_) {
        typed_.clear();
        drop();
    }
    pasting_ = which;
    pasted_.clear();
    offered_ = -1;
    if (which)
        openRows();
}

void Scene::accountChanged()
{
    const Player::Account now = player_.account();
    if (now.step != was_.step)
        offered_ = -1, turned_ = time_;
    if (!now.step.isEmpty() && was_.step.isEmpty() && place_ == Place::Who)
        swell_ = Swell::Ebb, swelled_ = time_;
    if (now.ended && (!was_.ended || !toldAccount_))
        place_ == Place::Who ? void() : say("Your sign-in at SoundCloud has ended"); // there it stands
    else if (toldAccount_ && !now.name.isEmpty() && !now.ended && (was_.ended || now.name != was_.name)) {
        say("Signed in as " + now.name);
        reading_ = now.name;
        readingFor_ = typed_;
    } else if (place_ != Place::Who && now.step.isEmpty() && !was_.step.isEmpty() && !now.note.isEmpty())
        say(now.note); // where one connects it stands
    else if (now.name.isEmpty() && !was_.name.isEmpty())
        reading_.clear();
    was_ = now;
    toldAccount_ = true;
    wake();
}

// Playlists of a file: the question stands in "Your music", and once it is answered with yes they are to be seen.
void Scene::offerChanged()
{
    const Player::Offer &o = player_.offer();
    turned_ = time_;
    offered_ = -1;
    wake();
    if (!o.text.isEmpty()) {
        dropped_ = place_ != Place::Folder;
        go(Place::Folder);
        typed_.clear();
        drop();
    } else if (std::exchange(adds_, o.busy) && !o.busy && place_ == Place::Folder)
        go(Place::Mine);
}

// Somebody's name in a sentence, which has to end somewhere. One that is read from the right doesn't turn the sentence.
QString Scene::called(const QString &who)
{
    const QString s = who.simplified();
    const QString shown = s.size() > 32 ? s.left(s[29].isHighSurrogate() ? 29 : 30).trimmed() + "…" : s;
    const QList<uint> all = shown.toUcs4(); // some letters are two QChars
    return std::any_of(all.begin(), all.end(), [](uint c) { return QChar::direction(c) == QChar::DirR || QChar::direction(c) == QChar::DirAL; }) ? QChar(0x2068) + shown + QChar(0x2069) : shown;
}

std::vector<Scene::Offer> Scene::offers() const
{
    if (!player_.isOpen())
        return {};
    if (place_ == Place::Search)
        return moreOffers();
    const Player::Source *own = source(ofPage());
    if (place_ == Place::Another) {
        const Player::More &m = player_.others();
        if (m.busy)
            return {};
        if (!m.asks.isEmpty())
            return {{Act::CallOff, "Cancel"}, {Act::Yes, "Add it"}};
        if (!(typed_ + composing_).trimmed().isEmpty())
            return {{Act::GoOn, "Add it"}};
        return {{Act::Pick, "Choose a file"}};
    }
    if (own && !own->addOn.busy.isEmpty())
        return {};
    if (own && leaves_)
        return {{Act::CallOff, "Cancel"}, {Act::Yes, "Remove " + called(own->name)}};
    if (own && own->missing && own->addOn.from.isEmpty())
        return {};
    if (own && own->missing)
        return {{Act::Add, own->addOn.note.isEmpty() ? "Add " + called(own->name) : QString("Try again")}};
    if (own && (own->addOn.damaged || own->addOn.later)) {
        std::vector<Offer> all;
        if (own->addOn.damaged && own->addOn.can)
            all.push_back({Act::Add, "Add it again"});
        all.push_back({Act::Unadd, "Remove " + called(own->name)});
        return all;
    }
    if (place_ == Place::Folder) {
        if (player_.offer().busy)
            return {};
        if (asks())
            return {{Act::Yes, "Add them"}, {Act::CallOff, "Cancel"}};
        if (!(typed_ + composing_).trimmed().isEmpty())
            return {{Act::Take, "Take my music from there"}};
        std::vector<Offer> all{{Act::Folder, own && !own->folder.isEmpty() ? "Choose another folder" : "Choose a folder"}};
        if (own && own->chosen)
            all.push_back({Act::Usual, "Back to the usual folder"});
        all.push_back({Act::Lists, "Add playlists from a file"});
        return all;
    }
    if (place_ == Place::Server)
        return serverOffers();
    std::vector<Offer> turns;
    if (own && !own->fixed) // named, unless there is hardly any room
        turns = {{own->on ? Act::TurnOff : Act::TurnOn, (own->on ? "Turn off" : "Turn on") + (l_.rows.h < 330 * l_.s ? QString() : ' ' + called(own->name))}};
    if (place_ == Place::Source && own && own->on && !own->tool.name.isEmpty())
        turns.push_back(own->tool.kept ? Offer{Act::Leaves, "Leave " + own->tool.name + " to me"} : Offer{Act::Keeps, "Keep " + own->tool.name + " up to date"});
    if (own && own->addOn.here)
        turns.push_back({Act::Unadd, l_.rows.h < 330 * l_.s ? QString("Remove") : "Remove " + called(own->name)});
    if (place_ == Place::Source || (own && !own->on))
        return turns;
    if (place_ != Place::Who)
        return {};
    if (pasting_) {
        if (typed_.isEmpty())
            return {{Act::CallOff, "Cancel"}};
        return {{Act::Pasted, pasting_ == 1 ? "Go on" : "Sign in"}, {Act::CallOff, "Cancel"}};
    }
    if (!rows_.empty() || !(typed_ + composing_).trimmed().isEmpty() || waits())
        return {};
    if (names_)
        return {{Act::CallOff, "Cancel"}};
    const Player::Account &a = player_.account();
    const bool low = l_.rows.h < 330 * l_.s; // there is hardly any room
    const bool connected = !a.name.isEmpty() || !player_.now().profile.isEmpty(), likes = connected && !a.ended && !player_.likes().isEmpty() && (!low || !a.name.isEmpty()); // so low there is only room for what is found nowhere else
    std::vector<Offer> all;
    if (likes)
        all = {{Act::Liked, "Play my likes", 0, Look::First}, {Act::Go, "See your likes", int(Place::Likes), Look::Link}};
    if (a.step == "other")
        return {{Act::Yes, "Go on as " + called(a.other)}, {Act::CallOff, "Leave it as it was"}};
    if (!a.step.isEmpty())
        return {{Act::CallOff, "Cancel"}};
    if (!a.name.isEmpty() && !a.ended) {
        all.push_back({Act::SignOut, "Sign out"});
        all.insert(all.end(), turns.begin(), turns.end());
        return all;
    }
    const bool first = listensFirst();
    if (first)
        all.push_back({Act::Go, "Search for a song", int(Place::Search), Look::First});
    all.push_back({Act::SignIn, "Sign in", 0, first || likes ? Look::Second : Look::First, !first ? QString() : a.note.isEmpty() ? whatFor() : a.note});
    if (!a.note.isEmpty())
        all.push_back({Act::Paste, "Paste two values instead"});
    if (a.ended)
        all.push_back({Act::SignOut, "Sign out"});
    else {
        if (!low || a.note.isEmpty())
            all.push_back({Act::Profile, player_.now().profile.isEmpty() ? low ? "Public profile" : "Use my public profile" : low ? "Another profile" : "Use another profile"});
        if (!player_.now().profile.isEmpty())
            all.push_back({Act::Disconnect, "Disconnect"});
    }
    all.insert(all.end(), turns.begin(), turns.end());
    return all;
}

// What there is to know where one connects, while nothing is typed.
QString Scene::aboutAccount() const
{
    const Player::Account &a = player_.account();
    const QString mine = called(player_.now().profile);
    const Player::Source *own = source(ofPage());
    if (own && (own->missing || own->addOn.damaged || own->addOn.later || !own->addOn.busy.isEmpty() || !own->addOn.note.isEmpty()))
        return aboutSource();
    if (own && !own->on)
        return called(own->name) + " is turned off: nothing is asked there. Your likes, your lists and your sign-in stay. Its songs play from another source if one has them.";
    if (pasting_ == 1)
        return "Sign in at soundcloud.com in a private window of your browser. Press F12 there and find the page's cookies, under Storage or Application. Copy the value of oauth_token and paste it here.";
    if (pasting_ == 2)
        return "Now the value of oauth_refresh_token. Then close the private window without signing out.";
    if (names_)
        return "Type your name on SoundCloud, or the address of your page there. Your public likes and playlists come here then, without a password.";
    if (a.step == "opening")
        return "Your browser opens…";
    if (a.step == "waiting")
#ifdef Q_OS_WIN // the browser's sign-in can't be read before
        return "Sign in at SoundCloud in the window that has opened. When you are in, close that window: then Afloat goes on. Saved passwords aren't there; don't save yours in it.";
#else
        return "Sign in at SoundCloud in the window that has opened. It is only for this and closes by itself, up to half a minute after you are in. Saved passwords aren't there; don't save yours in it.";
#endif
    if (a.step == "checking")
        return "Looking who you are…";
    if (a.step == "other")
        return "You signed in as " + called(a.other) + ", but the likes and lists here are from " + mine + ". They go if you go on. What you liked and kept in Afloat stays.";
    if (listensFirst()) // it stands by what there is to press
        return {};
    if (!a.note.isEmpty())
        return a.note;
    const QString trouble = own && !own->trouble.isEmpty() && !a.ended ? own->trouble + " " : "";
    if (a.ended)
        return "Your sign-in at SoundCloud has ended. What was read stays, but nothing new comes until you sign in again.";
    if (!a.name.isEmpty())
        return trouble + "Signed in" + (trouble.isEmpty() ? QString() : " as " + called(a.name)) + had() + ". Your private likes and lists and your mixes are here too.";
    if (!mine.isEmpty())
        return trouble + "Connected" + (trouble.isEmpty() ? QString() : " to " + mine) + ", without a sign-in" + had() + ". If you sign in, your private lists and your mixes come too.";
    return trouble + whatFor();
}

// What signing in brings. Nobody needs it to listen.
QString Scene::whatFor() const
{
    return l_.rows.h < 330 * l_.s ? "Only for your own likes, playlists and mixes." : "Sign in, and your likes, playlists and mixes come here. Your public profile brings only the public ones, without a password.";
}

// Nobody is known here and nothing is wrong: a song to listen to comes before signing in.
bool Scene::listensFirst() const
{
    const Player::Account &a = player_.account();
    const Player::Source *own = source(ofPage());
    return mine().isEmpty() && !a.ended && a.step.isEmpty() && (!own || (own->trouble.isEmpty() && !own->addOn.later && !own->addOn.damaged)) && (a.note.isEmpty() || l_.rows.h >= 330 * l_.s);
}

QString Scene::had() const
{
    const auto many = [](qsizetype n, const char *one) { return QString::number(n) + ' ' + one + (n == 1 ? "" : "s"); };
    return player_.likes().isEmpty() && player_.lists().empty() ? QString() : ", with " + many(player_.likes().size(), "like") + " and " + many(qsizetype(player_.lists().size()), "list");
}

QString Scene::mine() const
{
    const Player::Account &a = player_.account();
    return a.ended ? QString() : !a.name.isEmpty() ? a.name : player_.now().profile;
}

// Nobody needs an account, and that is easily overlooked: it stands there first, and once more while a page is open where one could be made.
QString Scene::largeAccount() const
{
    const Player::Account &a = player_.account();
    const Player::Source *own = source(ofPage());
    if (pasting_ || names_ || a.step == "other" || a.step == "checking" || (own && (!own->on || own->missing || own->addOn.damaged || own->addOn.later || !own->addOn.busy.isEmpty() || !own->addOn.note.isEmpty())))
        return {};
    if (!a.step.isEmpty())
        return "No account? You don't need one.";
    if (own && !own->trouble.isEmpty() && !a.ended)
        return {}; // what is wrong comes first
    return mine().isEmpty() ? QString("Songs play without an account.") : called(mine());
}

// How far the first reading is, in a few words.
QString Scene::readSoFar() const
{
    const Player::Reads &r = player_.reads();
    if (r.what.isEmpty())
        return {};
    const QString what = r.what == "likes" ? "Reading your likes" : r.what == "playlists" ? "Reading your playlists" : "Reading your mixes";
    return r.of > 0 ? what + QString(", %1 of %2").arg(std::min(r.at + 1, r.of)).arg(r.of) : what + "…";
}

// The listener has said who they are.
void Scene::choose(int person)
{
    const auto &all = player_.people().all;
    if (person < 0 || size_t(person) >= all.size())
        return;
    reading_ = all[size_t(person)].name;
    readingFor_ = typed_;
    player_.readProfileOf(all[size_t(person)].key);
    openRows();
}

QStringList Scene::keys() const
{
    QStringList all;
    for (const Row &r : rows_)
        if (r.list.isEmpty())
            all << r.key;
    return all;
}

void Scene::playAll(bool shuffled)
{
    if (rows_.empty())
        return;
    if (shuffled != player_.now().shuffle)
        player_.setShuffle(shuffled);
    const int first = shuffled ? int(QRandomGenerator::global()->bounded(quint32(rows_.size()))) : 0;
    fromRow_ = rows_[size_t(first)].id;
    fromAt_ = time_;
    const auto [name, list] = filled();
    player_.play(keys(), first, name, list);
}

const Scene::Spot *Scene::inHand() const
{
    if (way_) {
        const auto s = std::find_if(spots_.begin(), spots_.end(), [&](const Spot &q) { return q.id == way_; });
        return s == spots_.end() ? nullptr : &*s;
    }
    const size_t i = size_t(aim_ + .5);
    if (starting() && !chosen_)
        return nullptr;
    if (offered_ >= 0) {
        const auto s = std::find_if(spots_.begin(), spots_.end(), [&](const Spot &q) { return q.id == whoId + offered_; });
        return s == spots_.end() ? nullptr : &*s;
    }
    if (i >= rows_.size())
        return nullptr;
    const auto s = std::find_if(spots_.begin(), spots_.end(), [&](const Spot &q) { return q.id / 8 == rows_[i].id / 8 && q.act == Act::Row && !q.name.isEmpty(); });
    return s == spots_.end() ? nullptr : &*s;
}

void Scene::act(const Spot &s)
{
    wake();
    moved_ = time_;
    const Player::Now now = player_.now();
    const auto here = std::find_if(rows_.begin(), rows_.end(), [&](const Row &r) { return r.id == s.id / 8 * 8; });
    const auto row = [&]() -> const Row * { return here == rows_.end() ? nullptr : &*here; };
    const int at = int(here - rows_.begin());
    switch (s.act) {
    case Act::None:
        break;
    case Act::Bottle:
        bottle_.act(s.n);
        break;
    case Act::Rejoin:
        rejoin();
        break;
    case Act::Way:
        set(s.n / ways_, s.n % ways_);
        break;
    case Act::Go:
        if (s.n == int(Place::Settings))
            return openSettings();
        go(Place(s.n) == place_ ? Place::Home : Place(s.n));
        break;
    case Act::Up:
        go(Place::Home);
        break;
    case Act::Out:
        out();
        break;
    case Act::Artist:
        artist();
        break;
    case Act::Give: // the song that plays, or the row
        if (const Row *r = row())
            give({r->key});
        else if (const QString key = player_.playing(); !key.isEmpty())
            give({key});
        break;
    case Act::GiveAll:
        offers_ = Act::None;
        giveAll();
        break;
    case Act::Fresh:
        give({});
        break;
    case Act::Change:
        change();
        break;
    case Act::Discard:
        discard();
        break;
    case Act::Undo:
        offers_ = Act::None;
        layDown();
        player_.undo();
        break;
    case Act::Twice:
        offers_ = Act::None;
        player_.putIn(player_.nowCalled(lastInto_.first), lastInto_.second, true);
        break;
    case Act::Grip:
        if (carry_.on)
            layDown();
        else if (row())
            pickUp(at, held_ == Act::Grip ? Carry::Hand : Carry::Press);
        if (carry_.on && carry_.by == Carry::Press)
            say("Move along the list, and press where it belongs");
        break;
    case Act::Name:
        typedAt_ = time_;
        break;
    case Act::Keep:
        if (const Player::List *l = player_.list(list_)) {
            say(l->kept ? "No longer among your lists" : "Among your lists now");
            player_.keepList(l->id, !l->kept);
        }
        break;
    case Act::PlayAll:
    case Act::ShuffleAll:
        playAll(s.act == Act::ShuffleAll);
        break;
    case Act::Mute:
        if (now.volume)
            loud_ = now.volume;
        volume(now.volume ? 0 : std::min(100, loud_));
        break;
    case Act::Louder:
        warned_ = -99;
        player_.allowLouder();
        say("Louder now, until you turn it down again");
        break;
    case Act::File:
        player_.takeWords();
        break;
    case Act::Toggle:
        player_.toggle();
        break;
    case Act::Back:
        step(-1);
        break;
    case Act::Forth:
        step(1);
        break;
    case Act::Shuffle:
        player_.setShuffle(!now.shuffle);
        say(now.shuffle ? "In order" : "Shuffled");
        break;
    case Act::Repeat:
        player_.setRepeat(now.repeat == "off" ? "all" : now.repeat == "all" ? "one" : "off");
        say(now.repeat == "off" ? "Begins again at the end" : now.repeat == "all" ? "This song again and again" : "Goes on after this song");
        break;
    case Act::Like:
        if (const QString key = player_.playing(); !key.isEmpty())
            player_.like({key}, !player_.song(key).liked);
        break;
    case Act::Volume:
        point(px_, py_);
        break;
    case Act::Connect:
        go(Place::Who);
        break;
    case Act::Return:
        back();
        break;
    case Act::Keeps:
    case Act::Leaves:
        player_.keepTool(s.act == Act::Keeps);
        break;
    case Act::TurnOn:
    case Act::TurnOff:
        offered_ = -1;
        player_.turn(ofPage(), s.act == Act::TurnOn);
        break;
    case Act::Add:
        offered_ = -1;
        player_.addSource(ofPage());
        break;
    case Act::Unadd:
        offered_ = -1;
        typed_.clear();
        drop();
        leaves_ = true;
        turned_ = time_;
        break;
    case Act::Pick:
        player_.addOther();
        break;
    case Act::ToSources:
        openAll();
        break;
    case Act::Origin:
        for (const Row &r : origins())
            if (r.id / 8 == s.id / 8)
                return openOrigin(QString(r.key));
        break;
    case Act::Type: // it is ready: a light runs along it
        typedAt_ = time_;
        ties_.changed(field_);
        chosen_ = false;
        break;
    case Act::Profile:
        names_ = true;
        offered_ = -1;
        typedAt_ = turned_ = time_;
        method_.turn(); // what is composed next belongs here
        break;
    case Act::AddAll:
    case Act::AddOne: {
        hushed_ = false;
        offered_ = -1;
        const std::vector<QString> all = addable();
        const bool again = std::any_of(all.begin(), all.end(), [&](const QString &id) { return !source(id)->addOn.note.isEmpty(); });
        const size_t one = size_t(std::max<int64_t>(0, s.id - whoId - 1));
        for (size_t i = 0; i < all.size(); ++i)
            if (s.act == Act::AddOne ? i == one : !again || !source(all[i])->addOn.note.isEmpty())
                player_.addSource(all[i]);
        later_ = later_ || s.act == Act::AddOne; // the others: not now
        break;
    }
    case Act::NotNow:
        later_ = hushed_ = true;
        asking_ = false;
        offered_ = -1;
        turned_ = time_;
        openRows();
        break;
    case Act::Ask:
        later_ = hushed_ = false;
        offered_ = -1;
        turned_ = time_;
        break;
    case Act::Folder:
        player_.setFolder();
        break;
    case Act::Lists:
        player_.openLists();
        break;
    case Act::Wrong:
        say("Looking for another one…");
        player_.notThisSong();
        break;
    case Act::Usual:
        offered_ = -1;
        player_.usualFolder();
        break;
    case Act::Take:
        if (const QString path = typed_.trimmed(); !path.isEmpty()) {
            say("Looking…");
            player_.setFolder(path.startsWith("file://") ? QUrl(path).toLocalFile() : path);
        }
        break;
    case Act::Disconnect:
        offered_ = -1;
        player_.leaveProfile();
        break;
    case Act::Liked:
        if (s.n < player_.likes().size()) {
            fromRow_ = s.id >= afloatId ? s.id : 0;
            fromAt_ = time_;
            player_.play(player_.likes(), s.n, "Likes", "likes");
        }
        break;
    case Act::SignIn:
        offered_ = -1;
        player_.signIn();
        break;
    case Act::SignOut:
        offered_ = -1;
        player_.signOut();
        break;
    case Act::GoOn:
        if (place_ == Place::Another) {
            if (const QString from = typed_.trimmed(); !from.isEmpty() && !asksOther())
                player_.addOther(from);
            break;
        }
        goOn();
        break;
    case Act::Again:
        if (const auto *s = server(); s && entered_.address.isEmpty() && !s->address.isEmpty())
            entered_ = {s->address, source(ofPage())->who, {}};
        enters(1);
        break;
    case Act::Leave:
        offered_ = -1;
        player_.leaveServer();
        break;
    case Act::Yes:
        offered_ = -1;
        if (place_ == Place::Another) {
            player_.addOtherYes(true);
            break;
        }
        if (leaves_) {
            leaves_ = false;
            player_.removeSource(ofPage());
            break;
        }
        if (place_ == Place::Folder) {
            player_.takeLists(true);
            break;
        }
        if (place_ == Place::Server) {
            player_.connectServer(entered_.address, entered_.name, entered_.password, true);
            break;
        }
        player_.signInYes();
        break;
    case Act::CallOff:
        offered_ = -1;
        if (place_ == Place::Another)
            player_.addOtherYes(false);
        else if (leaves_)
            leaves_ = false, turned_ = time_;
        else if (place_ == Place::Folder)
            dropped_ ? back() : player_.takeLists(false); // to leave it is a no
        else if (place_ == Place::Server) {
            enters(0);
            entered_ = {};
            typed_.clear();
            player_.stopServer();
        } else if (pasting_) {
            typed_.clear();
            pastes(0);
        } else if (names_)
            back();
        else
            player_.signInStop();
        break;
    case Act::Paste:
        pastes(1);
        break;
    case Act::Pasted:
        if (typed_.trimmed().isEmpty())
            break;
        if (pasting_ == 1) {
            const QString first = typed_;
            pastes(2);
            pasted_ = first;
        } else if (pasting_ == 2) {
            player_.signInWith(pasted_, typed_);
            pastes(0);
        }
        break;
    case Act::Peek:
        if (std::none_of(player_.queue().begin(), player_.queue().end(), [&](const Player::Entry &e) { return e.id == s.entry; }))
            break;
        fromRow_ = s.id;
        fromAt_ = time_;
        player_.jump(s.entry);
        break;
    case Act::LikeRow:
        if (const Row *r = row())
            player_.like({r->key}, !player_.song(r->key).liked);
        break;
    case Act::MoreRow:
        if (const Row *r = row(); !r)
            break;
        else if (changing_)
            takeOut(at);
        else if (place_ == Place::Next) {
            if (at != player_.at() && size_t(at) < player_.queue().size())
                player_.remove(player_.queue()[size_t(at)].id);
        } else {
            const auto &queue = player_.queue();
            const size_t next = size_t(player_.at() + 1);
            const bool others = next < queue.size() && queue[next].why == Player::Added;
            player_.add({r->key});
            say((others ? "Added: " : "Next: ") + player_.song(r->key).title);
            if (const auto t = things_.all().find(s.id / 8 * 8); !still && t != things_.all().end()) {
                const Thing &c = t->second;
                flying_.push_back({flyingId + ++flown_ % 900, r->key, c.X + c.S / 2, c.Y, c.S, time_});
                things_.start(flying_.back().id, {c.X, c.Y, c.S, 0, 1});
            }
        }
        break;
    case Act::Row: {
        const Row *r = row();
        if (!r)
            break;
        if (place_ == Place::Settings) {
            change(r->n);
            return;
        }
        if (place_ == Place::Home)
            return openOrigin(QString(r->key));
        if (place_ == Place::Into)
            return putInto(Row(*r));
        if (carry_.on) {
            carryTo(at);
            return layDown();
        }
        if (changing_) { // it plays once that is done
            aim_ = at;
            break;
        }
        if (place_ == Place::Sources) {
            openSource(QString(r->key));
            return;
        }
        if (r->list == "+") {
            asking_ = true;
            offered_ = -1;
            turned_ = time_;
            return openRows();
        }
        if (place_ == Place::Keys)
            break;
        if (place_ == Place::Self)
            return selfPressed(r->n);
        if (place_ == Place::Sound) {
            if (r->n < player_.sounds().size())
                player_.setSound(player_.sounds()[r->n]);
            break;
        }
        if (place_ == Place::Words) {
            if (const auto &lines = player_.words().lines; size_t(r->n) < lines.size() && lines[size_t(r->n)].at >= 0) {
                player_.seek(lines[size_t(r->n)].at + .02);
                wheeled_ = -99;
            }
            break;
        }
        if (place_ == Place::Mine) {
            if (r->n == signsIn)
                go(Place::Who);
            else if (r->n < 0)
                go(Place::Likes, false);
            else if (size_t(r->n) < player_.lists().size()) {
                list_ = player_.lists()[size_t(r->n)].id;
                player_.openList(list_);
                go(Place::Inside, false);
            }
            break;
        }
        if (!r->list.isEmpty()) { // among what was found
            const QString text = typed_;
            const Place first = before_;
            player_.openList(list_ = r->list);
            go(Place::Inside, false);
            looked_ = text;
            first_ = first;
            break;
        }
        if (place_ == Place::Who) {
            choose(r->n);
            break;
        }
        fromRow_ = r->id;
        fromAt_ = time_;
        if (place_ == Place::Next) {
            if (size_t(at) < player_.queue().size())
                player_.jump(player_.queue()[size_t(at)].id);
        } else if (place_ == Place::Search && !player_.found().whole)
            player_.playNow(r->key);
        else {
            const auto [name, list] = filled();
            player_.play(keys(), int(std::count_if(rows_.begin(), here, [](const Row &q) { return q.list.isEmpty(); })), name, list);
        }
        break;
    }
    }
}

// ---- time ----

bool Scene::lively() const
{
    return afloat().phase != Afloat::Away || (inside_ && time_ - moved_ < .3) || time_ - opened_ < .9 || std::abs(aim_ - scroll_) > .004 || time_ - landing_ < 1.5 || !flying_.empty()
        || std::hypot(vx_, vy_, vs_) > 30 * l_.k || things_.moves() || (!turn_.key.isEmpty() && (crest_.moves() || strand_.moves())) || tide_.wave() || peeks_.moves();
}

double Scene::pictures(double screen) const
{
    const bool plays = player_.now().playing || player_.now().waiting;
    if (still) // what a hand does and what is told, and the time
        return idle_ < .3 ? std::min(30., screen) : idle_ < 8 ? 10 : !player_.now().playing ? 0 : player_.now().sung || place_ == Place::Words ? 10 : 4;
    if (lively())
        return std::max(30., screen);
    if (!plays && idle_ >= restAfter + restIn)
        return 0;
    return !plays && world_.pace().pool() > .98 && time_ - moved_ > 4 ? 15 : 30;
}

void Scene::advance(double dt)
{
    time_ += dt;
    const Player::Now &now = player_.now();
    const bool none = turn_.key.isEmpty(), plays = now.playing || now.waiting;

    // The sources are asked once the hand rests.
    if (looks() && typed_ != searched_ && typed_.trimmed().size() > 1 && time_ - typedAt_ > .55 && !waits()) {
        searched_ = typed_;
        place_ == Place::Who ? player_.searchPeople(typed_) : player_.search(typed_);
    }
    // A song the hand rests on is made ready: a press has its sound at once.
    if (const QStringList at = pointed(); at != pointed_) {
        pointed_ = at;
        pointedAt_ = time_;
    } else if (!at.isEmpty() && at != ready_ && time_ - pointedAt_ > .2)
        player_.point(ready_ = at);
    const bool follows = place_ == Place::Words && time_ - wheeled_ > 4 && !finger_.slides;
    const bool drift = drift_.advance(follows && !still && !rows_.empty(), scale, dt);
    if (drift != drifting_) {
        drifting_ = drift;
        head_ = {};
    }
    world_.carry(drift);
    if (drift)
        scroll_ = aim_ = drift_.index();
    else if (follows && now.playing)
        aim_ = lineNow();
    carryOn(dt);
    if (place_ != Place::Words && time_ - wheeled_ > .15 && !finger_.slides) { // never between two, which would both be large
        short_ += aim_ - std::round(aim_);
        aim_ = std::round(aim_);
    }
    if (held_ != Act::Volume) // it doesn't change under the hand
        most_ = now.louder ? 127 : 100;
    scroll_ += (aim_ - scroll_) * toward(dt, onBend() && place_ != Place::Words ? 1 / .15 : 1 / .07);
    if (std::abs(aim_ - scroll_) < .0005)
        scroll_ = aim_;

    l_ = lays(l_.w, l_.h);
    const float d = float(dt);
    const float travel = drifting_ ? 12 : 6; // clear the water before the first words surface
    spring(source_.x, vx_, springX(), travel, d);
    spring(source_.y, vy_, l_.art.y, travel, d);
    spring(source_.w, vs_, l_.art.w, travel, d);
    source_.h = source_.w;
    // The line goes down where it was and comes up at its new place.
    const bool there = std::abs(l_.line.y - line_.y) < 2 && std::abs(l_.line.x - line_.x) < 2, hidden = afloat().covers();
    lineDeep_ += ((there && !none && !hidden ? 0 : 1) - lineDeep_) * float(toward(dt, there && !hidden ? 4 : 11));
    if (there || lineDeep_ > .97f)
        line_ = l_.line;

    if (still)
        stand();

    for (size_t i = 0; i < flying_.size();)
        if (flying_[i].sinks && time_ - flying_[i].at < 1.1)
            ++i;
        else if (flying_[i].sinks)
            flying_.erase(flying_.begin() + long(i));
        else if (time_ - flying_[i].at > .66) {
            world_.drip(source_.x + source_.w / 2, source_.y + source_.h / 2, .4f);
            flying_.erase(flying_.begin() + long(i));
        } else
            ++i;

    turnRiver();
    shapeLine();
    if (now.sung && now.playing && now.length > 0 && !turn_.words && time_ - turn_.since > 1.5 && atHome()) { // not of every one that is skipped
        turn_.words = true;
        if (player_.words().key != turn_.key)
            player_.askForWords();
    }
    crest_.advance(dt);
    for (int i = 0; still && i < 99 && crest_.moves(); ++i)
        crest_.advance(.05);
    colour_ = lightOf(crest_.print());
    world_.lights(light);
    const world::World::Day &day = world_.day();
    const float dark = ramp(.35f, .65f, day.dark);
    ink_ = {.95f, .955f, .965f};
    for (size_t i = 0; i < 3; ++i) {
        ink_[i] += (day.ink[i] - ink_[i]) * dark;
        colour_[i] += (day.accent[i] - colour_[i]) * dark;
    }
    peeks_.advance(dt, beside(), !none && turn_.flown && held_ == Act::None && !seeking_);
    if (const bool asks_ = asksMore(); std::exchange(asked_, asks_) != asks_) // it wasn't there when the hand set out
        turned_ = time_, offered_ = -1;
    bottle_.advance(dt);
    arrange();
    reach();
    crest_.point(onLine_ || seeking_, (px_ - line_.x) / line_.w);
    if (seeking_)
        pulled(); // the line may move under a hand that lies still
    if (!none)
        strand_.advance(dt, crest_, {line_, l_.s, now.length <= 0 ? 0 : crest_.held() ? crest_.spot() : player_.position() / now.length, turn_.key.toStdString(), still, lineDeep_, dark, day.accent, day.stock});

    const bool rushing = std::abs(aim_ - scroll_) > 1.5;
    for (Want &w : wants_) {
        // What is only to be read stays as it is.
        w.lit = (w.id == over_ && w.id != noteId && w.id != largeId && (w.id < noteMoreId || w.id > noteMoreId + 9)) || (offered_ >= 0 && w.id == whoId + offered_) || (w.id >= pressId && w.id < pressId + 10 && (over_ == w.id - pressId + whoId || offered_ == w.id - pressId)) || (isRow(over_) && w.id / 8 == over_ / 8 && (w.id % 8 < 2 || w.id % 8 == Second)) || (isRow(w.id) && w.id / 8 == settingInHand());
        if (rushing && isRow(w.id) && !things_.has(w.id)) // a list that flies by doesn't come up row by row
            things_.start(w.id, {w.x, w.y, w.h, std::max(w.deep, .35f), w.show * .75f});
    }
    ties_.advance(float(dt), none ? colour_ : strand_.lit(), none ? ink_ : strand_.other()); // the song's line has no colours before there is one
    things_.still = still;
    things_.advance(dt, wants_, world_.river(), l_.k, l_.s);
    if (still) {
        idle_ += dt;
        lx_ = px_;
        ly_ = py_;
        world_.tide(nullptr);
        swell_ = Swell::None;
        front_ = 1e9f;
        world_.lamp(0, 0, 0);
        world_.answers(0, 0);
        glow_.calms(line_, lineDeep_);
        world_.hide(false);
        world_.place(source_);
        return world_.stand(dt);
    }

    // The hand in the water: it stirs it while it holds.
    const bool stirs = inside_ && down_ && holds({0, 0, float(l_.w), float(l_.h)}, px_, py_);
    lamp_ += ((stirs ? 1 : 0) - lamp_) * float(toward(dt, 1 / .25));
    if (stirs && !seeking_ && held_ != Act::Volume && lx_ >= 0) { // a bar has a wave of its own
        const float far = std::hypot(px_ - lx_, py_ - ly_), speed = far / std::max(1e-3f, d) / (l_.w * .9f);
        if (far > .3f) {
            world_.stroke(lx_, ly_, px_, py_, 2 * std::min(.20f, .045f + .11f * speed));
            world_.push(px_, py_, (px_ - lx_) / std::max(1e-3f, d), (py_ - ly_) / std::max(1e-3f, d));
        }
    }
    lx_ = px_;
    ly_ = py_;
    world_.lamp(px_, py_, lamp_);
    world_.answers(hand == Wake ? 1 : .35f, hand == Light ? 1 : 0);

    glow_.calms(line_, lineDeep_);
    leak(d);
    pull(d);
    dry_ -= dt;
    world_.hide((dry_ > 0 || (afloat().covers() && !bottle_.roomBeside())) && !none);
    world_.place(source_);
    const bool busy = plays || lively() || (!none && world_.pace().pool() < .98);
    idle_ = busy ? 0 : idle_ + dt;
    world_.advance(dt * (1 - ease(float((idle_ - restAfter) / restIn))), plays || none);
}

// A bar that is pulled takes the river along: the song's to where it will be, the volume's to how high the water stands.
void Scene::pull(float dt)
{
    const Player::Now &now = player_.now();
    const bool volume = held_ == Act::Volume, on = seeking_ || volume;
    const float loudness = std::min(1.f, float(now.volume) / float(most_));
    if (on)
        pullsTime_ = seeking_, swell_ = Swell::None; // a hand goes first
    if (const float t = float(time_ - swelled_); swell_ == Swell::Brings) { // from one side to the other
        const bool runs = front_ < l_.w * .97f && t < 6;
        tide_.advance(dt, {runs, false, -.04f * l_.w, l_.w * 1.25f, l_.h * .42f, .8f, float(l_.h), source_.w}, world_.river());
        if (tide_.wave())
            front_ = std::max(front_, tide_.wave()->at);
        if (!runs)
            swell_ = Swell::None, pullsTime_ = true;
    } else if (swell_ == Swell::Ebb) {
        const bool runs = t < 1.4f;
        tide_.advance(dt, {runs, true, l_.h * .62f, l_.h * 1.08f, l_.w * .6f, .5f, float(l_.w), source_.w}, world_.river());
        if (!runs)
            swell_ = Swell::None, pullsTime_ = false;
    } else if (pullsTime_) {
        const auto x = [&](double at) { return line_.x + float(at) * line_.w; };
        tide_.advance(dt, {on, false, x(now.length > 0 ? player_.position() / now.length : 0), x(crest_.spot()), line_.y + line_.h / 2, strand_.loudAt(crest_.spot()), float(l_.h), source_.w}, world_.river());
    } else {
        const auto y = [&](float v) { return l_.h * (1.02f - 1.06f * v); };
        tide_.advance(dt, {on, true, y(loudness_), y(loudness), l_.rail.x + loudness * l_.rail.w, loudness, float(l_.w), source_.w}, world_.river());
    }
    loudness_ = loudness;
    world_.tide(tide_.wave());
    if (swell_ == Swell::None)
        front_ = 1e9f;
}

void Scene::leaveNames()
{
    typed_.clear();
    drop();
    names_ = false;
    offered_ = -1;
    turned_ = time_;
}

void Scene::brings()
{
    reading_.clear(); // what else is read goes on by itself
    leaveNames();
    if (!still)
        swell_ = Swell::Brings, swelled_ = time_, front_ = 0;
    openRows();
}

// What a hand holds gives off its colours: a row its cover's, a sign the song's own.
void Scene::leak(float dt)
{
    if (seeking_) { // the song's line does where the hand pulls it
        const float x = line_.x + float(crest_.spot()) * line_.w, r = 44 * l_.s, high = line_.h * (.7f + .7f * strand_.loudAt(crest_.spot()));
        return glow_.holds(dt, Box{x - r, line_.y + line_.h / 2 - high, 2 * r, 2 * high});
    }
    const auto s = std::find_if(spots_.begin(), spots_.end(), [&](const Spot &q) { return q.id == over_; });
    if (!inside_ || !down_ || !over_ || s == spots_.end() || s->act == Act::Up || over_ == coverId + songs_ % 90) // that one does so by itself
        return glow_.holds(dt, nullptr);
    const auto i = things_.all().find(isRow(over_) && !sheet() && place_ != Place::Words && over_ % 8 != Heart && over_ % 8 != More && over_ % 8 != Gives ? over_ / 8 * 8 : over_);
    glow_.holds(dt, i == things_.all().end() ? nullptr : &i->second);
}

// Everything has already come to where it was going.
void Scene::stand()
{
    scroll_ = aim_;
    source_ = l_.art;
    source_.x = springX();
    vx_ = vy_ = vs_ = 0;
    line_ = l_.line;
    lineDeep_ = turn_.key.isEmpty() || afloat().covers() ? 1 : 0;
    turn_.flown = true;
    dry_ = 0;
    flying_.clear();
}

void Scene::paint()
{
    world_.paint();
    bottle_.paint();
    if (!turn_.key.isEmpty())
        strand_.paint(world_);
    ties_.paint();
    if (!currents_.empty())
        paintCurrents();
    if (drift_.opacity() > 0)
        drift_.paint();
    things_.paint(world_, -99, 9);
    bottle_.paintPaper();
    things_.paint(world_, 9, 99);
}
