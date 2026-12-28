// The whole player in the river, spoken to as a hand and a keyboard do, against an invented library.
#include "../world/testing.h"
#include "covers.h"
#include "ids.h"
#include "invented.h"
#include "scene.h"
#include "tide.h"
#include <QGuiApplication>
#include <QImage>
#include <QPainter>
#include <QThread>
#include <random>
#include <set>

namespace {

struct Stage {
    int w, h;
    Invented invented;
    Player player;
    Scene scene{player};

    explicit Stage(int songs = 260, int w_ = 1280, int h_ = 760, const QString &covers = {}) : w(w_), h(h_), invented(songs, covers, songs % 2)
    {
        const std::string wrong = scene.open(w, h);
        check(wrong.empty(), wrong);
        player.open(invented.socket());
        run(.2);
    }
    ~Stage() { scene.close(); }
    void run(double seconds) // as fast as it goes, but what is said on the line arrives
    {
        for (int i = 0; i < std::lround(seconds * 60); ++i) {
            for (int k = 0; k < 3; ++k)
                QCoreApplication::processEvents();
            scene.advance(1 / 60.);
        }
        QThread::msleep(2);
        QCoreApplication::processEvents();
    }
    // Of a round no more than 20 ms count: where a busy computer stands still for the whole time, nothing was waited for.
    void wait(int ms, const std::function<bool()> &over = {})
    {
        QElapsedTimer t;
        for (int waited = 0; waited < ms && !(over && over());) {
            t.start();
            run(.1), QThread::msleep(5);
            waited += int(std::min<qint64>(t.elapsed(), 20));
        }
        run(.7);
    }
    void settle() // covers are read beside it, in their own time
    {
        for (int i = 0; i < 40; ++i) {
            QThread::msleep(10);
            run(.05);
        }
    }
    void key(int k, const QString &text = {}, bool again = false) { check(scene.key(k, text, again), "a key isn't taken"); }
    const Scene::Spot *spot(Scene::Act act, int n = -1) const
    {
        for (const Scene::Spot &s : scene.spots())
            if (s.act == act && !s.name.isEmpty() && (n < 0 || s.n == n))
                return &s;
        return nullptr;
    }
    void press(Scene::Act act, int n = -1)
    {
        press(spot(act, n), std::to_string(int(act)) + " " + std::to_string(n));
    }
    const Scene::Spot *row(const QString &name) const // that begins so
    {
        for (const Scene::Spot &s : scene.spots())
            if (s.act == Scene::Act::Row && s.name.startsWith(name))
                return &s;
        return nullptr;
    }
    void press(const Scene::Spot *s, const std::string &what)
    {
        if (!s)
            return check(false, "there is nothing to press: " + what);
        scene.point(s->box.x + s->box.w / 2, s->box.y + s->box.h / 2);
        run(.1);
        scene.press();
        scene.release();
        scene.leave();
        run(.1);
    }
    void silent() // nothing has been played yet, though there are songs
    {
        invented.queue.clear();
        invented.ids.clear();
        invented.at = -1;
        invented.playing = false;
        invented.tellQueue();
        invented.tellNow();
        run(1);
    }
    void all() // where the music may come from, from the start
    {
        const Scene::Spot *s = row("More");
        press(s ? s : row("Where the music comes from"), "all sources");
        run(1);
        check(scene.place() == Place::Sources, "the start doesn't lead to the sources");
    }
    void name(const QString &who) // at SoundCloud, to be looked for
    {
        scene.act({0, Scene::Act::Connect});
        scene.act({0, Scene::Act::Profile});
        scene.write(who);
    }
    QString goesTo() const // what one searches for, as it is said
    {
        for (const Scene::Spot &s : scene.spots())
            if (s.id == noteId)
                return s.name;
        return {};
    }
    QString speech() const
    {
        QString all;
        for (const Scene::Spot &q : scene.spots())
            if (q.act == Scene::Act::None && q.id != typedId) // that the listener said
                all += q.name + ' ';
        return all;
    }
    int offers(const std::string &where) const
    {
        std::vector<Scene::Spot> all;
        for (const Scene::Spot &q : scene.spots())
            if (q.id >= whoId && q.id < whoId + 8) {
                all.push_back(q);
                check(q.box.x >= 0 && q.box.y >= 0 && q.box.x + q.box.w <= float(w) + 1 && q.box.y + q.box.h <= float(h), q.name.toStdString() + " lies outside" + where);
            }
        for (size_t i = 1; i < all.size(); ++i)
            check(all[i].box.y >= all[i - 1].box.y + .6f * all[i - 1].box.h || all[i].box.x >= all[i - 1].box.x + all[i - 1].box.w - 1, "two offers lie on each other" + where);
        return int(all.size());
    }
    QStringList asked(const QString &what)
    {
        run(.1);
        QStringList v;
        for (const QJsonObject &o : invented.asked)
            if (o["do"] == what)
                v << QJsonDocument(o).toJson(QJsonDocument::Compact);
        return v;
    }
    bool last(const QString &what, const QString &part)
    {
        const QStringList v = asked(what);
        return !v.isEmpty() && v.last().contains(part);
    }
};

// The song the hand rests on is made ready, by the pointer or the keys, and none it only passes over.
void ready()
{
    Stage s;
    const auto told = [&] { return s.asked("point").size(); };
    const auto over = [&](const Scene::Spot *q) {
        if (!q)
            return check(false, "nothing lies there");
        s.scene.point(q->box.x + q->box.w / 2, q->box.y + q->box.h / 2);
    };
    s.run(1);
    check(!told(), "something is made ready though nothing is pointed at");
    over(s.spot(Scene::Act::Forth));
    s.run(.5);
    check(told() == 1 && s.last("point", s.player.queue()[size_t(s.player.at() + 1)].key), "the next song isn't, at its button");
    s.scene.leave();
    s.scene.act({0, Scene::Act::Go, int(Place::Likes)});
    s.run(1);
    s.key(Qt::Key_Down);
    s.run(.1);
    s.key(Qt::Key_Down);
    s.run(.6);
    const auto before = told();
    const QString hand = s.scene.inHand() ? s.player.likes()[size_t(s.scene.inHand()->n)] : QString();
    check(!hand.isEmpty() && s.last("point", "[\"" + hand + '"'), "the row in hand isn't");
    std::vector<int> rows;
    for (const Scene::Spot &q : s.scene.spots())
        if (q.act == Scene::Act::Row && !q.name.isEmpty() && q.id / 8 != s.scene.inHand()->id / 8)
            rows.push_back(q.n);
    check(rows.size() > 2, "too few rows");
    for (int n : rows) {
        over(s.spot(Scene::Act::Row, n));
        s.run(.1);
    }
    s.scene.leave();
    s.run(.1);
    check(told() == before, "one that was passed over is");
    over(s.spot(Scene::Act::Row, rows[0]));
    s.run(2);
    const QString there = s.player.likes()[size_t(rows[0])];
    check(told() == before + 1 && s.last("point", "[\"" + there + '"'), "the row under the pointer isn't, once");
    s.scene.press();
    s.scene.release();
    s.run(.2);
    check(s.player.playing() == there, "another one is played than was made ready");
    // Elsewhere rows are no songs.
    const auto all = told();
    for (const Place p : {Place::Mine, Place::Settings, Place::Words, Place::Keys}) {
        s.scene.act({0, Scene::Act::Go, int(p)});
        s.scene.leave();
        s.key(Qt::Key_Down);
        s.run(1);
    }
    check(told() == all, "something that is no song is");
}

// What the keys' own list says is what they do, wherever one is.
void shortcuts()
{
    Stage s;
    const auto hold = [&](int with, int k) {
        check(s.scene.shortcut(k, with), "a shortcut isn't taken: " + std::to_string(k));
        s.run(.1);
    };
    const auto at = [&](Place p, const char *what) { check(s.scene.place() == p, std::string(what) + " leads to " + std::to_string(int(s.scene.place()))); };
    hold(Qt::ShiftModifier, Qt::Key_Right);
    const auto to = [&] { return s.invented.asked.last()["n"].toDouble(); };
    check(s.asked("seek").size() == 1 && to() > 51.9 && to() < 56, "five seconds on: " + std::to_string(to()));
    hold(Qt::ShiftModifier, Qt::Key_Left);
    hold(Qt::ShiftModifier, Qt::Key_Left);
    check(s.asked("seek").size() == 3 && to() > 41 && to() < 47, "five seconds back: " + std::to_string(to()));
    s.key(Qt::Key_Home);
    check(s.asked("seek").size() == 4 && to() == 0, "home isn't where the song begins");
    s.key(Qt::Key_End);
    check(s.asked("seek").size() == 5 && to() == s.player.now().length, "end isn't where it ends");
    s.key(Qt::Key_Plus, "+");
    check(s.last("volume", "74"), "+ isn't louder");
    s.key(Qt::Key_Minus, "-");
    check(s.last("volume", "70"), "- isn't quieter");
    hold(Qt::ControlModifier, Qt::Key_S);
    check(s.last("shuffle", "true"), "shuffle");
    hold(Qt::ControlModifier, Qt::Key_R);
    check(s.last("repeat", "all"), "repeat");
    hold(Qt::ControlModifier, Qt::Key_A);
    check(s.last("autoplay", "false"), "autoplay");
    hold(Qt::ControlModifier, Qt::Key_O);
    check(s.asked("file").size() == 1, "a file of words");
    hold(Qt::AltModifier, Qt::Key_L);
    at(Place::Words, "Alt+L");
    hold(Qt::ControlModifier, Qt::Key_Right); // also here
    check(s.asked("next").size() == 1, "the next song");
    hold(Qt::ControlModifier, Qt::Key_Left);
    check(s.asked("previous").size() == 1, "the song before");
    hold(Qt::AltModifier, Qt::Key_L);
    at(Place::Home, "Alt+L again");
    hold(Qt::AltModifier, Qt::Key_Down);
    at(Place::Next, "Alt+Down");
    hold(Qt::ControlModifier, Qt::Key_F);
    at(Place::Mine, "Ctrl+F");
    hold(Qt::ControlModifier, Qt::Key_Comma);
    at(Place::Settings, "Ctrl+,");
    s.key(Qt::Key_Question, "?");
    at(Place::Keys, "?");
    s.run(1);
    check(s.scene.inHand() && s.scene.inHand()->name == "Play or pause, Space", "the keys aren't told");
    s.key(Qt::Key_Return);
    at(Place::Keys, "Enter there");
    s.key(Qt::Key_Question, "?");
    at(Place::Settings, "? again");
    s.key(Qt::Key_End);
    s.key(Qt::Key_Up); // before Afloat itself
    s.run(.5);
    s.key(Qt::Key_Return);
    at(Place::Keys, "the shortcuts in the settings");
    s.key(Qt::Key_Backspace, "\b");
    at(Place::Settings, "backspace");
    // A letter there looks for a song; from that one comes back to the keys and from them to where one was.
    s.key(Qt::Key_Question, "?");
    s.scene.write("a");
    at(Place::Search, "a letter among the keys");
    s.key(Qt::Key_Escape);
    at(Place::Keys, "escape from the search");
    s.key(Qt::Key_Escape);
    at(Place::Settings, "escape from the keys after a search");
    hold(Qt::AltModifier, Qt::Key_Up);
    at(Place::Home, "Alt+Up");
    s.scene.write("a");
    s.key(Qt::Key_Question, "?");
    s.key(Qt::Key_Plus, "+");
    at(Place::Search, "? while one writes");
    check(s.last("find", "\"a?+\""), "signs aren't written");
    check(!s.scene.shortcut(Qt::Key_S, Qt::ControlModifier | Qt::AltModifier) && !s.scene.shortcut(Qt::Key_S, Qt::NoModifier) && !s.scene.shortcut(Qt::Key_X, Qt::ControlModifier), "it takes what isn't a shortcut");

    Stage none(0);
    for (int k : {Qt::Key_Left, Qt::Key_Right})
        none.scene.shortcut(k, Qt::ShiftModifier);
    none.key(Qt::Key_End);
    check(none.asked("seek").isEmpty(), "it seeks in no song");
}

// It stops where it is safe for ears, and goes further only once that was allowed.
void loud()
{
    Stage s;
    s.run(1);
    for (int i = 0; i < 9; ++i) {
        s.scene.wheel(-1);
        s.run(.05);
    }
    const auto offered = [&] { return s.spot(Scene::Act::Louder) != nullptr; };
    s.run(.2);
    check(s.invented.volume == 100 && offered(), "it doesn't stop at 100, or doesn't say so: " + std::to_string(s.invented.volume));
    s.run(8);
    check(!offered(), "it goes on offering it");
    s.key(Qt::Key_Return);
    check(s.asked("louder").isEmpty(), "enter allows what isn't offered");
    s.key(Qt::Key_Up);
    s.run(.2);
    check(offered(), "the keys don't get the offer");
    s.press(Scene::Act::Louder);
    s.run(.2);
    check(s.player.now().louder && !offered(), "it isn't allowed");
    s.key(Qt::Key_Up);
    s.run(.2);
    check(s.invented.volume == 104 && s.spot(Scene::Act::Volume)->name.contains("safe"), "it isn't louder");
    const Scene::Spot rail = *s.spot(Scene::Act::Volume);
    s.scene.point(rail.box.x + rail.box.w - 1, rail.box.y + rail.box.h / 2);
    s.run(.1);
    s.scene.press();
    s.run(.1);
    check(s.invented.volume == 127, "the end of the rail is " + std::to_string(s.invented.volume));
    const float most = rail.box.w - 14; // the rail itself
    s.scene.point(rail.box.x + 5 + most * 63.5f / 127, rail.box.y + rail.box.h / 2);
    s.run(.2);
    check(std::abs(s.invented.volume - 63) < 3 && !s.player.now().louder, "its middle is " + std::to_string(s.invented.volume));
    s.run(.2); // the rail stays as it was under the hand
    s.scene.point(rail.box.x + 5 + most * 80 / 127, rail.box.y + rail.box.h / 2);
    s.run(.2);
    check(std::abs(s.invented.volume - 80) < 3, "the rail changes under the hand: " + std::to_string(s.invented.volume));
    s.scene.point(rail.box.x + rail.box.w - 1, rail.box.y + rail.box.h / 2);
    s.run(.2);
    check(s.invented.volume == 100, "it is louder than was allowed");
    s.scene.release();
    s.press(Scene::Act::Mute);
    s.press(Scene::Act::Mute);
    check(s.invented.volume == 100, "it isn't as loud as before it was muted");
}

// Without movement everything is where it belongs in the next picture, and the river stands.
void stands()
{
    Stage s(260, 1280, 760);
    s.scene.still = true;
    s.run(1);
    const auto view = [&] { return picture(s.w, s.h, [&] { s.scene.paint(); }); };
    s.key(Qt::Key_Space, " "); // or the time goes on
    s.run(5); // the signs of a hand that was there go too
    s.settle();
    const auto first = view();
    s.run(2);
    check(first.edges() > 1 && apart(view(), first) == 0, "it moves");
    const auto lies = [&](const char *when) {
        for (const auto &[id, t] : s.scene.things())
            if (t.X != t.x || t.Y != t.y || t.S != t.h || t.V != t.show || !t.wanted)
                return check(false, std::string("something is on its way ") + when);
    };
    for (int k : {Qt::Key_Tab, Qt::Key_Return, Qt::Key_End, Qt::Key_Up, Qt::Key_Escape, Qt::Key_Tab, Qt::Key_Down, Qt::Key_Tab, Qt::Key_Tab, Qt::Key_Tab, Qt::Key_Right}) {
        s.key(k);
        s.run(1 / 60.);
        lies("after a key");
    }
    s.run(1);
    check(apart(view(), first) > 1, "another song looks the same");
    check(s.scene.pictures(60) <= 10, "it draws " + std::to_string(s.scene.pictures(60)) + " a second");
    s.key(Qt::Key_Space, " ");
    s.run(9);
    check(s.scene.pictures(60) == 0, "it never rests");
}

void fourCovers(const QTemporaryDir &dir)
{
    for (int i = 0; i < 4; ++i) {
        QImage p(300, 300, QImage::Format_RGB32);
        p.fill(QColor::fromHsv(90 * i, 200, 200));
        p.save(dir.filePath(QString::number(i) + ".png"));
    }
}

float clear(const Thing &t) { return t.V * (1 - .97f * world::ramp(.06f, 1, t.D)); }

// A list stays as it is till somebody does something with it: the cover of the song in hand lies large in the water below
// it, and the further a song is from there, the deeper it lies: hardly for half the way, and then steeply.
void stays()
{
    QTemporaryDir dir;
    fourCovers(dir);
    for (const auto [w, h] : {std::pair{1902, 1062}, {1366, 768}, {480, 900}, {2560, 1440}, {960, 420}})
        for (const Place p : {Place::Mine, Place::Likes, Place::Inside, Place::Next, Place::Search}) {
            Stage s(260, w, h, dir.path());
            const std::string at = std::to_string(int(p)) + " at " + std::to_string(w) + "x" + std::to_string(h);
            if (p == Place::Next)
                s.scene.act({0, Scene::Act::Go, int(Place::Next)});
            else if (p == Place::Search) {
                s.scene.write("an");
                for (int k = 0; k < 100 && !s.player.found().done; ++k) { // it answers in its own time
                    QThread::msleep(20);
                    s.run(.1);
                }
            } else {
                s.key(Qt::Key_Tab);
                s.run(.3);
                for (int i = 0; p == Place::Inside && i < 3; ++i)
                    s.key(Qt::Key_Down);
                if (p != Place::Mine)
                    s.key(Qt::Key_Return);
            }
            s.player.toggle(); // so that the song is the same
            s.settle();
            for (int i = 0; i < (p == Place::Mine ? 2 : 3); ++i) // to one that has a cover
                s.key(Qt::Key_Down);
            s.settle();
            s.key(Qt::Key_Down);
            s.run(.6); // it has just come to where it was going; what one can do with the song still comes up
            check(s.scene.place() == p, "another place than " + at + ": " + std::to_string(int(s.scene.place())));
            std::map<int64_t, Thing> before;
            float hand = 0, last = 0, deep = 0;
            const auto lies = [&] {
                float much = 0;
                for (const auto &[id, t] : s.scene.things())
                    if (isBelow(id) && t.wanted)
                        much = std::max(much, t.V);
                return much;
            };
            for (const auto &[id, t] : s.scene.things())
                if (((isRow(id) && id % 8 != Heart && id % 8 != More && id % 8 != Gives) || isBelow(id) || id == aboutId || id == aboutId + 5) && t.wanted) {
                    before.emplace(id, t);
                    if (id == s.scene.inHand()->id / 8 * 8 + Name)
                        hand = t.D;
                    if (isRow(id) && id % 8 == Name && t.Y > last) {
                        last = t.Y;
                        deep = t.D;
                    }
                }
            check(hand < .05f, "the one in hand lies deep in " + at);
            const float middle = before.at(s.scene.inHand()->id / 8 * 8 + Name).Y;
            for (const auto &[id, t] : before)
                if (isRow(id) && id % 8 == Name && t.Y > middle && t.Y < middle + .5f * (float(h) - middle))
                    check(clear(t) > .85f, "one halfway to the edge is only " + std::to_string(clear(t)) + " clear in " + at);
            if (p != Place::Inside && p != Place::Next && p != Place::Mine && h > 500) // there are enough of them
                check(deep > .8f, "the furthest one lies only " + std::to_string(deep) + " deep in " + at);
            if (p == Place::Mine)
                check(lies() == 0 && s.scene.inHand()->box.w > .9f * w, "the playlists aren't currents in " + at);
            else
                check(lies() > .8f, "no cover lies below while it moves in " + at);
            s.run(35);
            if (p == Place::Mine)
                check(lies() == 0 && s.scene.inHand()->box.w > .9f * w, "the currents went away in " + at);
            else
                check(lies() > .8f, "the cover below went away in " + at);
            check(s.scene.place() == p, "it went away from " + at);
            size_t same = 0;
            std::string other;
            for (const auto &[id, was] : before) {
                const auto t = s.scene.things().find(id);
                if (t != s.scene.things().end() && t->second.wanted && std::abs(t->second.X - was.X) < .6f && std::abs(t->second.Y - was.Y) < .6f && std::abs(clear(t->second) - clear(was)) < .02f)
                    ++same;
                else
                    other += " " + std::to_string(isRow(id) ? id % 8 : id);
            }
            check(!before.empty() && same == before.size(), std::to_string(before.size() - same) + " of " + std::to_string(before.size()) + " are other than before in " + at + ":" + other);
        }
    // Without movement it is the same, and then no more pictures are drawn.
    Stage calm(260, 1280, 760, dir.path());
    calm.scene.still = true;
    calm.key(Qt::Key_Space, " ");
    calm.key(Qt::Key_Tab);
    calm.key(Qt::Key_Return);
    calm.settle();
    double t = 0;
    for (double rate; t < 60 && (rate = calm.scene.pictures(60)) > 0; t += 1 / rate) {
        QCoreApplication::processEvents();
        calm.scene.advance(1 / rate);
    }
    size_t lie = 0;
    for (const auto &[id, q] : calm.scene.things())
        lie += isBelow(id) && q.wanted && q.V > .8f;
    check(calm.scene.place() == Place::Likes && lie == 1 && t < 45, "without movement " + std::to_string(lie) + " covers lie below, at rest after " + std::to_string(t));
}

// A finger presses when it goes, not when it comes: whoever pushes a list along starts no song.
void fingers()
{
    using Act = Scene::Act;
    using Finger = Scene::Finger;
    double at = 0;
    const auto swipe = [&](Stage &s, float x, float y, float dx, float dy, double seconds, double waits = 0) {
        const int n = std::max(1, int(std::lround(seconds * 60)));
        s.scene.finger(Finger::Comes, x, y, at);
        for (int i = 1; i <= n; ++i) {
            s.run(1 / 60.);
            at += 1 / 60.;
            s.scene.finger(Finger::Moves, x + dx * float(i) / float(n), y + dy * float(i) / float(n), at);
        }
        s.run(waits);
        at += waits + .001;
        s.scene.finger(Finger::Goes, x + dx, y + dy, at);
    };
    const auto plays = [](Stage &s) { return s.asked("play").size() + s.asked("jump").size(); };
    for (const Place p : {Place::Likes, Place::Next, Place::Mine})
        for (const bool small : {false, true})
            for (const bool bends : {false, true}) {
                Stage s(260, small ? 480 : 1280, small ? 900 : 760);
                s.scene.bends = bends;
                const std::string where = " in " + std::to_string(int(p)) + (small ? ", small" : "") + (bends ? ", on the bend" : "");
                s.scene.act({0, Act::Go, int(p)});
                s.run(1.5);
                const auto in = [&] { return s.scene.inHand() ? s.scene.inHand()->n : -9; };
                const auto row = [&](int further) -> const Scene::Spot * {
                    const Scene::Spot *hand = s.scene.inHand(), *best = nullptr;
                    for (const Scene::Spot &q : s.scene.spots())
                        if (hand && q.act == Act::Row && !q.name.isEmpty() && q.n == hand->n + further)
                            best = &q;
                    return best;
                };
                const Scene::Spot *one = row(2);
                check(one, "there is no row to touch" + where);
                if (!one)
                    continue;
                const float x = one->box.x + std::min(one->box.w, 200.f) / 2, y = one->box.y + one->box.h / 2;
                const auto before = plays(s);
                const int from = in();
                const Place place = s.scene.place();
                swipe(s, x, y, 4, -200, .4, .3); // slowly, and it rests before it goes
                s.run(1.5);
                const int slow = in() - from;
                check(plays(s) == before && s.scene.place() == place, "a finger that pushes the list along presses a row" + where);
                check(slow >= 1 && slow <= 8, "200 pixels lead " + std::to_string(slow) + " rows on" + where);
                swipe(s, x, y, 4, -200, .1); // with a swing
                s.run(2);
                if (p != Place::Mine) // which has few
                    check(in() - from - slow > slow, "a swing leads " + std::to_string(in() - from - slow) + " rows on, without one " + std::to_string(slow) + where);
                swipe(s, x, y, 0, 600, .1);
                swipe(s, x, y, 0, 600, .1);
                swipe(s, x, y, 0, 600, .1);
                s.run(2);
                check(in() <= from, "it doesn't come back up" + where + ": " + std::to_string(in()));
                check(plays(s) == before && s.scene.place() == place, "a swing presses a row" + where);
                // One that comes while the list still rolls holds it, and means no row.
                swipe(s, x, y, 0, -300, .06);
                s.run(.03);
                swipe(s, x, y, 0, 0, .05);
                s.run(1);
                check(plays(s) == before && s.scene.place() == place, "a finger that holds a rolling list presses a row" + where);
                one = row(1);
                check(one, "there is no row to touch at the end" + where);
                if (!one)
                    continue;
                swipe(s, one->box.x + std::min(one->box.w, 200.f) / 2, one->box.y + one->box.h / 2, 3, 2, .1);
                s.run(.5);
                check(p == Place::Mine ? s.scene.place() != place : plays(s) == before + 1, "a tap presses no row" + where);
            }

    Stage s;
    s.run(1);
    s.scene.act({0, Act::Go, int(Place::Words)});
    for (int k = 0; k < 100 && s.player.words().lines.size() < 12; ++k)
        s.run(.1);
    const auto at_ = [&] { return s.scene.inHand() ? s.scene.inHand()->n : -9; };
    check(s.player.words().lines.size() >= 12 && at_() >= 0, "there are no words to push along");
    const int sung = at_();
    swipe(s, float(s.w) * .75f, float(s.h) * .7f, 0, sung > 6 ? 200 : -200, .4, .3);
    s.run(1);
    check(std::abs(at_() - sung) >= 1 && std::abs(at_() - sung) <= 7 && s.scene.place() == Place::Words, "200 pixels lead from line " + std::to_string(sung) + " to " + std::to_string(at_()));
    s.scene.act({0, Act::Go, int(Place::Home)});
    s.run(1.5);
    { // the list goes while a finger moves it
        Stage gone(40);
        gone.scene.act({0, Act::Go, int(Place::Next)});
        gone.run(1.5);
        gone.scene.finger(Finger::Comes, 900, 500, at);
        gone.scene.finger(Finger::Moves, 900, 440, at += .02);
        gone.silent();
        gone.scene.finger(Finger::Moves, 900, 380, at += .02);
        gone.run(.1);
        gone.scene.finger(Finger::Goes, 900, 380, at += .02);
        gone.run(1);
        check(!gone.scene.inHand() || gone.scene.inHand()->n >= 0, "a list that went leaves something in hand");
    }
    const world::Box bar = layoutOf(float(s.w), float(s.h), true).line;
    const float line = bar.y + bar.h / 2;
    const auto seeks = s.asked("seek").size();
    swipe(s, bar.x + 60, line, 200, 0, .3);
    check(s.asked("seek").size() == seeks + 1, "a finger along the line says " + std::to_string(s.asked("seek").size() - seeks) + " places");
    s.scene.finger(Finger::Comes, bar.x + 60, line, at);
    s.run(.1);
    s.scene.finger(Finger::Moves, bar.x + 260, line, at += .1);
    s.run(.1);
    s.scene.finger(Finger::Lost, 0, 0, at);
    s.run(.5);
    check(s.asked("seek").size() == seeks + 1, "a finger that the desktop took leaves the song elsewhere");
    const Scene::Spot *v = s.spot(Act::Volume);
    check(v, "there is no volume");
    if (v) {
        const int was = s.player.now().volume;
        swipe(s, v->box.x + v->box.w * .5f, v->box.y + v->box.h / 2, v->box.w * .4f, 0, .2);
        s.run(.2);
        check(s.player.now().volume > was, "the volume doesn't go along with a finger");
    }
    const Scene::Spot *next = s.spot(Act::Forth);
    check(next, "there is no next");
    if (next) {
        const float x = next->box.x + next->box.w / 2, y = next->box.y + next->box.h / 2;
        s.scene.finger(Finger::Comes, x, y, at);
        s.run(.1);
        check(s.asked("next").isEmpty(), "it presses before it goes");
        s.scene.finger(Finger::Goes, x, y, at += .1);
        s.run(.2);
        check(s.asked("next").size() == 1, "a tap on next asks for " + std::to_string(s.asked("next").size()));
        swipe(s, x, y, 0, -150, .2);
        s.run(.2);
        check(s.asked("next").size() == 1, "a finger that went away from it presses it");
    }
    // Under a finger that rests a page comes to ask something else.
    bool tried = false;
    for (int much = 1; much < 60 && !tried; ++much) { // what it asks stands above, and moves the answers down
        Stage s(30);
        s.run(.5);
        s.scene.act({0, Act::Go, int(Place::Folder)});
        s.run(1);
        const Scene::Spot *one = s.spot(Act::Folder);
        check(one, "there is no folder to choose");
        if (!one)
            break;
        const int64_t id = one->id;
        const float x = one->box.x + 40, y = one->box.y + one->box.h / 2;
        s.scene.finger(Finger::Comes, x, y, at);
        s.run(.1);
        s.invented.offers = QString("Some words. ").repeated(much);
        s.player.openLists({"/a.csv"});
        s.run(1);
        const Scene::Spot *yes = s.spot(Act::Yes);
        if (!yes || yes->id != id || !holds(yes->box, x, y))
            continue;
        tried = true;
        s.scene.finger(Finger::Goes, x, y, at += 1);
        s.run(.1);
        check(s.asked("take").isEmpty(), "a finger that came to choose a folder adds playlists");
        s.scene.finger(Finger::Comes, x, y, at += 1);
        s.run(.1);
        s.scene.finger(Finger::Goes, x, y, at += .1);
        s.run(.1);
        check(s.asked("take").size() == 1, "nor does one that came after it was asked");
    }
    check(tried, "no page changes what it offers at one place");
    // The same with whatever else the player may say meanwhile.
    const std::tuple<const char *, Place, std::function<void(Stage &)>, std::function<void(Stage &)>> all[] = {
        {"a folder is chosen", Place::Folder, [](Stage &) {}, [](Stage &t) { t.invented.tellSources("file", {{"folder", "/x"}, {"chosen", true}}); }},
        {"the likes come", Place::Who, [](Stage &t) { for (auto &song : t.invented.songs) song.liked = false; t.invented.signedIn("Ana Fairwater"); t.invented.tellLikes(); }, [](Stage &t) { for (auto &song : t.invented.songs) song.liked = true; t.invented.tellLikes(); }},
        {"the sign-in ends", Place::Who, [](Stage &t) { for (auto &song : t.invented.songs) song.liked = true; t.invented.signedIn("Ana Fairwater"); t.invented.tellLikes(); }, [](Stage &t) { t.invented.tellAccount({{"name", "Ana Fairwater"}, {"ended", true}}); }},
    };
    for (const auto &[what, page, first, meanwhile] : all) {
        int others = 0, same = 0;
        const auto offerAt = [](Stage &t, float x, float y) {
            const Scene::Spot *best = nullptr;
            for (const Scene::Spot &q : t.scene.spots())
                if (q.id >= whoId && q.id < whoId + 8 && holds(q.box, x, y) && (!best || q.box.w * q.box.h < best->box.w * best->box.h))
                    best = &q;
            return best ? best->name : QString();
        };
        for (int k = 0; k < 40; ++k) { // here and there on what is offered at first
            Stage t(30);
            t.run(.5);
            first(t);
            t.scene.act({0, Act::Go, int(page)});
            t.run(1.2);
            std::vector<world::Box> boxes;
            for (const Scene::Spot &q : t.scene.spots())
                if (q.id >= whoId && q.id < whoId + 8)
                    boxes.push_back(q.box);
            if (boxes.empty())
                break;
            const world::Box b = boxes[size_t(k) % boxes.size()];
            const float x = b.x + b.w * (float(k / int(boxes.size())) + .5f) / 14, y = b.y + b.h / 2;
            const QString came = offerAt(t, x, y);
            if (came.isEmpty() || x > b.x + b.w)
                continue;
            t.scene.finger(Finger::Comes, x, y, at);
            t.run(.1);
            meanwhile(t);
            t.run(1);
            const QString now = offerAt(t, x, y);
            const auto asked = t.invented.asked.size();
            const Place place = t.scene.place();
            t.scene.finger(Finger::Goes, x, y, at += 1);
            t.run(.1);
            const bool did = t.invented.asked.size() != asked || t.scene.place() != place;
            if (now.isEmpty() || now == came) {
                same += now == came;
                continue;
            }
            ++others;
            check(!did, std::string("while ") + what + " a finger that came on \"" + came.toStdString() + "\" presses \"" + now.toStdString() + "\"");
        }
        check(others, std::string("nothing comes under a finger while ") + what + ", " + std::to_string(same) + " stay");
    }
}

// Wherever a wheel or two fingers leave a list, it comes to stand at one song, which is the only large one.
void steps()
{
    { // over the song it is the volume, and a slow finger moves that too
        Stage s(30);
        const int was = s.player.now().volume;
        for (int i = 0; i < 20; ++i) {
            s.scene.wheel(.1);
            s.run(.1);
        }
        check(s.player.now().volume == was - 8, "twenty tenths lead from " + std::to_string(was) + " to " + std::to_string(s.player.now().volume));
        s.scene.wheel(-1);
        s.run(.1);
        check(s.player.now().volume == was - 4, "a click leads to " + std::to_string(s.player.now().volume));
    }
    for (const Place p : {Place::Mine, Place::Likes, Place::Next, Place::Search, Place::Settings})
        for (const bool still : {false, true}) {
            Stage s(260, 480, 900); // here the settings are a list, too
            s.scene.still = still;
            const std::string at = std::to_string(int(p)) + (still ? " without movement" : "");
            if (p == Place::Search) {
                s.scene.write("an");
                for (int k = 0; k < 100 && !s.player.found().done; ++k) {
                    QThread::msleep(20);
                    s.run(.1);
                }
            } else if (p == Place::Likes) {
                s.key(Qt::Key_Tab);
                s.run(.3);
                s.key(Qt::Key_Return);
            } else
                s.scene.act({0, Scene::Act::Go, int(p)});
            s.run(1.5);
            const auto in = [&] { return s.scene.inHand() ? s.scene.inHand()->n : -9; };
            const auto stands = [&](const std::string &when) {
                float first = 0, second = 0; // how high the largest covers are, or names: a long one is smaller on its two lines
                for (const auto &[id, t] : s.scene.things())
                    if (isRow(id) && id % 8 == (p == Place::Settings || p == Place::Mine ? Name : Picture_) && t.wanted) {
                        const float height = p == Place::Mine ? t.letters : t.S;
                        second = std::max(second, std::min(first, height));
                        first = std::max(first, height);
                    }
                check(first > 1.08f * second, "two are equally large " + when + " in " + at + ": " + std::to_string(first) + " and " + std::to_string(second));
            };
            const int from = in();
            for (int i = 1; i <= 4; ++i) {
                s.scene.wheel(1);
                s.run(1.2);
                check(in() == from + i, "click " + std::to_string(i) + " leads from " + std::to_string(from) + " to " + std::to_string(in()) + " in " + at);
                stands("after click " + std::to_string(i));
            }
            s.scene.wheel(-1);
            s.run(1.2);
            check(in() == from + 3, "a click back leads to " + std::to_string(in()) + " in " + at);
            for (int i = 0; i < 8; ++i) { // a wheel that tells of eighths
                s.scene.wheel(.125);
                s.run(.03);
            }
            s.run(1.2);
            check(in() == from + 4, "eight eighths lead to " + std::to_string(in()) + " in " + at);
            for (const auto [step, times, rows] : {std::tuple{.125, 16, 2}, {-.125, 16, -2}, {.34, 6, 2}, {-.34, 6, -2}, {.6, 5, 3}, {-.6, 5, -3}}) { // turned slowly it adds up as well
                const int was = in();
                for (int i = 0; i < times; ++i) {
                    s.scene.wheel(step);
                    s.run(.2);
                }
                s.run(1.2);
                check(in() == was + rows, std::to_string(times) + " slow steps of " + std::to_string(step) + " lead from " + std::to_string(was) + " to " + std::to_string(in()) + " in " + at);
                stands("after slow steps");
            }
            const int stood = in();
            s.scene.wheel(.4);
            s.run(.5);
            s.key(Qt::Key_Down);
            s.run(.5);
            s.scene.wheel(.2);
            s.run(1.2);
            check(in() == stood + 1, "what was left of the wheel still counts after a key in " + at);
            s.scene.wheel(.4);
            s.run(.5);
            s.scene.wheel(-1);
            s.run(1.2);
            check(in() == stood, "a click back after a small step leads from " + std::to_string(stood + 1) + " to " + std::to_string(in()) + " in " + at);
            for (const double much : {.3, .7, 1.4, -.45, .5}) { // two fingers
                s.scene.wheel(much / 2);
                s.run(.03);
                s.scene.wheel(much / 2);
                s.run(1.2);
                stands("after " + std::to_string(much));
            }
            if (p == Place::Likes) { // turned fast it carries further
                const int was = in();
                for (int i = 0; i < 10; ++i) {
                    s.scene.wheel(1);
                    s.run(.03);
                }
                s.run(1.5);
                check(in() > was + 15, "ten quick clicks lead from " + std::to_string(was) + " to " + std::to_string(in()));
                stands("after quick clicks");
            }
        }
}

// The cover below is that of the song in hand and stays one and the same while others come and go; for another song another
// comes up, and none turns into the next.
void below()
{
    QTemporaryDir dir;
    fourCovers(dir);
    Stage s(260, 1366, 768, dir.path());
    std::map<int64_t, QString> paths;
    const auto runs = [&](double seconds, const std::string &when) { // how many there were at once
        size_t most = 0;
        for (int i = 0; i < std::lround(seconds * 60); ++i) {
            s.run(1 / 60.);
            size_t lie = 0;
            for (const auto &[id, t] : s.scene.things())
                if (isBelow(id) && t.V > .02f) {
                    ++lie;
                    const auto was = paths.emplace(id, t.path).first;
                    check(was->second == t.path, "one cover turns into another " + when);
                    was->second = t.path;
                }
            most = std::max(most, lie);
        }
        return most;
    };
    const auto lies = [&](const std::string &when) {
        const auto row = s.scene.things().find(s.scene.inHand() ? s.scene.inHand()->id / 8 * 8 : 0);
        size_t many = 0;
        for (const auto &[id, t] : s.scene.things())
            if (isBelow(id) && t.wanted) {
                ++many;
                check(t.V > .8f && row != s.scene.things().end() && t.path == row->second.path, "the cover below is another song's " + when);
            }
        check(many == 1, std::to_string(many) + " covers lie below " + when);
    };
    s.key(Qt::Key_Tab);
    s.run(.3);
    s.key(Qt::Key_Return);
    s.settle();
    s.key(Qt::Key_Escape);
    s.settle();
    s.key(Qt::Key_Return); // its covers are known by now
    runs(.45, "in a list just opened");
    lies("in a list just opened");
    s.settle();
    for (int i = 0; i < 4; ++i) {
        s.key(Qt::Key_Down);
        runs(1.5, "from song to song");
    }
    lies("after some steps");
    s.key(Qt::Key_Down); // as soon as one is at the next song, its cover is what is seen
    runs(.25, "at the next one");
    float its = 0, others = 0;
    for (const auto &[id, t] : s.scene.things())
        if (isBelow(id))
            (t.wanted ? its : others) += t.V;
    check(its > .8f && others < .1f, "a quarter of a second after a step its cover is at " + std::to_string(its) + ", others at " + std::to_string(others));
    runs(1, "at rest");
    const auto one = std::find_if(s.invented.songs.begin(), s.invented.songs.end(), [](const auto &q) { return q.liked; });
    one->liked = false; // above it
    s.invented.tellLikes();
    check(runs(1.5, "when one above it goes") == 1, "two lie below when one above it goes");
    lies("when one above it went");
    one->liked = true;
    s.invented.tellLikes();
    check(runs(1.5, "when one above it comes") == 1, "two lie below when one above it comes");
    lies("when one above it came");
    for (const char *text : {"a", "n", "d"}) { // what is found changes under the hand
        s.scene.write(text);
        for (int k = 0; k < 100 && !s.player.found().done; ++k) {
            QThread::msleep(5);
            runs(.1, "while one writes");
        }
        runs(1, "while one writes");
    }
    s.key(Qt::Key_Backspace);
    runs(1.5, "after a letter less");
    s.settle();
    lies("in what is found");
    s.scene.act({0, Scene::Act::Go, int(Place::Home)});
    s.run(2);
    size_t left = 0;
    for (const auto &[id, t] : s.scene.things())
        left += isBelow(id);
    check(left == 0, "a cover is left below at home");
}

// Where a list opens its first song is seen, nothing lies on the line one searches in, and what happens elsewhere moves no
// song that somebody looks at.
void keeps()
{
    for (const auto [w, h] : {std::pair{1902, 1062}, {1366, 768}, {2560, 1440}, {900, 380}, {900, 400}, {1366, 410}, {1366, 440}, {600, 660}, {480, 610}, {480, 300}, {480, 900}})
        for (const Place p : {Place::Mine, Place::Likes, Place::Next, Place::Search}) {
            Stage s(260, w, h);
            const std::string at = std::to_string(int(p)) + " at " + std::to_string(w) + "x" + std::to_string(h);
            if (p == Place::Next)
                s.scene.act({0, Scene::Act::Go, int(Place::Next)});
            else if (p == Place::Search) {
                s.scene.write("an");
                for (int k = 0; k < 100 && !s.player.found().done; ++k) {
                    QThread::msleep(20);
                    s.run(.1);
                }
            } else {
                s.key(Qt::Key_Tab);
                if (p == Place::Likes)
                    s.key(Qt::Key_Return);
            }
            const Layout l = layoutOf(float(w), float(h), false);
            for (int down = 0; down < 9; ++down) {
                s.run(1.2);
                const auto t = s.scene.inHand() ? s.scene.things().find(s.scene.inHand()->id / 8 * 8 + Name) : s.scene.things().end();
                check(t != s.scene.things().end() && clear(t->second) > .8f, "row " + std::to_string(down) + " in hand isn't seen in " + at + ": " + std::to_string(t != s.scene.things().end() ? clear(t->second) : -1));
                for (const auto &[id, o] : s.scene.things())
                    if (isRow(id) && o.wanted && o.kind == Want::Picture && o.Y - o.S / 2 < l.search.y + l.search.h * .7f && o.Y + o.S / 2 > l.search.y + l.search.h * .3f && l.search.y + l.search.h < l.rows.y + 20 * l.s)
                        check(clear(o) < .25f, "a cover lies on the search, row " + std::to_string(down) + " in " + at + ": " + std::to_string(clear(o)));
                const auto &all = s.scene.things();
                for (const int64_t line : {aboutId, aboutId + 5}) // nor does a song on what is said of the list
                    if (const auto q = all.find(line); q != all.end() && q->second.wanted && clear(q->second) > .3f)
                        for (const auto &[id, o] : all)
                            if (isRow(id) && id % 8 == Name && o.wanted && clear(o) > .4f)
                                check(std::abs(o.Y - q->second.Y) > 26 * l.s, "a song lies on the heading, row " + std::to_string(down) + " in " + at + ": " + std::to_string((o.Y - q->second.Y) / l.s));
                s.key(Qt::Key_Down);
            }
        }
    Stage s(260, 1366, 768);
    s.scene.act({0, Scene::Act::Go, int(Place::Next)});
    s.run(.5);
    for (int i = 0; i < 8; ++i)
        s.key(Qt::Key_Down);
    s.run(1.5);
    const int64_t row = s.scene.inHand()->id / 8 * 8;
    const auto lies = [&](int64_t id) { return s.scene.things().count(id) ? s.scene.things().at(id).Y : -1.f; };
    float was = lies(row);
    s.invented.to(s.invented.at + 1); // it ended
    s.run(2);
    check(s.scene.inHand()->id / 8 * 8 == row && std::abs(lies(row) - was) < 1, "the queue moves for the next song");
    s.scene.act({0, Scene::Act::Go, int(Place::Mine)});
    s.run(.5);
    s.key(Qt::Key_Home);
    s.key(Qt::Key_Return);
    s.run(.5);
    for (int i = 0; i < 6; ++i)
        s.key(Qt::Key_Down);
    s.run(1.5);
    const int64_t liked = s.scene.inHand()->id / 8 * 8;
    was = lies(liked);
    check(!s.invented.songs[5].liked, "it is liked already");
    s.invented.songs[5].liked = true; // above it
    s.invented.tellLikes();
    s.run(1.5);
    check(s.scene.place() == Place::Likes && s.scene.inHand()->id / 8 * 8 == liked && std::abs(lies(liked) - was) < 1, "the likes move for a like from elsewhere");
    // Also near the top, where the row in hand stands higher the fewer lines lie above it.
    for (const auto [w, h] : {std::pair{1902, 1062}, {480, 900}})
        for (const int down : {0, 1, 2, 4})
            for (const Place p : {Place::Next, Place::Likes, Place::Inside}) {
                Stage s(260, w, h);
                s.invented.to(p == Place::Next ? down : 0);
                s.run(1);
                if (p == Place::Next)
                    s.scene.act({0, Scene::Act::Go, int(Place::Next)});
                else {
                    s.key(Qt::Key_Tab);
                    s.run(.5);
                    if (p == Place::Inside)
                        for (int i = 0; i < 20 && !(s.scene.inHand() && s.scene.inHand()->name.startsWith("Driving home")); ++i) {
                            s.key(Qt::Key_Down);
                            s.run(.3);
                        }
                    s.key(Qt::Key_Return);
                    s.run(.5);
                    for (int i = 0; i < down; ++i)
                        s.key(Qt::Key_Down);
                }
                s.run(2);
                const std::string at = std::to_string(int(p)) + " row " + std::to_string(down) + " at " + std::to_string(w);
                const auto y = [&] { return s.scene.things().at(s.scene.inHand()->id / 8 * 8 + Name).Y; };
                if (!s.scene.inHand()) {
                    check(false, "nothing is in hand in " + at);
                    continue;
                }
                const int64_t row = s.scene.inHand()->id / 8 * 8;
                float was = y();
                if (p == Place::Inside && down > 0 && w == 480) { // many at once
                    QList<int> &songs = s.invented.lists[0].songs;
                    songs = QList<int>{101, 102, 103, 104, 105, 106, 107} + songs;
                    s.invented.tellLists();
                    s.run(1.5);
                    check(s.scene.inHand()->id / 8 * 8 == row && std::abs(y() - was) < 1, "it moves for many, " + at + ": " + std::to_string(y() - was));
                }
                for (int more = 0; more < 3; ++more) {
                    if (p == Place::Next)
                        s.invented.to(s.invented.at + 1);
                    else if (down == 0)
                        break; // at the top a new one is seen
                    else if (p == Place::Likes) {
                        const auto first = std::find_if(s.invented.songs.begin(), s.invented.songs.end(), [](const auto &q) { return q.liked; });
                        if (down - more < 1)
                            break;
                        first->liked = false;
                        s.invented.tellLikes();
                    } else {
                        if (down - more < 1)
                            break;
                        s.invented.lists[0].songs.removeFirst();
                        s.invented.tellLists();
                    }
                    s.run(1.5);
                    check(s.scene.inHand() && s.scene.inHand()->id / 8 * 8 == row && std::abs(y() - was) < 1, "it moves by itself, " + at + ": " + std::to_string(y() - was));
                }
                // A hand has it as it always was.
                s.key(Qt::Key_End);
                s.run(2);
                s.key(Qt::Key_Home);
                s.run(2);
                const float top = y();
                s.key(Qt::Key_End);
                s.run(2);
                s.key(Qt::Key_Home);
                s.run(2);
                check(std::abs(y() - top) < 1, "the top isn't where it was, " + at);
            }
    // The keys and the settings are read at once where there is room.
    for (const Place p : {Place::Settings, Place::Keys}) {
        Stage s(260, 1902, 1062);
        s.scene.act({0, Scene::Act::Go, int(p)});
        s.run(2);
        size_t seen = 0;
        for (const auto &[id, t] : s.scene.things())
            seen += isRow(id) && id % 8 == Name && t.wanted && clear(t) > .5f;
        check(seen >= (p == Place::Keys ? 22 : 11), std::to_string(seen) + " lines can be read in " + std::to_string(int(p)));
    }
}

// In every size of a window everything is in it, and nothing lies on something else.
void layouts()
{
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {640, 400}, {700, 1200}, {800, 800}, {960, 540}, {1100, 1000}, {1280, 720}, {1902, 1062}, {2560, 1440}, {3440, 1440}, {5120, 2880}, {1440, 2560}, {400, 1600}})
        for (bool home : {true, false}) {
            const Layout l = layoutOf(float(w), float(h), home);
            const std::string at = std::to_string(w) + "x" + std::to_string(h) + (home ? " at home: " : " beside a list: ");
            const auto in = [&](const world::Box &b, const char *what) { check(b.x >= 0 && b.y >= 0 && b.x + b.w <= w + 1 && b.y + b.h <= h + 1 && b.w > 0 && b.h > 0, at + what + " isn't in it"); };
            in(l.art, "the cover");
            in(l.line, "the line");
            in(l.title, "the title");
            in(l.artist, "the artist");
            in(l.heart, "the heart");
            in(l.rail, "the volume");
            in(l.gear, "the settings");
            in({l.note.x, l.note.y + l.note.h / 2 - l.small, l.note.w, 2 * l.small}, "what is said");
            in(l.search, "the search");
            for (const world::Box &b : l.signs)
                in(b, "a sign");
            const auto over = [](const world::Box &a, const world::Box &b) { return a.y + a.h <= b.y + 6; };
            check(over(l.title, l.artist) && over(l.artist, l.line) && over(l.line, l.signs[Layout::Play]), at + "title, artist, line and signs aren't below each other");
            check(l.title.y >= l.art.y + l.art.h || l.title.x > l.art.x + l.art.w, at + "the title lies on the cover");
            for (size_t i = 1; i < 3; ++i)
                check(l.signs[i].x + l.signs[i].w <= l.signs[i + 1].x + 1, at + "signs lie on each other");
            check(l.signs[Layout::Forth].x + l.signs[Layout::Forth].w <= l.signs[Layout::Shuffle].x + 1 && l.signs[Layout::Repeat].x + l.signs[Layout::Repeat].w <= l.rail.x, at + "signs lie on each other");
            if (home)
                continue;
            in(l.rows, "the list");
            check(l.rows.w > 200 * l.s && (l.folded ? l.rows.y >= l.signs[Layout::Play].y + l.signs[Layout::Play].h - 2 : l.rows.x > l.art.x + l.art.w && l.rows.x > l.rail.x + l.rail.w), at + "no room for a list");
            if (!l.bends)
                continue;
            float right = 0, below = 0;
            for (double away = 0; away < 12; away += .25) {
                const Berth b = bend(l, away);
                right = std::max(right, b.x + b.side / 2);
                below = std::max(below, b.y + b.side / 2);
                if (away >= 2 && b.show > .5f) // the first row's name lies free
                    check(b.y - b.side / 2 > bend(l, 0).y + 215 * l.k || b.x - b.side / 2 > bend(l, 0).x + 125 * l.k, at + "the bend runs over the first one's name");
            }
            check(right <= w + 1 && below + 60 * l.k <= h + 1, at + "the bend leaves the view: " + std::to_string(right) + ", " + std::to_string(below));
        }
}

void hears()
{
    Ear ear;
    int drops = 0;
    for (int i = 0; i < 30 * 60; ++i) { // a minute; quiet from 26 to 30 seconds and then the beat comes back
        const double t = i / 30., b = std::fmod(t, .5), loud = std::fmod(t, 30) > 26 ? .1 : 1;
        ear.hear((.2 + .6 * std::exp(-b * 9)) * loud, .3 * loud, .2 * loud);
        const world::Music m = ear.take();
        drops += m.drop;
        check(m.lively >= 0 && m.lively <= 1, "it hears more than there is");
    }
    check(drops == 1, "it hears " + std::to_string(drops) + " drops");
}

void keys()
{
    Stage s;
    s.key(Qt::Key_Space, " ");
    check(s.asked("toggle").size() == 1, "space doesn't pause");
    s.key(Qt::Key_Right);
    s.key(Qt::Key_Left);
    check(s.asked("next").size() == 1 && s.asked("previous").size() == 1, "the arrows don't change the song");
    s.key(Qt::Key_Up);
    check(s.last("volume", "74"), "up isn't louder");

    for (Place p : {Place::Mine, Place::Next, Place::Words, Place::Settings, Place::Home}) {
        s.key(Qt::Key_Tab);
        s.run(1);
        check(s.scene.place() == p, "tab goes elsewhere");
        check(p == Place::Home || (s.scene.inHand() && !s.scene.inHand()->name.isEmpty()), "no row is in hand at " + std::to_string(int(p)));
    }
    s.key(Qt::Key_Backtab);
    check(s.scene.place() == Place::Settings, "back tab");
    s.key(Qt::Key_End); // Afloat itself, the shortcuts, and before them this one
    s.key(Qt::Key_Up);
    s.key(Qt::Key_Up);
    s.key(Qt::Key_Return);
    check(s.last("autoplay", "false"), "enter doesn't change a setting");
    // Starting at login is there only where it can.
    const auto starts = [&]() -> const Scene::Spot * {
        for (const Scene::Spot &q : s.scene.spots())
            if (q.name.startsWith("Start at login"))
                return &q;
        return nullptr;
    };
    s.key(Qt::Key_End);
    s.key(Qt::Key_Up);
    s.run(1);
    check(!starts() && s.scene.inHand()->name == "Keyboard shortcuts, show", "it could start at login without being installed");
    s.invented.starts = "off";
    s.invented.tellNow();
    s.run(.5);
    s.key(Qt::Key_End);
    s.key(Qt::Key_Up);
    s.key(Qt::Key_Up);
    s.run(1);
    check(starts() && s.scene.inHand()->name == "Start at login, off", "there is no way to have it start at login");
    s.key(Qt::Key_Return);
    s.run(.5);
    check(s.last("starts", "true") && s.scene.inHand()->name == "Start at login, on", "it doesn't start at login");

    s.key(Qt::Key_Escape);
    s.key(Qt::Key_Tab);
    s.run(.5);
    check(s.scene.inHand() && s.scene.inHand()->name.startsWith("Likes, "), "the likes aren't the first of one's music");
    s.key(Qt::Key_Return);
    s.run(.5);
    check(s.scene.place() == Place::Likes, "the likes don't open");
    s.key(Qt::Key_Down);
    s.key(Qt::Key_Down);
    s.run(.5);
    s.key(Qt::Key_Return);
    check(s.last("play", "\"n\":2") && s.invented.at == 2 && s.player.queue().size() > 200, "enter doesn't play the row in hand");
    s.key(Qt::Key_End);
    s.run(1);
    check(s.scene.inHand() && s.scene.inHand()->n == s.player.likes().size() - 1, "end isn't the end");

    s.key(Qt::Key_Escape); // the lists
    s.key(Qt::Key_Down); // what was played
    s.key(Qt::Key_Down);
    s.run(.5);
    s.key(Qt::Key_Return);
    s.run(.5);
    check(s.scene.place() == Place::Inside && s.scene.inHand(), "a list doesn't open");
    s.key(Qt::Key_Return);
    s.run(.1);
    check(s.invented.queue == s.invented.lists[0].songs, "a list doesn't play");
    s.key(Qt::Key_Escape);
    check(s.scene.place() == Place::Mine, "escape doesn't go back to the lists");
    s.key(Qt::Key_Escape);
    check(s.scene.place() == Place::Home, "escape doesn't go home");
    s.key(Qt::Key_Slash, "/");
    check(s.scene.place() == Place::Mine, "/ doesn't open one's music");
    s.key(Qt::Key_Escape);
    check(!s.scene.key(Qt::Key_F9, {}) && !s.scene.key(Qt::Key_Backspace, "\b"), "it takes keys that aren't for it");
}

void looks()
{
    Stage s;
    s.scene.write("s");
    s.scene.write("un");
    check(s.scene.place() == Place::Search && s.last("find", "\"sun\"") && s.asked("search").isEmpty(), "letters don't look here first");
    s.run(1);
    check(s.asked("search").size() == 1, "the sources are asked " + std::to_string(s.asked("search").size()) + " times");
    s.scene.write(" ");
    s.scene.write("x");
    s.key(Qt::Key_Backspace);
    s.key(Qt::Key_Backspace);
    check(s.last("find", "\"sun\""), "backspace");
    QThread::msleep(400);
    s.run(1);
    check(s.scene.inHand(), "nothing is found");
    s.key(Qt::Key_Return);
    s.run(.1);
    check(s.asked("playnow").size() == 1 && s.invented.songs[s.invented.queue[s.invented.at]].title.contains("Sun"), "enter doesn't play what was found");
    s.key(Qt::Key_Space, " ");
    check(s.asked("toggle").isEmpty() && s.last("find", "\"sun \""), "a space in a search pauses");
    s.key(Qt::Key_Escape);
    check(s.scene.place() == Place::Home, "escape doesn't end the search");

    s.scene.input({}, "に");
    s.run(.3);
    check(s.scene.place() == Place::Search && !s.last("find", "に") && s.scene.caret().x > 10, "letters that aren't settled are looked for");
    s.scene.input({}, {});
    check(s.scene.place() == Place::Home, "letters given up leave the search open");
    s.scene.input({}, "にほ");
    s.scene.input("日本", {});
    check(s.last("find", "日本"), "settled letters aren't looked for");
    s.key(Qt::Key_Backspace);
    s.scene.write("🎵");
    s.key(Qt::Key_Backspace);
    check(s.last("find", "\"日\""), "half a sign is left");
    s.key(Qt::Key_Backspace);
    check(s.scene.place() == Place::Home, "an empty search stays open");

    s.scene.write("  \n soundcloud.com/someone\nmore ");
    s.run(1);
    QThread::msleep(400);
    s.run(.3);
    s.key(Qt::Key_Return);
    check(s.last("profile", "https://soundcloud.com/someone\""), "a profile isn't read");
    s.run(.2);
    check(s.scene.place() == Place::Likes, "what was read isn't shown");

    // Its likes come first. The lists can take minutes, and nobody is torn away from another search when they are there.
    s.invented.reads = false;
    const auto ask = [&] {
        s.scene.write("soundcloud.com/another");
        s.run(1);
        QThread::msleep(400);
        s.run(.3);
        s.key(Qt::Key_Return);
        s.run(.2);
    };
    ask();
    check(s.scene.place() == Place::Search, "nothing is read yet");
    s.invented.songs[3].liked = !s.invented.songs[3].liked;
    s.invented.tellLikes();
    s.run(.2);
    check(s.scene.place() == Place::Search, "a like by hand is taken for the profile's");
    for (auto &song : s.invented.songs)
        song.liked = true;
    s.invented.tellLikes();
    s.run(.2);
    check(s.scene.place() == Place::Likes, "the likes aren't shown before the lists are read");
    s.scene.write("silver");
    s.run(.2);
    s.invented.songs[3].liked = !s.invented.songs[3].liked;
    s.invented.tellLikes();
    s.run(.2);
    check(s.scene.place() == Place::Search, "a like takes one out of a search");
    s.invented.say({{"read", QJsonObject{{"text", "Read 2 likes and 1 list"}, {"ok", true}}}});
    s.run(.2);
    check(s.scene.place() == Place::Search, "a profile that was read takes one out of a search");
}

// Nothing plays yet: whoever comes for the first time finds where to write, and is asked for nothing before.
void arrives()
{
    using Act = Scene::Act;
    const auto wait = [](Stage &s, int ms = 300) { s.wait(ms); }; // for what the player answers in its own time
    const auto askBoth = [](Stage &s) {
        s.scene.write("nothing is called so");
        s.wait(5000, [&] { return s.spot(Act::AddAll); });
        check(s.spot(Act::AddAll), "the question about both sources never appeared");
    };
    const auto named = [](Stage &s, const QString &name) -> const Scene::Spot * { // one of the names, wherever they lie
        for (const Scene::Spot &q : s.scene.spots())
            if ((q.act == Act::Row || q.act == Act::Origin) && q.name.startsWith(name))
                return &q;
        return nullptr;
    };
    const auto coloured = [](Stage &s) { // in the song's colour, which says: press this, or mend this
        int n = 0;
        for (const auto &[id, x] : s.scene.things())
            n += x.wanted && x.kind == Want::Word && x.V > .1f && x.r - x.b > .15f;
        return n;
    };
    const auto lies = [](Stage &s, const std::string &where) { // whole, and on nothing else
        const auto &all = s.scene.spots();
        for (const Scene::Spot &q : all) {
            if (q.name.isEmpty() || (q.act == Act::Row && s.scene.place() != Place::Home) || q.act == Act::LikeRow || q.act == Act::MoreRow || (q.act == Act::Give && isRow(q.id)) || q.act == Act::PlayAll)
                continue;
            check(q.box.x >= -1 && q.box.y >= -1 && q.box.x + q.box.w <= float(s.w) + 31 && q.box.y + q.box.h <= float(s.h) + 4, q.name.toStdString() + " lies outside" + where);
            for (const Scene::Spot &o : all)
                if (o.id != q.id && !o.name.isEmpty() && o.act != Act::LikeRow && o.act != Act::MoreRow && !(o.act == Act::Give && isRow(o.id)) && o.act != Act::PlayAll)
                    check(o.box.y + o.box.h < q.box.y + 5 || o.box.y > q.box.y + q.box.h - 5 || o.box.x > q.box.x + q.box.w - 2 || q.box.x > o.box.x + o.box.w - 2, o.name.toStdString() + " lies on " + q.name.toStdString() + where);
        }
        for (const auto &[id, x] : s.scene.things())
            if (x.wanted && x.kind == Want::Word && x.V > .5f && x.D < .1f && !isRow(id))
                check(x.X >= -2 && x.X + x.S * x.aspect <= float(s.w) + 12 && x.Y < float(s.h), "a word goes out: " + std::to_string(id) + where);
    };

    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1024, 640}, {1100, 700}, {1280, 720}, {1366, 768}, {1902, 1062}, {2560, 1440}}) {
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h);
        Stage s(60, w, h);
        s.silent();
        s.invented.tellSources("file", {{"trouble", "There are no songs in it."}, {"songs", 0}});
        s.run(5);
        const Scene::Spot *field = s.spot(Act::Type);
        const bool names = named(s, "SoundCloud");
        check(field && field->name == "Search for a song" && s.scene.things().contains(playsId), "it isn't said what to do" + where);
        check(std::any_of(s.scene.spots().begin(), s.scene.spots().end(), [](const Scene::Spot &x) { return x.name == "Enter plays it."; }), "whoever hears it isn't told what plays" + where);
        check(field && s.scene.caret().x >= field->box.x - 1 && s.scene.caret().x < field->box.x + 30 && s.scene.caret().y >= field->box.y - 12 && s.scene.caret().y < field->box.y + field->box.h, "one doesn't write there" + where);
        check(s.goesTo() == "What you search for goes to SoundCloud and YouTube." && !coloured(s), "it isn't said where that goes, or something wants to be pressed" + where);
        check(!s.spot(Act::SignIn) && !s.spot(Act::Connect) && !named(s, "Home server"), "it wants something of whoever comes" + where);
        check(names ? named(s, "Your music")->name == "Your music" && named(s, "SoundCloud")->name == "SoundCloud" && named(s, "YouTube")->name == "YouTube" && named(s, "More") && s.scene.threads() == 4 && !s.scene.loose()
                    : named(s, "Where the music comes from") != nullptr, "the names aren't there, or say more than that" + where);
        check(names || w < 1000, "the names aren't there though there is room" + where);
        lies(s, " at the start" + where);
        s.key(Qt::Key_Return);
        check(s.scene.place() == Place::Home && !s.scene.inHand(), "enter alone does something" + where);

        // It is written there, by the keys or an input method, and what is found is played.
        s.scene.input({}, "slow");
        s.run(.3);
        check(s.scene.place() == Place::Search, "an input method doesn't get there" + where);
        s.scene.input("slow", {});
        wait(s, 500);
        check(s.scene.inHand() && s.scene.inHand()->name.contains("Slow"), "nothing is found" + where);
        const bool beside = named(s, "YouTube") && named(s, "YouTube")->act == Act::Origin;
        check(beside == (w >= 720 && h > 380), "the names don't stay beside what is found" + where);
        lies(s, " in the search" + where);
        const float before = s.scene.inHand() ? s.scene.inHand()->box.y : 0, writes = s.scene.caret().y;
        s.key(Qt::Key_Return);
        wait(s);
        s.run(2);
        check(s.asked("playnow").size() == 1 && !s.scene.name().isEmpty() && s.scene.name() != "Afloat" && s.scene.place() == Place::Search, "it isn't played" + where);
        check(s.scene.inHand() && std::abs(s.scene.inHand()->box.y - before) < 2 && std::abs(s.scene.caret().y - writes) < 1, "what was found moves when the song begins" + where);
        check(!named(s, "YouTube") && !s.spot(Act::Origin), "the names lie over the song" + where);
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.place() == Place::Home && !s.spot(Act::Type) && !s.scene.threads() && s.spot(Act::Toggle), "the song isn't there" + where);
    }

    // Each name leads somewhere, by hand and by the keys, and from there back; from one page to the next, too.
    Stage s(60, 1366, 768);
    s.silent();
    for (const auto &[name, to] : {std::pair{"Your music", Place::Mine}, {"SoundCloud", Place::Who}, {"YouTube", Place::Source}, {"More", Place::Sources}})
        for (const bool hand : {true, false}) {
            const std::string where = std::string(": ") + name + (hand ? " by hand" : " by the keys");
            if (hand)
                s.press(named(s, name), name);
            else {
                for (int i = 0; i < 6 && !(s.scene.inHand() && s.scene.inHand()->name.startsWith(name)); ++i) {
                    s.key(Qt::Key_Down);
                    s.run(.2);
                }
                s.key(Qt::Key_Return);
            }
            s.run(1);
            check(s.scene.place() == to, "it leads elsewhere" + where);
            hand && s.spot(Act::Return) ? s.press(Act::Return) : s.key(Qt::Key_Escape);
            s.run(1);
            check(s.scene.place() == Place::Home && s.spot(Act::Type), "it doesn't lead back" + where);
        }
    s.key(Qt::Key_Up);
    s.run(.2);
    check(s.scene.inHand() && s.scene.inHand()->name.startsWith("More"), "up isn't the last one");
    s.key(Qt::Key_Home);
    s.run(.2);
    check(s.scene.inHand() && s.scene.inHand()->name == "Your music", "the key Home isn't the first one");
    for (const char *name : {"SoundCloud", "YouTube", "Your music", "SoundCloud", "YouTube", "SoundCloud"}) {
        s.press(named(s, name), name);
        s.run(.5);
    }
    s.scene.write("slow");
    s.run(.5);
    int steps = 0;
    for (; steps < 6 && s.scene.place() != Place::Home; ++steps) {
        s.key(Qt::Key_Escape);
        s.run(.3);
    }
    check(steps < 5, "one goes round and round from page to page");
    s.press(Act::Type);
    s.run(.3);
    check(s.scene.place() == Place::Home, "to press where one writes leads away");
    s.press(s.spot(Act::Go, int(Place::Settings)), "the settings");
    s.run(1);
    s.press(Act::Up);
    s.run(1);
    check(s.scene.place() == Place::Home && s.spot(Act::Type), "the name doesn't lead back to the start");

    // What is wrong there is said, and only that.
    s.invented.tellSources("youtube", {{"on", false}});
    s.run(1);
    check(named(s, "YouTube")->name == "YouTube" && s.scene.loose() == 1 && !coloured(s), "one that was turned off isn't loose, or wants something");
    s.invented.tellSources("file", {{"trouble", "The folder isn't there, or can't be opened. Its songs stay in the list."}, {"chosen", true}});
    s.run(1);
    const int64_t gone = named(s, "Your music")->id / 8 * 8;
    check(named(s, "Your music")->name.contains("The folder isn't there") && coloured(s), "it isn't said that the folder is gone");
    check(s.scene.things().contains(gone + Below) && s.scene.things().at(gone + Below).Y - s.scene.things().at(gone + Name).Y > .6f * s.scene.things().at(gone + Name).letters, "what is wrong lies on its name");
    s.invented.tellSources("file", {{"trouble", ""}, {"chosen", false}});
    s.invented.tellSources("youtube", {{"on", true}});

    // SoundCloud's page: what is written there is a song, until one wants to say who one is. Beside a song, too.
    for (const bool song : {false, true}) {
        const std::string where = song ? " beside a song" : "";
        Stage s(60, 1366, 768);
        if (!song)
            s.silent();
        s.scene.act({0, Act::Connect});
        s.run(1);
        s.scene.write("slow");
        wait(s, 500);
        check(s.scene.place() == Place::Search && s.asked("people").isEmpty() && s.last("search", "slow") && s.scene.inHand(), "a song is taken for somebody" + where);
        s.key(Qt::Key_Escape);
        s.run(.5);
        check(s.scene.place() == Place::Who && s.speech().contains("without an account"), "it doesn't lead back to the page" + where);
        const auto had = s.asked("find").size();
        s.press(Act::Profile);
        s.run(.5);
        check(s.speech().startsWith("Type your name on SoundCloud") && !s.spot(Act::SignIn), "it isn't said what to write" + where);
        s.scene.write("ana");
        wait(s, 500);
        check(s.scene.place() == Place::Who && s.last("people", "ana") && s.asked("find").size() == had && s.row("Ana Fairwater"), "nobody is looked for" + where);
        s.key(Qt::Key_Escape);
        s.run(.8);
        check(s.scene.place() == Place::Who && s.spot(Act::SignIn) && !s.row("Ana Fairwater"), "one can't change one's mind" + where);
        s.press(Act::Profile);
        s.run(.7);
        s.press(Act::CallOff);
        s.run(.5);
        check(s.scene.place() == Place::Who && s.spot(Act::Profile), "nor by hand" + where);
        s.key(Qt::Key_Escape);
        check(s.scene.place() == Place::Home, "the page doesn't lead back" + where);
        check(s.asked("profile").isEmpty(), "somebody's likes are fetched" + where);
    }

    // Nothing is fetched from anywhere before that was said and answered.
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1024, 640}, {1366, 768}, {2560, 1440}}) {
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h);
        Stage s(60, w, h);
        s.invented.adding = 60; // they come when the test says so
        s.invented.bare();
        s.silent();
        check(s.goesTo() == "What you search for stays on this computer." && !coloured(s) && s.asked("addsource").isEmpty(), "it asks before anything is looked for" + where);
        askBoth(s);
        const QString text = s.speech();
        check(text.contains("Look for “nothing is called so” on SoundCloud and YouTube?") && text.contains("fetches a small program for each from example.org") && text.contains("What you search for then goes to SoundCloud and YouTube."), "it isn't said what a yes means: " + text.toStdString() + where);
        check(s.spot(Act::AddAll) && s.spot(Act::AddAll)->name == "Yes, both" && (s.spot(Act::AddOne) || h < 400) && s.spot(Act::NotNow), "there is no answer to give" + where);
        lies(s, " with the question" + where);
        for (int i = 0; i < 40; ++i) { // held down where nothing tells that from presses
            s.key(Qt::Key_Return);
            s.run(.05);
        }
        for (const double first : {.3, .66, 1.5}) { // and where it does, however late the first repeat comes
            s.run(1);
            s.scene.act({0, Act::Ask}); // none is in hand
            s.key(Qt::Key_Return);
            check(s.scene.inHand() && s.scene.inHand()->name == "Yes, both" && s.asked("addsource").isEmpty(), "enter doesn't take the first one in hand" + where);
            s.run(first);
            for (int i = 0; i < 30; ++i) {
                s.key(Qt::Key_Return, {}, true);
                s.run(.04);
            }
        }
        check(s.asked("addsource").isEmpty() && s.scene.inHand() && s.scene.inHand()->name == "Yes, both", "enter that is held is a yes" + where);
        s.key(Qt::Key_Up);
        const auto asked = s.asked("search").size();
        s.press(Act::AddAll);
        check(s.asked("addsource").size() == 2 && s.speech().contains("Adding SoundCloud and YouTube…") && !s.spot(Act::AddAll), "they aren't added" + where);
        s.invented.came("soundcloud");
        s.invented.came("youtube");
        wait(s);
        wait(s);
        check(s.asked("search").size() > asked && s.last("search", "nothing is called so") && !s.spot(Act::AddAll) && !s.speech().contains("Look for"), "it isn't looked for there by itself" + where);
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.goesTo() == "What you search for goes to SoundCloud and YouTube.", "it isn't said that a search goes there now" + where);
    }

    // By the keys alone: one takes it in hand, another one says yes.
    Stage hand(60, 1366, 768);
    hand.invented.adding = .1;
    hand.invented.bare();
    hand.silent();
    askBoth(hand);
    hand.key(Qt::Key_Return);
    hand.run(1);
    check(hand.asked("addsource").isEmpty(), "one enter is a yes");
    check(hand.scene.inHand() && hand.scene.inHand()->name == "Yes, both", "the first enter didn't select both sources");
    hand.key(Qt::Key_Return);
    check(hand.asked("addsource").size() == 2, "the keys can't say yes");

    // One alone, or not now: that holds, and there is a way back.
    for (const bool one : {true, false}) {
        Stage s(60, 1366, 768);
        s.invented.adding = .1;
        s.invented.bare();
        s.silent();
        askBoth(s);
        one ? s.press(s.spot(Act::AddOne), "only one") : s.press(Act::NotNow);
        wait(s);
        wait(s);
        check(s.asked("addsource") == (one ? QStringList{R"({"do":"addsource","text":"soundcloud"})"} : QStringList()), "the wrong one is added");
        for (int i = 0; i < 2; ++i) {
            check(!s.spot(Act::AddAll) && s.spot(Act::Ask) && s.speech().contains(one ? "YouTube isn't searched" : "SoundCloud and YouTube aren't searched"), "it is asked again, or not said what isn't searched: " + s.speech().toStdString());
            s.scene.write(" either");
            wait(s, 500);
        }
        s.press(Act::Ask);
        s.run(1);
        check(s.spot(Act::AddAll) && s.spot(Act::AddAll)->name == (one ? "Yes" : "Yes, both"), "there is no way back to the question");
    }

    // Something is found here: it isn't in the way, and the last row leads to it.
    Stage own(60, 1366, 768);
    own.invented.adding = .1;
    own.invented.bare();
    own.silent();
    own.scene.write("slow");
    wait(own, 500);
    check(own.scene.inHand() && own.scene.inHand()->name.contains("Slow") && !own.spot(Act::AddAll) && own.row("Look on SoundCloud and YouTube, too"), "what is here isn't shown, or nothing leads further");
    own.press(own.row("Look on"), "further");
    own.run(1);
    check(own.asked("addsource").isEmpty() && own.speech().startsWith("Look for “slow”") && !own.speech().contains("Nothing by that name"), "it isn't asked: " + own.speech().toStdString());
    own.key(Qt::Key_Escape);
    own.run(.5);
    check(own.scene.place() == Place::Search && own.row("Look on"), "escape doesn't lead back to what was found");
    own.press(own.row("Look on"), "further");
    own.run(1);
    own.press(Act::NotNow);
    own.run(.5);
    check(!own.row("Look on") && own.scene.inHand(), "not now doesn't hold");

    // One of them comes, the other doesn't: that is said too.
    Stage half(60, 1366, 768);
    half.invented.adding = 60;
    half.invented.bare();
    half.silent();
    half.scene.write("slow");
    wait(half, 500);
    half.press(half.row("Look on"), "further");
    half.run(1);
    half.press(Act::AddAll);
    half.invented.came("soundcloud");
    half.invented.refuses = "YouTube isn't added: nothing usable came from there.";
    half.invented.came("youtube");
    half.run(.8);
    const auto &things = half.scene.things();
    check(std::any_of(things.begin(), things.end(), [](const auto &t) { return t.first >= saidId && t.first < saidId + 90; }), "it isn't said that one didn't come");
    wait(half, 500);
    check(half.scene.inHand() && half.row("Look on YouTube too"), "nothing leads to the other one any more");

    // In vain: why, and again. Whoever turned one off isn't asked.
    Stage vain(60, 1366, 768);
    vain.invented.adding = .1;
    vain.invented.bare();
    vain.invented.refuses = "It isn't added: nothing usable came from there.";
    vain.silent();
    askBoth(vain);
    vain.press(Act::AddAll);
    wait(vain);
    wait(vain);
    check(vain.speech().contains(vain.invented.refuses) && vain.spot(Act::AddAll) && vain.spot(Act::AddAll)->name == "Try again", "it isn't said why, or there is no other try: " + vain.speech().toStdString());
    vain.press(Act::NotNow);
    vain.run(.5);
    for (int i = 0; i < 2; ++i) {
        check(!vain.spot(Act::AddAll) && vain.spot(Act::Ask) && vain.speech().contains("aren't searched") && !vain.speech().contains(vain.invented.refuses), "not now doesn't hold where it was in vain: " + vain.speech().toStdString());
        vain.scene.write(" at all");
        wait(vain, 500);
    }
    vain.press(Act::Ask);
    vain.run(.5);
    check(vain.speech().contains(vain.invented.refuses) && vain.spot(Act::AddAll), "there is no way back to another try: " + vain.speech().toStdString());
    vain.invented.refuses.clear();
    vain.press(Act::AddAll);
    wait(vain);
    wait(vain);
    check(vain.asked("addsource").size() == 4 && !vain.spot(Act::AddAll), "another try doesn't add them");
    for (const char *id : {"soundcloud", "youtube"})
        vain.invented.tellSources(id, {{"on", false}});
    vain.scene.write(" either");
    wait(vain, 500);
    check(!vain.spot(Act::AddAll) && !vain.spot(Act::Ask) && !vain.speech().contains("Look for"), "whoever turned them off is asked");
}

void many() // names, more than there is room for
{
    for (const auto [w, h] : {std::pair{700, 1200}, {1024, 640}, {1366, 768}, {2560, 1440}}) {
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h);
        Stage s(60, w, h);
        for (int i = 0; i < 25; ++i)
            s.invented.from_ << QJsonObject{{"id", QString("more%1").arg(i)}, {"name", i == 1 ? QString("A source with a name that goes on and on, far longer than others") : QString("Source %1").arg(i)}, {"on", true}};
        s.silent();
        s.invented.tellSources();
        s.run(1);
        for (const bool search : {false, true}) {
            if (search) {
                s.scene.write("slow");
                s.run(1);
                if (w < 720)
                    break;
            }
            float under = 0;
            const Scene::Spot *last = nullptr;
            for (const Scene::Spot &q : s.scene.spots())
                if (q.act == (search ? Scene::Act::Origin : Scene::Act::Row)) {
                    check(q.box.y >= under - 3 && q.box.y + q.box.h <= float(h), q.name.toStdString() + " lies outside or on another" + where);
                    under = q.box.y + q.box.h;
                    last = &q;
                }
            check(last && last->name.startsWith("More"), "nothing leads to the others" + where);
        }
    }
}

// Whoever has nothing here yet finds out by themselves how their likes come here.
void connects()
{
    const auto answered = [](Stage &s) {
        s.run(1);
        QThread::msleep(150);
        s.run(.6);
    };
    Stage s(0);
    s.run(1);
    check(s.row("SoundCloud") && s.row("SoundCloud")->name == "SoundCloud", "the start doesn't name SoundCloud, or wants something");
    for (Place p : {Place::Home, Place::Mine}) { // by hand and by key
        for (const bool hand : {true, false}) {
            s.run(1);
            if (p == Place::Home && hand)
                s.press(s.row("SoundCloud"), "SoundCloud");
            else if (hand)
                s.press(Scene::Act::Connect);
            else {
                if (p == Place::Home) { // among the sources
                    s.key(Qt::Key_Home);
                    s.key(Qt::Key_Down);
                }
                s.key(Qt::Key_Return);
            }
            check(s.scene.place() == Place::Who, "no way to SoundCloud from " + std::to_string(int(p)));
            s.key(hand ? Qt::Key_Escape : Qt::Key_Backspace);
            check(s.scene.place() == p, "it doesn't go back");
        }
        s.key(Qt::Key_Tab);
    }
    s.key(Qt::Key_Escape);
    s.key(Qt::Key_Return);
    check(s.scene.place() == Place::Home, "enter alone opens something at the start");
    s.run(1);
    s.press(s.row("SoundCloud"), "SoundCloud");
    s.run(1);
    s.key(Qt::Key_Return);
    s.key(Qt::Key_Return);
    s.press(Scene::Act::Profile);
    s.key(Qt::Key_Return);
    s.key(Qt::Key_Backspace);
    check(s.scene.place() == Place::Who && s.asked("people").isEmpty(), "nobody is looked for, or it closes when nothing is written");
    s.scene.write("ana");
    s.run(.2);
    check(s.scene.place() == Place::Who && s.asked("find").isEmpty() && s.asked("people").isEmpty(), "a name is looked for among the songs, or before the hand rests");
    answered(s);
    check(s.asked("people").size() == 1 && s.asked("search").isEmpty(), "a name isn't looked for once");
    check(s.scene.inHand() && s.scene.inHand()->name.startsWith("Ana Fairwater, 214 likes") && s.scene.inHand()->name.contains("3 playlists"), "nobody is found");
    check(s.spot(Scene::Act::Row, 1) && s.spot(Scene::Act::Row, 1)->name.contains("no likes") && s.spot(Scene::Act::Row, 2)->name.contains("1 like "), "what one has isn't said");
    check(!s.spot(Scene::Act::LikeRow) && !s.spot(Scene::Act::MoreRow), "people can be liked or played");

    // It can't be read: they are there again.
    s.invented.well = false;
    s.press(Scene::Act::Row, 2);
    s.run(.5);
    check(s.last("profile", "\"person:2\"") && s.scene.place() == Place::Who && s.scene.inHand(), "those found are gone after a failure");
    // Enter doesn't wait, and never takes one of those found for another name.
    s.invented.well = true;
    s.invented.reads = false;
    s.scene.write("t");
    s.key(Qt::Key_Return);
    check(s.asked("people").size() == 2 && s.asked("profile").size() == 1, "enter takes somebody else");
    s.key(Qt::Key_Return);
    check(s.asked("people").size() == 2 && s.asked("profile").size() == 1, "enter takes somebody before the answer is there");
    QThread::msleep(150);
    s.run(.5);
    s.key(Qt::Key_Return);
    s.run(.3);
    check(s.last("profile", "\"person:3\"") && !s.scene.inHand(), "enter doesn't take the one in hand");
    s.key(Qt::Key_Return);
    check(s.asked("profile").size() == 2, "it is asked for twice");
    s.invented.say({{"read", QJsonObject{{"text", "Read 2 likes and 1 list"}, {"ok", true}}}});
    s.run(.5);
    check(s.scene.place() == Place::Mine && !s.spot(Scene::Act::Connect), "one's music aren't shown, or it still wants to connect");

    // How far the reading is stands there till it is over, and what is there already can be used.
    const auto told = [&] {
        s.run(8); // whatever else was said is gone
        return s.scene.things().contains(readsId);
    };
    check(!told(), "it reads and nobody waits for it");
    for (const char *what : {"likes", "playlists", "mixes"}) {
        s.invented.say({{"reading", QJsonObject{{"what", what}, {"at", 3}, {"of", 12}}}});
        check(told(), std::string("nothing says that it reads the ") + what);
    }
    s.invented.say({{"reading", QJsonObject{{"what", ""}}}});
    check(!told(), "it goes on saying that it reads");

    // The way to sign in under one's music is written whole at every size, in hand or not.
    {
        Stage any(260);
        any.key(Qt::Key_Tab);
        any.run(1);
        const QString way = "Sign in to SoundCloud";
        for (const bool last : {false, true}) {
            if (last)
                any.key(Qt::Key_End);
            for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1024, 640}, {1100, 1000}, {1200, 640}, {1280, 760}, {1300, 900}, {1366, 768}, {1366, 1000}, {1902, 1062}, {2560, 1440}}) {
                any.scene.resize(w, h);
                any.run(1);
                const Scene::Spot *row = nullptr;
                for (const Scene::Spot &q : any.scene.spots())
                    if (q.act == Scene::Act::Row && q.name.startsWith(way))
                        row = &q;
                const std::string where = std::to_string(w) + "x" + std::to_string(h);
                if (!row && !last)
                    continue; // further down
                if (!row)
                    return check(false, "no way to sign in at " + where);
                const auto t = any.scene.things().find(row->id / 8 * 8 + Name);
                if (t == any.scene.things().end())
                    continue;
                const float scale = t->second.h / Inks::height;
                check(t->second.w / scale >= wide(way, {Face::Serif, t->second.letters / 1.4f / scale, 500, false, .015f}), "the way to sign in is cut at " + where);
                check(t->second.x + t->second.w <= float(w), "the way to sign in goes out at " + where);
            }
        }
    }

    // Also where there is little room it says all of it.
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {900, 380}, {1902, 1062}}) {
        Stage small(260, w, h);
        small.run(1);
        for (const auto &[what, text] : {std::pair{"likes", "Reading your likes…"}, {"playlists", "Reading your playlists, 199 of 200"}, {"mixes", "Reading your mixes, 41 of 42"}}) {
            small.invented.say({{"reading", QJsonObject{{"what", what}, {"at", QString(what) == "likes" ? 0 : QString(what) == "mixes" ? 40 : 198}, {"of", QString(what) == "likes" ? 0 : QString(what) == "mixes" ? 42 : 200}}}});
            small.run(8);
            const auto t = small.scene.things().find(readsId);
            const std::string where = std::string(text) + " at " + std::to_string(w) + "x" + std::to_string(h);
            if (t == small.scene.things().end())
                return check(false, "it isn't said: " + where);
            const float scale = t->second.h / Inks::height;
            check(t->second.w / scale >= wide(text, {Face::Small, t->second.letters / 1.4f / scale}), "cut: " + where);
        }
    }

    // In the settings one sees who it is, and lets go again.
    for (int i = 0; i < 3; ++i)
        s.key(Qt::Key_Tab);
    s.run(1);
    check(s.scene.place() == Place::Settings && s.scene.inHand()->name == "Sources, 3 of 3 on", "the settings don't lead to the sources");
    s.key(Qt::Key_Return);
    s.run(.5);
    s.key(Qt::Key_Down);
    s.run(.1);
    check(s.scene.place() == Place::Sources && s.scene.inHand() && s.scene.inHand()->name == "SoundCloud, on, Ana Fairwater", "the sources don't say who");
    s.key(Qt::Key_Return);
    s.run(1);
    s.invented.reads = true;
    s.press(Scene::Act::Disconnect);
    s.run(1);
    check(s.last("profile", "\"off\"") && s.scene.place() == Place::Who && !s.spot(Scene::Act::Disconnect), "one can't let go");
    s.key(Qt::Key_Escape);
    s.run(1);
    check(s.scene.place() == Place::Sources && s.scene.inHand() && s.scene.inHand()->name == "SoundCloud, on, sign in for your likes", "the sources still say who");
    s.key(Qt::Key_Escape);
    check(s.scene.place() == Place::Settings, "the sources don't lead back");

    // Who isn't connected finds the way among their music too, also when there is some.
    s.invented.say({{"lists", QJsonArray{QJsonObject{{"id", "own"}, {"title", "Mine"}, {"keys", QJsonArray{}}}}}});
    s.key(Qt::Key_Escape);
    s.key(Qt::Key_Tab);
    s.run(1);
    s.key(Qt::Key_End);
    s.run(1);
    check(s.scene.place() == Place::Mine && s.scene.inHand() && s.scene.inHand()->name.startsWith("Sign in to SoundCloud"), "one's music doesn't say how to sign in");
    s.key(Qt::Key_Return);
    check(s.scene.place() == Place::Who, "it leads nowhere");

    // The keys do it too, but Enter alone doesn't.
    s.name("ana");
    s.key(Qt::Key_Return);
    answered(s);
    s.key(Qt::Key_Return);
    s.run(1);
    check(s.scene.place() == Place::Mine && !s.player.now().profile.isEmpty(), "it doesn't connect again");
    s.scene.act({0, Scene::Act::Connect});
    s.run(.5);
    const auto offs = s.asked("profile").size();
    s.key(Qt::Key_Return);
    check(s.asked("profile").size() == offs, "enter alone lets go");
    for (int i = 0; i < 3; ++i)
        s.key(Qt::Key_Down);
    s.run(.2);
    check(s.scene.inHand() && s.scene.inHand()->name == "Disconnect", "the keys don't get to it");
    s.key(Qt::Key_Return);
    check(s.asked("profile").size() == offs + 1 && s.last("profile", "\"off\""), "the keys can't let go");
    s.run(.5);

    // One letter isn't looked for by itself. What failed is asked again.
    s.name("q");
    s.run(1);
    check(!s.scene.inHand() && s.asked("people").size() == 3, "one letter is looked for");
    s.scene.write("qq");
    s.key(Qt::Key_Return);
    answered(s);
    s.key(Qt::Key_Return);
    check(s.asked("people").size() == 5, "enter doesn't ask again");
    s.key(Qt::Key_Escape);

    // Whoever read has gone: nobody waits for it any more.
    s.invented.reads = false;
    s.name("ana");
    s.key(Qt::Key_Return);
    answered(s);
    s.invented.well = false;
    s.key(Qt::Key_Return);
    s.run(.3);
    s.key(Qt::Key_Escape);
    while (s.scene.place() != Place::Mine)
        s.key(Qt::Key_Tab);
    s.run(1);
    check(!s.spot(Scene::Act::Connect), "it is still being read");
    s.invented.leave();
    s.run(.5);
    s.player.open(s.invented.socket());
    s.run(1);
    check(s.spot(Scene::Act::Connect), "it is waited for though whoever read has gone");
    s.invented.reads = s.invented.well = true;

    // In every size nothing to press lies outside.
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {1280, 720}, {2560, 1440}}) {
        s.scene.resize(w, h);
        for (Place p : {Place::Home, Place::Mine}) {
            while (s.scene.place() != p)
                s.key(Qt::Key_Tab);
            s.run(1);
            const Scene::Spot *q = s.spot(Scene::Act::Connect);
            q = q ? q : s.row("SoundCloud"); // they have names where there is room
            q = q ? q : s.row("Where the music comes from");
            check(q && q->box.x >= 0 && q->box.y >= 0 && q->box.x + q->box.w <= float(w) && q->box.y + q->box.h <= float(h), "connecting lies outside at " + std::to_string(w) + "x" + std::to_string(h) + (q ? ": " + std::to_string(q->box.x) + " " + std::to_string(q->box.y) + " " + std::to_string(q->box.w) + " " + std::to_string(q->box.h) : ""));
        }
    }
}

// Somebody signs in: one stays there, a wave brings the likes, and their covers stay afloat to be played.
void brought()
{
    using Act = Scene::Act;
    for (const bool still : {false, true})
        for (const auto [w, h] : {std::pair{1280, 760}, {480, 300}, {480, 700}, {700, 1200}}) {
            const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + (still ? ", still" : "");
            Stage s(40, w, h);
            s.scene.still = still;
            for (auto &song : s.invented.songs)
                song.liked = false;
            s.invented.tellLikes();
            s.run(.5);
            s.scene.act({0, Act::Connect});
            s.run(1);
            s.invented.tellAccount({{"step", "waiting"}});
            s.run(1);
            check(s.goesTo().startsWith("No account? You don't need one."), "it isn't said while a page is open where one could be made" + where + ": " + s.goesTo().toStdString());
            s.invented.signedIn("Ana Fairwater");
            s.run(.5);
            check(!s.spot(Act::Liked), "there is something to play before anything was read" + where);
            for (int i = 0; i < 30; ++i)
                s.invented.songs[i].liked = true;
            s.invented.tellLikes();
            const auto afloat = [&] { return std::count_if(s.scene.spots().begin(), s.scene.spots().end(), [](const Scene::Spot &q) { return q.act == Act::Liked && q.id >= afloatId; }); };
            s.run(.1);
            const auto early = afloat();
            s.run(7);
            check(s.scene.place() == Place::Who && s.goesTo().contains("30 likes"), "one doesn't stay with who one is" + where + ": " + s.goesTo().toStdString());
            check(s.spot(Act::Liked, 0) && s.spot(Act::SignOut) && s.spot(Act::Go, int(Place::Likes)), "something to press is missing" + where);
            if (h > 700)
                check(afloat() >= 4 && (still ? early == afloat() : early < afloat()), "the covers don't come with the wave" + where + ": " + std::to_string(early) + " " + std::to_string(afloat()));
            for (const Scene::Spot &q : s.scene.spots())
                for (const Scene::Spot &o : s.scene.spots())
                    if (q.act == Act::Liked && q.id >= afloatId && o.id >= whoId && o.id < whoId + 8)
                        check(q.box.y >= o.box.y + o.box.h, "a cover lies on " + o.name.toStdString() + where);
            const auto cover = std::find_if(s.scene.spots().begin(), s.scene.spots().end(), [](const Scene::Spot &q) { return q.act == Act::Liked && q.id == afloatId + 2; });
            if (cover != s.scene.spots().end()) {
                const auto picked = *cover;
                const auto had = s.asked("play").size();
                s.scene.act(picked);
                s.run(1);
                check(s.asked("play").size() == had + 1 && s.player.now().playing && s.player.playing() == s.player.likes()[2], "a cover doesn't play its song" + where);
            }
            s.scene.act(Scene::Spot(*s.spot(Act::Go, int(Place::Likes))));
            s.run(1);
            check(s.scene.place() == Place::Likes, "the likes can't be seen" + where);
        }

    // A public profile, SoundCloud can be removed, and signing in fails: all there is to press lies in the view, and nothing on anything else.
    for (const auto [w, h] : {std::pair{480, 300}, {480, 324}, {520, 300}, {580, 300}, {720, 420}, {800, 440}, {1280, 760}}) {
        Stage s(40, w, h);
        s.invented.tellAddOn("soundcloud", {{"here", true}});
        s.invented.profile = "Ana Fairwater";
        s.invented.tellNow();
        s.invented.tellAccount({{"note", "Your browser didn't open. You can paste two values from it instead."}});
        s.scene.act({0, Act::Connect});
        s.run(2);
        for (const Scene::Spot &q : s.scene.spots()) {
            if (q.id < whoId || q.id >= whoId + 10)
                continue;
            check(q.box.x >= 0 && q.box.y >= 0 && q.box.x + q.box.w <= float(w) + .5f && q.box.y + q.box.h <= float(h) + .5f, q.name.toStdString() + " leaves the window at " + std::to_string(w) + "x" + std::to_string(h));
            for (const Scene::Spot &o : s.scene.spots())
                check(o.id <= q.id || o.id >= whoId + 10 || o.box.y >= q.box.y + q.box.h - .5f || o.box.x >= q.box.x + q.box.w - 20 * w / 1900.f - 20 || q.box.x >= o.box.x + o.box.w - 20, o.name.toStdString() + " lies on " + q.name.toStdString() + " at " + std::to_string(w) + "x" + std::to_string(h));
        }
    }

    // Before the first song they swim from side to side, but on nothing that stands at the left: what is said there has to be read.
    for (const auto [w, h] : {std::pair{720, 900}, {800, 360}, {900, 700}, {900, 1080}, {1024, 1440}, {1024, 640}, {1280, 360}, {1280, 760}, {1366, 700}, {1920, 1080}}) {
        Stage s(40, w, h);
        s.silent();
        s.invented.signedIn("Ana Fairwater");
        s.scene.act({0, Act::Connect});
        s.invented.say({{"reading", QJsonObject{{"what", "playlists"}, {"at", 3}, {"of", 12}}}});
        s.run(3);
        int words = 0;
        if (w >= 1280 && h >= 700) // from side to side where there is room
            check(std::any_of(s.scene.spots().begin(), s.scene.spots().end(), [&](const Scene::Spot &q) { return q.act == Act::Liked && q.id >= afloatId && q.box.x < float(w) * .1f; }), "they swim at one side only at " + std::to_string(w) + "x" + std::to_string(h));
        for (int i = 0; i < 40; ++i) {
            s.run(.2);
            for (const Scene::Spot &q : s.scene.spots())
                for (const auto &[id, o] : s.scene.things())
                    if (q.act == Act::Liked && q.id >= afloatId && o.wanted && o.V > .3f && (id == saidId || id == readsId || id == brandId || (id >= titleId && id < flyingId) || (isRow(id) && id % 8 == Name))) {
                        ++words;
                        check(q.box.x >= o.X + o.S * o.aspect || q.box.x + q.box.w <= o.X || q.box.y >= o.Y + o.letters * .4f || q.box.y + q.box.h <= o.Y - o.letters * .4f, "a cover lies on what is said at " + std::to_string(w) + "x" + std::to_string(h) + ": " + std::to_string(id));
                    }
        }
        check(words > 0, "nothing was said beside the covers at " + std::to_string(w) + "x" + std::to_string(h));
    }

    // What comes while a bar is pulled: the hand goes first, and nothing stays under water.
    Stage s(40);
    for (auto &song : s.invented.songs)
        song.liked = false;
    s.invented.tellLikes();
    s.scene.act({0, Act::Connect});
    s.run(1);
    s.invented.signedIn("Ana Fairwater");
    s.run(.3);
    for (auto &song : s.invented.songs)
        song.liked = true;
    s.invented.tellLikes();
    s.run(.2);
    if (const Scene::Spot *v = s.spot(Act::Volume)) {
        s.scene.point(v->box.x + v->box.w / 2, v->box.y + v->box.h / 2);
        s.run(.1);
        s.scene.press();
        s.run(.4);
        check(s.spot(Act::Liked, 3), "a pulled bar leaves the covers behind");
        s.scene.release();
    } else
        check(false, "there is no volume to pull");
}

void signsIn()
{
    Stage s(0);
    s.run(1);
    s.press(s.row("SoundCloud"), "SoundCloud");
    s.run(1);
    check(s.spot(Scene::Act::SignIn) && !s.spot(Scene::Act::Paste) && !s.spot(Scene::Act::SignOut) && !s.spot(Scene::Act::Disconnect), "one can't sign in where one connects");
    s.key(Qt::Key_Return);
    check(s.asked("signin").isEmpty(), "enter alone opens a browser");
    check(s.goesTo().startsWith("Songs play without an account."), "it doesn't say that nobody needs an account: " + s.goesTo().toStdString());
    s.key(Qt::Key_Down);
    s.run(.2);
    check(s.scene.inHand() && s.scene.inHand()->name == "Search for a song", "listening doesn't come first");
    s.key(Qt::Key_Down);
    s.run(.2);
    check(s.scene.inHand() && s.scene.inHand()->name == "Sign in", "the keys don't get to signing in");
    s.key(Qt::Key_Up);
    s.key(Qt::Key_Up);
    s.run(.1);
    check(!s.scene.inHand(), "the keys don't get back");
    s.key(Qt::Key_Down);
    s.key(Qt::Key_Down);
    s.key(Qt::Key_Return);
    s.run(.5);
    check(s.asked("signin").size() == 1 && s.last("signin", "\"screen\""), "it doesn't sign in");
    for (const char *step : {"opening", "waiting", "checking"}) {
        s.invented.tellAccount({{"step", step}});
        s.run(.6);
        check(!s.scene.inHand() && s.spot(Scene::Act::CallOff) && !s.spot(Scene::Act::SignIn), std::string("one can't call it off while ") + step);
    }
    s.press(Scene::Act::CallOff);
    s.run(.6);
    check(s.asked("signinstop").size() == 1 && s.spot(Scene::Act::SignIn), "it isn't called off");

    // Somebody else than the one whose music is here.
    s.invented.profile = "Ana Fairwater";
    s.invented.tellNow();
    s.invented.tellAccount({{"step", "other"}, {"other", "Ben"}});
    s.run(.6);
    check(s.spot(Scene::Act::Yes) && s.spot(Scene::Act::Yes)->name == "Go on as Ben" && s.spot(Scene::Act::CallOff), "one isn't asked");
    s.key(Qt::Key_Return);
    check(s.asked("signinyes").isEmpty(), "enter alone goes on as somebody else");
    s.press(Scene::Act::Yes);
    s.run(.6);
    check(s.asked("signinyes").size() == 1 && s.scene.place() == Place::Who && !s.spot(Scene::Act::Yes), "it doesn't go on");
    s.invented.say({{"read", QJsonObject{{"text", "Ben: 2 likes and 1 playlists."}, {"ok", true}}}});
    s.run(.6);
    check(s.scene.place() == Place::Mine, "one's music isn't shown");
    s.scene.act({0, Scene::Act::Connect});
    s.run(1);
    check(s.spot(Scene::Act::SignOut) && !s.spot(Scene::Act::SignIn) && !s.spot(Scene::Act::Disconnect), "one can't sign out");

    // It ends: that is said, wherever one is.
    s.key(Qt::Key_Escape);
    s.invented.tellAccount({{"name", "Ben"}, {"ended", true}});
    s.run(.3);
    check(s.speech().contains("Your sign-in at SoundCloud has ended"), "nothing is said of the end");
    s.scene.act({0, Scene::Act::Connect});
    s.run(1);
    check(s.spot(Scene::Act::SignIn) && s.spot(Scene::Act::SignOut), "it can't be renewed");
    s.press(Scene::Act::SignOut);
    s.run(.6);
    check(s.asked("signout").size() == 1 && !s.spot(Scene::Act::SignOut), "one isn't signed out");

    // The way out: two values. They are seen by nobody and go nowhere else.
    const auto looked = s.asked("people").size() + s.asked("find").size() + s.asked("search").size();
    s.invented.tellAccount({{"note", "No browser that fits is here."}});
    s.run(.6);
    s.press(Scene::Act::Paste);
    s.run(.6);
    check(s.spot(Scene::Act::CallOff) && !s.spot(Scene::Act::Pasted), "one can't go back from pasting");
    s.key(Qt::Key_Return);
    s.run(.2);
    const QString one = "first" + QString(1500, 'x') + "1", two = "second2";
    s.scene.write(one);
    s.run(1);
    check(s.spot(Scene::Act::Pasted), "one can't go on by hand");
    s.key(Qt::Key_Return);
    s.run(.3);
    s.scene.write(two);
    s.run(1);
    s.press(Scene::Act::Pasted);
    s.run(.5);
    check(s.invented.values == QJsonArray({one, two}), "the values don't arrive as they were");
    check(s.asked("people").size() + s.asked("find").size() + s.asked("search").size() == looked, "a value was looked for");
    s.invented.tellAccount({{"note", "Those aren't the two values."}});
    s.run(.6);
    s.press(Scene::Act::Paste);
    s.scene.write("third");
    s.key(Qt::Key_Escape);
    s.key(Qt::Key_Escape);
    s.run(.5);
    s.scene.act({0, Scene::Act::Connect});
    s.run(.6);
    s.name("q");
    s.key(Qt::Key_Return);
    s.run(.3);
    check(s.asked("people").size() == 1, "after leaving it one still pastes");
    s.key(Qt::Key_Backspace);
    s.key(Qt::Key_Escape); // to the page itself

    // In every size and at every step nothing to press lies outside or on another.
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1366, 768}, {1902, 1062}, {2560, 1440}}) {
        s.scene.resize(w, h);
        for (const QJsonObject &at : {QJsonObject{}, {{"step", "waiting"}}, {{"step", "other"}, {"other", "Somebody with a name that goes on and on, far longer than others"}}, {{"note", "No browser that fits is here. Chrome, Chromium, Brave, Edge, Vivaldi and Opera do. From another you can paste two values."}}, {{"name", "Ben"}, {"ended", true}, {"note", "Your browser didn't open. You can paste two values from it instead."}}}) {
            s.invented.tellAccount(at);
            s.run(.8);
            const std::string where = std::to_string(w) + "x" + std::to_string(h) + " " + QJsonDocument(at).toJson(QJsonDocument::Compact).left(60).toStdString();
            std::vector<world::Box> all;
            for (const Scene::Spot &q : s.scene.spots())
                if (q.act == Scene::Act::SignIn || q.act == Scene::Act::SignOut || q.act == Scene::Act::Yes || q.act == Scene::Act::CallOff || q.act == Scene::Act::Paste || q.act == Scene::Act::TurnOff || q.act == Scene::Act::Profile)
                    all.push_back(q.box);
            check(!all.empty(), "nothing is offered at " + where);
            for (size_t i = 0; i < all.size(); ++i) {
                const world::Box &b = all[i];
                check(b.x >= 0 && b.y >= 0 && b.x + b.w <= float(w) + 1 && b.y + b.h <= float(h), "what is offered lies outside at " + where + ": " + std::to_string(b.x) + " " + std::to_string(b.y) + " " + std::to_string(b.w) + " " + std::to_string(b.h));
                for (size_t j = 0; j < i; ++j)
                    check(all[j].x + all[j].w <= b.x + 1 || all[j].y + all[j].h <= b.y + 3, "offers lie on each other at " + where);
            }
        }
    }

    // As an add-on it can be taken off, too: with what is wrong said before, that is the most there is.
    s.scene.resize(480, 300);
    s.invented.tellAddOn("soundcloud", {{"here", true}});
    for (const char *profile : {"", "Somebody with a rather long name"})
        for (const char *trouble : {"SoundCloud doesn't take your sign-in just now.", "SoundCloud asks us to wait. Try again later."}) {
            s.invented.profile = profile;
            s.invented.tellNow();
            s.invented.tellAccount({});
            s.invented.tellSources("soundcloud", {{"trouble", trouble}});
            s.run(1);
            const Scene::Spot *off = s.spot(Scene::Act::Unadd);
            check(off && off->box.y + off->box.h <= 300, std::string("the last to press is cut off after: ") + trouble + (off ? " " + std::to_string(off->box.y + off->box.h) : ""));
        }
}

// A hand stirs the water while its button is held, and only then. A finger does as long as it is there.
void stirs()
{
    using Finger = Scene::Finger;
    double moved[6];
    for (int way : {0, 1, 2, 3, 4, 5}) { // it is away, only there, holds, held and let go where nobody saw it, or clicked and moves no more; or a finger is there
        Stage s;
        s.key(Qt::Key_Space, " ");
        s.run(10); // till the song's colours have come by
        s.settle();
        const world::Box a = layoutOf(s.w, s.h, true).art;
        const float x = a.x + a.w + 260 * layoutOf(s.w, s.h, true).s, y = 60;
        if (way && way < 5)
            s.scene.point(x, y);
        s.run(.2);
        const auto view = [&] { return picture(s.w, s.h, [&] { s.scene.paint(); }); };
        const auto before = view();
        if (way == 5)
            s.scene.finger(Finger::Comes, x, y, 0);
        else if (way >= 2)
            s.scene.press();
        for (int i = 0; i < 40; ++i) { // the same steps for all, or the water itself differs
            if (way == 4)
                s.scene.release();
            else if (way == 5)
                s.scene.finger(Finger::Moves, x + 150 * std::sin(i * .3f), y + 40 * std::cos(i * .3f), i / 60.);
            else if (way) {
                s.scene.button(way == 2);
                s.scene.point(x + 150 * std::sin(i * .3f), y + 40 * std::cos(i * .3f));
            }
            s.run(1 / 60.);
        }
        const auto after = view();
        double sum = 0;
        int n = 0;
        for (int yy = 0; yy < int(y) + 70; ++yy)
            for (int xx = int(x) - 190; xx < std::min(s.w, int(x) + 190); ++xx, ++n)
                sum += std::abs(after.at(xx, yy, 1) - before.at(xx, yy, 1));
        moved[way] = sum / n;
        s.scene.release();
        s.scene.finger(Finger::Goes, x, y, 1);
        check(!s.scene.stirring(), "it goes on after the hand or the finger went");
    }
    check(moved[1] < moved[0] * 1.15 + .15, "the water answers a hand that only passes: " + std::to_string(moved[0]) + " " + std::to_string(moved[1]));
    check(moved[3] < moved[4] * 1.15 + .15, "it goes on after the button was let go elsewhere: " + std::to_string(moved[4]) + " " + std::to_string(moved[3]));
    check(moved[2] > moved[1] * 1.5 + .5, "the water doesn't answer a hand that holds: " + std::to_string(moved[1]) + " " + std::to_string(moved[2]));
    check(moved[5] > moved[1] * 1.5 + .5 && moved[5] > moved[2] * .7, "the water doesn't answer a finger as it does a hand that holds: " + std::to_string(moved[2]) + " " + std::to_string(moved[5]));

    // On a list, too, across it; along it, it moves the list. And one that came on something that can be pressed.
    for (const bool list : {true, false}) {
        Stage s(60);
        s.run(1);
        if (list)
            s.scene.act({0, Scene::Act::Go, int(Place::Likes)});
        s.run(1.5);
        const auto spot = std::find_if(s.scene.spots().begin(), s.scene.spots().end(), [&](const auto &q) { return list ? q.act == Scene::Act::Row && !q.name.isEmpty() : q.act == Scene::Act::Forth; });
        check(spot != s.scene.spots().end(), "there is nothing to touch");
        if (spot == s.scene.spots().end())
            continue;
        const float x = spot->box.x + spot->box.w / 2, y = spot->box.y + spot->box.h / 2;
        const auto asked = s.asked("play").size() + s.asked("jump").size() + s.asked("next").size();
        const Place place = s.scene.place();
        s.scene.finger(Finger::Comes, x, y, 0);
        s.run(.1);
        check(!s.scene.stirring(), "a finger that may still press stirs already");
        s.scene.finger(Finger::Moves, x - 60, y, .1);
        s.run(.1);
        check(s.scene.stirring(), list ? "a finger across a list doesn't stir the water" : "a finger that left a button doesn't stir the water");
        s.scene.finger(Finger::Goes, x - 60, y, .2);
        s.run(.1);
        check(!s.scene.stirring() && s.scene.place() == place && s.asked("play").size() + s.asked("jump").size() + s.asked("next").size() == asked, "a finger that stirred leaves something behind");
        if (!list)
            continue;
        s.scene.finger(Finger::Comes, x, y, 1);
        s.scene.finger(Finger::Moves, x, y - 60, 1.1);
        s.run(.1);
        check(!s.scene.stirring(), "a finger that moves the list stirs the water");
        s.scene.finger(Finger::Lost, 0, 0, 1.2);
    }
}

void hand()
{
    Stage s;
    s.run(5);
    check(s.spot(Scene::Act::Go), "a screen reader finds no places while no hand is there");
    s.scene.point(10, 10);
    s.run(1);
    for (const auto &[act, what] : {std::pair{Scene::Act::Toggle, "toggle"}, {Scene::Act::Forth, "next"}, {Scene::Act::Back, "previous"}, {Scene::Act::Shuffle, "shuffle"}, {Scene::Act::Repeat, "repeat"}, {Scene::Act::Like, "like"}}) {
        s.press(act);
        check(s.asked(what).size() == 1, std::string(what) + " can't be pressed");
    }
    check(s.last("repeat", "all"), "repeat");

    // The volume follows the hand while it is held.
    const world::Box v = s.spot(Scene::Act::Volume)->box;
    s.scene.point(v.x + v.w * .3f, v.y + v.h / 2);
    s.run(.1);
    s.scene.press();
    s.scene.point(v.x + v.w * .9f, v.y + v.h / 2);
    s.run(.1);
    s.scene.point(v.x + 900, v.y + 200);
    s.run(.1);
    check(s.player.now().volume == 100, "the volume doesn't follow: " + std::to_string(s.player.now().volume));
    s.scene.release();
    s.scene.point(v.x, v.y);
    s.run(.1);
    check(s.player.now().volume == 100, "the volume is still held");

    // The song's line, where the hand lets go.
    const world::Box l = layoutOf(1280, 760, true).line;
    s.scene.point(l.x + l.w * .25f, l.y + l.h / 2);
    s.run(.2);
    s.scene.press();
    s.scene.point(l.x + l.w * .5f, l.y + 300);
    s.run(.1);
    check(s.asked("seek").isEmpty(), "it seeks before the hand lets go");
    s.scene.release();
    s.run(.1);
    check(std::abs(s.player.position() - s.player.now().length / 2) < 1, "it isn't where the hand let go");

    s.press(Scene::Act::Go, int(Place::Next));
    check(s.scene.place() == Place::Next, "a place can't be pressed");
    s.run(1.5);
    const int before = s.invented.queue.size(), song = s.invented.queue[s.invented.at + 2];
    const Scene::Spot *row = s.spot(Scene::Act::Row, s.invented.at + 2);
    s.scene.point(row->box.x + row->box.w / 2, row->box.y + row->box.h / 3);
    s.run(.3);
    s.press(Scene::Act::MoreRow, s.invented.at + 2);
    check(s.invented.queue.size() == before - 1 && s.invented.queue[s.invented.at + 2] != song, "a song can't be taken out");
    s.run(1);
    s.press(Scene::Act::Row, s.invented.at + 1);
    check(s.asked("jump").size() == 1, "a row can't be pressed");

    const double here = s.player.now().volume;
    s.scene.point(1000, 300);
    s.scene.wheel(3);
    s.run(1);
    check(s.scene.inHand() && s.scene.inHand()->n > s.invented.at + 2 && s.player.now().volume == here, "the wheel doesn't move the list");
}

// Feed a known clock through the player's line. At each frame the strongest
// text must be the one for that time, in full and clear of every other line.
void drifting()
{
    const QString longOne = QString("Only the wind could tell where the little boats went ").repeated(9);
    const QStringList lyrics{"From the left", "and again", "and again", "햇살이 부서지는 강", "明かりが水に映る", "في النهر ضوء", "הנהר ממשיך לזרום", "🌊 over the hill 🌅",
                             longOne.left(90), longOne.left(200), longOne.left(400), QString(400, 'W'), "Two voices", "together", "", "Over the water"};
    const double times[] = {0, 3.8, 4, 4.12, 4.28, 4.62, 5, 5.38, 6, 6.6, 7.2, 7.8, 8.4, 8.4, 9.2, 10};
    QJsonArray rows;
    for (int i = 0; i < lyrics.size(); ++i)
        rows << QJsonObject{{"at", times[i]}, {"text", lyrics[i]}};
    for (const auto [w, h] : {std::pair{480, 300}, {800, 600}, {1366, 768}, {1920, 1080}, {420, 900}, {1900, 420}, {1024, 720}}) {
        Stage s(20, w, h);
        s.scene.scale = w == 1024 ? 1.5f : 1;
        s.scene.resize(w, h);
        s.scene.act({0, Act::Go, int(Place::Words)});
        s.run(.5);
        const auto send = [&](const QJsonArray &v) {
            s.invented.say({{"words", QJsonObject{{"key", s.player.words().key}, {"lines", v}}}});
        };
        send(rows);
        std::minstd_rand seed(7919 + w);
        int seen = 0, stillFrames = 0;
        std::map<int, float> previous;
        int previousCue = -1;
        float previousX = 0;
        for (int frame = 0; frame < 504; ++frame) {
            const double at = frame / 24. + (seed() % 15) * .001;
            s.invented.say({{"now", QJsonObject{{"position", at}, {"playing", false}, {"waiting", true}, {"length", 90}}}}); // the clock stands, see quick()
            for (int k = 0; k < 4; ++k)
                QCoreApplication::processEvents();
            const double now = s.player.position();
            s.scene.advance(1. / 24);
            const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + ", frame " + std::to_string(frame);
            const int i = int(std::upper_bound(std::begin(times), std::end(times), now) - std::begin(times)) - 1;
            const auto *art = s.spot(Act::Up);
            if (!art || art->box.y < h / 2) {
                check(h == 300 || i == 10 || i == 11, "no song in a strip" + where);
                previous.clear();
                previousCue = -1;
                continue; // the list is calmer when even a whole window won't hold the text
            }
            const auto *d = s.scene.drift();
            if (!d)
                return check(false, "no drifting words" + where);
            const auto &all = d->visible();
            if (i != 14) {
                const auto *hand = s.scene.inHand();
                if (all.empty() || !hand || i < 0)
                    return check(false, "nothing is sung" + where);
                const QString text = i == 13 ? "Two voices   together" : lyrics[i];
                check(hand->name == text && all.front().text == text && all.front().strength == 1, "wrong or faint line" + where);
                const Box b = hand->box;
                check(b.x >= 0 && b.x + b.w <= w && b.w > 1, "cut at a bank" + where);
                if (i >= 8 && i <= 11)
                    check(all.front().rows > 1, "a long line is squeezed onto one row" + where);
                const float x = b.x + b.w / 2;
                stillFrames = previousCue == i && x == previousX ? stillFrames + 1 : 0;
                check(stillFrames != 3, "the current leaves the words standing still" + where);
                previousX = x;
                previousCue = i;
                ++seen;
            }
            // Count a disappearing or newly visible line as crossing zero.
            std::map<int, float> strengths;
            for (const auto &a : all) {
                strengths[a.index] = a.strength;
                if (!previous.empty())
                    check(std::abs(a.strength - previous[a.index]) < .24f, "a line flashes" + where);
                check(a.box.y >= 44 && a.box.y + a.box.h <= art->box.y, "over the search or song" + where);
                if (&a != &all.front() || i == 14)
                    check(a.strength < 1.f && (a.strength < .8f || std::abs(times[a.index] - now) < .20 ||
                          (a.index + 1 < lyrics.size() && std::abs(times[a.index == 12 ? 14 : a.index + 1] - now) < .20)),
                          "a second voice is as strong" + where);
                for (const auto &b : all)
                    if (&a != &b)
                        check(a.box.x + a.box.w <= b.box.x + .01f || b.box.x + b.box.w <= a.box.x + .01f ||
                              a.box.y + a.box.h <= b.box.y + .01f || b.box.y + b.box.h <= a.box.y + .01f, "lines overlap" + where);
            }
            for (const auto &[id, strength] : previous)
                if (!strengths.contains(id))
                    check(strength < .24f, "a line vanishes" + where);
            previous = std::move(strengths);
        }
        check(h == 300 ? !s.scene.drift() : seen > 440, "not enough of the song in view at " + std::to_string(w));
        send({QJsonObject{{"at", -1}, {"text", "never timed"}}});
        s.run(.5);
        check(!s.scene.drift() && s.row("never timed"), "untimed words drift");
    }
    // Where a line is too long to drift, the list costs no more than one of untimed words.
    Stage s;
    s.scene.act({0, Act::Go, int(Place::Words)});
    s.run(.5);
    const auto each = [&](double at) {
        const QString words = QString("wide water ").repeated(9000);
        s.invented.say({{"words", QJsonObject{{"key", s.player.words().key}, {"lines", QJsonArray{QJsonObject{{"at", at}, {"text", words}}}}}},
                        {"now", QJsonObject{{"position", 10}, {"playing", true}, {"length", 90}}}});
        s.run(1);
        check(!s.scene.drift() && s.player.words().lines.size() == 1, "the long line isn't in a list");
        double least = 1e9;
        for (int i = 0; i < 5; ++i) { // whatever else the computer does meanwhile
            QElapsedTimer t;
            t.start();
            for (int k = 0; k < 6; ++k)
                s.scene.advance(1 / 60.);
            least = std::min(least, double(t.nsecsElapsed()) / 6e6);
        }
        return least;
    };
    const double untimed = each(-1), timed = each(0);
    std::printf("a very long line in the list: %.2f ms, untimed %.2f ms\n", timed, untimed);
    check(timed < 3 * untimed + 1, "a line too long to drift is shaped for each picture");
}

// Look at successive pictures, including the time when the rows have already
// taken over the controls but the letters are still going under.
void carried()
{
    for (const auto [w, h] : {std::pair{480, 300}, {800, 600}, {1280, 720}, {1366, 768}, {1920, 1080}, {420, 900}, {1900, 420}, {1024, 720}}) {
        Stage s(40, w, h);
        s.scene.scale = w == 1024 ? 1.5f : 1;
        s.scene.resize(w, h);
        s.scene.act({0, Act::Go, int(Place::Words)});
        s.run(.3);
        QJsonArray rows;
        const auto verse = s.invented.verse(0);
        for (int i = 0; i < 50; ++i)
            rows << QJsonObject{{"at", i * 3.6 + (i % 3) * .4}, {"text", verse[i % verse.size()]}};
        s.invented.say({{"words", QJsonObject{{"key", s.player.words().key}, {"lines", rows}}}});
        double at = 0;
        bool playing = true, waiting = false;
        const auto tick = [&] {
            s.invented.say({{"now", QJsonObject{{"playing", playing}, {"waiting", waiting}, {"position", at}, {"length", 200}}}});
            for (int k = 0; k < 4; ++k)
                QCoreApplication::processEvents();
            s.scene.advance(1. / 60);
            if (playing)
                at += 1. / 60;
        };
        tick();
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h);
        if (h == 300) {
            for (int k = 0; k < 60; ++k)
                tick();
            check(!s.scene.drift() && s.scene.inHand(), "no small reading list" + where);
            continue;
        }
        bool jumped = false, pushed = false;
        double water = 0, words = 0;
        const auto motion = [&](int frames) {
            for (int f = 0; f < frames; ++f) {
                if (!s.scene.drift())
                    return check(false, "lost the drift" + where);
                const auto before = s.scene.drift()->visible();
                const auto &r = s.scene.water();
                std::map<int, std::pair<float, float>> flow;
                for (const auto &a : before) {
                    const int x = std::clamp(int((a.box.x + a.box.w / 2) / r.cell), 0, r.columns - 1);
                    const int y = std::clamp(int(middle(a.box) / r.cell), 0, r.rows - 1);
                    const size_t k = size_t(y * r.columns + x);
                    flow[a.index] = {r.vx[k] * r.cover() / 60, r.vy[k] * r.cover() / 60};
                }
                tick();
                if (!s.scene.drift())
                    return check(false, "lost the drift" + where);
                for (const auto &b : s.scene.drift()->visible())
                    for (const auto &a : before) {
                        if (a.index != b.index)
                            continue;
                        const auto [vx, vy] = flow.at(a.index);
                        const float dx = b.box.x + b.box.w / 2 - a.box.x - a.box.w / 2;
                        const float dy = middle(b.box) - middle(a.box);
                        water += std::hypot(vx, vy);
                        words += std::hypot(dx, dy);
                        // Near a bank a line can travel more slowly than the water.
                        const float excess = std::max(std::abs(dx) - std::abs(vx), std::abs(dy) - std::abs(vy));
                        if (!pushed && excess > 3.1f) {
                            pushed = true;
                            check(false, "a neighbour jumps" + where + " at " + std::to_string(at));
                        }
                        if (!jumped && a.strength == 1 && b.strength == 1 &&
                            (std::abs(dy - vy) > 1.3f + std::abs(vy) || excess > 1.6f)) {
                            jumped = true;
                            check(false, "the sung line jumps" + where + " at " + std::to_string(at));
                        }
                    }
            }
        };
        motion(60 * 34);
        check(water < 2.5 * words && words < 1.5 * water, "the river and the words in it don't go equally fast" + where + ": " + std::to_string(water / words));
        const auto here = [&]() {
            const auto *d = s.scene.drift();
            return d && !d->visible().empty() ? d->visible().front().box : Box{};
        };
        const auto distance = [](Box a, Box b) { return std::hypot(a.x + a.w / 2 - b.x - b.w / 2, middle(a) - middle(b)); };
        // In the tall view keep resizing as a line comes to the surface.
        for (int k = 0; k < (w == 420 ? 160 : 2); ++k) {
            if (!s.scene.drift())
                return check(false, "no drifting words before resize" + where);
            const auto old = s.scene.drift()->visible();
            s.scene.resize(w + (k % 2 ? 0 : 2), h);
            if (!s.scene.drift())
                return check(false, "no drifting words after resize" + where);
            for (const auto &a : old) {
                const auto &all = s.scene.drift()->visible();
                const auto b = std::find_if(all.begin(), all.end(), [&](const auto &v) { return v.index == a.index; });
                check(b != all.end() && distance(a.box, b->box) < 3, "a tiny resize throws the words elsewhere" + where);
            }
            motion(1);
        }
        playing = false;
        waiting = true;
        const auto start = here();
        motion(90);
        check(distance(start, here()) > .5f, "the words stop while waiting for sound" + where);
        waiting = false;
        const auto pause = here();
        motion(50);
        check(distance(pause, here()) > .1f, "the words stop before the water" + where);
        motion(670);
        const auto rested = here();
        motion(30);
        check(distance(rested, here()) < .1f, "the words move after the water rests" + where);
        const auto fade = [&] {
            float last = 1;
            const auto from = here();
            for (int k = 0; k < 22; ++k) {
                tick();
                const auto *d = s.scene.drift();
                const float level = d ? d->opacity() : 0;
                check(level <= last && last - level < .13f, "the words vanish in a step" + where);
                if (level > 0)
                    check(distance(from, here()) < 2, "a fading line jumps" + where);
                last = level;
            }
            check(last == 0, "the words don't leave" + where);
        };
        s.scene.wheel(1);
        fade();
        float level = 0;
        for (int i = 0; i < 270; ++i) {
            tick();
            const auto *d = s.scene.drift();
            const float up = d ? d->opacity() : 0;
            check(up >= level && up - level < .13f, "the words reappear in a step" + where);
            level = up;
        }
        check(s.scene.drift() && s.scene.drift()->opacity() == 1, "the drift doesn't return" + where);
        s.scene.act({0, Act::Go, int(Place::Home)});
        fade();
        s.scene.act({0, Act::Go, int(Place::Words)});
        for (int i = 0; i < 24; ++i)
            tick();
        s.scene.still = true;
        fade();
        s.scene.still = false;
        for (int i = 0; i < 24; ++i)
            tick();
        s.scene.wheel(-1);
        tick();
        s.scene.act({0, Act::Go, int(Place::Home)});
        tick();
        check(s.scene.place() == Place::Home && s.scene.drift() && s.scene.drift()->opacity() > .8f,
              "going Home interrupts the fade" + where);
        at += 40;
        tick();
        check(!s.scene.drift(), "a seek leaves old words on the way out" + where);
    }
    Stage s;
    s.scene.act({0, Act::Go, int(Place::Words)});
    s.run(.4);
    s.invented.say({{"words", QJsonObject{{"key", s.player.words().key}, {"lines", QJsonArray{QJsonObject{{"at", 0}, {"text", "Sil\aver\twater"}}}}}}});
    s.run(.5);
    check(s.row("Silver water"), "control marks in the water");
    s.scene.still = true;
    s.run(.6);
    check(s.row("Silver water"), "control marks in the list");
}

// Lines sung within fractions of a second, looked at in many shifted moments: each has its strength and its size when its
// time comes, though the ones before it still leave.
void quick()
{
    const QStringList lyrics{"From the left", "and again", "and again", "あかりが水に", "水に映る明かり", "And on", "it goes on again", "over the hill", QString("Only the wind could tell where the little boats went ").repeated(2).trimmed()};
    const double times[] = {0, 3.8, 4, 4.12, 4.28, 4.62, 5, 5.38, 6};
    QJsonArray rows;
    for (int i = 0; i < lyrics.size(); ++i)
        rows << QJsonObject{{"at", times[i]}, {"text", lyrics[i]}};
    int sung = 0, small = 0;
    for (const auto [w, h] : {std::pair{800, 600}, {1024, 720}, {1902, 1062}, {1920, 1080}})
        for (int seed = 0; seed < 6; ++seed) {
            Stage s(20, w, h);
            s.scene.scale = w == 1024 ? 1.5f : 1;
            s.scene.resize(w, h);
            s.scene.act({0, Act::Go, int(Place::Words)});
            s.run(.5);
            s.invented.say({{"words", QJsonObject{{"key", s.player.words().key}, {"lines", rows}}}});
            std::minstd_rand draw(seed * 31 + 5);
            const int rate = seed % 3 == 0 ? 24 : seed % 3 == 1 ? 30 : 60;
            const double shift = (draw() % 40) * .001;
            for (int f = rate * 3 / 2; f < rate * 63 / 10; ++f) { // waiting: the clock stands, whatever else the computer does
                s.invented.say({{"now", QJsonObject{{"position", f / double(rate) + shift + (draw() % 25) * .001}, {"playing", false}, {"waiting", true}, {"length", 90}}}});
                for (int k = 0; k < 4; ++k)
                    QCoreApplication::processEvents();
                const double now = s.player.position();
                s.scene.advance(1. / rate);
                const auto *d = s.scene.drift();
                if (!d || d->visible().empty())
                    return check(false, "no drifting words at " + std::to_string(w));
                const auto &one = d->visible().front();
                if (now < times[one.index] || (one.index + 1 < lyrics.size() && now >= times[one.index + 1]))
                    continue;
                ++sung;
                small += d->growth(one.index) < .95f;
                check(one.strength == 1, "a quick line is faint at " + std::to_string(w) + ", " + std::to_string(now));
            }
        }
    std::printf("  %d of %d looks at a quick line find it small\n", small, sung);
    check(sung > 3000 && small < 25, "quick lines are sung while they are small");
}

// Look through handovers as well as the quieter middle of each line.
// Compare with the shaped text, since a two-row line can have a tall box
// even when the letters in it have shrunk to almost nothing.
void fullSize()
{
    for (const auto [w, h] : {std::pair{800, 600}, {420, 900}, {480, 640}, {640, 480}, {1280, 720}, {1024, 720}, {1902, 1062}})
        for (const unsigned seed : {71u, 991u}) {
            QTemporaryDir dir;
            std::minstd_rand draw(seed);
            QImage cover(160, 160, QImage::Format_RGB32);
            for (int y = 0; y < cover.height(); ++y)
                for (int x = 0; x < cover.width(); ++x)
                    cover.setPixel(x, y, qRgb((x + seed) % 256, (y + x) % 256, (x * y / seed) % 256));
            check(cover.save(dir.filePath("one.png")), "no test cover");
            Stage s(40, w, h, dir.path());
            s.scene.scale = w == 1024 ? 1.5f : 1;
            s.scene.resize(w, h);
            s.scene.act({0, Act::Go, int(Place::Words)});
            s.run(.4);
            QStringList verse = s.invented.verse(0);
            verse.removeAll("");
            QJsonArray rows;
            std::vector<double> times;
            double at = 0;
            for (int i = 0; i < 28; ++i) {
                QString words = verse[draw() % verse.size()];
                if (draw() % 3 == 0)
                    words += " " + verse[draw() % verse.size()];
                times.push_back(at);
                rows << QJsonObject{{"at", at}, {"text", words}};
                at += 1.8 + (draw() % 260) * .01;
            }
            s.invented.say({{"words", QJsonObject{{"key", s.player.words().key}, {"lines", rows}}}});
            const auto view = playlists(w, h, s.scene.scale);
            std::map<int, Drift::Visible> last;
            float least = 1, most = 0;
            const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + ", seed " + std::to_string(seed);
            for (int frame = 0; frame < 60 * 40; ++frame) {
                s.invented.say({{"now", QJsonObject{{"position", frame / 60.}, {"playing", true}, {"length", 100}}}});
                for (int k = 0; k < 4; ++k)
                    QCoreApplication::processEvents();
                const auto &r = s.scene.water();
                s.scene.advance(1. / 60);
                const auto *d = s.scene.drift();
                if (!d || d->visible().empty())
                    return check(false, "lost the words" + where);
                const auto &sung = d->visible().front();
                const int i = sung.index;
                check(sung.strength == 1 && sung.box.x >= 0 && sung.box.x + sung.box.w <= w, "sung line cut or faint" + where);
                least = std::min(least, d->growth(i)); // from its first moment on
                std::map<int, Drift::Visible> seen;
                for (const auto &a : d->visible()) {
                    const Box b = a.box;
                    check(b.y >= view.rows.y && b.y + b.h <= view.rows.y + view.rows.h, "over a bank" + where);
                    for (const auto &[id, other] : seen) {
                        const Box q = other.box;
                        check(b.y + b.h <= q.y + .01f || q.y + q.h <= b.y + .01f, "lines overlap" + where);
                    }
                    const auto old = last.find(a.index);
                    const float prior = old == last.end() ? 0 : old->second.strength;
                    if (frame > 2)
                        check(std::abs(a.strength - prior) < .15f, "a line appears or fades in a step" + where);
                    if (old != last.end()) {
                        const Box q = old->second.box;
                        const float x = q.x + q.w / 2, y = middle(q);
                        const int col = std::clamp(int(x / r.cell), 0, r.columns - 1);
                        const int row = std::clamp(int(y / r.cell), 0, r.rows - 1);
                        const size_t k = size_t(row * r.columns + col);
                        const float dx = std::abs(b.x + b.w / 2 - x) - std::abs(r.vx[k]) * r.cover() / 60;
                        const float dy = std::abs(middle(b) - y) - std::abs(r.vy[k]) * r.cover() / 60;
                        most = std::max(most, std::max(dx, dy));
                        if (prior == 1 && a.strength == 1)
                            check(std::max(dx, dy) < 1.6f, "the singer jumps" + where);
                    }
                    seen.emplace(a.index, a);
                }
                for (const auto &[id, a] : last)
                    if (!seen.contains(id))
                        check(a.strength < .15f, "a line vanishes" + where);
                last = std::move(seen);
            }
            check(most < 3.1f, "a neighbour jumps" + where);
            check(least >= .90f, "letters shrink to " + std::to_string(least) + " of their size" + where);
        }
}

void reading()
{
    Stage s;
    s.invented.playing = false;
    s.invented.position = 17.6;
    s.invented.tellNow();
    s.scene.act({0, Act::Go, int(Place::Words)});
    s.run(1);
    const auto *line = s.scene.inHand();
    if (!line || line->n != 5 || !s.spot(Act::Up) || s.spot(Act::Up)->box.y < s.h / 2)
        return check(false, "the current line isn't above the strip on entry");
    const auto b = line->box;
    s.run(2);
    line = s.scene.inHand();
    check(line && std::abs(line->box.x - b.x) + std::abs(line->box.y - b.y) < .1, "paused words move");
    s.scene.finger(Scene::Finger::Comes, b.x + b.w / 2, middle(b), 1);
    s.scene.finger(Scene::Finger::Goes, b.x + b.w / 2, middle(b), 1.1);
    s.run(.2);
    check(std::abs(s.player.position() - 17) < .1, "touch doesn't sing a drifting line");
    s.scene.wheel(1);
    s.run(1);
    check(s.scene.inHand() && s.scene.inHand()->n == 6 && s.scene.things().contains(s.scene.inHand()->id), "wheel doesn't open the reading list");
    s.scene.bends = true;
    s.key(Qt::Key_Up);
    s.run(3.5);
    check(s.scene.inHand() && s.scene.things().contains(s.scene.inHand()->id), "the list leaves early");
    s.run(1);
    check(s.spot(Act::Up) && s.spot(Act::Up)->box.y > s.h / 2, "the strip doesn't come back");
    s.invented.position = 44.6;
    s.invented.tellNow();
    s.run(.1);
    check(s.scene.inHand() && s.scene.inHand()->n == 13, "after a seek the previous words remain");
    s.scene.still = true;
    s.run(.5);
    check(s.scene.inHand() && s.scene.things().contains(s.scene.inHand()->id), "the words still drift without motion");
}

void sings()
{
    Stage s;
    s.invented.position = 3.4 * 5 + .5;
    s.invented.tellNow();
    for (int i = 0; i < 3; ++i)
        s.key(Qt::Key_Tab);
    s.run(1);
    check(s.scene.place() == Place::Words && s.scene.inHand() && s.scene.inHand()->n == 5, "the line that is sung isn't in hand");
    s.key(Qt::Key_Down);
    s.key(Qt::Key_Down);
    s.run(.2);
    s.key(Qt::Key_Return);
    s.run(.1);
    check(std::abs(s.player.position() - 3.4 * 7) < .5, "a line can't be sung from");
    // A long line is there whole, on two.
    for (const auto [w, h] : {std::pair{1902, 1062}, {1366, 768}, {480, 700}}) {
        Stage t(20, w, h);
        t.invented.verse = [](int) { return QStringList{"Short", "and a longer one that says rather more than all of the others ever do, sung in one breath", "End"}; };
        for (int i = 0; i < 3; ++i)
            t.key(Qt::Key_Tab);
        t.invented.position = 3.5;
        t.invented.tellNow();
        t.run(1.5);
        check(t.scene.drift() && !t.scene.drift()->visible().empty() && t.scene.drift()->visible().front().rows >= 2, "the long line doesn't wrap in the water");
        t.key(Qt::Key_Down);
        t.key(Qt::Key_Up);
        t.run(1.5);
        std::vector<Thing> parts;
        for (const auto &[id, q] : t.scene.things())
            if (isRow(id) && q.wanted && (id % 8 == Name || id % 8 == Second) && t.scene.inHand() && id / 8 == t.scene.inHand()->id / 8)
                parts.push_back(q);
        check(parts.size() == 2 && parts[0].Y + parts[0].letters * .4f < parts[1].Y && parts[0].S * parts[0].aspect > layoutOf(float(w), float(h), false).rows.w * .4f, "a long line isn't on two at " + std::to_string(w));
    }
    s.invented.verse = [](int) { return QStringList(); };
    s.key(Qt::Key_Right);
    s.run(.5);
    check(!s.scene.inHand(), "the last song's words are still there");
    // It takes no word away: what is sung next is seen as well as without it, and it doesn't come from elsewhere.
    // Short lines, some as wide as the page, and some on two.
    const QStringList kinds{"", "and the water carried every light we had", "and everything we carried over the water in the long evening came back to us again and again until morning"};
    for (const auto [w, h] : {std::pair{480, 300}, {480, 310}, {480, 320}, {480, 330}, {480, 340}, {480, 370}, {480, 700}, {640, 310}, {640, 320}, {700, 300}, {700, 330}, {900, 300}, {900, 500}})
        for (const bool bends : {false, true})
            for (int kind = 0; kind < 3; ++kind) {
                const std::string at = " at " + std::to_string(w) + "x" + std::to_string(h) + (bends ? " on the bend" : "") + ", words " + std::to_string(kind);
                float seen[2]{}, onSearch[2]{};
                for (const bool own : {true, false}) {
                    Stage t(20, w, h);
                    t.scene.bends = bends;
                    if (kind)
                        t.invented.verse = [&](int) { return QStringList(12, kinds[kind]); };
                    t.invented.wordsFrom = own ? "" : "lrclib.net";
                    t.invented.playing = false;
                    t.invented.tellNow();
                    t.run(.3);
                    t.scene.act({0, Scene::Act::Go, int(Place::Words)});
                    t.run(.6);
                    for (int i = 0; i < 5; ++i)
                        t.key(Qt::Key_Down);
                    t.run(.2);
                    const int64_t id = t.scene.inHand() ? t.scene.inHand()->id : 0;
                    t.key(Qt::Key_Up);
                    t.run(1.2);
                    check(id && t.scene.inHand() && t.scene.inHand()->id != id, "the keys don't go through the words" + at);
                    const auto &all = t.scene.things();
                    const auto next = all.find(id), more = all.find(id - Name + Second), now = all.find(t.scene.inHand()->id), field = all.find(typedId);
                    seen[own] = next != all.end() && next->second.wanted ? next->second.V : 0;
                    if (more != all.end() && more->second.wanted)
                        seen[own] = std::min(seen[own], more->second.V);
                    check(now != all.end() && now->second.V > .97f, "the line in hand is faded" + at);
                    if (!bends && field != all.end())
                        for (const auto &[row, q] : all)
                            if (isRow(row) && q.wanted && q.Y - q.letters * .4f < field->second.Y + field->second.letters * .3f)
                                onSearch[own] = std::max(onSearch[own], q.V * (1 - q.D));
                }
                check(seen[true] > (h < 320 ? .1f : .6f) && seen[false] > seen[true] - .05f, "the next line is hidden" + at + ": " + std::to_string(seen[true]) + " without, " + std::to_string(seen[false]) + " with whose it is");
                check(onSearch[false] < std::max(.06f, onSearch[true] + .02f), "words lie on the search" + at + ", seen " + std::to_string(onSearch[false]));
            }
    {
        Stage t(20, 1366, 768);
        t.scene.act({0, Scene::Act::Go, int(Place::Sound)});
        t.run(1);
        t.scene.act({0, Scene::Act::Go, int(Place::Words)});
        for (int i = 0; i < 30; ++i) {
            t.run(.04);
            if (const auto f = t.scene.things().find(originId); f != t.scene.things().end() && f->second.V > .05f)
                check(f->second.Y > 700, "it flies through the words, " + std::to_string(f->second.Y) + " seen " + std::to_string(f->second.V));
        }
    }
    // Whose words they are is said where they are read, whole and clear of them; not of the listener's own.
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {900, 400}, {1100, 700}, {1366, 768}, {1902, 1062}, {2560, 1440}, {3440, 1440}, {3840, 2160}})
        for (const bool bends : {false, true}) {
            Stage t(20, w, h);
            const std::string at = " at " + std::to_string(w) + "x" + std::to_string(h) + (bends ? " on the bend" : "");
            t.scene.bends = bends;
            const auto from = [&]() -> const Thing * {
                const auto f = t.scene.things().find(originId);
                return f != t.scene.things().end() && f->second.wanted && f->second.V > .3f ? &f->second : nullptr;
            };
            t.run(1);
            check(!from(), "it is said beside the song, too" + at);
            t.scene.act({0, Scene::Act::Go, int(Place::Words)});
            t.run(1.5);
            for (int row = 0; row < 14; ++row) {
                const Thing *f = from();
                if (!f) {
                    check(false, "nobody says whose words they are" + at);
                    break;
                }
                check(f->w / (f->h / Inks::height) + 1 >= wide("from " + t.invented.wordsFrom, plain(f->letters / 1.4f / (f->h / Inks::height))), "whose words they are is cut" + at);
                check(f->x >= 0 && f->x + f->w <= float(w) && f->y >= 0 && f->Y + f->letters * .4f < float(h) && f->letters / 1.4f > 9, "whose words they are can't be read" + at + ": " + std::to_string(f->letters));
                for (const auto &[id, q] : t.scene.things())
                    if (isRow(id) && q.wanted && q.V * (1 - q.D) > .06f)
                        check(q.Y + q.letters * .3f < f->Y - f->letters * .3f || q.X + q.S * q.aspect < f->X, "words lie on whose they are" + at + ", seen " + std::to_string(q.V * (1 - q.D)));
                t.key(Qt::Key_Down);
                t.run(.4);
            }
            t.invented.wordsFrom.clear();
            t.key(Qt::Key_Right);
            t.run(1.5);
            check(t.scene.inHand() && !from(), "the listener's own words are somebody else's" + at);
        }
}

// When words come up and are let go.
void sentencesOf()
{
    const auto of = [](std::vector<Player::Line> l, double length = 200) { return sentences(l, length); };
    check(of({}).empty() && of({{-1, "without a time"}}).empty(), "there is something to sing without times");
    auto a = of({{1, "one two"}, {5, "three"}, {6, ""}, {30, "four"}});
    check(a.size() == 3 && a[0].words.size() == 2 && a[0].words[1].at > 1 && a[0].words[1].at < 2 && a[0].letGo < 4 && a[1].letGo < 6 && a[2].letGo < 34, "lines come and go wrongly");
    check(sungAt(a, .5) == -1 && sungAt(a, 1) == 0 && sungAt(a, 4.5) == -1 && sungAt(a, 5.1) == 1 && sungAt(a, 20) == -1 && sungAt(a, 30.1) == 2 && sungAt(a, 100) == -1, "another line stands there");
    a = of({{1, "la"}, {1.4, "la"}, {4, "end"}, {4.1, " "}});
    check(a.size() == 2 && a[0].words.size() == 2, "short lines aren't sung as one");
    check(of({{1, "one"}, {199.9, "too late"}}).size() == 1, "a line comes up at the very end");
    for (const Sentence &s : of({{3, "same"}, {3, "same"}, {2, "back"}, {0, "again"}}))
        check(s.letGo > s.from, "a line goes before it comes");
    a = of(std::vector<Player::Line>(5000, {0, "all of it at once "}));
    check(a.size() == 1 && a[0].words.size() == 90, "a whole song at one time is one endless line");
    a = of({{0, QString(1 << 20, 'a')}});
    check(a.size() == 1 && a[0].words[0].text.size() <= 200, "a word without an end");
}

// The line that is sung stands under the signs, word by word, and goes with the current.
void sung()
{
    sentencesOf();
    for (const auto [w, h] : {std::pair{1902, 1062}, {1280, 760}, {480, 900}, {700, 1200}}) {
        Stage s(260, w, h);
        const std::string at = " at " + std::to_string(w);
        const auto words = [&](bool wanted) {
            std::vector<Thing> v;
            for (const auto &[id, t] : s.scene.things())
                if (id >= sungId && id < sungId + 4000 && t.wanted == wanted)
                    v.push_back(t);
            return v;
        };
        s.run(.8);
        check(s.asked("words").empty(), "words are asked for at once" + at);
        s.run(1);
        check(s.asked("words").size() == 1, "words aren't asked for" + at);
        const auto to = [&](double t) { s.invented.position = t; s.invented.tellNow(); s.run(.05); };
        const auto on = [&](double seconds) { for (int i = 0; i < std::lround(seconds * 20); ++i) to(s.invented.position + .05); }; // the song's time is the clock's
        to(3.4);
        on(.1);
        const auto few = words(true).size();
        on(1.95);
        const auto all = words(true);
        check(few >= 1 && few < 4 && all.size() == 4, std::to_string(few) + " and then " + std::to_string(all.size()) + " words" + at);
        const Layout l = layoutOf(float(w), float(h), true);
        for (const Thing &t : all) {
            check(t.V > .8f && t.D < .15f, "a word doesn't stand clear" + at);
            check(t.Y - t.letters / 2 > l.note.y + l.note.h && t.Y + t.letters / 2 < float(h) - 8 && t.X > 0 && t.X + t.S * t.aspect < float(w) + 8, "a word lies on something, or outside" + at);
        }
        on(.7);
        check(words(true).empty() && !words(false).empty(), "a line that is done doesn't sink" + at);
        to(3.4 * 2 + 1.5); // in the middle of a line
        on(.3);
        check(words(true).size() == 4, "what was sung isn't there" + at);
        const auto replace = [&](const QJsonArray &lines) {
            s.invented.say({{"words", QJsonObject{{"key", s.player.playing()}, {"lines", lines}}}});
            s.run(.3);
        };
        replace({QJsonObject{{"at", 8}, {"text", "Changed"}}});
        check(words(true).size() == 1, "the old words stay after a replacement" + at);
        replace({});
        check(words(true).empty(), "the old words stay after an empty replacement" + at);
        s.player.askForWords();
        to(3.4 * 2 + 1.5);
        on(.3);
        check(words(true).size() == 4, "the old words cannot come back" + at);
        to(3.4 * 4 + .5); // nothing is sung
        check(words(true).empty(), "words where nothing is sung" + at);
        to(3.4 * 2 + 1.5);
        s.key(Qt::Key_Tab);
        s.run(.1);
        check(words(true).empty(), "the line stands beside a list" + at);
        s.key(Qt::Key_Escape);
        s.invented.sung = false;
        to(3.4 * 2 + 1.5);
        check(words(true).empty(), "the line can't be left out" + at);
        s.key(Qt::Key_Right);
        s.run(2.5);
        check(s.asked("words").size() == 2, "words are asked for though nobody wants them" + at);
    }
    Stage low(260, 480, 300); // no room
    low.run(2);
    low.invented.position = 4;
    low.invented.tellNow();
    low.run(.5);
    for (const auto &[id, t] : low.scene.things())
        check(id < sungId || id >= sungId + 4000, "a line where there is no room for one");
}

// How it sounds is chosen from a list of its own.
void equaliser()
{
    Stage s;
    s.press(Scene::Act::Go, int(Place::Settings));
    s.run(.5);
    const auto row = [&](const QString &name) {
        for (const Scene::Spot &q : s.scene.spots())
            if (q.act == Scene::Act::Row && q.name.startsWith(name))
                return q;
        return Scene::Spot{};
    };
    check(row("Equaliser").name == "Equaliser, Flat" && row("Find lyrics on lrclib.net").name.contains("lrclib.net"), "the settings don't say it");
    s.scene.act(row("Equaliser"));
    s.run(.5);
    check(s.scene.place() == Place::Sound && s.scene.inHand() && s.scene.inHand()->name == "Flat, chosen", "the sounds aren't there");
    s.key(Qt::Key_Down);
    s.run(.2);
    s.key(Qt::Key_Return);
    check(s.last("sound", "Rock"), "a sound can't be chosen");
    s.run(.2);
    check(s.scene.place() == Place::Sound && row("Rock").name == "Rock, chosen" && row("Flat").name == "Flat", "it isn't said which is chosen");
    s.key(Qt::Key_Escape);
    check(s.scene.place() == Place::Settings, "there is no way back");
    s.run(.3);
    s.scene.act(row("Find lyrics on lrclib.net"));
    check(s.last("sung", "false"), "the sung line can't be left out");
}

// Which Afloat it is, whether it keeps itself up to date, and the way to a version that is ready.
void itself()
{
    for (const auto [w, h, songs] : {std::tuple{480, 300, 30}, {480, 700, 30}, {1100, 700, 30}, {900, 380, 30}, {1000, 1100, 30}, {1228, 668, 30}, {1280, 720, 30}, {1366, 768, 30}, {1902, 1062, 30}, {1366, 768, 0}}) {
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + (songs ? "" : " without a song");
        Stage s(songs, w, h);
        s.run(1);
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(1);
        s.key(Qt::Key_End); // in a low window it is seen from there
        s.run(1);
        s.press(s.row("Afloat, 1.0"), "Afloat in the settings" + where);
        s.run(.6);
        check(s.scene.place() == Place::Self && s.scene.inHand() && s.scene.inHand()->name == "Version, 1.0, the newest on 24 Dec 2026", "it isn't said which it is" + where);
        s.key(Qt::Key_End);
        s.run(1);
        check(s.row("Licence, GPL 3"), "the licence isn't said" + where);
        s.key(Qt::Key_Home);
        s.run(1);
        check(s.row("Updates, on, asks example.org daily") && !s.row("Restart"), "the page isn't right" + where);
        s.key(Qt::Key_Return); // the version is only said
        s.key(Qt::Key_Down);
        s.run(.3);
        check(s.asked("updates").isEmpty() && s.scene.place() == Place::Self, "what is only said does something" + where);
        // One comes while the switch is in hand: that stays there.
        int began = 0;
        QString last;
        s.scene.starter = [&](const QString &does) { return last = does, ++began, w != 480; };
        s.invented.self["ready"] = "1.1";
        s.invented.self["line"] = "1.0";
        s.invented.tellSelf();
        s.run(.4);
        check(s.scene.inHand() && s.scene.inHand()->name.startsWith("Updates") && s.row("Restart with 1.1"), "another is in hand" + where);
        s.key(Qt::Key_Return);
        check(s.last("updates", "false"), "it can't be turned off" + where);
        s.run(.3);
        check(s.row("Updates, off (asks example.org daily)"), "it isn't said that it is off" + where);
        s.key(Qt::Key_Return);
        check(s.last("updates", "true"), "it can't be turned on" + where);
        check(began == 0, "it restarts by itself" + where);
        s.key(Qt::Key_Down);
        s.run(.4);
        check(s.scene.inHand() && s.scene.inHand()->name.startsWith("Restart with 1.1"), "the keys don't lead there" + where);
        s.key(Qt::Key_Return);
        s.run(.2);
        check(began == 1 && last == "restart", "it doesn't restart" + where);
        // What the row in hand says is read to its last word.
        const auto whole = [&] {
            s.run(1);
            if (!s.scene.inHand())
                return check(false, "nothing is in hand" + where);
            const Scene::Spot in = *s.scene.inHand();
            const auto t = s.scene.things().find(in.id / 8 * 8 + Below);
            if (t == s.scene.things().end())
                return check(false, "nothing is said beside " + in.name.toStdString() + where);
            const float scale = t->second.h / Inks::height;
            check(t->second.w / scale >= wide(in.name.section(", ", 1), {Face::Serif, t->second.letters / 1.4f / scale, 400, true, .01f}), "cut: " + in.name.toStdString() + where);
        };
        s.invented.self["ready"] = "0.10.12";
        s.invented.self["from"] = "github.com";
        s.invented.self["keeps"] = "off";
        s.invented.self["goes"] = true;
        s.invented.tellSelf();
        s.key(Qt::Key_Home);
        for (int i = 0; i < 6; ++i, s.key(Qt::Key_Down))
            whole();
        s.invented.self["also"] = "sources.example"; // those of added sources, too
        s.invented.tellAddOn("youtube", {{"here", true}});
        s.invented.tellSelf();
        s.key(Qt::Key_Home);
        for (int i = 0; i < 7; ++i, s.key(Qt::Key_Down))
            whole();
        check(s.row("Remove Afloat, nothing else goes"), "it isn't said that sources stay" + where);
        s.key(Qt::Key_Home);
        s.key(Qt::Key_Down);
        s.key(Qt::Key_Down);
        s.run(1);
        check(s.row("For sources, off (sources.example)"), "it isn't said whom sources ask" + where);
        s.invented.self["keeps"] = "on";
        s.invented.self["also"] = "sources.example other.example a.example";
        s.invented.tellSelf();
        s.run(.3);
        check(s.row("For sources, asks sources.example, other.example and a.example"), "it isn't said that sources ask" + where);
        s.invented.self["from"] = ""; // it can't update itself
        s.invented.tellSelf();
        s.run(.3);
        check(s.row("Source updates, asks sources.example, other.example and a.example") && !s.row("For sources") && !s.row("Updates, "), "it seems to update itself" + where);
        // Whom they ask is read there too where it is more than fits beside it, and of a long name the end, which says whose it is.
        for (const char *also : {"sources.example second.standin.example", "sources.example", "a-rather-long-name-for-the-site-of-somebody.sources.example"}) {
            s.invented.self["also"] = also;
            s.invented.self["keeps"] = "on";
            s.invented.tellSelf();
            s.key(Qt::Key_Home);
            s.key(Qt::Key_Down);
            s.run(1);
            const int64_t row = s.scene.inHand()->id / 8 * 8;
            const QStringList all = QString(also).split(' ');
            check(s.row(("Source updates, asks " + all.join(" and ")).toUtf8().constData()), "it isn't said whom they ask" + where);
            // Measured as it is drawn: a line that ends in "…" is less wide.
            const auto reads = [&](Part part, const QString &text, bool italic) {
                const auto t = s.scene.things().find(row + part);
                if (t == s.scene.things().end())
                    return false;
                const float scale = t->second.h / Inks::height;
                return t->second.w / scale + 1 >= wide(text, {italic ? Face::Serif : Face::Sans, t->second.letters / 1.4f / scale, 400, italic, italic ? .01f : 0});
            };
            const bool beside = reads(Below, "asks " + all.join(" and "), true);
            check(beside || reads(Second, all.size() == 1 && all[0].size() > 40 ? "…" + all[0].right(24) : all.join(" and "), false), std::string("it isn't read whom they ask: ") + also + where);
            if (const auto t = s.scene.things().find(row + Second); !beside && t != s.scene.things().end())
                check(t->second.X > 0 && t->second.X + t->second.S * t->second.aspect <= float(w) + 6 && t->second.y < float(h), "whom they ask lies outside" + where);
        }
        s.invented.self["also"] = "sources.example";
        for (const char *keeps : {"on", "off"}) {
            s.invented.self["keeps"] = keeps;
            s.invented.tellSelf();
            s.key(Qt::Key_Home);
            s.key(Qt::Key_Down);
            whole();
        }
        s.invented.self["from"] = "github.com";
        s.invented.self["keeps"] = "off";
        s.invented.self["also"] = "";
        s.invented.tellAddOn("youtube", {{"here", false}});
        s.invented.self["goes"] = false;
        s.invented.self["ready"] = "1.1";
        s.invented.tellSelf();
        s.run(.3);
        // To remove it one presses twice, one after the other.
        check(!s.row("Remove"), "it offers to remove what it can't" + where);
        s.invented.self["goes"] = true;
        s.invented.tellSelf();
        s.run(.3);
        s.key(Qt::Key_End);
        s.run(1);
        check(s.scene.inHand() && s.scene.inHand()->name == "Remove Afloat, your data stays", "it can't be removed" + where);
        s.key(Qt::Key_Return);
        s.run(.3);
        check(began == 1 && s.row("Remove Afloat, press again"), "it doesn't ask back" + where);
        s.run(9);
        s.key(Qt::Key_Return);
        s.run(.3);
        check(began == 1, "it is removed long after" + where);
        s.key(Qt::Key_Return);
        s.run(.3);
        check(began == 2 && last == "remove", "it isn't removed" + where);
        s.key(Qt::Key_Escape);
        s.run(.6);
        s.key(Qt::Key_End);
        s.run(1);
        check(s.scene.place() == Place::Settings && s.row("Afloat, 1.1 is ready"), "the settings don't say that one is ready" + where);
    }
    // Built from source: nothing to turn on.
    Stage s(30, 1366, 768);
    s.invented.self = {{"version", ""}, {"line", "built from source, 0123abc"}};
    s.invented.tellSelf();
    s.run(.5);
    s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
    s.run(1);
    s.press(s.row("Afloat, built from source"), "Afloat, built from source");
    s.run(.6);
    check(s.row("Version, built from source, 0123abc") && !s.row("Updates") && !s.row("Restart"), "built from source, it offers what it can't do");
}

// What can be set, wherever it lies: a press on what a setting says changes that one and no other, nothing is cut or lies
// outside, and the keys reach it all.
void settings()
{
    static const QHash<QString, QString> here{{"Equaliser", "Equaliser: Flat"}, {"Afloat", "Afloat 1.0"}};
    using Act = Scene::Act;
    const auto rows = [](const Stage &s) {
        QStringList v;
        for (const Scene::Spot &q : s.scene.spots())
            if (q.act == Act::Row)
                v << q.name;
        return v;
    };
    bool threads = false, list = false;
    for (const auto [w, h, songs] : {std::tuple{480, 300, 30}, {480, 700, 30}, {900, 380, 30}, {1000, 1100, 30}, {1100, 700, 30}, {1280, 720, 30}, {1366, 768, 30}, {1902, 1062, 30}, {2560, 1440, 30}, {1902, 1062, 0}}) {
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + (songs ? "" : " without a song");
        Stage s(songs, w, h);
        s.invented.starts = "off";
        s.invented.profile = "Ana Fairwater";
        s.invented.tellNow();
        s.run(1);
        const bool round = songs && layoutOf(float(w), float(h), true).threads;
        (round ? threads : list) = true;
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(1.2);
        check(s.scene.place() == Place::Settings, "they don't open" + where);
        check(std::any_of(s.scene.things().begin(), s.scene.things().end(), [&](const auto &t) { return t.first == gearId + 0; }), "the sign is gone" + where);

        QStringList seen; // every one, by the keys
        for (int i = 0; i < 30 && s.scene.inHand(); ++i) {
            const Scene::Spot in = *s.scene.inHand();
            if (seen.contains(in.name))
                break;
            seen << in.name;
            check(in.box.x >= -20 && in.box.y >= 0 && in.box.x + in.box.w <= w + 20 && in.box.y + in.box.h <= h, in.name.toStdString() + " lies outside" + where);
            const auto t = s.scene.things().find(in.id / 8 * 8 + Name);
            const QString name = in.name.section(", ", 0, 0);
            if (round && t != s.scene.things().end() && name != "The river is" && name != "Drag it and it") {
                const float scale = t->second.h / Inks::height, size = t->second.letters / 1.4f / scale;
                check(t->second.w / scale >= wide(here.value(name, name), {Face::Serif, size, 500, false, .015f}), "cut: " + name.toStdString() + where);
                check(size * scale >= 14, "small: " + name.toStdString() + where + ", " + std::to_string(size * scale));
                check(t->second.x >= 0 && t->second.x + t->second.w <= float(w) + 8, "outside: " + name.toStdString() + where);
            }
            s.key(Qt::Key_Down);
            s.run(.4);
        }
        check(seen.filter("lrclib.net").size() == 1, "where the lyrics come from isn't said" + where);
        for (const char *name : {"Lists along a curve", "Clean up song titles", "Find lyrics on lrclib.net", "Bright river for bright covers", "Equal loudness", "Keep playing similar songs"})
            check(seen.filter(QString(name) + ", ").size() == 1, std::string("missing ") + name + where);
        check(seen.size() == 13, std::to_string(seen.size()) + " settings are reached by the keys" + where);

        // Those that lie further from the one in hand, too, closer to each other: each where it is seen.
        s.key(Qt::Key_Home);
        s.run(1);
        for (const QString &full : seen)
            for (const float down : {.08f, .5f, .92f}) {
                const QString name = full.section(", ", 0, 0);
                const auto &all = s.scene.spots();
                const auto q = std::find_if(all.begin(), all.end(), [&](const Scene::Spot &x) { return x.act == Act::Row && x.name.section(", ", 0, 0) == name; });
                if (name == "Sources" || name == "Equaliser" || name == "Keyboard shortcuts" || name == "Afloat" || q == all.end())
                    continue;
                const auto t = s.scene.things().find(q->id / 8 * 8 + Name); // on what is written there
                if (t == s.scene.things().end() || t->second.V < .4f)
                    continue;
                const QStringList before = rows(s);
                s.scene.point(q->box.x + q->box.w * .3f, t->second.Y + (down - .5f) * t->second.letters);
                s.run(.1);
                s.scene.press();
                s.scene.release();
                s.run(.3);
                int others = 0, itself = 0;
                for (const QString &x : rows(s))
                    if (!before.contains(x))
                        ++(x.section(", ", 0, 0) == name ? itself : others);
                check(itself == 1 && others == 0, name.toStdString() + ", where it lies, pressed at " + std::to_string(down) + where + " changes " + std::to_string(itself) + " and " + std::to_string(others) + " others");
                s.scene.leave();
            }

        for (const QString &full : seen) { // by hand, all over it
            const QString name = full.section(", ", 0, 0);
            s.key(Qt::Key_Home);
            s.run(.8);
            for (int i = 0; i < 13 && s.scene.inHand() && s.scene.inHand()->name.section(", ", 0, 0) != name; ++i) {
                s.key(Qt::Key_Down);
                s.run(.4);
            }
            s.run(.8);
            for (const float down : {.03f, .5f, .97f}) {
                const auto all = s.scene.spots();
                const auto q = std::find_if(all.begin(), all.end(), [&](const Scene::Spot &x) { return x.act == Act::Row && x.name.section(", ", 0, 0) == name; });
                if (q == all.end())
                    return check(false, name.toStdString() + " isn't there" + where + ", but " + rows(s).join("; ").toStdString() + ", in hand " + (s.scene.inHand() ? s.scene.inHand()->name.toStdString() : "nothing"));
                const QStringList before = rows(s);
                s.scene.point(q->box.x + q->box.w / 2, q->box.y + q->box.h * down);
                s.run(.1);
                s.scene.press();
                s.scene.release();
                s.run(.4);
                const std::string what = name.toStdString() + ", pressed at " + std::to_string(down) + where;
                const Place leads = name == "Sources" ? Place::Sources : name == "Equaliser" ? Place::Sound : name == "Keyboard shortcuts" ? Place::Keys : name == "Afloat" ? Place::Self : Place::Settings;
                check(s.scene.place() == leads, what + " leads to " + std::to_string(int(s.scene.place())));
                if (leads != Place::Settings) {
                    s.key(Qt::Key_Escape);
                    s.scene.leave();
                    s.run(.8);
                    check(s.scene.place() == Place::Settings, what + ": there is no way back");
                    continue;
                }
                const QStringList after = rows(s);
                int others = 0, itself = 0;
                for (const QString &x : after)
                    if (!before.contains(x))
                        ++(x.section(", ", 0, 0) == name ? itself : others);
                check(itself == 1 && others == 0, what + " changes " + std::to_string(itself) + " and " + std::to_string(others) + " others");
                s.scene.leave();
                s.run(.6);
            }
        }
        check(s.scene.place() == Place::Settings, "they went away" + where);
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(.5);
        check(s.scene.place() == Place::Home, "the same keys don't close them" + where);
    }
    check(threads && list, "not both ways were seen");

    // Names from outside may be long: they stay inside and clear of what lies beside them, with a title of two lines too.
    for (const auto [w, h] : {std::pair{1280, 720}, {1366, 768}, {1902, 1062}, {1100, 700}}) {
        Stage s(30, w, h);
        s.invented.starts = "off";
        s.invented.profile = QString("Ana Fairwater of the Upper River ").repeated(4);
        s.invented.sound = QString("A sound of one's own ").repeated(4);
        s.invented.tellNow();
        s.run(1);
        for (const char *title : {"An Extraordinarily Long Title About a River That Would Not Stop Running", "Midnight Drive (Slowed + Reverb)", "Lanterns over the Northern Water", "Rain"}) {
            s.scene.act({0, Act::Go, int(Place::Home)});
            s.invented.say({{"songs", QJsonArray{QJsonObject{{"key", Invented::key(s.invented.queue[s.invented.at])}, {"title", title}, {"artist", "Someone"}, {"length", 140}}}}});
            s.run(1);
            const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + " under " + title;
            s.scene.act({0, Act::Go, int(Place::Settings)});
            s.run(1.2);
            if (!layoutOf(float(w), float(h), true).threads)
                continue;
            const auto &all = s.scene.spots();
            for (size_t i = 0; i < all.size(); ++i) {
                if (all[i].act != Act::Row && all[i].act != Act::Way)
                    continue;
                if (const QString name = all[i].name.section(", ", 0, 0); name == "Clean up song titles" || name == "Find lyrics on lrclib.net") {
                    const Thing &t = s.scene.things().at(all[i].id);
                    const float scale = t.h / Inks::height;
                    check(t.w / scale >= wide(here.value(name, name), {Face::Serif, t.letters / 1.4f / scale, 500, false, .015f}), "cut beside a long title: " + name.toStdString() + where);
                }
                const world::Box &a = all[i].box;
                check(a.x > -20 && a.x + a.w < w + 20 && a.y > 0 && a.y + a.h < h, all[i].name.left(30).toStdString() + " lies outside" + where);
                for (size_t j = 0; j < all.size(); ++j) {
                    const world::Box &b = all[j].box;
                    if (i != j && all[j].act != Act::None && !all[j].name.isEmpty())
                        check(a.x + a.w <= b.x + 1 || b.x + b.w <= a.x + 1 || a.y + a.h <= b.y + 1 || b.y + b.h <= a.y + 1, all[i].name.left(30).toStdString() + " lies on " + all[j].name.left(30).toStdString() + where);
                }
            }
        }
    }

    // Where the words come from is said before they are asked for, too.
    for (const auto [w, h] : {std::pair{480, 700}, {1366, 768}}) {
        Stage s(30, w, h);
        s.invented.sung = false;
        s.invented.tellNow();
        s.run(1);
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(1);
        check(rows(s).filter("Find lyrics on lrclib.net, off").size() == 1, "lrclib.net isn't said while they are off at " + std::to_string(w));
    }

    // Each way of what has more than two; and the lowest of the river's is that nothing moves, and it stays so.
    Stage s(30, 1366, 768);
    s.run(1);
    s.scene.act({0, Act::Go, int(Place::Settings)});
    s.run(1);
    int told = 0;
    QObject::connect(&s.scene, &Scene::chosen, &s.scene, [&] { ++told; });
    const auto way = [&](const QString &name) {
        for (const Scene::Spot &q : std::vector(s.scene.spots()))
            if (q.act == Act::Way && q.name.startsWith(name)) {
                s.scene.point(q.box.x + q.box.w / 2, q.box.y + q.box.h / 2);
                s.run(.2);
                s.scene.press();
                s.scene.release();
                s.run(.5);
                return;
            }
        check(false, "no way " + name.toStdString());
    };
    way("The river is: slow");
    check(s.scene.calm == 1 && !s.scene.still && told == 1, "it doesn't run slowly");
    way("The river is: lively");
    check(s.scene.calm == 0 && !s.scene.still && told == 2, "it isn't lively");
    way("The river is: still");
    check(s.scene.still && told == 3 && s.scene.place() == Place::Settings, "something moves");
    way("The river is: still");
    check(s.scene.still && told == 3 && s.scene.place() == Place::Settings, "what is chosen isn't left alone");
    way("The river is: usual");
    check(!s.scene.still && s.scene.calm == .5f && told == 4, "it doesn't move again");
    way("Drag it and it: lights up");
    check(s.scene.hand == Scene::Light && told == 5, "the hand doesn't light");
    way("Drag it and it: stirs");
    check(s.scene.hand == Scene::Wake && told == 6, "the hand doesn't stir");
    way("Drag it and it: comes along");
    check(s.scene.hand == Scene::Along && told == 7, "it doesn't come along");
    Stage kept(30, 1366, 768); // as the window opens it after an evening without movement
    kept.scene.still = true;
    kept.scene.calm = 1;
    kept.run(1);
    kept.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
    kept.run(1);
    check(kept.scene.still && rows(kept).contains("The river is, still"), "it moves though it was off");
}

// Threads are seen in the settings and nowhere else; the ways in and out of there.
void threads()
{
    using Act = Scene::Act;
    for (const auto [w, h] : {std::pair{1100, 700}, {1280, 720}, {1366, 768}, {1902, 1062}, {2560, 1440}}) {
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h);
        Stage s(30, w, h);
        s.invented.starts = "off";
        s.invented.tellNow();
        s.run(2);
        if (!layoutOf(float(w), float(h), true).threads) {
            check(false, "no room for threads" + where);
            continue;
        }
        const auto quiet = [&](const std::string &when) {
            s.run(.6);
            check(s.scene.place() == Place::Home && s.scene.threads() == 0, std::to_string(s.scene.threads()) + " threads in the song's view " + when + where);
        };
        const auto open = [&](const std::string &when) {
            s.run(.6);
            check(s.scene.place() == Place::Settings && s.scene.threads() == 12, std::to_string(s.scene.threads()) + " threads in the settings " + when + where);
        };
        const auto cover = [&] {
            float side = 0;
            for (const auto &[id, x] : s.scene.things())
                side = id >= coverId && id < coverId + 90 && x.wanted ? x.S : side;
            return side;
        };
        quiet("without a hand");
        const float large = cover();
        for (int i = 0; i < 40; ++i) { // all over it
            s.scene.point(float(w) * (.03f + .94f * float(i % 8) / 7), float(h) * (.03f + .94f * float(i / 8) / 4));
            s.run(.1);
            check(s.scene.threads() == 0, "a thread for a hand" + where);
        }
        const auto water = [&] { // below the cover
            s.scene.point(float(w) * .25f, float(h) * .985f);
            s.run(.1);
        };
        s.press(Act::Go, int(Place::Settings));
        open("by the sign");
        check(large > 0 && std::abs(cover() - large) < 1 && s.spot(Act::Toggle) && s.spot(Act::Like), "the song's view changes" + where);
        s.press(Act::Go, int(Place::Settings));
        quiet("after the sign");
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        open("by the keys");
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        quiet("after the keys");
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        water();
        s.scene.press();
        for (int i = 0; i < 10; ++i) {
            s.scene.point(float(w) * (.25f + .02f * float(i)), float(h) * .985f);
            s.run(.03);
        }
        s.scene.release();
        open("after a drag");
        water();
        s.scene.press();
        for (int i = 0; i <= 12; ++i) { // round, and back to where it began
            s.scene.point(float(w) * .25f - 40 + 40 * std::cos(float(i) * .5236f), float(h) * .985f - 30 * std::sin(float(i) * .5236f));
            s.run(.03);
        }
        s.scene.release();
        open("after a drag that comes back");
        for (const char *name : {"Sources", "Equaliser", "Keyboard shortcuts", "Afloat"}) { // lists of their own, and back
            const auto &all = s.scene.spots();
            const auto q = std::find_if(all.begin(), all.end(), [&](const Scene::Spot &x) { return x.act == Act::Row && x.name.startsWith(name); });
            if (q == all.end())
                return check(false, std::string(name) + " isn't there" + where);
            s.scene.point(q->box.x + q->box.w / 2, q->box.y + q->box.h / 2);
            s.run(.1);
            s.scene.press();
            s.scene.release();
            s.run(.6);
            check(s.scene.place() != Place::Settings && s.scene.threads() == (s.scene.place() == Place::Sources ? 4 : 0), std::string(name) + " doesn't open, or threads lie over it" + where);
            s.key(Qt::Key_Escape);
            open(std::string("back from ") + name);
        }
        s.scene.write("ri");
        s.run(.3);
        check(s.scene.place() == Place::Search, "one can't search from there" + where);
        for (int i = 0; i < 3 && s.scene.place() == Place::Search; ++i) {
            s.key(Qt::Key_Escape);
            s.run(.5);
        }
        open("back from a search");

        // The bars are theirs from end to end, there and in the song's view.
        for (const bool in : {true, false}) {
            const Layout l = layoutOf(float(w), float(h), true);
            for (const float x : {l.line.x + 1, l.line.x + l.line.w - 1, l.line.x + l.line.w + 4}) {
                const auto was = s.asked("seek").size();
                s.scene.point(x, l.line.y + l.line.h / 2);
                s.run(.3);
                s.scene.press();
                s.run(.3);
                s.scene.release();
                check(s.asked("seek").size() == was + 1 && s.scene.place() == (in ? Place::Settings : Place::Home), "the line isn't pulled at " + std::to_string(x) + where);
            }
            s.invented.volume = 40;
            s.invented.tellNow();
            s.scene.point(l.rail.x + l.rail.w - 1, l.rail.y + 1);
            s.run(.3);
            s.scene.press();
            s.scene.point(l.rail.x + l.rail.w, l.rail.y + 1);
            s.run(.3);
            s.scene.release();
            check(s.player.now().volume == 100, "the volume isn't pulled to its end" + where);
            if (in) {
                water();
                s.scene.press();
                s.scene.release();
                quiet("after a press on water");
            }
        }
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(.5);
        s.key(Qt::Key_Escape);
        quiet("after Esc");
    }

    // Words that are sung make room for the settings, and come back.
    Stage s(30, 1366, 768);
    s.run(3);
    const auto sung = [&] {
        s.invented.position = 3.4 * 2 + 1.2; // in the middle of a line
        s.invented.tellNow();
        s.run(.5);
        for (const auto &[id, t] : s.scene.things())
            if (id >= sungId && id < sungId + 4000 && t.wanted)
                return true;
        return false;
    };
    check(sung(), "nothing is sung");
    s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
    check(!sung(), "words lie under the settings");
    s.scene.resize(480, 700); // while they are open
    s.run(1);
    check(s.scene.place() == Place::Settings && s.scene.threads() == 0 && s.scene.inHand() && s.scene.inHand()->name.startsWith("Sources"), "a small window has no list");
    s.scene.resize(1366, 768);
    s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
    check(sung() && s.scene.threads() == 0, "nothing is sung afterwards");

    // The first start, without a song: the sign leads to the sources.
    Stage first(0, 1366, 768);
    first.invented.profile.clear();
    first.invented.tellNow();
    first.run(1);
    first.press(Act::Go, int(Place::Settings));
    first.run(1);
    const auto &all = first.scene.spots();
    const auto account = std::find_if(all.begin(), all.end(), [](const Scene::Spot &q) { return q.act == Act::Row && q.name.startsWith("Sources"); });
    if (account == all.end())
        return check(false, "the sources aren't in the settings at the first start");
    first.scene.point(account->box.x + account->box.w / 2, account->box.y + account->box.h / 2);
    first.run(.1);
    first.scene.press();
    first.scene.release();
    first.run(.5);
    check(first.scene.place() == Place::Sources && first.scene.threads() == 4, "the sources don't open at the first start");
    first.press(first.row("SoundCloud"), "SoundCloud");
    first.run(.5);
    check(first.scene.place() == Place::Who, "the account doesn't open at the first start");
}

// Where the music comes from: what is on flows into the song that plays, or into the name while nothing does. All of it is
// reached by hand and by the keys, says how it is, and turns off and on.
void server()
{
    using Act = Scene::Act;
    const auto open = [](Stage &s) {
        s.run(.5);
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(.5);
        s.press(s.row("Sources"), "the sources");
        s.run(1);
        for (int i = 0; i < 9 && !(s.scene.inHand() && s.scene.inHand()->name.startsWith("Home server")); ++i) {
            s.key(Qt::Key_Down);
            s.run(.5);
        }
        s.key(Qt::Key_Return);
        s.run(.7);
        check(s.scene.place() == Place::Server, "the home server doesn't open");
    };
    const auto type = [](Stage &s, const QString &text) {
        for (const QChar c : text)
            s.key(0, c);
        s.run(.1);
    };
    // Nothing of what is written for a server is looked for, wherever that would be.
    const auto quiet = [](Stage &s, const std::string &when) {
        s.run(1.2);
        check(s.asked("find").isEmpty() && s.asked("search").isEmpty() && s.asked("people").isEmpty() && s.asked("folder").isEmpty(), "what is for a server is searched for " + when);
        for (const Scene::Spot &q : s.scene.spots())
            check(!q.name.contains("hunter") || (q.id == typedId && !s.scene.hides()), "the password can be read " + when); // but the next address, by whoever hears it as by whoever sees it
    };
    const auto values = [](Stage &s) {
        s.run(.1);
        for (auto o = s.invented.asked.crbegin(); o != s.invented.asked.crend(); ++o)
            if ((*o)["do"] == "server")
                return QJsonDocument(*o).toJson(QJsonDocument::Compact).toStdString();
        return std::string();
    };
    const QString mine = "music.example/nd", trust = "This server has no encryption (https): others in the same network could see what gets you in. Connect all the same?";

    // All of it lies inside, at every size, in every state.
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1024, 640}, {1366, 768}, {1902, 1062}, {2560, 1440}})
        for (int state = 0; state < 9; ++state) {
            const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + " in state " + std::to_string(state);
            Stage s(30, w, h);
            const QString at = "https://a-very-long-name-of-a-server-at-home.fairwater.example:4533/music";
            if (state > 3)
                s.invented.tellServer({{"address", state == 4 ? "http://nas.local:4533" : at}});
            if (state == 6)
                s.invented.tellSources("server", {{"trouble", "The server doesn't take the name and password any more. Connect it again."}});
            open(s);
            if (state == 1 || state == 2 || state == 3) {
                type(s, at);
                for (int i = 1; i < state; ++i) {
                    s.key(Qt::Key_Return);
                    type(s, "Ana Fairwater, who has a long name there");
                }
            }
            if (state == 7)
                s.invented.tellServer({{"trying", true}});
            if (state == 8)
                s.invented.tellServer({{"note", trust}, {"plain", true}});
            s.run(.8);
            const int offers = s.offers(where);
            const int many[] = {0, 2, 2, 2, 2, 2, 3, 1, 2}; // where it is low there is no room for one of three
            check(offers == many[state] || (state == 6 && h <= 640 && offers == 2 && s.spot(Act::Again) && s.spot(Act::Leave)), std::to_string(offers) + " offers" + where);
            check(!s.goesTo().isEmpty() && s.scene.threads() == 0, "nothing is said" + where);
        }

    // Its address, a name and the password, by Enter, by Tab, and by hand.
    for (int way = 0; way < 3; ++way) {
        Stage s(30, 1366, 768);
        const auto on = [&](const char *what) { way == 0 ? s.key(Qt::Key_Return) : way == 1 ? s.key(Qt::Key_Tab) : s.press(s.row(what) ? s.row(what) : s.spot(Act::GoOn), what); s.run(.7); };
        open(s);
        check(s.goesTo().contains("Type its address above"), "it isn't said what to do: " + s.goesTo().toStdString());
        type(s, mine);
        on("Go on");
        check(s.goesTo() == "Type your name on " + mine + ".", "the name isn't asked for: " + s.goesTo().toStdString());
        s.key(Qt::Key_Tab); // nothing was written yet
        s.key(Qt::Key_Return);
        type(s, "ana");
        check(!s.scene.hides(), "the name is hidden");
        on("Go on");
        check(s.scene.hides() && s.goesTo().startsWith("Type your password on " + mine), "the password isn't asked for: " + s.goesTo().toStdString());
        type(s, "iiii");
        const float narrow = s.scene.things().at(typedId).w;
        for (int i = 0; i < 4; ++i)
            s.key(Qt::Key_Backspace);
        s.scene.input({}, "WW");
        s.scene.input("WWWW", {});
        s.run(.1);
        check(s.scene.things().at(typedId).w == narrow, "the password's letters are painted");
        for (int i = 0; i < 4; ++i)
            s.key(Qt::Key_Backspace);
        type(s, "hunter 2 ");
        quiet(s, "while it is typed");
        check(s.asked("server").isEmpty(), "it is connected too early");
        if (way == 1) { // Tab doesn't send a password
            s.key(Qt::Key_Tab);
            s.run(.5);
            check(s.asked("server").isEmpty() && s.scene.place() == Place::Server, "Tab sends the password, or leaves");
            s.key(Qt::Key_Return);
        } else
            on("Connect");
        check(values(s) == R"({"do":"server","on":false,"values":["music.example/nd","ana","hunter 2 "]})", "asked was " + values(s));
        s.run(.7);
        check(!s.scene.hides() && s.goesTo() == "Looking for your server…" && s.spot(Act::CallOff), "it isn't said that it is looked for: " + s.goesTo().toStdString());
        type(s, "hunter");
        s.scene.input({}, "hunter");
        s.scene.input("hunter", {});
        quiet(s, "while it is connected");
        s.invented.tellServer({{"trying", false}, {"address", "https://" + mine}});
        s.invented.tellSources("server", {{"who", "ana"}});
        s.run(.1);
        const Scene::Spot *where = s.spot(Act::TurnOff);
        if (!where)
            check(false, "one can't turn it off");
        else { // "Cancel" lay there until now
            s.scene.point(where->box.x + 20, where->box.y + where->box.h / 2);
            s.run(.05);
            s.scene.press();
            s.scene.release();
            s.scene.leave();
            check(s.asked("source").isEmpty() && s.asked("serveroff").isEmpty(), "whoever cancels turns it off");
        }
        s.run(1);
        check(s.goesTo().startsWith("Connected to " + mine + " as ana. "), "it isn't said that it is connected: " + s.goesTo().toStdString());
        type(s, "hunter");
        quiet(s, "after it was connected");
        s.key(Qt::Key_Escape);
        check(s.scene.place() == Place::Server, "escape leaves at once");
        type(s, "2");
        quiet(s, "after escape");
        s.key(Qt::Key_Escape);
        s.key(Qt::Key_Escape);
        s.run(.7);
        check(s.scene.place() == Place::Sources && s.row("Home server, on, " + mine), "it doesn't stand among the sources");
        check(s.goesTo().endsWith("YouTube and your home server."), "it isn't said that searches go there: " + s.goesTo().toStdString());
        s.press(s.row("Home server"), "the server");
        s.run(.8);
        s.press(Act::Leave);
        check(s.asked("serveroff").size() == 1, "it isn't disconnected");
        s.run(.7);
        check(s.goesTo().contains("Type its address above"), "it is still there");
    }

    // A password that an input method still holds goes with its page, however that is left.
    for (int way = 0; way < 4; ++way) {
        Stage s(30, 1366, 768);
        open(s);
        for (const char *text : {"nas.local:4533", "ana"}) {
            type(s, text);
            s.key(Qt::Key_Return);
        }
        check(s.scene.hides(), "the password isn't asked for");
        s.scene.input({}, "hunter");
        const auto leaves = [&] {
            if (way == 0)
                s.key(Qt::Key_Escape), s.key(Qt::Key_Escape);
            else if (way == 1)
                s.key(Qt::Key_Backtab);
            else if (way == 2)
                s.scene.shortcut(Qt::Key_L, Qt::AltModifier);
            else
                s.press(Act::CallOff);
        };
        leaves();
        s.scene.input("hunter", {}); // it lets go, late
        quiet(s, "once its page was left, way " + std::to_string(way));
        check(s.scene.place() != Place::Search, "a password begins a search");
    }

    // A try in vain says why, and is mended without typing all of it again. The password is.
    {
        Stage s(30, 1366, 768);
        open(s);
        const auto fill = [&] {
            for (const char *text : {"nas.local:4533", "ana", "hunter2"}) {
                type(s, text);
                s.key(Qt::Key_Return);
            }
            s.run(.3);
        };
        fill();
        s.invented.tellServer({{"trying", false}, {"note", "The name or the password is wrong."}});
        s.run(1);
        type(s, "ab");
        quiet(s, "after a try in vain");
        s.key(Qt::Key_Backspace);
        s.key(Qt::Key_Backspace);
        s.run(.7);
        check(s.goesTo() == "The name or the password is wrong.", "it isn't said why: " + s.goesTo().toStdString());
        s.press(Act::Again);
        s.key(Qt::Key_Return);
        s.key(Qt::Key_Return);
        s.key(Qt::Key_Return); // there is no password yet
        check(s.asked("server").size() == 1 && s.scene.hides(), "the password was kept");
        s.key(Qt::Key_Backspace); // back to the name
        check(!s.scene.hides(), "one can't go back to the name");
        s.key(Qt::Key_Backspace);
        s.key(Qt::Key_Return);
        type(s, "hunter3");
        s.key(Qt::Key_Return);
        check(values(s) == R"({"do":"server","on":false,"values":["nas.local:4533","an","hunter3"]})", "asked was " + values(s));

        // Without encryption only on the listener's word, which nobody gives by a press that was for something else.
        s.invented.tellServer({{"trying", false}, {"note", trust}, {"plain", true}});
        s.run(1);
        check(s.goesTo() == trust && s.spot(Act::Yes), "the listener isn't asked: " + s.goesTo().toStdString());
        s.key(Qt::Key_Return);
        check(s.asked("server").size() == 2, "it is connected without encryption, unasked");
        s.key(Qt::Key_Escape);
        s.run(1);
        s.press(s.row("Home server"), "the server"); // the password went when one left: it is asked for again
        s.run(.8);
        check(!s.spot(Act::Yes) && s.spot(Act::Again), "the password outlives the page");
        s.press(Act::CallOff);
        check(s.asked("serverstop").size() == 1, "it isn't called off");
        s.run(.7);
        fill();
        s.invented.tellServer({{"trying", false}, {"note", trust}, {"plain", true}});
        s.run(1);
        s.press(Act::Yes);
        check(values(s) == R"({"do":"server","on":true,"values":["nas.local:4533","ana","hunter2"]})", "asked was " + values(s));
        s.invented.tellServer({{"trying", false}, {"note", ""}, {"plain", false}, {"address", "http://nas.local:4533"}});
        s.run(1);
        check(s.goesTo().contains("without encryption"), "it isn't said that it has no encryption: " + s.goesTo().toStdString());
        // Another one instead, in vain: this one stays, and says so.
        fill();
        s.invented.tellServer({{"trying", false}, {"note", "The server can't be reached."}});
        s.run(1);
        check(s.goesTo() == "The server can't be reached. Until then nas.local:4533 stays connected.", "it isn't said that the other one stays: " + s.goesTo().toStdString());
        // What happens to it while one is elsewhere is said there.
        s.press(Act::Again);
        s.key(Qt::Key_Return);
        s.key(Qt::Key_Return);
        type(s, "hunter2");
        s.key(Qt::Key_Return);
        s.key(Qt::Key_Escape);
        s.run(.3);
        check(s.scene.place() == Place::Sources && s.row("Home server, connecting"), "one can't leave meanwhile");
        s.invented.tellServer({{"trying", false}, {"note", "The server doesn't answer."}});
        s.run(.7);
        const auto &things = s.scene.things();
        check(std::any_of(things.begin(), things.end(), [](const auto &t) { return t.first >= saidId && t.first < saidId + 90; }), "it isn't said what became of it");
        quiet(s, "at last");
    }

    // Beside a song or at the start: one that nobody has is nothing that is wrong.
    Stage s(0, 1366, 768);
    s.run(1);
    check(!s.row("Home server") && !s.scene.loose(), "at the start stands one that nobody has");
    s.all();
    check(s.scene.threads() == 4 && s.scene.loose() == 1 && s.row("Home server, not connected"), "it isn't among all sources");
    s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
    s.run(.6);
    check(s.row("Sources, 3 of 3 on"), "the settings count one that nobody has");
}

// Playlists of a file: what they bring and what then leaves the computer is asked first, wherever one is.
void imports()
{
    using Act = Scene::Act;
    const auto song = [](Stage &s) { s.scene.shortcut(Qt::Key_Up, Qt::AltModifier); s.run(.5); };
    const QString large = "143 playlists, 10,000 songs. 12 are here already: 1,304 songs new, 214 gone. To play a song from it, its title and artist go to YouTube and SoundCloud, and to lrclib.net for its words. 2,411 songs more are left out: 10,000 songs at once are the most. Zusammenfassungen_Zusammen…assungen.csv: there are no playlists in it. 3 more files gave nothing.";
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1024, 640}, {1366, 768}, {1902, 1062}, {2560, 1440}})
        for (const bool most : {false, true}) {
            const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + (most ? " with much to say" : "");
            Stage s(30, w, h);
            if (most)
                s.invented.offers = large;
            s.run(.5);
            s.player.openLists({"/a.csv"}); // as when it is dropped
            s.run(1);
            check(s.scene.place() == Place::Folder && s.goesTo() == s.invented.offers, "it isn't asked" + where + ": " + s.goesTo().toStdString());
            const auto *yes = s.spot(Act::Yes), *no = s.spot(Act::CallOff);
            check(yes && no && !s.spot(Act::Folder) && !s.spot(Act::Lists), "there is no answer to give" + where);
            float under = 0;
            s.scene.point(yes ? yes->box.x + 60 : 0, yes ? yes->box.y - 60 : 0); // a hand on the text does nothing to it
            s.run(1);
            for (const auto &[id, t] : s.scene.things())
                if (id == noteId || (id > noteMoreId && id < noteMoreId + 12)) {
                    under = std::max(under, float(t.y));
                    check(t.X + t.S * t.aspect <= float(w) + 6, "the text runs out of the window" + where);
                }
            check(under > 0, "nothing is to be read" + where);
            check(s.spot(Act::Yes) && s.spot(Act::CallOff), "the answers disappeared" + where);
            for (const auto *q : {s.spot(Act::Yes), s.spot(Act::CallOff)})
                if (q)
                    check(q->box.x >= 0 && q->box.x + q->box.w <= float(w) + 1 && q->box.y + q->box.h <= float(h) && q->box.y + q->box.h / 2 > under, q->name.toStdString() + " lies outside or on the text" + where);
        }
    // No, by the button, by the way back, and by going elsewhere.
    for (int how = 0; how < 3; ++how) {
        Stage s(30, 1366, 768);
        s.run(.5);
        s.player.openLists({"/a.csv"});
        s.run(1);
        s.scene.write("never mind"); // nothing is written over it
        s.run(.2);
        check(s.scene.place() == Place::Folder && s.spot(Act::Yes), "typing takes the question away");
        s.key(Qt::Key_Return); // the first time it only takes an answer in hand
        s.run(.2);
        check(s.asked("take").isEmpty() && s.scene.inHand() && s.scene.inHand()->act == Act::Yes, "Enter says yes at once");
        how == 0 ? s.press(Act::CallOff) : how == 1 ? s.key(Qt::Key_Escape) : song(s);
        s.run(.7);
        const auto said = s.invented.asked;
        const auto last = std::find_if(said.rbegin(), said.rend(), [](const QJsonObject &o) { return o["do"] == "take"; });
        check(last != said.rend() && !(*last)["on"].toBool() && s.scene.place() == Place::Home, "it isn't a no, or one isn't back at the song: " + std::to_string(how));
        check(s.player.offer().text.isEmpty() && s.player.lists().front().title != "From a file", "they came all the same");
    }
    // Yes, from the page where one chooses a file.
    for (const bool hand : {true, false}) {
        Stage s(30, 1366, 768);
        s.invented.slow = .2;
        s.run(.5);
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(.5);
        s.press(s.row("Sources"), "the sources");
        s.run(1);
        for (int i = 0; i < 9 && !(s.scene.inHand() && s.scene.inHand()->name.startsWith("Your music")); ++i) {
            s.key(Qt::Key_Up);
            s.run(.4);
        }
        s.key(Qt::Key_Return);
        s.run(.8);
        s.press(Act::Lists);
        s.run(.8);
        const auto all = s.asked("lists");
        check(all.size() == 1 && s.spot(Act::Yes), "it isn't asked for a file");
        if (hand)
            s.press(Act::Yes);
        else {
            s.key(Qt::Key_Return);
            s.key(Qt::Key_Return);
        }
        s.run(.3);
        check(s.goesTo() == "Adding them…" && !s.spot(Act::Yes) && !s.spot(Act::CallOff), "it isn't said that they are being added: " + s.goesTo().toStdString());
        s.settle();
        check(s.scene.place() == Place::Mine && s.asked("take").size() == 1, "one doesn't see what came");
    }
    // A song that was found by its name can be another one.
    Stage s(30, 1366, 768);
    s.run(1);
    check(!s.spot(Act::Wrong), "a song of one's own is doubted");
    s.invented.guess = true;
    s.invented.tellNow();
    s.scene.point(300, 300);
    s.run(.5);
    s.press(Act::Wrong);
    s.run(.3);
    check(s.asked("wrong").size() == 1 && !s.spot(Act::Wrong), "it isn't said that it is another song");
}

// The program that YouTube needs: which one runs, who keeps it up to date, and one press that changes that.
void upkeep()
{
    using Act = Scene::Act;
    const auto open = [](Stage &s) {
        s.run(.5);
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(.5);
        s.press(s.row("Sources"), "the sources");
        s.run(1);
        for (int i = 0; i < 9 && !(s.scene.inHand() && s.scene.inHand()->name.startsWith("YouTube")); ++i) {
            s.key(Qt::Key_Down);
            s.run(.5);
        }
        s.key(Qt::Key_Return);
        s.run(.8);
        check(s.scene.place() == Place::Source, "YouTube doesn't open");
    };
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1024, 640}, {1366, 768}, {1902, 1062}, {2560, 1440}})
        for (int state = 0; state < 6; ++state) {
            const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + " in state " + std::to_string(state);
            Stage s(30, w, h);
            s.invented.tellSources("youtube", {{"on", state != 4}, {"trouble", state == 3 ? "yt-dlp couldn't be fetched: github.com can't be reached." : ""}, {"tool", QJsonObject{{"name", "yt-dlp"}, {"version", state == 1 ? "" : "2027.01.05"}, {"ours", state != 5}, {"kept", state != 2}}}});
            open(s);
            check(s.offers(where) == (state == 4 ? 1 : 2) && !s.spot(state == 2 ? Act::Leaves : Act::Keeps) && !s.spot(Act::Leaves) == (state == 2 || state == 4), "it offers the wrong things" + where);
            const QString says = s.goesTo();
            const bool right = state == 0 ? says.endsWith("which Afloat fetches from github.com and keeps up to date. Now version 2027.01.05 runs.") : state == 1 ? says.endsWith("keeps up to date.") : state == 2 ? says.endsWith("which you keep up to date yourself. Now version 2027.01.05 runs.") : state == 3 ? says.startsWith("yt-dlp couldn't be fetched") : state == 5 ? says.endsWith("Now your own runs, version 2027.01.05.") : !says.contains("yt-dlp");
            check(right, "it says " + says.toStdString() + where);
        }
    for (const bool hand : {true, false}) {
        Stage s(30, 1366, 768);
        open(s);
        for (const bool on : {false, true}) {
            const Act act = on ? Act::Keeps : Act::Leaves;
            if (hand)
                s.press(act);
            else {
                for (int i = 0; i < 4 && !(s.scene.inHand() && s.scene.inHand()->act == act); ++i)
                    s.key(Qt::Key_Down);
                s.key(Qt::Key_Return);
            }
            s.run(.7);
            const auto asked = s.asked("tool");
            QJsonObject last;
            for (const QJsonObject &o : s.invented.asked)
                if (o["do"] == "tool")
                    last = o;
            check(asked.size() == (on ? 2 : 1) && last["on"].toBool() == on && s.scene.place() == Place::Source, "it isn't asked for");
            check(s.goesTo().contains(on ? "Afloat fetches" : "you keep"), "it isn't said who does it now: " + s.goesTo().toStdString());
        }
        check(s.asked("source").isEmpty(), "YouTube was turned off with it");
    }
}

// What a song waits for is said as long as it does.
void waiting()
{
    Stage s(30, 1366, 768);
    s.run(1);
    const auto now = [&](bool waiting, const char *note) { s.invented.say({{"now", QJsonObject{{"playing", true}, {"waiting", waiting}, {"position", 0}, {"length", 100}, {"note", note}}}}); };
    const auto stands = [&] {
        for (const auto &[id, t] : s.scene.things())
            if (id == waitsId || (id >= saidId && id < saidId + 90))
                return true;
        return false;
    };
    now(true, "Fetching yt-dlp, which this song needs…");
    s.run(1);
    check(stands(), "it isn't said what the song waits for");
    s.run(20);
    check(stands(), "after a while it isn't said any more");
    s.scene.act({0, Scene::Act::Go, int(Place::Likes)});
    s.run(1);
    s.key(Qt::Key_Down);
    s.run(1);
    const auto &things = s.scene.things();
    check(s.speech().contains("Fetching yt-dlp") && things.contains(waitsId) && things.contains(aboutId + 5)
          && waitsId != aboutId + 5, "waiting hides the position in the list");
    now(false, "");
    s.run(2);
    check(!stands(), "it is still said while the song plays");
}

// Sources that come and go: each with one press where it stands what that means, else from its page.
void adds()
{
    using Act = Scene::Act;
    const auto wait = [](Stage &s) { s.wait(400); };
    const auto lies = [](Stage &s, const std::string &where) { // inside, and on nothing else
        const auto &all = s.scene.spots();
        for (const Scene::Spot &q : all) {
            const bool words = q.id == noteId || q.id == addsId, offer = q.id >= whoId && q.id < whoId + 8;
            if ((!words && !offer) || q.name.isEmpty())
                continue;
            check(q.box.x >= 0 && q.box.y >= 0 && q.box.x + q.box.w <= float(s.w) + 30 && q.box.y + q.box.h <= float(s.h) + 4, q.name.toStdString() + " lies outside" + where);
            for (const Scene::Spot &o : all)
                if (o.id != q.id && !o.name.isEmpty() && ((o.id == noteId || o.id == addsId) || (o.id >= whoId && o.id < whoId + 8) || o.act == Act::Row))
                    check(o.box.y + o.box.h < q.box.y + 3 || o.box.y > q.box.y + q.box.h - 3 || o.box.x > q.box.x + q.box.w - 1 || q.box.x > o.box.x + o.box.w - 1, o.name.toStdString() + " lies on " + q.name.toStdString() + where);
        }
    };
    const QString means = "fetched from example.org, and what you search for then goes there too.";
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1024, 640}, {1366, 768}, {1920, 1080}, {2560, 1440}})
        for (const bool song : {false, true}) {
            const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + (song ? "" : " without a song");
            Stage s(song ? 30 : 0, w, h);
            s.invented.adding = .1;
            s.invented.bare();
            s.invented.tellNow();
            s.run(1);
            if (song)
                s.scene.act({0, Act::ToSources}), s.run(1);
            else
                s.all();
            const Place was = s.scene.place();
            lies(s, where);
            QStringList seen; // where it is low some lie further down
            s.key(Qt::Key_Home);
            s.run(.7);
            for (int i = 0; i < 5; ++i) {
                seen << (s.scene.inHand() ? s.scene.inHand()->name : QString());
                s.key(Qt::Key_Down);
                s.run(.5);
            }
            s.key(Qt::Key_Home);
            s.run(.7);
            check(seen.mid(1) == QStringList{"SoundCloud, add", "YouTube, add", "Home server, not connected", "Another source, from an address or a file"} && s.goesTo().startsWith("What you search for stays on this computer."), "it isn't said how they are" + where);
            const bool one = s.scene.threads() > 0;
            if (one)
                check(s.speech().contains("Add SoundCloud and YouTube") && s.speech().contains(means), "it isn't said what a press does" + where);
            s.press(s.row("SoundCloud"), "SoundCloud" + where);
            s.run(.3);
            if (!one) { // no room for that: it has a page
                check(s.scene.place() == Place::Source && s.asked("addsource").isEmpty() && s.speech().contains(means), "it is added unsaid" + where);
                lies(s, where);
                s.press(Act::Add);
            }
            check(s.asked("addsource") == QStringList{R"({"do":"addsource","text":"soundcloud"})"}, "it isn't asked for" + where);
            wait(s);
            check(s.scene.place() == (one ? was : Place::Who), "one is somewhere else" + where);
            if (!one) {
                lies(s, where);
                check(s.spot(Act::SignIn), "one can't sign in" + where);
                s.press(Act::Return);
                s.run(.7);
                check(s.scene.place() == was, "its page doesn't lead back" + where);
            }
            check(s.row("SoundCloud, on, sign in for your likes") && s.goesTo().startsWith("What you search for goes to SoundCloud."), "it isn't there" + where);
            check(!s.speech().contains("Add SoundCloud"), "it is still to be added" + where);

            // And off again, once that is meant.
            s.press(s.row("SoundCloud"), "SoundCloud" + where);
            s.run(1);
            check(s.scene.place() == Place::Who && s.asked("addsource").size() == 1, "its page doesn't open" + where);
            lies(s, where);
            s.press(Act::Unadd);
            s.run(1);
            check(s.asked("removesource").isEmpty() && s.speech().contains("Remove SoundCloud from Afloat?") && s.spot(Act::CallOff), "it isn't asked back" + where);
            lies(s, where);
            s.press(Act::CallOff);
            s.run(1);
            check(s.asked("removesource").isEmpty() && s.spot(Act::Unadd), "a no isn't one" + where);
            s.press(Act::Unadd);
            s.run(1);
            s.press(Act::Yes);
            wait(s);
            check(s.asked("removesource").size() == 1 && s.scene.place() == was && s.row("SoundCloud, add"), "it doesn't go" + where);
        }

    // From the start its own page opens first, and says that nobody needs an account there.
    for (const char *name : {"SoundCloud", "YouTube"}) {
        Stage t(0, 1366, 768);
        t.invented.bare();
        t.invented.tellNow();
        t.run(1);
        t.press(t.row(name), name);
        t.run(1);
        check(t.scene.place() == Place::Source && t.asked("addsource").isEmpty() && t.speech().contains(means + " You don't need an account."), std::string("whether it needs an account isn't said: ") + name + ": " + t.speech().toStdString());
    }

    // By the keys alone, and why it was in vain.
    Stage s(0, 1366, 768);
    s.invented.adding = .1;
    s.invented.bare();
    s.invented.refuses = "SoundCloud isn't added: nothing usable came from there. Is the computer connected?";
    s.invented.tellNow();
    s.run(1);
    s.all();
    s.key(Qt::Key_Down);
    s.run(.6);
    s.key(Qt::Key_Return);
    s.run(.05);
    s.key(Qt::Key_Return); // under way
    wait(s);
    check(s.asked("addsource").size() == 1 && s.row("SoundCloud, not added, try again") && s.speech().contains(s.invented.refuses) && s.speech().contains("Add YouTube for songs from there. It is " + means), "it isn't said why, or what the other one means: " + s.speech().toStdString());
    s.invented.refuses.clear();
    s.key(Qt::Key_Return);
    wait(s);
    check(s.asked("addsource").size() == 2 && s.row("SoundCloud, on"), "a second try doesn't add it");
    // It can't be taken off just now: that stands on its page.
    s.key(Qt::Key_Return);
    s.run(.7);
    s.invented.refuses = "SoundCloud isn't gone: nothing can be saved right now.";
    s.press(Act::Unadd);
    s.run(1);
    s.key(Qt::Key_Return); // enter alone isn't a yes
    check(s.asked("removesource").isEmpty() && s.scene.inHand() && s.scene.inHand()->name == "Cancel", "enter alone removes it");
    s.key(Qt::Key_Down);
    s.run(.2);
    s.key(Qt::Key_Return);
    wait(s);
    check(s.scene.place() == Place::Who && s.speech().contains(s.invented.refuses) && s.spot(Act::Unadd), "it isn't said why it stays: " + s.speech().toStdString());
    // To write on, or to leave, is a no.
    s.press(Act::Unadd);
    s.run(1);
    s.scene.write("an");
    s.run(.3);
    check(!s.speech().contains("Remove SoundCloud"), "it still asks");
    s.key(Qt::Key_Escape);
    s.key(Qt::Key_Escape);
    s.run(.7);
    s.invented.refuses.clear();

    // What is to be read or pressed there is sharp: what lies deep is blurred.
    for (const bool page : {false, true}) {
        Stage clear(0, 1902, 1062);
        clear.invented.bare();
        clear.invented.tellSources();
        clear.invented.tellMore();
        clear.run(1);
        clear.all();
        if (page)
            clear.press(clear.row("Another source"), "another one");
        clear.run(2);
        int words = 0;
        for (const auto &[id, t] : clear.scene.things())
            if (t.wanted && t.kind == Want::Word && t.V > .1f && (isRow(id) || id == noteId || (id > noteMoreId && id < noteMoreId + 12)))
                ++words, check(t.D < .02f, "something to be read lies deep: " + std::to_string(id) + ", " + std::to_string(t.D) + (page ? " on a page" : ""));
        check(words > (page ? 0 : 7), "nothing is to be read");
    }

    // Somebody else's.
    s.press(s.row("Another source"), "another one");
    s.run(1);
    check(s.scene.place() == Place::Another && s.speech().contains("can do on this computer whatever you can") && s.spot(Act::Pick), "it isn't said what that is");
    s.scene.write("https://example.org/radio.afloat");
    s.run(.3);
    s.key(Qt::Key_Return);
    wait(s);
    check(s.last("another", "https://example.org/radio.afloat") && s.speech().startsWith("This source isn't from Afloat's makers. It is a program") && s.speech().trimmed().endsWith("It calls itself: Ana's radio") && s.spot(Act::Yes) && s.spot(Act::Yes)->name == "Add it", "it isn't asked back: " + s.speech().toStdString());
    s.scene.write("x"); // nothing is to be written now
    s.key(Qt::Key_Return);
    check(s.asked("anotheryes").isEmpty() && s.scene.inHand() && s.scene.inHand()->name == "Cancel", "enter alone adds it");
    s.key(Qt::Key_Escape);
    s.run(.7);
    check(s.last("anotheryes", "false") && s.scene.place() == Place::Sources, "to leave isn't a no");
    s.press(s.row("Another source"), "another one");
    s.run(1);
    s.press(Act::Pick);
    wait(s);
    s.press(Act::Yes);
    wait(s);
    check(s.last("anotheryes", "true") && s.scene.place() == Place::Sources && s.row("Ana's radio, used after the next start"), "it isn't said when it is used");
    s.press(s.row("Ana's radio"), "Ana's radio");
    s.run(1);
    check(s.scene.place() == Place::Source && s.spot(Act::Unadd) && !s.spot(Act::TurnOff), "it can't be taken off again");
    s.key(Qt::Key_Escape);
    s.run(.7);

    // One whose program is damaged.
    s.invented.tellAddOn("soundcloud", {{"damaged", true}});
    s.run(.5);
    s.press(s.row("SoundCloud, damaged"), "a damaged one");
    s.run(1);
    check(s.scene.place() == Place::Source && s.spot(Act::Add) && s.spot(Act::Unadd) && !s.spot(Act::SignIn), "it can't be mended");
    s.press(Act::Add);
    wait(s);
    check(s.scene.place() == Place::Who && s.spot(Act::SignIn), "it isn't there again");
    s.key(Qt::Key_Escape);
    s.run(.7);
    check(s.scene.place() == Place::Sources, "it doesn't lead back");

    // A name that is read from the right turns only itself.
    Stage right(0, 1366, 768);
    right.invented.bare();
    right.invented.tellSources();
    right.invented.tellMore();
    right.run(1);
    right.all();
    right.press(right.row("Another source"), "another one");
    right.run(1);
    for (const char *name : {"רדיו אנה", "𞤀𞤣𞤤𞤢𞤥"}) { // the second one's letters are two QChars each
        const QString one = QString::fromUtf8(name);
        right.invented.tellMore({{"asks", one}});
        right.run(.5);
        check(right.speech().startsWith("This source isn't from Afloat's makers.") && right.speech().trimmed().endsWith("It calls itself: " + (QChar(0x2068) + one + QChar(0x2069))), "a name turns the sentence: " + right.speech().toStdString());
    }

    // A long one isn't cut within a letter.
    right.invented.tellMore({{"asks", QString(29, 'a') + QString::fromUtf8("😀😀😀😀😀")}});
    right.run(.5);
    check(right.speech().contains("It calls itself: " + QString(29, 'a') + "…"), "a name is cut within a letter: " + right.speech().toStdString());

    // All of the question is to be read, in a narrow window too: its end is what the program calls itself.
    for (const auto [w, h] : {std::pair{320, 640}, {320, 760}, {360, 640}, {360, 760}, {400, 760}, {480, 760}, {1280, 760}}) {
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h);
        Stage s(0, w, h);
        s.invented.bare();
        s.invented.tellSources();
        s.invented.tellMore();
        s.run(1);
        s.all();
        s.press(s.row("Another source"), "another one");
        s.run(1);
        s.invented.tellMore({{"asks", "Nobody can say that this"}});
        s.run(1);
        float read = 0, under = 0, size = 0;
        for (const auto &[id, t] : s.scene.things())
            if (t.wanted && (id == noteId || (id > noteMoreId && id < noteMoreId + 12))) {
                const float scale = t.h / Inks::height;
                size = t.letters / 1.4f / scale, read += t.w / scale - 10 + float(wide(" ", {Face::Small, size})), under = std::max(under, t.y);
            }
        const auto *yes = s.spot(Act::Yes);
        QString text;
        for (const Scene::Spot &one : s.scene.spots())
            if (one.id == noteId)
                text = one.name;
        check(yes && size > 0 && text.contains("It calls itself: Nobody can say that this"), "it isn't asked" + where);
        if (yes && size > 0)
            check(read >= .975f * wide(text, {Face::Small, size}) && yes->box.y + yes->box.h <= float(h) && yes->box.y + yes->box.h / 2 > under, "the question isn't read whole" + where + ": " + std::to_string(read) + " of " + std::to_string(wide(text, {Face::Small, size})));
    }

    // One that wasn't told where the two are invites nobody to press.
    Stage lost(0, 1366, 768);
    lost.invented.bare();
    for (const char *id : {"soundcloud", "youtube"})
        lost.invented.tellAddOn(id, {{"from", ""}});
    lost.run(1);
    lost.all();
    check(lost.row("SoundCloud, not added") && lost.speech().contains("doesn't know where SoundCloud and YouTube can be fetched") && !lost.speech().contains("Add "), "it invites to what it can't: " + lost.speech().toStdString());

    // An Afloat that brings them along shows none of this.
    Stage usual(0, 1366, 768);
    usual.run(1);
    usual.all();
    check(!usual.row("Another source") && !usual.speech().contains("Add ") && usual.row("SoundCloud, on"), "a source can be added where none can");
    usual.press(usual.row("SoundCloud"), "SoundCloud");
    usual.run(1);
    check(!usual.spot(Act::Unadd), "it can be removed where it can't");
}

void sources()
{
    using Act = Scene::Act;
    const auto more = [](Stage &s, int n) {
        for (int i = 0; i < n; ++i)
            s.invented.from_ << QJsonObject{{"id", QString("more%1").arg(i)}, {"name", i == 1 ? QString("A source with a name that goes on and on, far longer than others") : QString("Source %1").arg(i)}, {"on", i != 2}, {"trouble", i == 3 ? "Its songs need some-program, which isn't installed." : ""}};
        s.invented.tellSources();
    };
    bool plain = false, streams = false;
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {900, 380}, {1024, 640}, {1100, 700}, {1280, 720}, {1366, 768}, {1902, 1062}, {2560, 1440}})
        for (const bool song : {false, true})
            for (const int others : {0, 5, 17}) {
                const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + (song ? "" : " without a song") + " with " + std::to_string(4 + others);
                Stage s(song ? 30 : 0, w, h);
                more(s, others);
                s.run(1);
                const auto &all = s.scene.spots();
                if (!song)
                    s.all();
                else {
                    s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
                    s.run(.6);
                    s.key(Qt::Key_Home);
                    s.key(Qt::Key_Return);
                    s.run(1);
                }
                check(s.scene.place() == Place::Sources, "the sources don't open" + where);
                (s.scene.threads() ? streams : plain) = true;
                if (s.scene.threads() == 4 + others || (s.scene.threads() && h > 700 && others < 6)) // else some are further down
                    check(s.scene.threads() == 4 + others && s.scene.loose() == (others ? 3 : 1), std::to_string(s.scene.threads()) + " threads, " + std::to_string(s.scene.loose()) + " of them loose" + where);
                check(s.goesTo().startsWith("What you search for goes to SoundCloud") && s.goesTo().contains("YouTube"), "it isn't said where a search goes" + where);
                const auto sentence = s.scene.things().find(noteId);
                check(sentence != s.scene.things().end() && sentence->second.X >= 0 && sentence->second.X + sentence->second.S * sentence->second.aspect <= float(w) + 6 && sentence->second.Y < float(h) - 4, "it is cut" + where);

                QStringList seen;
                s.key(Qt::Key_Home);
                s.run(.6);
                for (int i = 0; i < 30 && s.scene.inHand(); ++i) {
                    const Scene::Spot in = *s.scene.inHand();
                    if (seen.contains(in.name))
                        break;
                    seen << in.name;
                    check(in.box.x >= -20 && in.box.y >= 0 && in.box.x + in.box.w <= float(w) + 30 && in.box.y + in.box.h <= float(h) + 4, in.name.toStdString() + " lies outside" + where);
                    for (const Scene::Spot &q : all) // none lies on another, or on what is said below
                        if (q.id != in.id && (q.act == Act::Row || (q.id == noteId && s.scene.threads())) && !q.name.isEmpty())
                            check(q.box.y + q.box.h < in.box.y + 2 || q.box.y > in.box.y + in.box.h - 2 || q.box.x > in.box.x + in.box.w, q.name.toStdString() + " lies on " + in.name.toStdString() + where);
                    if (const auto t = s.scene.things().find(in.id / 8 * 8 + Name); t == s.scene.things().end())
                        check(false, "no name for " + in.name.toStdString() + where);
                    else {
                        const float scale = t->second.h / Inks::height, size = t->second.letters / 1.4f / scale;
                        const QString name = in.name.section(", ", 0, 0);
                        check(name.size() > 20 || t->second.w / scale >= wide(name, {Face::Serif, size, 500, false, .015f}), "cut: " + name.toStdString() + where);
                        check(name.size() > 20 || size * scale > 13, "small: " + name.toStdString() + where);
                        check(t->second.V > .5f, "it can't be seen: " + name.toStdString() + where);
                    }
                    s.key(Qt::Key_Down);
                    s.run(.5);
                }
                check(seen.size() == 4 + others, std::to_string(seen.size()) + " sources are reached by the keys" + where);
                check(seen.value(0).startsWith("Your music, ~/Music, ") && seen.value(1).startsWith("SoundCloud, on") && seen.value(2) == "YouTube, on", "it isn't said how they are: " + seen.join("; ").toStdString() + where);
                if (others)
                    check(seen.filter("isn't installed").size() == 1 && seen.filter(QRegularExpression("^Source 2, off$")).size() == 1, "it isn't said what is wrong" + where);

                // Each leads to a page of its own and back, by hand too, where nothing lies outside.
                for (const char *name : {"Your music", "SoundCloud", "YouTube"}) {
                    s.key(Qt::Key_Home);
                    s.run(1);
                    for (int i = 0; i < 3 && s.scene.inHand() && !s.scene.inHand()->name.startsWith(name); ++i) {
                        s.key(Qt::Key_Down);
                        s.run(.6);
                    }
                    const Place was = s.scene.place();
                    s.press(s.row(name), name + where);
                    s.run(.8);
                    check(s.scene.place() == (QString(name) == "Your music" ? Place::Folder : QString(name) == "SoundCloud" ? Place::Who : Place::Source) && (!song || s.scene.threads() == 0), std::string(name) + " doesn't open" + where);
                    int offers = 0;
                    for (const Scene::Spot &q : s.scene.spots())
                        if (q.id >= whoId && q.id < whoId + 9 && ++offers)
                            check(q.box.x >= 0 && q.box.y >= 0 && q.box.x + q.box.w <= float(w) + 1 && q.box.y + q.box.h <= float(h), q.name.toStdString() + " lies outside" + where);
                    check(offers > 0 && (QString(name) == "Your music") == !s.spot(Act::TurnOff), std::string(name) + " offers the wrong things" + where);
                    s.press(Act::Return);
                    check(s.scene.place() == was, std::string(name) + " doesn't lead back" + where);
                }
            }
    check(plain && streams, "not both ways were seen");

    for (const bool song : {false, true}) {
        Stage s(song ? 30 : 0, 1366, 768);
        s.run(1);
        if (song) {
            check(!s.scene.threads(), "threads in the song's view");
            s.scene.act({0, Act::Go, int(Place::Settings)});
            s.run(.5);
            s.press(s.row("Sources"), "the sources");
            s.run(1);
        } else
            s.all();
        const Place where = s.scene.place();
        s.press(s.row("YouTube"), "YouTube");
        s.run(.5);
        s.key(Qt::Key_Return);
        check(s.asked("source").isEmpty(), "enter alone turns it off");
        s.key(Qt::Key_Down);
        s.run(.2);
        check(s.scene.inHand() && s.scene.inHand()->name == "Turn off YouTube", "the keys don't get to it");
        s.key(Qt::Key_Return);
        s.run(.5);
        check(s.asked("source").size() == 1 && s.last("source", "\"on\":false,\"text\":\"youtube\"") && s.spot(Act::TurnOn) && !s.spot(Act::TurnOff), "it isn't turned off");
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.place() == where && s.row("YouTube, off") && s.scene.loose() == 2 && s.goesTo() == "What you search for goes to SoundCloud.", "it doesn't hang loose, or it is still said to be asked");
        s.press(s.row("SoundCloud"), "SoundCloud");
        s.run(.5);
        s.press(Act::TurnOff);
        s.run(.5);
        check(s.last("source", "soundcloud") && s.spot(Act::TurnOn) && !s.spot(Act::SignIn), "one can sign in to what is off");
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.loose() == 3 && s.goesTo() == "What you search for stays on this computer.", "with all off a search still goes somewhere");
        // Whoever turned all off isn't told so again with every search that finds something here; what went wrong is said.
        const auto told = [&](const QString &note) {
            s.scene.write("a");
            s.run(9); // whatever was said before is gone
            s.invented.say({{"found", QJsonObject{{"for", "a"}, {"keys", QJsonArray{Invented::key(0)}}, {"lists", QJsonArray{}}, {"done", true}, {"note", note}}}});
            s.run(.5);
            const auto &all = s.scene.things();
            bool said = false;
            for (int64_t id = saidId; id < saidId + 90; ++id)
                said = said || all.contains(id);
            s.key(Qt::Key_Escape);
            s.run(.5);
            return said;
        };
        check(!told("Every other source is turned off."), "it is said again that all is off");
        s.invented.tellSources("youtube", {{"on", true}});
        check(told("YouTube can't be reached."), "what went wrong isn't said");
        s.invented.tellSources("youtube", {{"on", false}});
        for (int i = 0; i < 9 && s.scene.place() != Place::Mine; ++i)
            s.key(Qt::Key_Tab);
        s.run(.6);
        check(!s.spot(Act::Connect) && !s.row("Sign in"), "it is offered to sign in to what is off");
        while (s.scene.place() != Place::Home)
            s.key(Qt::Key_Escape);

        // The folder: chosen on the desktop, typed, or the usual one again. What is typed is looked for nowhere.
        const auto looked = [&] { return s.asked("find").size() + s.asked("search").size() + s.asked("people").size(); };
        const auto before = looked();
        s.scene.act({0, Act::Go, int(Place::Settings)});
        s.run(.5);
        s.press(s.row("Sources"), "the sources");
        s.run(.5);
        s.press(s.row("Your music"), "the folder");
        s.run(.5);
        check(s.spot(Act::Folder) && !s.spot(Act::Usual), "the usual folder is offered though it is that one");
        s.key(Qt::Key_Return);
        check(s.asked("folder").isEmpty(), "enter alone chooses");
        s.press(Act::Folder);
        s.run(.5);
        check(s.asked("folder") == QStringList{R"({"do":"folder"})"} && s.spot(Act::Usual), "a folder isn't chosen");
        s.press(Act::Usual);
        s.run(.5);
        check(s.asked("usualfolder").size() == 1 && !s.spot(Act::Usual), "it doesn't go back to the usual one");
        const QString path = "/somewhere/" + QString(500, 'x') + "/My music, old";
        s.scene.write(path);
        s.run(2);
        check(s.spot(Act::Take) && !s.spot(Act::Folder), "what is typed can't be taken by hand");
        s.key(Qt::Key_Return);
        s.run(.5);
        check(s.last("folder", path) && s.scene.place() == Place::Folder && s.spot(Act::Usual), "a path that is typed isn't taken, or stays there");
        s.scene.write("/nothing");
        s.key(Qt::Key_Return);
        s.run(.5);
        check(s.last("folder", "\"/nothing\"") && s.spot(Act::Take), "what is wrong can't be mended");
        s.key(Qt::Key_Backspace);
        s.run(1);
        check(looked() == before, "a folder's path is looked for");

        // The rest of a path is searched for nowhere, whatever stands between its letters: Tab, as elsewhere it completes one, or
        // what an input method still composes when the page is left.
        for (const int k : {Qt::Key_Tab, Qt::Key_Backtab}) {
            s.scene.write("/home/ana/Pri");
            s.key(k);
            s.scene.write("vate");
            s.run(2);
            check(s.scene.place() == Place::Folder && looked() == before, "Tab sends the rest of a path to a search");
            for (int i = 0; i < 17; ++i)
                s.key(Qt::Key_Backspace);
        }
        s.scene.input({}, "gehe");
        s.press(Act::Return);
        check(s.scene.cut() && s.scene.place() != Place::Folder, "the input method isn't told to let go");
        s.scene.letGo();
        s.scene.input("gehe", {});
        s.run(2);
        check(s.scene.place() != Place::Search && looked() == before, "what was composed for the folder is searched for");
        s.scene.write("ab");
        s.run(2);
        check(s.scene.place() == Place::Search && looked() > before, "nothing is searched for any more");
        s.key(Qt::Key_Escape);
        s.run(.5);
        // Also by the artist's name, which leaves two pages at once, and by Tab while all of it is composed.
        if (song) {
            s.scene.act({0, Act::Go, int(Place::Settings)});
            s.run(.5);
            s.press(s.row("Sources"), "the sources");
            s.run(1);
            s.press(s.row("Your music"), "your music");
            s.run(.7);
            const auto had = looked();
            // Neither what was pasted meanwhile nor how long ago that was makes it the next page's, told or not.
            for (const bool told : {false, true})
                for (const bool pasted : {false, true}) {
                    s.scene.input({}, "/home/ana/Secret");
                    s.key(Qt::Key_Tab);
                    check(s.scene.place() == Place::Folder, "Tab leaves a path that is composed");
                    if (pasted)
                        s.scene.write("/home/ana/");
                    s.press(Act::Artist);
                    check(s.scene.place() == Place::Inside && s.scene.cut(), "the input method isn't told to let go by the artist's name");
                    if (told)
                        s.scene.letGo();
                    check(s.scene.cut() != told, "it is told again and again");
                    s.run(3);
                    if (!told)
                        s.scene.input({}, "/home/ana/Secrets"); // it goes on
                    s.run(1);
                    s.scene.input(told ? "/home/ana/Secret" : "/home/ana/Secrets", {});
                    s.run(2);
                    check(s.scene.place() == Place::Inside && looked() == had, "what was composed is searched for after the artist's name");
                    s.key(Qt::Key_Escape);
                    s.run(.7);
                    if (s.scene.place() != Place::Folder) {
                        s.scene.act({0, Act::Go, int(Place::Settings)});
                        s.run(.5);
                        s.press(s.row("Sources"), "the sources");
                        s.run(1);
                        s.press(s.row("Your music"), "your music");
                        s.run(.7);
                    }
                }
            // It may settle that in parts, and otherwise than it was shown.
            s.scene.input({}, "/home/ana/Secret");
            s.press(Act::Artist);
            s.scene.letGo();
            for (const char *part : {"/HOME/ANA/", "SECRET "}) {
                s.run(.6);
                s.scene.input(part, {});
            }
            s.run(2);
            check(s.scene.place() == Place::Inside && looked() == had, "what was composed is searched for in other letters");
            s.scene.input("m", {}); // later on, what comes settled at once is new
            check(s.scene.place() == Place::Search, "what is settled at once isn't looked for");
            s.key(Qt::Key_Escape);
            s.run(.7);
            // What is composed anew is looked for, also when it is the same.
            s.press(Act::Artist);
            s.scene.input({}, "mi");
            s.key(Qt::Key_Escape);
            s.scene.letGo();
            s.scene.input({}, "mi");
            s.scene.input("mi", {});
            s.run(2);
            check(s.scene.place() == Place::Search && looked() > had, "what is composed anew isn't looked for");
        }

        // What is wrong is said first, and however long the folder's path is, how many songs are there is said, too.
        s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
        s.run(.5);
        s.invented.tellSources("file", {{"folder", "/a/" + QString(300, 'W') + "/end"}, {"songs", 1204}, {"trouble", "The folder isn't there."}});
        s.run(.5);
        s.press(s.row("Sources"), "the sources");
        s.run(.5);
        check(s.row("Your music, The folder isn't there."), "it isn't said that the folder is away");
        s.press(s.row("Your music"), "the folder");
        s.run(.5);
        check(s.goesTo().startsWith("The folder isn't there. ") && s.goesTo().contains("/end, 1,204 songs") && s.goesTo().size() < 200, "what is wrong is lost behind a long path: " + s.goesTo().toStdString());
        s.invented.tellSources("file", {{"trouble", ""}});
        s.key(Qt::Key_Escape);
        check(s.scene.place() == Place::Sources, "it doesn't lead back");
        s.key(Qt::Key_Escape);
        check(s.scene.place() == Place::Settings, "the sources don't lead back");
    }

    // The second press of a double click takes nothing that lies on the page the first one opened, or in place of what it
    // pressed: beside a song, by whoever one is there. A press by itself does.
    for (const auto &[w, h] : {std::pair{1024, 640}, {1366, 768}, {1902, 1062}, {480, 700}, {480, 300}})
        for (const char *who : {"in", "ended", "name", "nobody"})
            for (const char *source : {"SoundCloud", "YouTube", "Your music"})
                for (const float down : {.15f, .5f, .85f}) {
                    Stage s(6, w, h);
                    s.run(.5);
                    if (const std::string is = who; is == "in" || is == "ended")
                        s.invented.say({{"account", QJsonObject{{"name", "Ana Fairwater"}, {"ended", is == "ended"}}}});
                    else
                        s.invented.profile = is == "name" ? "Ana" : "";
                    s.invented.tellSources("file", {{"folder", "/elsewhere"}, {"chosen", true}});
                    s.scene.act({0, Act::Go, int(Place::Settings)});
                    s.run(.5);
                    s.press(s.row("Sources"), "the sources");
                    s.run(1);
                    for (int i = 0; i < 9 && !s.row(source); ++i) { // where it is low they don't all fit
                        s.scene.wheel(1);
                        s.run(1);
                    }
                    const auto count = [&] { return s.asked("signout").size() + s.asked("signin").size() + s.asked("source").size() + s.asked("profile").size() + s.asked("folder").size() + s.asked("usualfolder").size(); };
                    const auto had = count();
                    const Scene::Spot *row = s.row(source);
                    if (!row) {
                        check(false, "there is no " + std::string(source));
                        continue;
                    }
                    s.scene.point(row->box.x + 40, row->box.y + row->box.h * down);
                    s.run(.1);
                    for (int i = 0; i < 3; ++i) {
                        s.scene.press();
                        s.run(.05);
                        s.scene.release();
                        s.run(.3);
                    }
                    check(s.scene.place() != Place::Sources, "pressed again, " + std::string(source) + " is left at once, " + std::to_string(w) + "x" + std::to_string(h));
                    check(count() == had, "pressed again, " + std::string(source) + " does something, " + who + ", " + std::to_string(w) + "x" + std::to_string(h));
                    s.run(1);
                    if (const Act off = std::string(source) == "Your music" ? Act::Usual : Act::TurnOff; s.spot(off)) {
                        s.press(off);
                        check(count() == had + 1, "it isn't taken by a press of its own");
                    } else
                        check(false, "there is nothing to take on the page of " + std::string(source) + ", " + who + ", " + std::to_string(w) + "x" + std::to_string(h));
                }

    // Nor does Enter, pressed once more or held. And what is wrong at SoundCloud hides nobody who is signed in.
    for (const char *who : {"in", "nobody"})
        for (const char *source : {"SoundCloud", "YouTube", "Your music"}) {
            Stage s(6, 1366, 768);
            s.run(.5);
            const bool in = std::string(who) == "in";
            if (in)
                s.invented.say({{"account", QJsonObject{{"name", "Ana Fairwater"}}}});
            else
                s.invented.profile = "";
            s.invented.tellSources("file", {{"folder", "/elsewhere"}, {"chosen", true}});
            s.invented.tellSources("soundcloud", {{"trouble", "SoundCloud can't be reached."}});
            s.scene.act({0, Act::Go, int(Place::Settings)});
            s.run(.5);
            s.press(s.row("Sources"), "the sources");
            s.run(1);
            const auto count = [&] { return s.asked("signout").size() + s.asked("signin").size() + s.asked("source").size() + s.asked("profile").size() + s.asked("folder").size() + s.asked("usualfolder").size(); };
            const auto had = count();
            for (int i = 0; i < 9 && !(s.scene.inHand() && s.scene.inHand()->name.startsWith(source)); ++i)
                s.key(Qt::Key_Down);
            check(s.scene.inHand() && s.scene.inHand()->name.startsWith(source), "one doesn't get to " + std::string(source) + " by the keys");
            for (int i = 0; i < 5; ++i) {
                s.key(Qt::Key_Return);
                s.run(.1);
            }
            check(s.scene.place() != Place::Sources && count() == had, "Enter, held, does something on the page of " + std::string(source) + ", " + who);
            if (s.scene.place() == Place::Who)
                check(s.goesTo().startsWith("SoundCloud can't be reached. ") && s.goesTo().contains(in ? "Signed in as Ana Fairwater" : "Sign in, and your likes"), "what is wrong hides who is signed in: " + s.goesTo().toStdString());
        }

    // The first song: they go, and come back when nothing plays any more. Nothing is chosen for it, and nothing is in hand.
    Stage s(0);
    s.run(1);
    check(s.scene.threads() == 4 && s.invented.asked.size() < 4, "the start isn't there by itself, or asks for something");
    s.scene.write("a");
    s.run(.6);
    check(s.scene.place() == Place::Search && s.scene.threads() == 4 && s.spot(Scene::Act::Origin), "one can't just type, or the names go");
    s.key(Qt::Key_Escape);
    s.invented.songs.push_back({"First", "Someone", 100, false});
    s.invented.say({{"songs", QJsonArray{QJsonObject{{"key", Invented::key(0)}, {"title", "First"}, {"artist", "Someone"}, {"length", 100}}}}});
    s.invented.say({{"queue", QJsonObject{{"at", 0}, {"ids", QJsonArray{1}}, {"keys", QJsonArray{Invented::key(0)}}}}});
    s.run(1);
    check(s.scene.name() == "Afloat: First, Someone" && s.scene.threads() == 0 && !s.scene.inHand(), "they lie over the first song");
    const int loud = s.player.now().volume;
    s.key(Qt::Key_Up);
    s.run(.2);
    check(s.player.now().volume > loud, "the keys don't change how loud it is");
    s.invented.say({{"queue", QJsonObject{{"at", -1}, {"ids", QJsonArray{}}, {"keys", QJsonArray{}}}}});
    s.run(1);
    check(s.scene.threads() == 4 && s.row("SoundCloud") && !s.scene.inHand(), "they don't come back, or one is in hand");
    s.scene.resize(480, 300);
    s.run(1);
    check(!s.row("SoundCloud") && !s.scene.inHand() && s.row("Where the music comes from"), "a small window has something in hand that isn't seen, or no way to the sources");
    s.scene.resize(1280, 720);
    s.run(1);
    check(s.scene.threads() == 4 && s.row("SoundCloud") && !s.scene.inHand(), "they don't come back in a large one");
    s.scene.still = true;
    s.run(1);
    check(s.scene.threads() == 4, "they aren't there while nothing moves");
}

// Nothing to play, then a song; the player goes, and nothing breaks.
void nothing()
{
    Stage s(0);
    s.run(2);
    check(s.scene.name() == "Afloat" && !s.spot(Scene::Act::Toggle), "signs without a song");
    for (int i = 0; i < 6; ++i) {
        s.key(Qt::Key_Tab);
        s.key(Qt::Key_Down);
        s.key(Qt::Key_Return);
        s.run(.5);
    }
    s.key(Qt::Key_Escape);
    s.invented.songs.push_back({"First", "Someone", 100, false});
    s.invented.say({{"songs", QJsonArray{QJsonObject{{"key", Invented::key(0)}, {"title", "First"}, {"artist", "Someone"}, {"length", 100}}}}});
    s.scene.write("first");
    s.run(1);
    QThread::msleep(400);
    s.run(.5);
    check(s.scene.inHand(), "it isn't found");
    s.key(Qt::Key_Return);
    s.run(1);
    check(s.scene.name() == "Afloat: First, Someone" && s.spot(Scene::Act::Toggle), "the first song isn't there");
    s.invented.leave();
    s.run(1);
    check(s.scene.name() == "Afloat: First, Someone" && !s.player.now().playing, "the last song is gone, or still plays");
    s.key(Qt::Key_Escape);
    s.key(Qt::Key_Space, " ");
    s.run(1);
}

// The player says what there is before the window has a size. The start is laid out for the size it gets then.
void early()
{
    Invented invented(0, {}, false);
    Player player;
    Scene scene{player};
    player.open(invented.socket());
    for (int i = 0; i < 200 && player.sources().empty(); ++i) {
        QThread::msleep(2);
        QCoreApplication::processEvents();
    }
    const auto names = [&] {
        QStringList v;
        for (const Scene::Spot &s : scene.spots())
            if (s.act == Act::Row)
                v << s.name;
        return v;
    };
    const auto runs = [&] {
        for (int i = 0; i < 60; ++i)
            scene.advance(1 / 60.); // the player says nothing more
    };
    check(!player.sources().empty() && scene.spots().empty(), "the player hasn't said what there is, or something is laid out already");
    const std::string wrong = scene.open(1280, 760);
    check(wrong.empty(), wrong);
    runs();
    const QStringList now = names();
    for (const char *id : {"soundcloud", "youtube"}) { // each leads to its own page
        const auto &all = scene.spots();
        const auto i = std::find_if(all.begin(), all.end(), [&](const Scene::Spot &q) { return q.act == Act::Row && q.name.toLower() == id; });
        check(i != all.end(), std::string("the start doesn't name ") + id);
        if (i == all.end())
            continue;
        scene.act(Scene::Spot(*i));
        check(scene.place() != Place::Home && scene.place() != Place::Sources, std::string("pressing ") + id + " doesn't lead there");
        scene.key(Qt::Key_Escape, {});
        runs();
    }
    scene.resize(1280, 760); // which lays it out anew
    runs();
    check(now.size() > 1 && now == names(), "the start says “" + now.join("”, “").toStdString() + "” and, laid out anew, “" + names().join("”, “").toStdString() + "”");
    scene.close();
}

// The same cover, still pressable. Loading and the next song don't inherit a pause.
void submerged()
{
    Stage s;
    const auto art = [&]() -> const Thing & {
        for (const auto &[id, t] : s.scene.things())
            if (id >= coverId && id < heartId && t.wanted)
                return t;
        throw std::runtime_error("no cover");
    };
    s.run(2);
    const float top = art().Y;
    s.key(Qt::Key_Space, " ");
    s.run(.16);
    check(art().D > .02f && art().D < .2f, "pause doesn't ease down");
    const float under = art().D;
    s.key(Qt::Key_Space, " ");
    s.run(.05);
    check(art().D < under && art().D > .01f, "a quick play jumps");
    s.invented.to(2);
    s.invented.playing = false;
    s.invented.tellNow();
    s.run(2);
    check(art().D > .22f && art().D < .28f && art().Y > top, "the next paused song isn't just under");
    s.press(Scene::Act::Go, int(Place::Next));
    s.scene.resize(480, 300);
    s.run(2);
    check(s.scene.place() == Place::Next && art().D > .22f, "the small cover or its press is lost");
    s.scene.still = true;
    s.key(Qt::Key_Escape);
    s.run(.1);
    const float y = art().Y;
    s.run(1);
    check(art().Y == y && art().D > .22f, "a still cover sways or comes up");
    s.invented.say({{"now", QJsonObject{{"playing", false}, {"waiting", true}}}});
    s.run(.1);
    check(art().D == 0, "a song that is loading is under");
}

// A pool nobody looks at costs nothing, and wakes.
void rests()
{
    Stage s;
    s.run(2);
    check(s.scene.pictures(60) == 30, "a calm river asks for " + std::to_string(s.scene.pictures(60)));
    s.scene.point(300, 300);
    s.run(.1);
    check(s.scene.pictures(144) == 144, "a hand in it isn't followed");
    s.scene.leave();
    s.key(Qt::Key_Space, " ");
    s.run(30);
    check(s.scene.pictures(60) == 15, "a pool asks for " + std::to_string(s.scene.pictures(60)));
    s.run(70);
    check(s.scene.pictures(60) == 0, "it never rests");
    s.invented.to(1);
    s.run(.1);
    check(s.scene.pictures(60) > 0, "it doesn't wake for a song");
    s.run(.2); // the last song goes while its line still grows
    s.invented.queue.clear();
    s.invented.ids.clear();
    s.invented.playing = false;
    s.invented.tellQueue();
    s.invented.tellNow();
    s.run(8);
    check(s.scene.pictures(144) <= 30, "without a song it draws " + std::to_string(s.scene.pictures(144)) + " a second");
}

// The settings and the keys are told in full, in letters of about one size.
void told()
{
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {640, 400}, {900, 380}, {1100, 700}, {1280, 720}, {1280, 760}, {1366, 768}, {1902, 1062}, {2560, 1440}})
        for (Place p : {Place::Settings, Place::Keys}) {
            Stage s(3, w, h);
            s.scene.shortcut(Qt::Key_Comma, Qt::ControlModifier);
            if (p == Place::Keys)
                s.key(Qt::Key_Question, "?");
            s.run(1);
            if (p == Place::Settings && layoutOf(float(w), float(h), true).threads) // there they lie round the song: settings()
                continue;
            float large = 0;
            QString last;
            for (int i = 0; i < 40 && s.scene.inHand() && s.scene.inHand()->name != last; ++i) {
                last = s.scene.inHand()->name;
                const QString name = last.left(p == Place::Keys ? last.lastIndexOf(", ") : last.indexOf(", "));
                const world::Box in = s.scene.inHand()->box;
                const auto &all = s.scene.things();
                const auto t = std::find_if(all.begin(), all.end(), [&](const auto &q) { return q.first % 8 == Name && q.second.wanted && q.second.x >= in.x && q.second.x < in.x + in.w / 2 && std::abs(q.second.y - in.y - in.h / 2) < 2; });
                if (t == all.end())
                    return check(false, "a row without a name: " + last.toStdString());
                const float scale = t->second.h / Inks::height, size = t->second.letters / 1.4f / scale;
                large = std::max(large, t->second.letters);
                const std::string where = name.toStdString() + " at " + std::to_string(w) + "x" + std::to_string(h);
                check(t->second.w / scale >= wide(name, {Face::Serif, size, 500, false, .015f}), "cut: " + where);
                check(t->second.letters > large * .72f, "small: " + where + ", " + std::to_string(t->second.letters / large));
                s.key(Qt::Key_Down);
                s.run(.5);
            }
        }
}

// What a list shows can be read in every size.
void reads()
{
    for (const auto [w, h] : {std::pair{480, 300}, {640, 400}, {480, 700}, {700, 500}, {1280, 720}}) {
        Stage s(260, w, h);
        for (Place p : {Place::Mine, Place::Likes, Place::Next, Place::Who}) {
            if (p == Place::Likes)
                s.key(Qt::Key_Return);
            else if (p == Place::Who) {
                s.name("ana");
                s.key(Qt::Key_Return);
                s.run(.1);
                QThread::msleep(150);
            } else
                while (s.scene.place() != p)
                    s.key(Qt::Key_Tab);
            s.run(2);
            const std::string at = std::to_string(int(p)) + " at " + std::to_string(w) + "x" + std::to_string(h);
            const Scene::Spot *q = s.scene.inHand();
            if (!q)
                return check(false, "nothing is in hand in " + at);
            const auto name = s.scene.things().find(q->id / 8 * 8 + 1);
            if (name == s.scene.things().end())
                return check(false, "no name in " + at);
            const Thing &t = name->second;
            check(t.V > .9f && t.S * t.aspect > 70 && t.X + t.S * t.aspect <= float(w), "a name can't be read in " + at + ": " + std::to_string(t.S * t.aspect) + " wide, seen " + std::to_string(t.V) + ", at " + std::to_string(t.Y));
            for (const Scene::Spot &heart : s.scene.spots())
                check(heart.act != Scene::Act::LikeRow || s.scene.things().at(heart.id).X >= t.X + t.S * t.aspect - 8, "a heart lies on a name in " + at);
        }
    }
}

// The song still plays across the foot of the playlists. The whole current,
// including its far end, opens the list and changes nothing in the queue.
void currents()
{
    Stage s;
    s.key(Qt::Key_Tab);
    s.run(2);
    for (const auto [w, h] : {std::pair{480, 300}, {480, 1100}, {800, 600}, {1366, 768}, {1920, 1080}}) {
        s.scene.resize(w, h);
        s.run(1);
        const auto where = " at " + std::to_string(w) + "x" + std::to_string(h);
        for (Act act : {Act::Up, Act::Go, Act::Artist, Act::Like, Act::Back, Act::Toggle, Act::Forth, Act::Shuffle, Act::Repeat, Act::Volume, Act::Mute}) {
            const auto *q = s.spot(act);
            if (!q)
                return check(false, "missing song control " + std::to_string(int(act)) + where);
            const auto b = q->box;
            check(b.y >= h * .54f && b.y + b.h <= h && b.x >= 0 && b.x + b.w <= w, q->name.toStdString() + " outside the strip" + where);
        }
        const auto *q = s.scene.inHand();
        if (!q || q->box.w < w * .9f)
            return check(false, "the current doesn't cross the window" + where);
        const auto queue = s.invented.queue;
        s.scene.point(w * .92f, middle(q->box));
        s.run(.1);
        s.scene.press();
        s.scene.release();
        s.scene.leave();
        s.run(.8);
        check(s.scene.place() == Place::Likes && queue == s.invented.queue && s.asked("play").isEmpty(), "its far end doesn't open the likes quietly" + where);
        s.key(Qt::Key_Escape);
        s.run(1);
        s.press(Act::Toggle);
        check(!s.invented.playing, "the strip doesn't pause" + where);
        s.press(Act::Toggle);
        check(s.invented.playing, "the strip doesn't play" + where);
        s.press(Act::Volume);
        check(std::abs(s.invented.volume - 50) < 8, "volume in the strip" + where);
        const auto heart = s.spot(Act::Like)->box, shuffle = s.spot(Act::Shuffle)->box;
        const auto next = s.spot(Act::Forth)->box;
        const float x = w < 850 ? (heart.x + heart.w + w) / 2 : (next.x + next.w + shuffle.x) / 2;
        const auto seeks = s.asked("seek").size();
        s.scene.point(x, w < 850 ? middle(heart) - 6 : middle(next) - 4);
        s.scene.press();
        s.scene.release();
        s.scene.leave();
        s.run(.2);
        check(s.asked("seek").size() == seeks + 1, "the song can't be sought in the strip" + where);
    }
    s.press(Act::Shuffle);
    s.press(Act::Repeat);
    s.press(Act::Like);
    check(s.invented.shuffle && s.invented.repeat == "all" && !s.invented.songs[0].liked, "shuffle, repeat or like in the strip");
    s.press(Act::Forth);
    check(s.invented.at == 1, "next in the strip");
    s.run(1);
    s.press(Act::Back);
    check(s.invented.at == 0, "previous in the strip");
    s.run(1);
    s.press(Act::Artist);
    check(s.scene.place() == Place::Inside, "the strip doesn't lead to the artist");
    s.key(Qt::Key_Escape);
    s.run(1);
    s.press(Act::Go, int(Place::Words));
    check(s.scene.place() == Place::Words, "the strip doesn't lead to the words");
    s.key(Qt::Key_Escape);
    s.run(1);
    s.key(Qt::Key_Tab);
    s.run(1);
    s.press(Act::Up);
    s.run(2);
    check(s.scene.place() == Place::Home && s.spot(Act::Go, int(Place::Next))->box.w > 300, "the cover doesn't return from the strip");
    s.key(Qt::Key_Tab);
    s.run(.5);
    s.scene.still = true;
    s.scene.scale = 1.5f;
    s.scene.resize(800, 600);
    for (auto &song : s.invented.songs)
        song.liked = false;
    s.invented.tellLikes();
    s.invented.lists.clear();
    s.invented.say({{"played", QJsonArray{}}});
    s.invented.tellLists();
    s.run(.5);
    check(!s.scene.inHand(), "a current remains without a list");
    for (int n : {1, 2, 300}) {
        for (int i = int(s.invented.lists.size()); i < n; ++i)
            s.invented.lists << Invented::List{QString("노래الموسيقى").repeated(40) + QString::number(i), i ? QList<int>{1} : QList<int>{}};
        s.invented.tellLists();
        s.run(.5);
        s.key(Qt::Key_Home);
        s.run(.2);
        check(s.scene.inHand() && s.scene.inHand()->name.contains("0, 0 songs"), "the empty list is lost");
        int seen = 0;
        for (const auto &q : s.scene.spots())
            seen += q.act == Act::Row;
        check(seen < 20, "lists outside the window are drawn");
        if (n > 1) {
            s.key(Qt::Key_Down);
            s.run(.5);
            check(s.scene.inHand() && s.scene.inHand()->name.contains("1, 1 song"), "the names' different ends are lost");
        }
    }
    s.key(Qt::Key_Return);
    s.run(.5);
    check(s.scene.place() == Place::Inside && s.asked("play").isEmpty(), "a one-song list starts by itself");
}

void destinations()
{
    Stage s;
    s.scene.point(20, 20);
    s.run(1);
    const auto link = [&](const QString &name) -> const Scene::Spot * {
        for (const auto &q : s.scene.spots())
            if (q.act == Act::Go && q.name == name && q.box.y < 60 && q.box.h < 50)
                return &q;
        return nullptr;
    };
    float right = 0;
    for (const char *name : {"Your music", "Playlists", "Up next", "Lyrics", "Message in a bottle", "Settings"}) {
        const auto *q = QString(name) == "Message in a bottle" ? s.spot(Act::Bottle) : link(name);
        if (!q)
            return check(false, std::string("missing ") + name);
        check(q->box.x >= right, std::string("overlap at ") + name);
        right = q->box.x + q->box.w;
    }
    const auto b = link("Lyrics")->box;
    s.scene.finger(Scene::Finger::Comes, b.x + 10, middle(b), 1);
    s.scene.finger(Scene::Finger::Goes, b.x + 10, middle(b), 1.1);
    check(s.scene.place() == Place::Words, "a finger doesn't reach Lyrics");
    s.key(Qt::Key_Escape);
    s.run(1);
    s.press(link("Playlists"), "Playlists");
    check(s.scene.place() == Place::Mine, "Playlists isn't a way in");
    s.key(Qt::Key_Escape);
    s.run(1);
    s.key(Qt::Key_Return);
    s.key(Qt::Key_Tab);
    s.run(.1);
    check(s.scene.inHand() && s.scene.inHand()->name == "Up next", "no keyboard focus on Up next");
    s.key(Qt::Key_Return);
    check(s.scene.place() == Place::Next, "Enter doesn't reach Up next");
    s.key(Qt::Key_Escape);
    s.scene.write("harbour");
    s.run(.5);
    check(!link("Playlists") && !link("Lyrics"), "still beside the search while typing");
    s.key(Qt::Key_Escape);
    s.scene.resize(480, 300);
    s.run(1);
    check(!link("Playlists") && !link("Lyrics"), "still beside a search without room");
}

// The next songs' covers look out from behind the one that plays while a hand is there, and can be played there.
void peeks()
{
    Stage s;
    const auto out = [&] { return std::count_if(s.scene.spots().begin(), s.scene.spots().end(), [](const Scene::Spot &q) { return q.act == Scene::Act::Peek; }); };
    for (const bool home : {true, false}) {
        if (!home)
            s.key(Qt::Key_Tab);
        s.scene.leave();
        s.run(3);
        check(out() == 0, "the edges can be pressed by accident");
        check(std::count_if(s.scene.things().begin(), s.scene.things().end(), [](const auto &item) {
            return item.first >= peekId && item.first < peekNameId && item.second.wanted && item.second.V > .8f;
        }) == 3, "the next covers are hidden at rest");
        const auto art = [&] { return home ? layoutOf(float(s.w), float(s.h), true).art : s.spot(Act::Up)->box; };
        const auto near = [&] { s.scene.point(art().x + art().w / 2, art().y + art().h / 2); };
        near();
        s.run(.1);
        check(out() == 0, "they jump out at a hand that only comes by");
        s.run(1);
        check(out() == 3, std::to_string(out()) + " look out");
        const int was = s.invented.at;
        const Scene::Spot second = *s.spot(Scene::Act::Peek, was + 2);
        check(second.box.x >= art().x + art().w && second.name.startsWith("Play " + s.invented.songs[s.invented.queue[was + 2]].title + ", ") && second.name.endsWith(s.invented.songs[s.invented.queue[was + 2]].artist), "the second one lies wrong, or says: " + second.name.toStdString());
        s.scene.point(second.box.x + second.box.w / 2, second.box.y + second.box.h / 2);
        s.run(1);
        check(out() == 3 && s.scene.things().at(second.id).L > .8f && s.scene.things().at(second.id).D < .05f, "it doesn't come up to the hand");
        const auto asked = s.asked("toggle").size();
        s.scene.press();
        s.scene.release();
        s.run(.05);
        check(s.asked("jump").size() == (home ? 1 : 2) && s.invented.at == was + 2 && s.asked("toggle").size() == asked, "it doesn't play");
        check(!s.scene.things().count(second.id) || s.scene.things().at(second.id).V < .1f, "it lies there twice");
        s.run(2);
        near();
        s.run(1);
        check(out() == 3 && s.spot(Scene::Act::Peek, was + 3), "the ones after it don't look out");
        s.scene.leave();
        s.run(1.5);
        check(out() == 0, "they don't go back");
    }
    s.key(Qt::Key_Escape); // round again only where the queue begins again
    s.invented.to(int(s.invented.queue.size()) - 1);
    const world::Box a = layoutOf(float(s.w), float(s.h), true).art;
    s.scene.point(a.x + 20, a.y + 20);
    s.run(3);
    check(out() == 0, "something comes after the last one");
    s.invented.repeat = "all";
    s.invented.tellNow();
    s.run(1);
    check(out() == 3 && s.spot(Scene::Act::Peek, 0), "the first one doesn't come after the last one");
    for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {700, 1200}, {2560, 1440}, {3440, 1440}})
        for (const bool home : {true, false}) {
            s.scene.resize(w, h);
            if ((s.scene.place() == Place::Home) != home)
                s.key(home ? Qt::Key_Escape : Qt::Key_Tab);
            const Layout l = layoutOf(float(w), float(h), home);
            s.run(2);
            const auto art = home ? l.art : s.spot(Act::Up)->box;
            s.scene.point(art.x + 20, art.y + 20);
            s.run(2);
            for (const Scene::Spot &q : s.scene.spots())
                check(q.act != Scene::Act::Peek || q.box.x + q.box.w <= (home ? l.beside ? l.title.x : float(w) : s.spot(Act::Go, int(Place::Words))->box.x), "a cover lies over the names at " + std::to_string(w) + "x" + std::to_string(h));
        }
}

// The queue may change between the picture one sees and the press: what was seen there is what is meant.
void meant()
{
    Stage s;
    const auto songOf = [&](int at) { return s.invented.queue[at]; };
    s.invented.to(3);
    s.run(1);
    const world::Box a = layoutOf(float(s.w), float(s.h), true).art;
    s.scene.point(a.x + a.w / 2, a.y + a.h / 2);
    s.run(1.5);
    const Scene::Spot *first = s.spot(Scene::Act::Peek);
    if (!first)
        return check(false, "nothing looks out");
    const auto change = [&] { // the first one goes, and no picture is drawn since
        s.invented.queue.removeAt(0);
        s.invented.ids.removeAt(0);
        --s.invented.at;
        s.invented.tellQueue();
        for (int i = 0; i < 20; ++i) {
            QThread::msleep(1);
            QCoreApplication::processEvents();
        }
    };
    Scene::Spot seen = *first;
    int song = songOf(4);
    change();
    s.scene.act(seen);
    s.run(.2);
    check(songOf(s.invented.at) == song, "another song plays than the one that looked out");

    s.scene.act({0, Scene::Act::Go, int(Place::Next)});
    s.run(1);
    seen = *s.spot(Scene::Act::Row, s.invented.at + 2);
    song = songOf(s.invented.at + 2);
    change();
    s.scene.act(seen);
    s.run(.2);
    check(songOf(s.invented.at) == song, "another song plays than the row that was pressed");
    s.scene.act({peekId, Scene::Act::Peek, 0, 999999});
    s.scene.act({rowId + 8, Scene::Act::Row, 2});
    s.run(.2);
    check(songOf(s.invented.at) == song, "what has gone still plays something");
}

// The line is thick where a song is loud. What nobody has drawn goes by its cover, and is no bar either.
void lines()
{
    QTemporaryDir dir;
    QImage black(300, 300, QImage::Format_RGB32);
    black.fill(Qt::black);
    black.save(dir.filePath("0.png"));
    Stage s(30, 1280, 760, dir.path());
    s.invented.wave = [](int i) {
        QJsonArray l;
        for (int n = 0; n < 400 && i != 2; ++n)
            l << ((n < 200) == (i == 0) ? .9 : .2);
        return l;
    };
    const auto high = [&](float at) { // how far the light reaches up and down there
        const world::Box b = layoutOf(1280, 760, true).line;
        const Picture p = picture(s.w, s.h, [&] { s.scene.paint(); });
        int first = 0, last = 0;
        for (int y = int(b.y); y < int(b.y + b.h); ++y)
            for (int x = -6; x <= 6; ++x)
                if (p.at(int(b.x + b.w * at) + x, y, 1) > 120) {
                    first = first ? first : y;
                    last = y;
                }
        return last - first;
    };
    s.invented.songs[0].length = s.invented.songs[1].length = 5000;
    s.invented.to(0);
    for (int song : {0, 1}) {
        s.invented.to(song);
        s.run(.6);
        check(s.asked("wave").last().contains(QString("invented:%1\"").arg(song)), "it isn't asked how loud the song is");
        s.run(3);
        const int left = high(.3f), right = high(.7f);
        check(song ? 2 * right > 3 * left : 2 * left > 3 * right, "the line isn't as the song is: " + std::to_string(left) + " and " + std::to_string(right));
    }
    const auto asks = s.asked("wave").size();
    s.run(2);
    check(s.asked("wave").size() == asks, "it is asked again and again");
    for (int i = 0; i < 5; ++i) {
        s.invented.to(i % 2);
        s.run(.1);
    }
    s.run(1);
    check(s.asked("wave").size() == asks + 1, "every song that is skipped is asked for");

    // The cover alone gives the threads their way, and always the same.
    const auto folds = [](uint32_t seed) {
        Crest c;
        c.take(Print(plain(seed)));
        c.advance(1);
        return c.shape().folds;
    };
    check(folds(7) == folds(7) && folds(7) != folds(8), "a cover folds no line, or never the same");
    // Lifting the hand off the line makes its way finer.
    Crest c;
    c.drag({100, 40}, {0, 0, 700, 80}, 3600);
    const double coarse = c.drag({200, 40}, {0, 0, 700, 80}, 3600) - c.drag({100, 40}, {0, 0, 700, 80}, 3600);
    c.drag({100, -200}, {0, 0, 700, 80}, 3600);
    const double from = c.drag({100, -200}, {0, 0, 700, 80}, 3600), fine = c.drag({200, -200}, {0, 0, 700, 80}, 3600) - from;
    check(coarse > .1 && fine > 0 && fine < coarse / 20, "a lifted hand isn't finer: " + std::to_string(coarse) + " and " + std::to_string(fine));
}

// What was heard lies in the light and what is to come in the shade. Where the hand is stands the time.
void lit()
{
    Stage s(30);
    s.invented.songs[0].length = 100;
    s.invented.to(0);
    s.invented.playing = false;
    s.invented.position = 50;
    s.invented.tellNow();
    s.run(4);
    const world::Box b = layoutOf(float(s.w), float(s.h), true).line;
    const auto light = [&](float from, float to) {
        const Picture p = picture(s.w, s.h, [&] { s.scene.paint(); });
        double sum = 0;
        for (int y = int(b.y); y < int(b.y + b.h); ++y)
            for (int x = int(b.x + b.w * from); x < int(b.x + b.w * to); ++x)
                sum += p.at(x, y, 0) + p.at(x, y, 1) + p.at(x, y, 2);
        return sum / double(b.w * (to - from) * b.h);
    };
    const double heard = light(.25f, .45f), waits = light(.55f, .75f);
    check(heard > 1.25 * waits, "one doesn't see how far the song is: " + std::to_string(heard) + " and " + std::to_string(waits));
    const auto time = [&] { // where it stands along the line, -1 for none
        const auto t = s.scene.things().find(handId);
        return t == s.scene.things().end() || t->second.V < .5f ? -1 : (t->second.X + t->second.S * t->second.aspect / 2 - b.x) / b.w;
    };
    check(time() == -1, "a time stands there without a hand");
    s.scene.point(b.x + b.w * .25f, b.y + b.h / 2);
    s.run(.5);
    check(std::abs(time() - .25f) < .01f, "the time isn't under the hand: " + std::to_string(time()));
    s.scene.press();
    s.scene.point(b.x + b.w * .75f, b.y + b.h / 2);
    s.run(.5);
    s.run(3); // the wave it raised lights up what lies before it
    const double to = light(.55f, .70f), on = light(.80f, .95f);
    check(std::abs(time() - .75f) < .01f && to > 1.15 * waits && to > 1.25 * on, "the line doesn't follow the hand: " + std::to_string(time()) + " " + std::to_string(to) + " " + std::to_string(on) + " " + std::to_string(waits));
    check(s.asked("seek").isEmpty(), "it seeks before the hand lets go");
    s.scene.release();
    check(s.asked("seek").size() == 1 && std::abs(s.invented.asked.last()["n"].toDouble() - 75) < .6, "it seeks elsewhere");
    // The line goes elsewhere under a hand that holds it: what lies under the hand counts.
    for (const auto [w, h] : {std::pair{900, 560}, {1700, 1000}}) {
        s.scene.resize(1280, 760);
        s.run(1);
        s.scene.point(b.x + b.w * .4f, b.y + b.h / 2);
        s.run(.1);
        s.scene.press();
        s.scene.resize(w, h);
        s.run(1);
        const world::Box n = layoutOf(float(w), float(h), true).line;
        const auto t = s.scene.things().find(handId);
        const float x = n.x + n.w * .6f, stands = t == s.scene.things().end() ? -99 : t->second.X + t->second.S * t->second.aspect / 2;
        check(std::abs(stands - std::clamp(b.x + b.w * .4f, n.x, n.x + n.w)) < 40, "the time isn't under a hand that lies still: " + std::to_string(stands));
        s.scene.point(x, b.y + b.h / 2);
        s.run(.1);
        s.scene.release();
        s.asked("seek");
        const double to = s.invented.asked.last()["n"].toDouble();
        check(std::abs(to - 60) < .6, "in another size it seeks to " + std::to_string(to));
    }
}

// The wave a pulled bar raises has weight: it follows the hand, further off later and weaker, runs past it, and ends.
void wave()
{
    constexpr float cover = 400, long_ = 760, step = 1 / 60.f;
    world::River river;
    river.resize(1280, 760);
    river.source({80, 180, cover, cover});
    const auto at = [](const Tide &t, int i, int what) { return t.wave() ? t.wave()->v[size_t(i) * 4 + size_t(what)] : 0; };
    constexpr int hand = 80, off = 45; // where on it, and more than half a cover away
    Tide t;
    Tide::Pull p{false, false, 400, 400, long_ * hand / (world::Prow::cells - 1), .8f, long_, cover};
    t.advance(step, p, river);
    check(!t.wave(), "there is a wave without a hand");
    p.on = true;
    p.to = 1000;
    float was = 400, fastest = 0, furthest = 0, high = 0;
    int near = 0, later = 0;
    for (int i = 0; i < 240; ++i) {
        t.advance(step, p, river);
        if (!t.wave())
            return check(false, "a hand raises no wave");
        const float x = t.wave()->at;
        fastest = std::max(fastest, (x - was) / cover / step);
        furthest = std::max(furthest, x);
        high = std::max(high, at(t, hand, 3));
        near = !near && x > 700 ? i : near;
        later = !later && at(t, off, 0) > 700 ? i : later;
        was = x;
    }
    check(fastest > .8f && fastest < 2, "it is as fast as " + std::to_string(fastest) + " covers a second");
    check(near && (!later || later > near + 4), "further off it isn't later: " + std::to_string(near) + " and " + std::to_string(later));
    check(furthest > 1004 && furthest < 1000 + cover * .6f, "it doesn't run past the hand: " + std::to_string(furthest));
    check(std::abs(was - 1000) < 12, "it doesn't come to where the hand is: " + std::to_string(was));
    check(at(t, hand, 1) > .8f && at(t, off, 1) < .5f * at(t, hand, 1) && at(t, 0, 1) < .05f, "it is as strong far from the hand");
    p.on = false;
    double ends = 0;
    for (; t.wave() && ends < 20; ends += step)
        t.advance(step, p, river);
    check(ends > .4 && ends < 6, "let go it goes on for " + std::to_string(ends) + " s");

    p.on = true; // a quiet song raises less
    p.loud = .1f;
    p.from = 400;
    float low = 0;
    for (int i = 0; i < 240; ++i) {
        t.advance(step, p, river);
        low = std::max(low, at(t, hand, 3));
    }
    check(low > .05f && low < .6f * high, "a quiet song raises as much: " + std::to_string(low) + " and " + std::to_string(high));

    // Whatever it is given it stays a number and near the hand.
    uint32_t seed = 5;
    const auto any = [&](float most) { return float((seed = seed * 1664525 + 1013904223) >> 8) / float(1 << 24) * most; };
    for (int i = 0; i < 3000; ++i) {
        const float size = i % 500 < 250 ? 400 : 12;
        p = {any(1) < .8f, i % 700 > 400, any(3000), any(3000), any(long_ * 1.2f), any(1), i % 900 < 30 ? 1 : long_, size};
        t.advance(i % 40 ? any(.05f) : any(3), p, river);
        for (int k = 0; t.wave() && k < world::Prow::cells * 8; ++k)
            if (const float v = t.wave()->v[size_t(k)]; !std::isfinite(v) || std::abs(v) > 20000)
                return check(false, "it says " + std::to_string(v) + " at " + std::to_string(k));
    }
}

// A bar that is pulled takes the river with it. The bar itself and what it does stay exact, and the river rests again.
void pulls()
{
    double moved[4];
    for (int way : {0, 1, 2, 3}) { // nobody, the song's line, the same without movement, the volume
        Stage s(30);
        s.invented.songs[0].length = 100;
        s.invented.to(0);
        s.invented.playing = false;
        s.invented.position = 20;
        s.invented.tellNow();
        s.scene.still = way == 2;
        s.run(10); // till the song's colours have come
        s.settle();
        const Layout l = layoutOf(float(s.w), float(s.h), true);
        const auto view = [&] { return picture(s.w, s.h, [&] { s.scene.paint(); }); };
        const world::Box b = way == 3 ? l.rail : l.line;
        const float y = b.y + b.h / 2;
        const auto at = [&](float v) { s.scene.point(b.x + b.w * v, y); };
        if (way) {
            at(.2f);
            s.run(.1);
            s.scene.press();
        }
        const Picture before = view();
        for (int i = 0; i < 40; ++i) {
            if (way)
                at(.2f + .015f * float(std::min(i, 30)));
            s.run(1 / 60.);
        }
        const Picture after = view();
        double sum = 0;
        int n = 0;
        const int from = way == 3 ? 40 : int(l.line.y - 130), to = way == 3 ? 160 : int(l.line.y - 30); // away from the bar itself
        for (int yy = from; yy < to; ++yy)
            for (int xx = int(l.line.x + l.line.w * .1f); xx < int(l.line.x + l.line.w * .8f); ++xx, ++n)
                sum += std::abs(after.at(xx, yy, 1) - before.at(xx, yy, 1));
        moved[way] = sum / n;
        if (way != 1)
            continue;
        check(s.scene.pictures(144) == 144, "the wave is shown in steps");
        s.scene.release();
        s.scene.leave();
        check(s.asked("seek").size() == 1 && std::abs(s.invented.asked.last()["n"].toDouble() - 65) < .6, "with the wave it seeks elsewhere");
        s.run(12);
        check(s.scene.pictures(144) <= 30, "the river never comes to rest again");
    }
    const std::string all = std::to_string(moved[0]) + " " + std::to_string(moved[1]) + " " + std::to_string(moved[2]) + " " + std::to_string(moved[3]);
    check(moved[1] > 5 * moved[0], "the song's line takes no water along: " + all);
    check(moved[3] > 2.5 * moved[0], "the volume lifts no water: " + all);
    check(moved[2] < .5, "it moves where nothing should: " + all);
}

// How loud a song really was is kept for the next time, and nothing else of it.
void heard()
{
    QTemporaryDir dir;
    const std::string folder = dir.filePath("heard").toStdString();
    const auto files = [&] { return QDir(dir.filePath("heard")).entryInfoList(QDir::Files, QDir::Time); };
    const auto play = [](Heard &h, const std::string &song, float loud) {
        h.turn(song);
        for (int i = 0; i < 512; ++i)
            h.hear(song, i / 1024., i < 256 ? loud : loud / 4, 0, 0);
    };
    {
        Heard none, h;
        play(none, "a song", .8f);
        none.save();
        check(!QFile::exists(QString::fromStdString(folder)), "it is kept without a place for it");
        h.keep(folder);
        play(h, "another", .8f);
        h.hear("a third", .9, 1, 1, 1);
        const std::vector<float> v = h.told();
        check(v[100 * 4] > .95f && std::abs(v[400 * 4] - .25f) < .05f && v[100 * 4 + 3] > .99f, "it isn't told as it was heard");
        check(v[900 * 4 + 3] == 0, "what plays elsewhere is heard here");
        h.turn("a song");
    }
    check(files().size() == 1 && files()[0].size() < 4096 && !files()[0].fileName().contains("another"), "not one small file without a name");
    const auto open = [&] { // to others
        bool any = QFileInfo(QString::fromStdString(folder)).permissions() & (QFile::ReadGroup | QFile::ReadOther);
        for (const QFileInfo &f : files())
            any = any || f.permissions() & (QFile::ReadGroup | QFile::ReadOther);
        return any;
    };
    check(!open(), "others may look into it");
    { // a folder that was there before, and a link where it is written first
        QFile::setPermissions(QString::fromStdString(folder), QFile::Permissions(0x7755));
        QFile mine(dir.filePath("mine"));
        check(mine.open(QIODevice::WriteOnly) && mine.write("mine") == 4, "no file");
        mine.close();
        const QString there = files()[0].filePath();
        check(QFile::link(mine.fileName(), there + ".new"), "no link");
        Heard again;
        again.keep(folder);
        play(again, "another", .8f);
        again.save();
        check(QFileInfo(mine.fileName()).size() == 4, "it writes through a link");
        check(!open() && files().size() == 1 && !files()[0].isSymLink(), "others may look into a folder that was there");
    }
    Heard h;
    h.keep(folder);
    h.turn("another");
    std::vector<float> v = h.told();
    check(v[100 * 4] > .95f && std::abs(v[400 * 4] - .25f) < .05f && v[900 * 4 + 3] == 0, "it isn't there the next time");
    for (const char *broken : {"", "afloat heard 1\n and too short"}) {
        QFile f(files()[0].filePath());
        check(f.open(QIODevice::WriteOnly) && f.write(broken) >= 0, "no file");
        f.close();
        Heard other;
        other.keep(folder);
        other.turn("another");
        v = other.told();
        check(std::all_of(v.begin(), v.end(), [](float x) { return x == 0; }), "a broken file says something");
    }
    { // something else in the folder's place is left as it is
        const QString plain = dir.filePath("plain");
        QFile f(plain);
        check(f.open(QIODevice::WriteOnly), "no file");
        f.close();
        const auto was = QFile::permissions(plain);
        Heard other;
        other.keep(plain.toStdString());
        play(other, "another", .8f);
        other.save();
        check(QFileInfo(plain).isFile() && QFile::permissions(plain) == was, "it changes a file that isn't its own");
    }
    // It stays small: those not heard for the longest time go.
    for (int i = 0; i < int(Heard::most) + 5; ++i) {
        QFile f(QString::fromStdString(folder) + QString("/%1").arg(i, 16, 10, QLatin1Char('0')));
        check(f.open(QIODevice::WriteOnly), "no file");
        f.setFileTime(QDateTime::currentDateTime().addSecs(i - 9999), QFileDevice::FileModificationTime);
    }
    play(h, "another", .5f);
    h.save();
    check(files().size() == int(Heard::most) && files()[0].size() > 3000 && !QFile::exists(QString::fromStdString(folder) + "/0000000000000005"), "it grows for ever: " + std::to_string(files().size()));

    // The window's own.
    QTemporaryDir own;
    for (int turn : {0, 1}) {
        Stage s(30);
        s.scene.remember(own.path());
        s.invented.to(3);
        s.run(turn ? 1 : 6);
    }
    const auto kept = QDir(own.filePath("heard")).entryInfoList(QDir::Files);
    check(kept.size() >= 1, "nothing was kept of what was heard");
}

// Every way of the player before Afloat leads where it did.
void ways()
{
    Stage s;
    s.run(1);
    const auto to = [&](Scene::Act act, int n, Place p, const char *what) {
        s.press(act, n);
        s.run(1);
        check(s.scene.place() == p, std::string(what) + " leads elsewhere");
    };
    to(Scene::Act::Go, int(Place::Next), Place::Next, "the cover");
    to(Scene::Act::Up, -1, Place::Home, "the cover beside a list");
    to(Scene::Act::Go, int(Place::Words), Place::Words, "the title");
    to(Scene::Act::Go, int(Place::Settings), Place::Settings, "the sign of the settings");
    to(Scene::Act::Go, int(Place::Settings), Place::Home, "the same sign again");
    to(Scene::Act::Go, int(Place::Mine), Place::Mine, "the search");
    check(s.asked("toggle").isEmpty(), "something else pauses");
    to(Scene::Act::Row, 0, Place::Likes, "the likes");
    s.press(Scene::Act::ShuffleAll);
    check(s.last("shuffle", "true") && s.asked("play").size() == 1, "the likes can't be shuffled");
    s.press(Scene::Act::PlayAll);
    check(s.last("shuffle", "false") && s.last("play", "\"n\":0") && s.asked("play").size() == 2, "the likes can't be played from the first");
    to(Scene::Act::Out, -1, Place::Mine, "the way back");
    to(Scene::Act::Row, 1, Place::Inside, "a list");
    to(Scene::Act::Out, -1, Place::Mine, "the way back from a list");

    const int loud = s.player.now().volume;
    s.press(Scene::Act::Mute);
    check(loud > 0 && s.player.now().volume == 0, "it can't be muted");
    s.press(Scene::Act::Mute);
    check(s.player.now().volume == loud, "it isn't as loud as before");
}

// The row in hand stands in the middle once there is something above it, and what lies far from it has gone into the deep
// before the view ends.
void sinks()
{
    for (const auto [w, h] : {std::pair{1902, 1062}, {1366, 768}, {1000, 600}, {700, 1100}, {2560, 1440}, {3440, 1440}, {480, 300}}) {
        Stage s(260, w, h);
        for (Place p : {Place::Mine, Place::Likes, Place::Next})
            for (const int down : {0, 8}) {
                if (down)
                    s.key(Qt::Key_PageDown);
                else if (p == Place::Next) {
                    s.key(Qt::Key_Escape);
                    s.key(Qt::Key_Tab);
                } else
                    s.key(p == Place::Likes ? (s.key(Qt::Key_Home), Qt::Key_Return) : Qt::Key_Tab);
                s.run(3);
                const std::string at = std::to_string(int(s.scene.place())) + " at " + std::to_string(w) + "x" + std::to_string(h) + " row " + std::to_string(down);
                const Layout l = layoutOf(float(w), float(h), false);
                const Scene::Spot *q = s.scene.inHand();
                if (!q)
                    return check(false, "nothing in hand in " + at);
                const Thing &t = s.scene.things().at(q->id / 8 * 8 + (p == Place::Mine ? Name : Picture_));
                check(t.V > .9f && t.Y + t.S * .4f < float(h), "the row in hand isn't seen in " + at);
                if (p == Place::Mine)
                    check(t.Y > l.search.h && t.Y + .5f * t.letters < s.spot(Act::Up)->box.y, "the current isn't between the search and song in " + at);
                else if (down && l.rows.h > 600)
                    check(t.Y > l.rows.y + l.rows.h * .4f && t.Y < l.rows.y + l.rows.h * .52f, "the row in hand isn't in the middle in " + at + ": " + std::to_string(t.Y));
                float most = 0;
                for (const auto &[id, o] : s.scene.things())
                    if (isRow(id) && o.Y + o.S / 2 * (o.kind == Want::Picture ? 1 : .3f) > float(h) - 3)
                        most = std::max(most, o.V * (1 - .97f * world::ramp(.06f, 1, o.D)));
                check(most < .04f, "something is left at the lower edge in " + at + ": " + std::to_string(most));
            }
    }
}

// On the pages of settings the heading stands over its rows, and the one in hand is clear, also in a small window.
void headed()
{
    for (const auto &[w, h] : {std::pair{1902, 1062}, {1366, 768}, {900, 620}, {854, 480}, {760, 480}}) {
        Stage t(60, w, h);
        for (const Place p : {Place::Sound, Place::Keys, Place::Self}) {
            t.scene.act({0, Scene::Act::Go, int(p)});
            t.run(2.5);
            const std::string where = " on page " + std::to_string(int(p)) + " at " + std::to_string(w) + "x" + std::to_string(h);
            const Scene::Spot *const first = t.scene.inHand();
            const auto head = t.scene.things().find(headId), it = first ? t.scene.things().find(first->id / 8 * 8 + Name) : t.scene.things().end();
            if (head == t.scene.things().end() || it == t.scene.things().end()) {
                check(false, "no heading or no row" + where);
                continue;
            }
            check(std::abs(head->second.x - it->second.x) < 4, "the heading stands beside its rows" + where + ": " + std::to_string(head->second.x) + ", " + std::to_string(it->second.x));
            check(it->second.show > .98f, "the row in hand is dim" + where + ": " + std::to_string(it->second.show));
        }
    }
}

// The keys stand evenly in letters of one size, all at once where there is room; elsewhere they pass by, and each can be reached.
void evenly()
{
    using Finger = Scene::Finger;
    struct Line { float y, high, show; };
    const auto clear = [](const Thing &t) { return t.V * (1 - .97f * world::ramp(.06f, 1, t.D)); };
    const auto id = [](int64_t i) { return rowId + int64_t(qHashMulti(0, int(Place::Keys), quint64(i)) & ((size_t(1) << 40) - 1)) * 8; }; // as the scene's own
    const auto lines = [&](const Stage &s) {
        std::vector<Line> all;
        for (int64_t i = 0;; ++i) {
            const auto &things = s.scene.things();
            const auto what = things.find(id(i) + Name), key = things.find(id(i) + Below);
            const bool here = what != things.end() && key != things.end() && what->second.wanted && key->second.wanted;
            if (i >= 24)
                return all;
            if (here)
                check(std::abs(what->second.y - key->second.y) < 1, "a key stands beside another line");
            all.push_back(here ? Line{what->second.y, what->second.letters / 1.4f, std::min(clear(what->second), clear(key->second))} : Line{0, 0, 0});
        }
    };
    for (const auto &[w, h, scale, fits] : {std::tuple{1280, 720, 1.f, true}, {1366, 768, 1.f, true}, {1920, 1080, 1.f, true}, {2560, 1440, 1.f, true}, {800, 1200, 1.f, true}, {1264, 1040, 1.f, true}, {1280, 1000, 1.f, true}, {720, 1400, 1.f, true}, {560, 905, 1.f, false}, {560, 945, 1.f, true}, {1280, 720, 1.5f, false}, {900, 620, 1.f, false}, {854, 480, 1.f, false}, {640, 400, 1.f, false}, {480, 700, 1.f, false}, {480, 300, 1.f, false}, {1900, 420, 1.f, false}}) {
        Stage s(60, w, h);
        s.scene.scale = scale;
        s.scene.resize(w, h);
        s.scene.act({0, Scene::Act::Go, int(Place::Keys)});
        s.run(2.5);
        const std::string where = " at " + std::to_string(w) + "x" + std::to_string(h) + (scale > 1 ? ", large" : "");
        const auto even = [&](const char *when) {
            const std::vector<Line> all = lines(s);
            float apart = 0, high = 0;
            for (size_t i = 0; i < all.size(); ++i) {
                if (all[i].show < .05f)
                    continue;
                check(high == 0 || std::abs(all[i].high - high) < .3f, "letters of two sizes" + where + when);
                check(all[i].high >= 14 * scale - .02f, "letters of " + std::to_string(all[i].high) + where + when);
                high = all[i].high;
                if (i && all[i - 1].show >= .05f) {
                    const float d = all[i].y - all[i - 1].y;
                    check(apart == 0 || std::abs(d - apart) < (fits ? .1f : 1.1f), "uneven" + where + when + ": " + std::to_string(d) + ", " + std::to_string(apart));
                    check(d > 1.4f * high, "lines too close" + where + when);
                    apart = d;
                }
            }
            return all;
        };
        const auto clearly = [](const std::vector<Line> &all) { return std::count_if(all.begin(), all.end(), [](const Line &l) { return l.show > .95f; }); };
        std::vector<Line> all = even(" at first");
        check((clearly(all) == 24) == fits, std::to_string(clearly(all)) + " of 24 are clear" + where);
        for (const char *place : {"Playlists, /", "Up next, Alt ↓", "Lyrics, Alt L"}) // as the first screen calls them
            check(!fits || std::any_of(s.scene.spots().begin(), s.scene.spots().end(), [&](const Scene::Spot &q) { return q.name == QString::fromUtf8(place); }), std::string("nothing is called ") + place + where);
        const float first = all[0].y;
        std::set<int> read;
        for (int i = 0; i < 24; ++i) { // each by keys
            all = even(" by keys");
            check(all[size_t(i)].show > .95f, "line " + std::to_string(i) + " in hand is dim" + where);
            check(all[size_t(i)].y < float(h) - all[size_t(i)].high * .7f, "line " + std::to_string(i) + " lies at the edge" + where);
            s.key(Qt::Key_Down);
            s.run(.5);
        }
        if (fits) {
            check(std::abs(all[0].y - first) < 1, "what fits moves" + where);
            s.key(Qt::Key_Home);
            const Layout l = layoutOf(float(w), float(h), false);
            s.scene.point(l.rows.x + l.rows.w / 2, l.rows.y + l.rows.h / 2);
            for (int i = 0; i < 9; ++i)
                s.scene.wheel(1);
            s.scene.resize(900, 520);
            s.run(1);
            check(lines(s)[0].show > .95f, "a wheel that moved nothing is seen in a smaller window" + where);
            continue;
        }
        s.key(Qt::Key_Home);
        s.run(1);
        const world::Box rows = layoutOf(float(w), float(h), false, scale).rows;
        s.scene.point(rows.x + rows.w / 2, rows.y + rows.h / 2);
        const float apart = lines(s)[1].y - lines(s)[0].y;
        for (int i = 0; i < 24; ++i) { // and by the wheel: a click is a line
            all = lines(s);
            for (int k = 0; k < 24; ++k)
                if (all[size_t(k)].show > .95f)
                    read.insert(k);
            s.scene.wheel(1);
            s.run(.6);
            if (i == 0)
                check(std::abs(lines(s)[1].y - all[1].y + apart) < .6f * apart, "a click moves them by " + std::to_string(all[1].y - lines(s)[1].y) + where);
        }
        check(read.size() == 24, std::to_string(read.size()) + " can be read by the wheel" + where);
        s.key(Qt::Key_Home);
        s.run(1);
        const size_t seen = 1;
        const float was = lines(s)[seen].y, x = rows.x + rows.w / 2, y = rows.y + rows.h * .6f, far = std::min(60.f, rows.h * .3f);
        double at = 0;
        s.scene.finger(Finger::Comes, x, y, at);
        for (int i = 1; i <= 30; ++i) {
            s.run(1 / 60.);
            s.scene.finger(Finger::Moves, x, y - far * float(i) / 30, at += 1 / 60.);
        }
        s.run(.5);
        const auto t = s.scene.things().find(id(seen) + Name);
        if (t != s.scene.things().end())
            check(std::abs(was - t->second.y - far) < 12 * scale + 2, "a finger's " + std::to_string(far) + " moves them by " + std::to_string(was - t->second.y) + where);
        s.scene.finger(Finger::Goes, x, y - far, at += 1);
    }
}

// A version that isn't in the title stands beside the artist, and whoever wants titles as they were written has them.
void versions()
{
    Stage s;
    s.invented.to(4); // slowed · reverb
    s.run(1);
    check(s.scene.name().endsWith("slowed · reverb, " + s.invented.songs[4].artist), "the version isn't said: " + s.scene.name().toStdString());
    s.key(Qt::Key_Backtab);
    s.run(.5);
    for (int i = 0; i < 2; ++i)
        s.key(Qt::Key_Down);
    s.run(1);
    check(s.scene.inHand()->name == "Clean up song titles, on", "it isn't in the settings: " + s.scene.inHand()->name.toStdString());
    s.key(Qt::Key_Return);
    check(s.last("titles", "false"), "it can't be turned off");
    s.run(.3);
    check(s.scene.inHand()->name == "Clean up song titles, off", "the settings don't say so");
    // It is whole where there is room for it, however large its letters are.
    for (int h = 600; h < 1500; h += 37) {
        Stage t(60, h * 16 / 9, h);
        t.scene.act({0, Scene::Act::Go, int(Place::Next)});
        t.run(2);
        const Scene::Spot *const of = t.row(t.invented.songs[4].title);
        const auto it = of ? t.scene.things().find(of->id / 8 * 8 + Below) : t.scene.things().end();
        if (it == t.scene.things().end()) {
            check(false, "no such row at " + std::to_string(h));
            continue;
        }
        const Player::Song song = t.player.song(Invented::key(4));
        const float size = it->second.letters / 1.4f;
        const float drawn = std::round(17 * layoutOf(float(h * 16 / 9), float(h), false).s), larger = size / drawn; // in whole pixels, and shown so much larger
        const qreal needs = larger * (10 + wide(song.artist, plain(drawn)) + drawn * .75 + wide(song.version, plain(std::round(drawn * .87f))));
        check(!song.version.isEmpty() && std::abs(it->second.w - needs) < 1, "“" + song.version.toStdString() + "” is cut or out of shape at " + std::to_string(h) + ": " + std::to_string(it->second.w) + " of " + std::to_string(needs));
    }
}

// Lists are found among songs, opened, kept and let go; the way back leads to what was found.
void finds()
{
    for (const bool bends : {false, true})
        for (const auto [w, h] : {std::pair{1280, 760}, {480, 900}}) {
            const std::string how = std::to_string(w) + (bends ? " on a bend: " : ": ");
            Stage s(260, w, h);
            s.scene.bends = bends;
            s.key(Qt::Key_Tab); // from here one looks for it
            s.run(.5);
            const QString before = s.scene.inHand()->name;
            s.scene.write("midnight");
            s.run(1);
            QThread::msleep(320);
            s.run(1);
            for (int i = 0; i < 3; ++i)
                s.key(Qt::Key_Down);
            s.run(1);
            check(s.scene.inHand() && s.scene.inHand()->name == "Midnight trains, Playlist by Oda Vester  ·  4 songs", how + "the playlist isn't found: " + (s.scene.inHand() ? s.scene.inHand()->name.toStdString() : "nothing"));
            const int64_t row = s.scene.inHand()->id;
            check(std::none_of(s.scene.spots().begin(), s.scene.spots().end(), [&](const auto &q) { return q.id / 8 == row / 8 && (q.act == Scene::Act::LikeRow || q.act == Scene::Act::MoreRow); }), how + "a playlist is liked like a song");
            s.invented.slow = .2;
            s.key(Qt::Key_Return);
            s.run(.1);
            check(s.last("open", "other:Midnight trains"), how + "it isn't opened");
            check(s.scene.place() == Place::Inside && !s.spot(Scene::Act::Keep), how + "what isn't there yet can be kept");
            QThread::msleep(220);
            s.run(1);
            const Scene::Spot *keep = s.spot(Scene::Act::Keep);
            check(keep && keep->name == "Keep Midnight trains", how + "it can't be kept");
            check(s.scene.inHand() && s.scene.inHand()->name.contains(s.invented.songs[3].artist), how + "its songs aren't there");
            s.press(Scene::Act::Keep);
            s.run(.3);
            const bool sentTrue = s.last("keep", "\"on\":true");
            keep = s.spot(Scene::Act::Keep);
            check(sentTrue && keep && keep->name == "No longer keep Midnight trains", how + "it isn't kept");
            s.press(Scene::Act::Keep);
            s.run(.3);
            const bool sentFalse = s.last("keep", "\"on\":false");
            keep = s.spot(Scene::Act::Keep);
            check(sentFalse && keep && keep->name == "Keep Midnight trains" && s.scene.place() == Place::Inside, how + "it can't be let go, or is gone from the view");
            s.key(Qt::Key_Down);
            s.key(Qt::Key_Return);
            check(s.last("play", "\"n\":1") && s.last("play", "\"text\":\"Midnight trains\"") && s.last("play", "[\"invented:3\",\"invented:5\",\"invented:8\",\"invented:1\"]"), how + "it doesn't play");
            const auto searches = s.asked("search").size();
            s.key(Qt::Key_Escape);
            s.run(1);
            check(s.scene.place() == Place::Search && s.scene.inHand() && s.scene.inHand()->name.startsWith("Midnight trains"), how + "the way back doesn't lead to what was found");
            check(s.asked("search").size() == searches, how + "it is looked for again");
            s.key(Qt::Key_Escape);
            s.run(1);
            check(s.scene.place() == Place::Mine && s.scene.inHand() && s.scene.inHand()->name == before, how + "nor from there to where one was");
        }

    // What was played is a list too, and what waits says where it is from.
    Stage s(260);
    s.key(Qt::Key_Tab);
    s.run(.5);
    s.key(Qt::Key_Down);
    s.run(1);
    check(s.scene.inHand()->name == "Played, 13 songs", "what was played isn't there: " + s.scene.inHand()->name.toStdString());
    s.key(Qt::Key_Return);
    s.run(1);
    check(!s.spot(Scene::Act::Keep), "what was played can be kept");
    s.key(Qt::Key_Return);
    s.run(.3);
    check(s.player.from() == "Played", "where the queue is from isn't said");
    const auto &all = s.scene.things();
    const auto wide = [&](int why) {
        s.run(1);
        const auto t = all.find(headsId + 1 + why);
        return t == all.end() || t->second.V < .3f ? 0 : t->second.w;
    };
    s.key(Qt::Key_Tab);
    const float from = wide(Player::Chosen);
    s.invented.from.clear();
    s.invented.tellQueue();
    const float bare = wide(Player::Chosen);
    check(bare > 0 && from > bare && !wide(Player::Added) && !wide(Player::Similar), "nor beside what waits: " + std::to_string(bare) + ", " + std::to_string(from));
}

// What waits says why it is there, each kind above its songs, and leads back to the list that was left.
void whys()
{
    for (const auto &[w, h] : {std::pair{1280, 760}, {1920, 1080}, {1366, 768}, {420, 760}, {360, 500}}) {
        const std::string at = " at " + std::to_string(w) + "x" + std::to_string(h);
        Stage s(60, w, h);
        const auto &all = s.scene.things();
        const auto lies = [&](int64_t id) {
            const auto t = all.find(id);
            return t == all.end() || !t->second.wanted || t->second.V < .15f ? -1.f : t->second.Y;
        };
        const auto name = [&](int row) {
            for (const Scene::Spot &q : s.scene.spots())
                if (q.act == Scene::Act::Row && q.n == row)
                    return lies(q.id / 8 * 8 + Name);
            return -1.f;
        };
        s.player.play({"invented:1", "invented:2", "invented:3", "invented:4"}, 1, "Evening", "0");
        s.run(.3);
        s.scene.act({0, Scene::Act::Go, int(Place::Next)});
        s.run(1);
        check(!s.spot(Scene::Act::Rejoin), "a way back to nothing" + at);
        s.player.add({"invented:9"});
        s.player.add({"invented:10"});
        s.run(1);
        check(s.player.queue()[2].key == "invented:9" && s.player.queue()[3].key == "invented:10", "not in the order they were added in" + at);
        const float playing = lies(headsId), added = lies(headsId + 1 + Player::Added), list = lies(headsId + 1 + Player::Chosen);
        check((playing > 0 || h < 760) && playing < name(1) && added > 0 && name(1) < added && (added < name(2) || (name(2) < 0 && h < 760)), "its heading isn't above what was added" + at);
        check(list < 0 ? h < 760 : list > name(3) && (name(4) < 0 || list < name(4)), "nor the list's above its songs" + at);
        const float uncut = all.at(headsId + 1 + Player::Added).w / all.at(headsId + 1 + Player::Added).h;
        // One step back from an added song it is still what was added.
        s.invented.whys[2] = 2;
        s.invented.tellQueue();
        s.run(1);
        check(s.player.queue()[2].why == Player::Passed && lies(headsId + 1 + Player::Added) == added, "one stepped back from isn't said to be added" + at);
        s.invented.whys[2] = 1;
        s.invented.tellQueue();
        s.run(.3);
        // A single song: what was added stays, the list is one press away.
        s.player.playNow("invented:20");
        s.run(.3);
        s.invented.queue << 30 << 31;
        s.invented.ids << 9001 << 9002;
        s.invented.why_();
        s.invented.whys[s.invented.whys.size() - 2] = s.invented.whys.back() = 3;
        s.invented.tellQueue();
        s.run(1);
        while (s.scene.inHand()->n != s.player.at())
            s.key(s.scene.inHand()->n < s.player.at() ? Qt::Key_Down : Qt::Key_Up);
        s.run(1.5);
        const Scene::Spot *back = s.spot(Scene::Act::Rejoin);
        check(back && back->name == "Back to Evening", "no way back" + at);
        if (!back)
            continue;
        const auto box = back->box;
        const Thing &says = all.at(headsId + 1 + Player::Added), &offer = all.at(rejoinId);
        check(box.x >= 0 && box.x + box.w <= float(w) + .5f && says.X + says.w <= offer.X + 1 && std::abs(says.Y - offer.Y) < 1.5f, "it lies on something" + at);
        check(says.w / says.h > uncut - .1f, "a word of it is cut" + at);
        const auto asked = s.asked("back").size();
        if (w >= 1280) { // where the lists lie on a bend, too
            s.scene.bends = true;
            s.run(1);
            const Scene::Spot *there = s.spot(Scene::Act::Rejoin);
            check(there, "no way back on the bend" + at);
            for (const Scene::Spot &q : s.scene.spots())
                if (there && q.act != Scene::Act::Rejoin && !q.name.isEmpty())
                    check(q.box.x >= there->box.x + there->box.w || q.box.x + q.box.w <= there->box.x || q.box.y >= there->box.y + there->box.h || q.box.y + q.box.h <= there->box.y, "it lies on " + q.name.toStdString() + at);
            s.scene.bends = false;
            s.run(1);
        }
        s.scene.point(box.x + box.w / 2, box.y + box.h / 2);
        s.run(.2);
        s.scene.press();
        s.scene.release();
        s.run(1.5);
        check(s.asked("back").size() == asked + 1 && s.player.playing() == "invented:2" && !s.spot(Scene::Act::Rejoin), "it doesn't lead back" + at);
        check(s.scene.place() == Place::Next && s.scene.inHand() && s.scene.inHand()->n == s.player.at(), "the song that plays isn't in hand" + at);
        // By the keys, from anywhere; and where there is none it does nothing.
        s.player.playNow("invented:21");
        s.run(.3);
        s.scene.act({0, Scene::Act::Up});
        s.run(.3);
        check(s.scene.shortcut(Qt::Key_Left, Qt::AltModifier), "the keys don't lead back" + at);
        s.scene.shortcut(Qt::Key_Left, Qt::AltModifier);
        s.run(.3);
        check(s.asked("back").size() >= asked + 2 && s.player.playing() == "invented:2" && s.scene.place() == Place::Home, "the keys lead elsewhere" + at);
    }
    // A name that goes on and on, and none.
    Stage s(60, 420, 760);
    s.player.play({"invented:1", "invented:2"}, 0, QString("Donaudampfschifffahrtsgesellschaftskapitänsmütze").repeated(4), "0");
    s.run(.3);
    s.player.playNow("invented:20");
    s.scene.act({0, Scene::Act::Go, int(Place::Next)});
    s.run(1.5);
    const auto &all = s.scene.things();
    if (check(all.count(rejoinId) && all.count(headsId), "a long name takes the way back"); all.count(rejoinId))
        check(all.at(rejoinId).X >= all.at(headsId).X + all.at(headsId).w - 1 && all.at(rejoinId).X + all.at(rejoinId).w <= 421, "a long name doesn't fit");
    s.invented.left.clear();
    s.invented.tellQueue();
    s.run(1);
    check(s.spot(Scene::Act::Rejoin) && s.spot(Scene::Act::Rejoin)->name == "Back to the list", "one without a name");
    for (const auto &[title, said] : {std::pair{"Teardrop (feat. Somebody) (Remastered 2011)", "Teardrop"}, {"99 (Ninety-Nine) Red Balloons", "99 (Ninety-Nine) Red Balloons"}, {"(What) a Day", "(What) a Day"}, {"(I Can't Get No)", "(I Can't Get No)"}, {"", ""}})
        check(Scene::withoutBrackets(title) == said, std::string("not said: ") + said);
}

// The setting for light water: dark letters where the cover is light, and only there.
void light()
{
    QTemporaryDir dir;
    for (int i = 0; i < 2; ++i) {
        QImage p(400, 400, QImage::Format_RGB32);
        p.fill(i ? QColor(20, 20, 30) : QColor(180, 205, 225));
        p.save(dir.filePath(QString::number(i) + ".png"));
    }
    Stage s(8, 1280, 760, dir.path());
    const auto look = [&] {
        for (int i = 0; i < 110; ++i) {
            s.run(1 / 30.);
            picture(s.w, s.h, [&] { s.scene.paint(); });
        }
        return picture(s.w, s.h, [&] { s.scene.paint(); }).light();
    };
    const auto title = [&] { // how light its letters are
        for (const auto &[id, t] : s.scene.things())
            if (id >= 2000 && id < 5000 && id % 4 == 0 && t.wanted && t.V > .5f)
                return t.r;
        return -1.f;
    };
    const double dark = look();
    check(title() > .9f, "the letters are dark on dark water");
    for (int i = 0; i < 2; ++i) {
        s.scene.still = i;
        s.scene.act({0, Scene::Act::Go, int(Place::Settings)});
        s.key(Qt::Key_Home);
        for (int k = 0; k < 6; ++k)
            s.key(Qt::Key_Down);
        s.run(.5);
        check(s.scene.inHand() && s.scene.inHand()->name.startsWith("Bright river for bright covers"), "where is the setting?");
        s.key(Qt::Key_Return);
        s.key(Qt::Key_Escape);
        const double now = look();
        check(i ? now < dark + 25 && title() > .9f : now > dark + 40 && title() < .3f, "light water " + std::string(i ? "goes on" : "isn't light") + ": " + std::to_string(dark) + ", then " + std::to_string(now) + ", letters " + std::to_string(title()));
    }
    s.scene.still = false;
    s.scene.light = true;
    s.key(Qt::Key_Right);
    look();
    check(title() > .9f, "dark letters on the water of a dark cover");

    // Something to press keeps its dark letters under the hand: a cover's colour is hard to read on a light one.
    QTemporaryDir red;
    QImage p(400, 400, QImage::Format_RGB32);
    p.fill(QColor(235, 205, 195));
    for (int y = 0; y < 120; ++y)
        for (int x = 0; x < 400; ++x)
            p.setPixelColor(x, y, QColor(225, 40, 50));
    p.save(red.filePath("0.png"));
    Stage r(8, 1280, 760, red.path());
    r.scene.light = true;
    r.scene.act({0, Scene::Act::Connect});
    for (int i = 0; i < 110; ++i) {
        r.run(1 / 30.);
        picture(r.w, r.h, [&] { r.scene.paint(); });
    }
    int links = 0;
    for (int n = 0; n < 8; ++n) {
        const auto was = r.scene.things().find(pressId + n);
        const auto p = std::find_if(r.scene.spots().begin(), r.scene.spots().end(), [&](const auto &q) { return q.id == whoId + n; });
        if (was == r.scene.things().end() || p == r.scene.spots().end() || was->second.over > 1)
            continue; // not there, or a button
        const std::array rest{was->second.r, was->second.g, was->second.b};
        r.scene.point(p->box.x + p->box.w / 2, p->box.y + p->box.h / 2);
        r.run(1);
        const auto &now = r.scene.things().at(pressId + n);
        check(rest[0] < .3f && std::abs(now.r - rest[0]) + std::abs(now.g - rest[1]) + std::abs(now.b - rest[2]) < .05f, "the letters of a link turn pale under the hand");
        ++links;
    }
    check(links > 0, "no link is there to be tried");
}

// Songs with covers, skipped quickly; and the window in other sizes. Something is seen, and it is the last one's.
void covers()
{
    QTemporaryDir dir;
    const QColor colours[] = {{230, 30, 30}, {30, 220, 30}, {40, 40, 230}};
    for (int i = 0; i < 3; ++i) {
        QImage p(800, 800, QImage::Format_RGB32);
        p.fill(colours[i]);
        p.save(dir.filePath(QString::number(i) + ".png"));
    }
    Stage s(30, 1280, 760, dir.path());
    const auto middle = [&] {
        for (int i = 0; i < 100; ++i) { // the readers need a moment
            s.run(1 / 30.);
            picture(s.w, s.h, [&] { s.scene.paint(); });
        }
        const world::Box a = s.scene.place() == Place::Mine ? playlists(float(s.w), float(s.h), 1).art : layoutOf(float(s.w), float(s.h), true).art;
        const Picture p = picture(s.w, s.h, [&] { s.scene.paint(); });
        const int x = int(a.x + a.w / 2), y = int(a.y + a.h / 2);
        return std::array{p.at(x, y, 0), p.at(x, y, 1), p.at(x, y, 2)};
    };
    auto c = middle();
    check(c[0] > 200 && c[1] < 60, "the first cover isn't seen");
    for (int i = 0; i < 5; ++i) {
        s.key(Qt::Key_Right);
        s.run(.05);
    }
    c = middle();
    check(s.invented.at == 5 && c[2] > 200 && c[0] < 70, "the last cover isn't seen: " + std::to_string(c[0]) + " " + std::to_string(c[1]) + " " + std::to_string(c[2]));
    s.key(Qt::Key_Tab);
    for (const auto [w, h] : {std::pair{640, 400}, {480, 300}, {700, 1200}, {2560, 1440}, {1280, 760}}) {
        s.scene.resize(s.w = w, s.h = h);
        c = middle();
        check(c[2] > 200, "no cover at " + std::to_string(w));
    }
}

using Afloat = Scene::Afloat;

// A bottle comes when the player says so, only by the song, and has come once it was there to the end.
void bottles()
{
    const auto until = [](Stage &s, Afloat::Phase p, double most) {
        for (double t = 0; t < most && s.scene.afloat().phase != p; t += .25)
            s.run(.25);
        return s.scene.afloat().phase == p;
    };
    {
        Stage s(40);
        s.run(5);
        check(s.scene.afloat().phase == Afloat::Away, "a bottle comes unasked");
        s.scene.shortcut(Qt::Key_F, Qt::ControlModifier);
        s.invented.tellFeedback({{"due", "first"}});
        s.run(3);
        check(s.scene.afloat().phase == Afloat::Away, "a bottle floats over a list");
        s.scene.shortcut(Qt::Key_Up, Qt::AltModifier);
        s.run(1);
        check(s.scene.afloat().phase == Afloat::Floats && s.scene.afloat().kind == Afloat::First, "the bottle that was due doesn't come");
        s.run(5);
        s.scene.shortcut(Qt::Key_L, Qt::AltModifier);
        check(until(s, Afloat::Away, 5) && s.invented.bottles.isEmpty(), "one that was cut short counts as having come");
        s.scene.shortcut(Qt::Key_Up, Qt::AltModifier);
        check(until(s, Afloat::Floats, 30), "it doesn't come again");
        check(until(s, Afloat::Away, 60), "it stays");
        s.run(.2); // the line takes a moment
        check(s.invented.bottles == QStringList{"floated first"}, "it came by, and the player doesn't know: " + s.invented.bottles.join(", ").toStdString());
        s.run(5);
        check(s.scene.afloat().phase == Afloat::Away, "it comes twice");
    }
    { // nothing moves: the sign shows it
        Stage s(40);
        s.scene.still = true;
        s.invented.tellFeedback({{"due", "first"}});
        s.run(1);
        check(s.scene.afloat().phase == Afloat::Away && s.invented.bottles == QStringList{"floated first"}, "without movement a bottle never counts as having come");
    }
    { // an answer, with the listener's own words
        Stage s(40);
        s.invented.tellFeedback({{"due", "back"}, {"answers", "a sleep timer"}});
        for (int i = 0; i < 160 && s.scene.bottle().x < 640; ++i) // past the cover
            s.run(.25);
        s.press(Scene::Act::Bottle, 1);
        s.run(5);
        check(s.scene.afloat().phase == Afloat::Writes && s.scene.afloat().kind == Afloat::Back && s.scene.afloat().answers == "a sleep timer", "the answer isn't there");
        check(s.invented.bottles == QStringList{"clicked back"}, "the player doesn't know that it was opened");
        s.key(Qt::Key_A, "a");
        check(s.scene.afloat().text.isEmpty() && s.scene.place() == Place::Home, "one writes on an answer");
        s.press(Scene::Act::Bottle, 13);
        s.key(Qt::Key_A, "a");
        check(s.scene.afloat().kind == Afloat::Own && s.scene.afloat().text == "a", "one can't write another");
    }
    { // it went by unopened: the sign has it
        Stage s(40);
        s.invented.tellFeedback({{"lies", true}, {"answers", "a sleep timer"}});
        s.run(.5);
        check(s.spot(Scene::Act::Bottle, 0) && s.spot(Scene::Act::Bottle, 0)->name == "Something came back to you", "the sign doesn't say that something came back");
        s.press(Scene::Act::Bottle, 0);
        s.run(6);
        check(s.scene.afloat().kind == Afloat::Back && s.scene.afloat().answers == "a sleep timer" && s.invented.bottles == QStringList{"clicked back"}, "it isn't in the sign");
    }
}

// A stage whose window has a place to keep what is written.
struct Paper : Stage {
    QTemporaryDir own;
    Draft another; // window's
    explicit Paper(const QString &text = {}, int w = 1280, int h = 760) : Stage(40, w, h)
    {
        QThread::msleep(5); // what is written now is newer than what has arrived
        another.keepIn(own.filePath("draft.txt"));
        other(text);
        scene.remember(own.path());
        run(.6);
    }
    QString kept()
    {
        scene.written(); // that is done beside
        QFile f(own.filePath("draft.txt"));
        return f.open(QIODevice::ReadOnly) ? QString::fromUtf8(f.readAll()) : QString();
    }
    void other(const QString &text)
    {
        scene.written();
        another.news(); // this window has seen what it is about to edit
        another.keep(text);
        another.written();
        QThread::msleep(2); // what comes after it is newer
    }
};

void openPaper(Paper &s)
{
    s.scene.point(5, 5); // the sign is there while a hand is
    s.run(.3);
    s.press(Scene::Act::Bottle, 0);
    for (int i = 0; i < 40 && s.scene.afloat().phase != Afloat::Writes; ++i)
        s.run(.25);
    check(s.scene.afloat().phase == Afloat::Writes, "the paper doesn't open");
}

void drafts()
{
    { // the input method's letters are seen but aren't part of the draft yet
        Paper s;
        openPaper(s);
        const auto &paper = s.scene.afloat();
        s.scene.input({}, "ab");
        s.key(Qt::Key_End);
        check(paper.caret == 0 && paper.composing == "ab" && s.kept().isEmpty(), "End moved into unsettled letters");
        s.scene.input("a\n😀x", "🌊");
        s.key(Qt::Key_Up);
        check(paper.caret == 1, "Up missed the first line while composing");
        s.run(.1); // lay out the line with the extra character before going back down
        s.key(Qt::Key_Down);
        check(paper.caret == 2, "Down split a character while composing");
        s.key(Qt::Key_End);
        check(paper.caret == 5 && paper.composing == "🌊" && s.kept() == "a\n😀x", "End included an unsettled character");
        s.key(Qt::Key_Home);
        s.scene.input("🌊", {});
        check(paper.text == "a\n🌊😀x" && paper.composing.isEmpty() && s.kept() == paper.text, "settled on the wrong line");
    }
    { // changing just the letters, even within the same clock tick
        Paper s("old");
        const QString file = s.own.filePath("draft.txt");
        const QDateTime when = QFileInfo(file).lastModified();
        s.other("new");
        QFile f(file);
        check(f.open(QIODevice::ReadWrite) && f.setFileTime(when, QFileDevice::FileModificationTime), "cannot set the draft's clock");
        f.close();
        s.run(1);
        check(s.scene.afloat().text == "new", "a change of the same size and time is missed");
    }
    { // both windows began with the same paper
        QTemporaryDir dir;
        const QString file = dir.filePath("draft.txt");
        Draft first, second;
        first.keepIn(file);
        second.keepIn(file);
        first.news();
        second.news();
        first.keep("one");
        second.keep("two");
        first.written();
        second.written();
        QFile f(file);
        const QByteArray kept = f.open(QIODevice::ReadOnly) ? f.readAll() : QByteArray();
        check(kept == "one\n\ntwo" || kept == "two\n\none", "two writers lost a draft");
    }
    {
        Paper s("😀x\na");
        openPaper(s);
        s.key(Qt::Key_Up);
        s.key(Qt::Key_Delete);
        check(s.scene.afloat().text == "x\na" && s.kept() == s.scene.afloat().text, "moving up split a character");
    }
    {
        Paper s("a\n😀x");
        openPaper(s);
        s.key(Qt::Key_Up);
        s.key(Qt::Key_Down);
        s.key(Qt::Key_Right);
        s.key(Qt::Key_Backspace);
        check(s.scene.afloat().text == "a\nx" && s.kept() == s.scene.afloat().text, "moving down split a character");
    }
    {
        Paper s("own");
        openPaper(s);
        s.invented.answers = -1;
        s.scene.input({}, "!");
        s.other("elsewhere");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.2);
        check(s.last("send", "\"text\":\"own!\"") && s.kept().contains("elsewhere"), "what another window wrote went along unseen");
    }
    {
        Paper s("old");
        openPaper(s);
        s.invented.answers = -1;
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.2);
        s.other("new");
        s.invented.arrives("old");
        s.run(1);
        check(s.kept() == "new" && s.scene.afloat().text == "new", "a late answer cleared newer words");
    }
}

// What is written is sent when that is wanted, called sent when it is, and never lost.
void notes()
{
    const auto opens = openPaper;
    const auto types = [](Paper &s, const QString &text) { for (const QChar c : text) s.key(0, QString(c)); };
    const auto &of = [](Paper &s) -> const Afloat & { return s.scene.afloat(); };
    const auto waits = [](Paper &s, double seconds) { QThread::msleep(unsigned(seconds * 1000)); s.run(.1); };
    {
        Paper s;
        opens(s);
        check(s.invented.bottles == QStringList{"clicked own"}, "the player doesn't know that it was opened");
        check(!s.spot(Scene::Act::Bottle, 10), "nothing can be sent");
        types(s, "  ");
        s.run(.1);
        check(!s.spot(Scene::Act::Bottle, 10), "spaces can be sent");
        types(s, "a wi/sh? +");
        s.key(Qt::Key_Return, "\r");
        s.scene.key(Qt::Key_Return, "\r", true); // held, it is written again and again
        s.scene.shortcut(Qt::Key_F1, 0);
        s.run(.5);
        check(of(s).text == "  a wi/sh? +\n\n" && s.scene.place() == Place::Home, "it isn't written as it was typed: " + of(s).text.toStdString());
        check(s.invented.sent.isEmpty() && s.kept() == of(s).text, "it isn't kept while one writes, or is sent already");
        s.scene.input({}, "か");
        s.press(Scene::Act::Bottle, 10);
        check(!of(s).going.isEmpty() && of(s).phase == Afloat::Writes && of(s).open() && s.invented.sent.isEmpty(), "it is called sent before it is");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        waits(s, .4);
        check(s.invented.sent == QStringList{"  a wi/sh? +\n\nか"}, "it wasn't sent once and whole: " + s.invented.sent.join("|").toStdString());
        check(of(s).phase == Afloat::Rolls && of(s).text.isEmpty(), "the paper doesn't go once it was sent");
        s.run(8);
        check(of(s).phase == Afloat::Away, "the bottle stays");
        opens(s);
        check(of(s).text.isEmpty(), "what was sent is there again");
    }
    { // who writes at once loses nothing, though the paper is still on its way
        Paper s;
        s.scene.point(5, 5);
        s.run(.3);
        s.press(Scene::Act::Bottle, 0);
        types(s, "at oncf");
        s.key(Qt::Key_Backspace);
        s.scene.input({}, "か");
        types(s, "e");
        s.run(6);
        check(of(s).phase == Afloat::Writes && of(s).text == "at once", "what was typed while it opened is lost: " + of(s).text.toStdString());
        s.key(Qt::Key_Escape);
        s.run(8);
        s.scene.point(5, 5);
        s.run(.3);
        s.press(Scene::Act::Bottle, 0);
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        waits(s, .4);
        s.run(8);
        check(s.invented.sent == QStringList{"at once"} && of(s).phase == Afloat::Away && of(s).text.isEmpty(), "sent while it opened, it stays without a word");
    }
    { // an input method settles its words on the paper, a wide space too, and on an answer they go nowhere
        Paper s;
        opens(s);
        s.scene.input({}, "か");
        s.scene.input("歌", {});
        s.scene.input("\u3000", {});
        s.scene.input("手", "き");
        s.run(.1);
        check(of(s).text == "歌\u3000手" && of(s).composing == "き", "what was composed isn't there: " + of(s).text.toStdString());
        s.press(Scene::Act::Bottle, 10);
        check(s.scene.cut(), "it still composes what is sent");
        s.scene.letGo();
        s.scene.input("き", {});
        check(of(s).text == "歌\u3000手き", "it is there twice: " + of(s).text.toStdString());
        waits(s, .4);
        s.run(8);
        s.invented.tellFeedback({{"lies", true}, {"answers", "a wish"}});
        s.run(.1);
        opens(s);
        s.scene.input({}, "か");
        s.key(Qt::Key_Escape);
        check(s.scene.cut(), "it still composes on a paper that was put away");
        s.scene.letGo();
        s.scene.input("か", {});
        s.run(8);
        check(s.scene.place() == Place::Home, "letters for an answer look for a song");
    }
    { // the sign takes the bottle that floats
        Paper s;
        s.invented.tellFeedback({{"due", "first"}});
        s.run(6);
        check(of(s).phase == Afloat::Floats, "no bottle floats by");
        s.scene.point(5, 5);
        s.run(.5);
        s.press(Scene::Act::Bottle, 0);
        s.run(6);
        check(of(s).phase == Afloat::Writes, "the sign does nothing while a bottle floats");
    }
    { // it can't be sent
        Paper s;
        s.invented.unsent = "Not sent. Check your internet connection and try again.";
        opens(s);
        types(s, "hello");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        waits(s, .4);
        check(of(s).phase == Afloat::Writes && of(s).text == "hello" && of(s).trouble == s.invented.unsent && of(s).going.isEmpty(), "it isn't said that it wasn't sent");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        waits(s, .4);
        check(of(s).trouble == s.invented.unsent && of(s).going.isEmpty(), "the second time it hangs");
        s.invented.unsent.clear();
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        types(s, " you"); // while it is on its way
        waits(s, .4);
        check(s.invented.sent == QStringList{"hello"} && of(s).text == "hello you" && of(s).phase == Afloat::Writes && of(s).going.isEmpty() && of(s).trouble.startsWith("Sent."), "what was written on is lost or called sent");
        s.key(Qt::Key_Escape);
        s.run(8);
        check(s.kept() == "hello you", "what was written on isn't kept");
        opens(s);
        check(of(s).text == "hello you", "it isn't there again");
    }
    { // the paper is put away while it is on its way, and the line breaks
        Paper s;
        opens(s);
        types(s, "one");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        s.key(Qt::Key_Escape);
        waits(s, .4);
        s.run(8);
        check(s.invented.sent == QStringList{"one"} && of(s).text.isEmpty() && of(s).going.isEmpty(), "it goes only with its paper");
        s.invented.answers = -1;
        opens(s);
        types(s, "two");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(1);
        s.invented.leave();
        s.run(.3);
        s.invented.feedback["try"] = QJsonObject(); // the player was ended and started
        s.player.open(s.invented.socket());
        s.run(.5);
        check(of(s).going.isEmpty() && of(s).text == "two" && of(s).trouble.startsWith("Nobody can say"), "it hangs when the player has gone");
        s.invented.leave();
        s.run(.3);
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        check(of(s).going.isEmpty() && of(s).trouble.startsWith("Not sent."), "without a player it seems to be sent");
    }
    { // it was sent from a window that has gone, or from another one: this one knows how that went
        for (const bool written : {false, true}) {
            Paper s("a wish");
            s.invented.answers = -1;
            s.invented.tellFeedback({{"try", s.invented.goes("a wish")}});
            s.run(.2);
            opens(s);
            check(of(s).text == "a wish" && !s.spot(Scene::Act::Bottle, 10), "what is on its way can be sent once more");
            if (written)
                types(s, "!");
            s.invented.arrives("a wish");
            s.run(.5);
            if (written)
                check(of(s).text == "a wish!" && of(s).trouble.startsWith("Sent.") && s.spot(Scene::Act::Bottle, 10), "what was written on is lost, or it isn't said that the rest has arrived");
            else
                check(of(s).phase == Afloat::Rolls && of(s).text.isEmpty(), "what has arrived is offered as if it hadn't");
            s.run(8);
        }
    }
    // The player is ended and started again.
    const auto again = [](Paper &s) {
        s.invented.feedback["try"] = QJsonObject();
        s.player.open(s.invented.socket());
        s.run(.5);
    };
    for (const bool sends : {false, true}) { // written while no player was there: it is kept all the same
        Paper s;
        opens(s);
        types(s, "the first part");
        check(s.kept() == "the first part", "it isn't kept");
        s.invented.leave();
        s.run(.3);
        types(s, " and the second");
        if (sends)
            s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        check(s.kept() == "the first part and the second", "it isn't kept while no player is there");
        s.key(Qt::Key_Escape);
        s.run(8);
        again(s);
        opens(s);
        check(of(s).text == "the first part and the second" && s.kept() == of(s).text, "words that were to stay are lost: " + of(s).text.toStdString());
        for (; !of(s).text.isEmpty();)
            s.key(Qt::Key_Backspace);
        s.invented.leave();
        s.run(1);
        again(s);
        check(of(s).text.isEmpty() && s.kept().isEmpty(), "what was cleared comes back");
    }
    { // it can't be saved: that is said, the words stay, and once they can be they are
        Paper s("old words");
        opens(s);
        const auto locks = [&](bool is) { QFile::setPermissions(s.own.path(), is ? QFile::ReadOwner | QFile::ExeOwner : QFile::ReadOwner | QFile::WriteOwner | QFile::ExeOwner); };
        const auto says = [&] { const auto t = s.scene.things().find(bottleId + 14); return t != s.scene.things().end() ? t->second.V : 0.f; };
        const float calm = says();
        locks(true);
        types(s, " and new ones");
        s.run(2);
        check(of(s).text == "old words and new ones" && s.kept() == "old words", "words that can't be saved are gone from the paper");
        check(calm < .8f && says() > .9f, "it isn't said");
        s.key(Qt::Key_Escape);
        s.run(8);
        opens(s);
        check(of(s).text == "old words and new ones", "it takes back older words");
        locks(false);
        s.run(1);
        check(s.kept() == "old words and new ones", "it isn't saved once it can be");
        locks(true);
        types(s, "!");
        s.run(1);
        locks(false);
        s.other("other words"); // written meanwhile where it could be saved
        s.run(1);
        check(of(s).text == "other words\n\nold words and new ones!" && s.kept() == of(s).text, "one of two is lost: " + of(s).text.toStdString());
        s.run(3);
        check(of(s).text == "other words\n\nold words and new ones!", "it is there again and again");
        QFile::remove(s.own.filePath("draft.txt")); // by whomever
        s.run(1.5);
        check(!of(s).text.isEmpty() && s.kept() == of(s).text, "a file that somebody took away takes the words along");
        check((QFile::permissions(s.own.filePath("draft.txt")) & (QFile::ReadGroup | QFile::ReadOther)) == 0, "others can read it");
    }
    { // what couldn't be saved here doesn't give way to a paper that was emptied in another window
        Paper s("old");
        opens(s);
        QFile::setPermissions(s.own.path(), QFile::ReadOwner | QFile::ExeOwner); // an empty file can be written even then, as on a full disk
        types(s, " and new words");
        s.run(1);
        s.other({});
        s.run(1);
        check(of(s).text == "old and new words", "words that couldn't be saved are gone with those of another window: " + of(s).text.toStdString());
        QFile::setPermissions(s.own.path(), QFile::ReadOwner | QFile::WriteOwner | QFile::ExeOwner);
        s.run(1);
        check(of(s).text == "old and new words" && s.kept() == of(s).text, "they aren't saved once they can be: " + s.kept().toStdString());
    }
    { // the same words once more, as they stand there by themselves: how the first ones went says nothing of these
        Paper s;
        const auto sends = [&](int nth) {
            s.invented.tellFeedback({{"failed", nth}});
            s.run(6);
            s.press(Scene::Act::Bottle, 2);
            s.run(6);
            s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
            s.run(.1);
        };
        sends(1);
        waits(s, .4);
        s.run(8);
        check(s.invented.sent.size() == 1 && of(s).text.isEmpty() && of(s).phase == Afloat::Away, "the first one isn't sent");
        s.invented.answers = -1;
        sends(2);
        s.run(2);
        const QString all = "A song couldn't be played.\n";
        check(of(s).going == all && of(s).phase == Afloat::Writes && s.kept() == all, "it is called sent before it is");
        s.invented.unsent = "Not sent. A reason.";
        s.invented.arrives(all);
        s.run(.5);
        check(of(s).text == all && s.kept() == all && of(s).trouble == s.invented.unsent, "what was refused is gone, or nobody says so");
    }
    { // it arrived, and the window was closed, or the player ended before it could say so
        for (const int then : {0, 1, 2}) {
            Paper s("a wish");
            const auto went = [] { return QJsonObject{{"text", "a wish"}, {"at", QDateTime::currentMSecsSinceEpoch()}}; };
            const QJsonObject early = went();
            if (then == 1) { // the same words since
                s.other({});
                s.other("a wish");
                s.run(1);
            }
            if (then == 2) { // on its way when the player ended
                s.invented.answers = -1;
                opens(s);
                s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
                s.run(.3);
                s.invented.leave();
                s.run(.3);
                s.invented.feedback["went"] = went(); // it arrived after it was sent
                again(s);
                check(of(s).text.isEmpty() && of(s).trouble.isEmpty() && of(s).going.isEmpty(), "it has arrived, and is offered again");
            } else
                s.invented.tellFeedback({{"went", early}});
            s.run(.3);
            check(then == 1 ? of(s).text == "a wish" && s.kept() == "a wish" : of(s).text.isEmpty() && s.kept().isEmpty(), then == 1 ? "the same words typed again are gone" : "what has arrived is there again");
        }
    }
    { // while no player is there the paper doesn't say that it sends
        Paper s;
        s.invented.answers = -1;
        opens(s);
        types(s, "a wish");
        const auto stands = [&](int64_t id) { const auto t = s.scene.things().find(id); return t != s.scene.things().end() && t->second.wanted; };
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.5);
        check(stands(bottleId + 19), "it doesn't say that it sends");
        s.invented.leave();
        s.run(1);
        check(!stands(bottleId + 19) && !s.spot(Scene::Act::Bottle, 10) && s.spot(Scene::Act::Bottle, 11), "it says that it sends, and nobody is there");
    }
    for (const int then : {0, 1, 2}) { // one has arrived while an answer was open, the next one hasn't: only that is said
        Paper s;
        opens(s);
        types(s, "one");
        s.invented.answers = -1;
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        s.key(Qt::Key_Escape);
        s.run(8);
        s.invented.tellFeedback({{"lies", true}, {"answers", "a wish"}});
        s.run(.1);
        opens(s);
        s.invented.arrives("one");
        s.run(.2);
        s.press(Scene::Act::Bottle, 13);
        types(s, "two");
        if (then == 2) // from another window
            s.invented.tellFeedback({{"try", s.invented.goes("two")}});
        else
            s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        if (then == 1) { // put away before that is known
            s.key(Qt::Key_Escape);
            s.run(8);
            check(s.scene.said() != "On its way", "a message is called sent and nobody knows");
            opens(s);
        }
        s.invented.unsent = "Not sent. A reason.";
        s.invented.arrives("two");
        s.run(.2);
        const QString was = s.scene.said();
        s.key(Qt::Key_Escape);
        s.run(8);
        check(s.scene.said() == was && s.scene.said() != "On its way", "a message that failed is called sent");
        opens(s);
        check(of(s).text == "two" && of(s).trouble == s.invented.unsent, "why it wasn't sent isn't said again");
    }
    { // what has arrived isn't there again below or above what went wrong
        Paper s;
        s.invented.answers = -1;
        opens(s);
        types(s, "only once");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        s.key(Qt::Key_Escape);
        s.run(8);
        s.invented.tellFeedback({{"failed", 1}});
        s.run(6);
        s.press(Scene::Act::Bottle, 2);
        s.run(6);
        check(of(s).text == "only once" && !s.spot(Scene::Act::Bottle, 10), "what is on its way can be sent once more");
        s.invented.arrives("only once");
        s.run(8);
        check(of(s).text.isEmpty() && s.kept().isEmpty(), "what has arrived is a draft again");
        // And the other way round: what was kept goes along, and the paper is put away before it has arrived.
        opens(s);
        types(s, "kept");
        s.key(Qt::Key_Escape);
        s.run(8);
        s.invented.tellFeedback({{"failed", 2}});
        s.run(6);
        s.press(Scene::Act::Bottle, 2);
        s.run(6);
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        const QString all = of(s).going;
        check(s.kept() == all, "what is on its way isn't what is kept: " + s.kept().toStdString()); // else its beginning is there again if this window goes
        s.key(Qt::Key_Escape);
        s.run(8);
        s.invented.arrives(all);
        s.run(1);
        check(all.startsWith("kept\n\nA song") && of(s).text.isEmpty() && s.kept().isEmpty(), "what has arrived is there again: " + of(s).text.toStdString());
    }
    { // another window writes on, and that is what stands here too
        Paper s;
        opens(s);
        types(s, "from one");
        s.run(1);
        s.other("from one and two");
        s.run(.6);
        check(of(s).text == "from one and two", "it isn't seen here");
        s.key(Qt::Key_Escape);
        s.run(8);
        check(s.kept() == "from one and two", "a paper that is put away takes back what another window wrote");
        s.invented.tellFeedback({{"failed", 1}});
        s.run(6);
        s.press(Scene::Act::Bottle, 2);
        s.run(6);
        s.other("a third");
        s.run(.6);
        check(of(s).text.startsWith("a third\n\nA song") && s.kept() == "a third", "below what happened it isn't seen: " + of(s).text.toStdString());
        s.other("a fourth"); // and at once something is typed here
        types(s, "!");
        check(s.kept().startsWith("a fourth\n\nA song") && s.kept().endsWith("!"), "what another window wrote is written over: " + s.kept().toStdString());
    }
    { // refused here, twice for the same reason; and a text that leaves no room for what happened
        const QString all(9990, 'a');
        Paper s(all);
        s.invented.answers = -1;
        s.invented.tellFeedback({{"failed", 1}});
        s.run(6);
        s.press(Scene::Act::Bottle, 2);
        s.run(6);
        check(of(s).text == all, "more is written than there is room for");
        for (int i = 0; i < 2; ++i) {
            s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
            s.run(.2);
            check(of(s).going == all, "it isn't sent");
            s.invented.unsent = "Not sent. A reason.";
            s.invented.arrives(all);
            s.run(.2);
            check(of(s).going.isEmpty() && of(s).trouble == s.invented.unsent && s.spot(Scene::Act::Bottle, 10), "it hangs");
        }
    }
    { // one that arrived earlier says nothing of this one, whose player has gone and couldn't keep it
        Paper s;
        s.invented.tellFeedback({{"arrived", true}, {"try", QJsonObject{{"id", "earlier"}, {"text", "two"}, {"over", true}}}});
        s.invented.answers = -1;
        opens(s);
        types(s, "two");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(1);
        s.invented.leave();
        s.run(.3);
        s.invented.tellFeedback({{"try", QJsonObject()}});
        s.player.open(s.invented.socket());
        s.run(.5);
        check(of(s).text == "two" && of(s).trouble.startsWith("Nobody can say"), "it is called sent and nobody knows");
    }
    { // the same with the paper put away: the words are there again, and the player is given them
        Paper s;
        s.invented.answers = -1;
        opens(s);
        types(s, "two");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.key(Qt::Key_Escape);
        s.run(8);
        s.invented.leave();
        s.run(.3);
        s.invented.tellFeedback({{"try", QJsonObject()}});
        s.player.open(s.invented.socket());
        s.run(1);
        check(of(s).text == "two" && s.kept() == "two", "words that are called kept are gone");
        opens(s);
        check(of(s).text == "two" && of(s).going.isEmpty(), "the paper is empty, or hangs");
    }
    { // begun in a window that has gone, after others that arrived: it fails, and is neither called sent nor deleted
        for (const int open : {0, 1, 2}) {
            Paper s("a wish");
            s.invented.answers = -1;
            s.invented.unsent = "Not sent. A reason.";
            s.invented.feedback["arrived"] = true;
            s.invented.feedback["try"] = s.invented.goes("a wish");
            s.invented.leave();
            s.run(.3);
            s.player.open(s.invented.socket());
            s.run(.5);
            check(of(s).going == "a wish", "it doesn't know that something is on its way");
            if (open)
                opens(s);
            if (open == 2) { // on its way back into the bottle
                s.key(Qt::Key_Escape);
                s.run(.2);
                check(of(s).phase == Afloat::Rolls, "it doesn't roll");
            }
            s.invented.arrives("a wish");
            s.run(.3);
            check(of(s).text == "a wish" && of(s).going.isEmpty() && s.scene.said() != "On its way", "what has failed is gone, or called sent");
            check(open != 1 || (of(s).trouble == s.invented.unsent && of(s).phase == Afloat::Writes), "the paper doesn't say that it failed");
            for (int i = 0; open == 2 && i < 120 && of(s).phase != Afloat::Away; ++i) {
                check(s.scene.said() != s.invented.unsent, "it is said while nobody can read it");
                s.run(.1);
            }
            check(open == 1 || s.scene.said() == s.invented.unsent, "nobody says that it failed");
            s.run(8);
            check(of(s).text == "a wish" && s.scene.said() != "On its way", "it is gone in the end, or called sent");
        }
    }
    { // it arrives while the paper rolls up: that is said too
        Paper s;
        s.invented.answers = -1;
        opens(s);
        types(s, "a wish");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.key(Qt::Key_Escape);
        s.run(.2);
        s.invented.arrives("a wish");
        bool told = false;
        for (int i = 0; i < 40 && !told; ++i) {
            s.run(.25);
            told = s.scene.said() == "On its way";
        }
        check(told && of(s).text.isEmpty(), "nobody says that it has arrived");
    }
    { // how the last one ended says nothing of the next, which the player hasn't heard of yet
        Paper s;
        opens(s);
        s.invented.unsent = "Not sent. A reason.";
        types(s, "a wish");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        waits(s, .4);
        check(of(s).going.isEmpty(), "it hangs");
        s.invented.answers = -1;
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.invented.tellFeedback({{"failed", 1}}); // said before it reads what it is asked
        bool all = true;
        for (int i = 0; i < 20; ++i) {
            s.run(.03);
            all = all && of(s).going == "a wish" && of(s).trouble.isEmpty();
        }
        check(all, "an old end is taken for a new one");
    }
    { // the player was ended, and in the next one another window has sent something
        for (const bool away : {false, true}) {
            Paper s;
            s.invented.answers = -1;
            opens(s);
            types(s, "mine");
            s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
            s.run(.3);
            if (away) {
                s.key(Qt::Key_Escape);
                s.run(8);
            }
            s.invented.leave();
            s.run(.3);
            s.invented.tellFeedback({{"arrived", true}, {"try", QJsonObject{{"id", "another"}, {"text", "theirs"}, {"over", true}}}});
            s.player.open(s.invented.socket());
            s.run(1);
            check(of(s).text == "mine" && of(s).going.isEmpty(), "the words are gone with their player");
            check(away ? s.scene.said().startsWith("Nobody can say") : of(s).trouble.startsWith("Nobody can say"), "another one's arrival is taken for this one's");
        }
    }
    { // two windows, one try each at the same time: only what has arrived goes
        Paper s;
        s.invented.answers = -1;
        opens(s);
        types(s, "mine");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        s.invented.tellFeedback({{"try", s.invented.goes("theirs")}});
        s.run(.1);
        s.invented.arrives("theirs");
        s.run(.3);
        check(of(s).text == "mine" && of(s).phase == Afloat::Writes && of(s).going.isEmpty(), "another one's arrival takes this text");
    }
    { // an answer that is read isn't taken away by it
        Paper s;
        s.invented.answers = -1;
        opens(s);
        types(s, "a wish");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.key(Qt::Key_Escape);
        s.run(8);
        s.invented.tellFeedback({{"lies", true}, {"answers", "an older one"}});
        s.run(.1);
        opens(s);
        s.invented.arrives("a wish");
        s.run(.5);
        check(of(s).kind == Afloat::Back && of(s).phase == Afloat::Writes && of(s).text.isEmpty(), "the answer goes, or the sent words stay");
        s.key(Qt::Key_Escape);
        s.run(8);
        check(s.scene.said() == "On its way", "it isn't said once the answer was read");
    }
    { // somebody who writes without a pause
        Paper s;
        opens(s);
        for (int i = 0; i < 30; ++i)
            types(s, "a");
        check(s.kept().size() == 30, "nothing is kept while one writes on");
    }
    { // a draft from before, and a song that can't be played
        Paper s("from before");
        opens(s);
        check(of(s).text == "from before", "what was written before isn't there");
        s.key(Qt::Key_Escape);
        s.run(8);
        s.invented.tellFeedback({{"failed", 1}, {"name", "“A” by B"}});
        s.invented.tellNow("Skipped: A");
        s.run(1);
        check(!s.spot(Scene::Act::Bottle, 2), "the reason can't be read");
        s.run(5);
        s.press(Scene::Act::Bottle, 2);
        s.run(5);
        check(of(s).text == "from before\n\nA song couldn't be played.\n", "it doesn't begin with what happened: " + of(s).text.toStdString());
        s.key(Qt::Key_Escape);
        s.run(8);
        check(of(s).text == "from before" && s.kept() == "from before", "a sentence nobody wrote is kept");
        s.other({});
        s.invented.tellFeedback({{"failed", 2}});
        s.run(1);
        s.press(Scene::Act::Bottle, 2);
        s.run(5);
        s.press(Scene::Act::Bottle, 14);
        check(of(s).text == "“A” by B couldn't be played.\n", "its name isn't in what is sent: " + of(s).text.toStdString());
        s.key(Qt::Key_Escape);
        s.run(8);
        s.invented.tellFeedback({{"failed", 3}, {"name", ""}});
        s.run(1);
        s.press(Scene::Act::Bottle, 2);
        s.run(5);
        check(!s.spot(Scene::Act::Bottle, 14), "a name is offered that must stay here");
    }
    { // songs that failed before the window was there are no news
        Paper s;
        s.invented.feedback["failed"] = 7;
        s.invented.leave();
        s.run(.3);
        s.player.open(s.invented.socket());
        s.run(6);
        check(!s.spot(Scene::Act::Bottle, 2), "an old failure is news");
    }
    { // as much as fits
        Paper s;
        opens(s);
        s.scene.write(QString(9999, 'a'));
        s.scene.write("😀");
        check(of(s).text.size() == 9999 && of(s).trouble.startsWith("There is room"), "half a letter is taken, or nobody says that something is left out");
        s.scene.write("b");
        check(of(s).text.size() == 10000 && of(s).trouble.isEmpty(), "what fits isn't taken");
        s.scene.write("c");
        check(of(s).text.size() == 10000, "more than fits is taken");
        s.run(.3);
    }
    // What goes along can be read whole in every window, and a long text costs no picture.
    for (const auto &[w, h] : {std::pair{480, 700}, {480, 360}, {480, 300}, {760, 360}, {1366, 768}}) {
        Paper s({}, w, h);
        opens(s);
        s.run(1);
        double shown = 0, needed = 0;
        for (const int64_t id : {bottleId + 14, bottleId - 20, bottleId - 21})
            if (const auto it = s.scene.things().find(id); it != s.scene.things().end() && it->second.V > .3f) {
                const float scale = it->second.h / Inks::height;
                needed = wide("Goes along: Afloat " + s.player.feedback().version + ", Linux. Nothing else.", {Face::Small, it->second.letters / 1.4f / scale});
                shown += it->second.w / scale + wide(" ", {Face::Small, it->second.letters / 1.4f / scale});
            }
        check(needed > 0 && shown >= needed, "what goes along can't be read whole at " + std::to_string(w) + ": " + std::to_string(shown) + " of " + std::to_string(needed));
        // A long reason and what is written don't lie over each other either.
        s.invented.unsent = "Not sent. The inbox takes no more messages today. Try again tomorrow.";
        s.scene.write("a wish");
        s.scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        s.run(.1);
        waits(s, .4);
        s.run(1);
        const auto &all = s.scene.things();
        check(all.count(bottleId + 20) && all.count(bottleId + 14) && of(s).trouble == s.invented.unsent, "the reason isn't there");
        if (h <= 360) { // what is written about a song can be read there too
            Paper low({}, w, h);
            low.invented.tellFeedback({{"failed", 1}, {"name", "“A” by B"}});
            low.run(6);
            low.press(Scene::Act::Bottle, 2);
            low.run(6);
            const auto it = low.scene.things().find(bottleId + 20);
            check(it != low.scene.things().end() && it->second.V > .5f && it->second.S * it->second.aspect > 60, "in a low window the sentence can't be read");
        }
        if (all.count(bottleId + 20) && all.count(bottleId + 14))
            check(all.at(bottleId + 14).Y - all.at(bottleId + 20).Y >= (all.at(bottleId + 14).letters + all.at(bottleId + 20).letters) * .4f, "the reason lies over what is written at " + std::to_string(w) + "x" + std::to_string(h));
        for (int i = 0; i < 1400; ++i)
            s.scene.write("a wish ");
        s.run(.2);
        const auto from = std::chrono::steady_clock::now();
        for (int i = 0; i < 20; ++i)
            s.scene.write("x"), s.scene.advance(1 / 60.);
        const double each = std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - from).count() / 20;
        std::printf("a letter in a text of %d: %.1f ms\n", int(of(s).text.size()), each);
    }
    // Off the paper what is typed looks for a song again, and nothing of the paper gets there.
    for (int way = 0; way < 5; ++way) {
        Paper s;
        opens(s);
        types(s, "secret");
        s.scene.input({}, "か");
        if (way == 0)
            s.key(Qt::Key_Escape), s.run(8);
        else if (way == 1)
            s.key(Qt::Key_Tab, "\t"), s.key(Qt::Key_Escape), s.run(8), s.key(Qt::Key_Tab), s.run(.5);
        else if (way == 2)
            s.scene.point(5, 5), s.run(.3), s.press(Scene::Act::Go, int(Place::Mine));
        else if (way == 3)
            s.scene.shortcut(Qt::Key_F, Qt::ControlModifier);
        else
            s.scene.shortcut(Qt::Key_L, Qt::AltModifier);
        check(s.scene.cut(), "an input method isn't told to let go, way " + std::to_string(way));
        s.scene.letGo();
        s.scene.input("か", {}); // some say it once more then
        s.run(.1);
        s.scene.write("mid");
        s.run(1);
        check(s.scene.place() == Place::Search || way == 1 || way == 3, "nothing is looked for, way " + std::to_string(way));
        for (const QString &q : s.asked("find") + s.asked("search"))
            check(!q.contains("secret") && !q.contains("か"), "what stood on the paper is looked for: " + q.toStdString());
        check(s.asked("find").size() + s.asked("search").size() > 0 && s.kept() == "secretか", "way " + std::to_string(way) + ": the search gets nothing, or the words are lost: " + s.kept().toStdString());
    }
}

// Anything in any order.
void anything()
{
    Stage s(701, 900, 600);
    srand(7);
    const int all[] = {Qt::Key_Escape, Qt::Key_Left, Qt::Key_Right, Qt::Key_Up, Qt::Key_Down, Qt::Key_PageUp, Qt::Key_PageDown, Qt::Key_Home, Qt::Key_End, Qt::Key_Tab, Qt::Key_Backtab, Qt::Key_Return, Qt::Key_Backspace};
    for (int i = 0; i < 1500; ++i) {
        switch (rand() % 9) {
        case 0: case 1: s.scene.key(all[rand() % 13], {}); break;
        case 2: s.scene.write(QString(QChar('a' + rand() % 26))); break;
        case 3: s.scene.point(float(rand() % 900), float(rand() % 600)); break;
        case 4: s.scene.press(); break;
        case 5: s.scene.release(); break;
        case 6: s.scene.wheel(rand() % 9 - 4); break;
        case 7: rand() % 2 ? s.scene.leave() : s.scene.input(rand() % 3 ? "" : "ん", rand() % 2 ? "ん" : ""); break;
        case 8: if (rand() % 8 == 0) s.scene.resize(480 + rand() % 900, 300 + rand() % 900); break;
        }
        s.run(1 / 30. * (rand() % 3));
        std::set<int64_t> seen;
        for (const Scene::Spot &q : s.scene.spots())
            if (!seen.insert(q.id).second)
                return check(false, "two things go by one number");
    }
}

// A long list flies by: its names don't lie in heaps, and come up again where it stops.
void flies()
{
    for (const bool bends : {true, false}) {
        Stage s(900);
        s.scene.bends = bends;
        s.run(3);
        s.scene.key(Qt::Key_Tab, {});
        s.run(.5);
        s.scene.key(Qt::Key_Return, {});
        s.run(3);
        const auto names = [&](int part) {
            return std::count_if(s.scene.things().begin(), s.scene.things().end(), [&](const auto &t) { return isRow(t.first) && t.first % 8 == part && t.second.V * (1 - .9f * t.second.D) > .12f; });
        };
        const auto before = names(1);
        check(before > 4, "no names to begin with");
        for (int i = 0; i < 5; ++i) {
            s.scene.wheel(3);
            s.run(.05);
        }
        long most = 0, hearts = 0;
        for (int i = 0; i < 20; ++i) {
            s.run(.05);
            most = std::max(most, long(names(1)));
            hearts = std::max(hearts, long(names(2)));
        }
        check(most <= before + 6, std::to_string(most) + " names in a list that flies by, " + std::to_string(before) + " in one that lies still");
        check(hearts <= 3, std::to_string(hearts) + " hearts");
        s.run(3);
        check(names(1) > 4, "no names where it stops");
    }
}

} // namespace

// The artist under the song that plays leads to their songs, and from there back to where one was.
void artists()
{
    using Act = Scene::Act;
    for (const auto [w, h] : {std::pair{1280, 760}, {480, 900}, {960, 420}}) {
        const std::string how = std::to_string(w) + ": ";
        Stage s(260, w, h);
        const int plays = s.invented.queue[s.invented.at];
        const QString who = s.invented.songs[plays].artist, page = Invented::pageOf(who);
        s.invented.slow = .2;
        s.run(1);
        check(s.spot(Act::Artist) && s.spot(Act::Artist)->name == "Songs by " + who, how + "the artist can't be pressed");
        const auto opens = [&](const std::string &from) {
            s.press(Act::Artist);
            s.run(.1);
            check(s.scene.place() == Place::Inside && s.last("open", page), how + "nothing opens from " + from);
            QThread::msleep(220);
            s.run(1);
            check(s.scene.inHand() && s.scene.inHand()->name.contains(who), how + "their songs aren't there from " + from);
            const Scene::Spot *all = s.spot(Act::PlayAll);
            check(all && all->name == "Play " + who, how + "it isn't called by their name from " + from);
        };
        opens("the song");
        s.press(Act::Artist); // one is there already
        s.run(.2);
        check(s.scene.place() == Place::Inside && s.asked("open").size() == 1, how + "it opens over itself");
        s.press(Act::Keep);
        s.run(.2);
        check(s.last("keep", page), how + "it can't be kept");
        s.key(Qt::Key_Down);
        s.key(Qt::Key_Return);
        check(s.last("play", "\"n\":1") && s.last("play", "\"text\":\"" + who + "\""), how + "it doesn't play");
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.place() == Place::Home, how + "the way back doesn't lead to the song");
    }
    for (const int from : {0, 1, 2, 3}) { // the likes, a list, what was found, what waits
        Stage s(260);
        const QString page = Invented::pageOf(s.invented.songs[s.invented.queue[s.invented.at]].artist);
        const std::string how = "from " + std::to_string(from) + ": ";
        if (from == 3)
            s.press(Act::Go, int(Place::Next));
        else
            s.key(Qt::Key_Tab);
        s.run(.5);
        if (from == 1)
            for (int i = 0; i < 3; ++i)
                s.key(Qt::Key_Down);
        if (from < 2)
            s.key(Qt::Key_Return);
        if (from == 2) {
            s.scene.write("midnight");
            s.run(1);
            QThread::msleep(320);
        }
        s.run(1);
        const Place was = s.scene.place();
        const QString hand = s.scene.inHand() ? s.scene.inHand()->name : QString();
        s.press(Act::Artist);
        s.run(1);
        check((was == Place::Inside) == (from == 1) && s.scene.place() == Place::Inside && s.last("open", page), how + "it doesn't open");
        s.press(Act::Out);
        s.run(1);
        check(s.scene.place() == was && s.scene.inHand() && s.scene.inHand()->name == hand, how + "the way back leads elsewhere: " + std::to_string(int(s.scene.place())) + ", " + (s.scene.inHand() ? s.scene.inHand()->name.toStdString() : "nothing"));
    }
    { // the row one left, in a list of one's own and in one that was found, wherever one is on the artist's page
        Stage s(260);
        const auto hand = [&] { return s.scene.inHand() ? s.scene.inHand()->name.toStdString() : std::string("nothing"); };
        const auto keys = [&](int key, int times) {
            for (int i = 0; i < times; ++i)
                s.key(key);
            s.run(1);
        };
        s.run(1);
        const auto there = [&](const std::string &from) {
            const std::string row = hand();
            for (const int down : {0, 2}) {
                s.press(Act::Artist);
                s.run(1);
                keys(Qt::Key_Down, down);
                keys(Qt::Key_Escape, 1);
                check(s.scene.place() == Place::Inside && hand() == row, from + ": back at " + hand() + " and not at " + row);
            }
        };
        keys(Qt::Key_Tab, 1);
        keys(Qt::Key_Down, 3);
        keys(Qt::Key_Return, 1);
        keys(Qt::Key_Down, 5);
        const std::string own = hand();
        there("a list");
        s.scene.write("midnight trains");
        s.run(1);
        QThread::msleep(320);
        keys(Qt::Key_Down, 0);
        const auto &rows = s.scene.inHand();
        check(rows && rows->name.startsWith("Midnight trains"), "the playlist isn't found: " + hand());
        keys(Qt::Key_Return, 1);
        keys(Qt::Key_Down, 2);
        there("a found list");
        keys(Qt::Key_Escape, 1);
        check(s.scene.place() == Place::Search && hand().starts_with("Midnight trains"), "not back at what was found: " + hand());
        keys(Qt::Key_Escape, 1);
        check(s.scene.place() == Place::Inside && hand() == own, "not back in the list one looked from: " + std::to_string(int(s.scene.place())) + " " + hand());
        keys(Qt::Key_Escape, 1);
        check(s.scene.place() == Place::Mine, "not back at one's music");
    }
    { // a list of one's own whose songs come while one is there
        Stage s(260);
        const QList<int> songs = std::exchange(s.invented.lists[0].songs, {});
        s.invented.tellLists();
        s.run(1);
        s.key(Qt::Key_Tab);
        s.run(.5);
        for (int i = 0; i < 20 && !(s.scene.inHand() && s.scene.inHand()->name.startsWith("Driving home")); ++i) {
            s.key(Qt::Key_Down);
            s.run(.3);
        }
        s.key(Qt::Key_Return);
        s.run(.5);
        check(s.scene.place() == Place::Inside && !s.scene.inHand(), "the empty list doesn't open");
        s.invented.lists[0].songs = songs;
        s.invented.tellLists();
        s.run(.5);
        for (int i = 0; i < 5; ++i)
            s.key(Qt::Key_Down);
        s.run(1);
        const QString row = s.scene.inHand() ? s.scene.inHand()->name : QString();
        s.scene.write("x");
        s.run(.5);
        s.key(Qt::Key_Escape);
        s.run(1);
        check(!row.isEmpty() && s.scene.place() == Place::Inside && s.scene.inHand() && s.scene.inHand()->name == row, "its row is lost: " + (s.scene.inHand() ? s.scene.inHand()->name.toStdString() : "nothing") + " for " + row.toStdString());
    }
    { // each step back is the one before, also over a search and the keys' own list
        Stage s(260);
        s.run(1);
        const auto name = [&] { return s.spot(Act::PlayAll) ? s.spot(Act::PlayAll)->name.toStdString() : std::string("nothing"); };
        s.press(Act::Artist);
        s.run(1);
        const std::string first = name();
        s.scene.write("midnight");
        s.run(1);
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.place() == Place::Inside && name() == first, "a search leads elsewhere: " + name());
        s.scene.write("?");
        s.run(.5);
        if (s.scene.place() == Place::Search)
            s.key(Qt::Key_Escape);
        s.scene.act({0, Act::Go, int(Place::Keys)});
        s.run(.5);
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.place() == Place::Inside && name() == first, "the keys lead elsewhere: " + name());
        for (int i = 0; i < 2; ++i) {
            const QString was = s.invented.songs[s.invented.queue[s.invented.at]].artist;
            while (s.invented.songs[s.invented.queue[s.invented.at]].artist == was)
                s.invented.to(s.invented.at + 1);
            s.run(2);
            s.press(Act::Artist);
            s.run(1);
            check(name() != first, "the next artist doesn't open");
        }
        s.key(Qt::Key_Escape);
        s.run(1);
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.place() == Place::Inside && name() == first, "two artists back is " + name());
        check(s.spot(Act::Out) && s.spot(Act::Out)->name == "Back to the song", "it says another way");
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.place() == Place::Home, "and then the song: " + std::to_string(int(s.scene.place())));
    }
    for (unsigned seed = 1; seed <= 6; ++seed) { // wherever one wanders: back from an artist is where one was, and esc comes to an end at the song
        Stage s(260);
        s.run(.5);
        std::minstd_rand any(seed * 7919);
        std::string way = std::to_string(seed) + ":";
        for (int i = 0; i < 14; ++i) {
            const int what = int(any() % 9);
            way += " " + std::to_string(what);
            if (what == 0)
                s.key(Qt::Key_Tab);
            else if (what <= 2 && s.scene.place() != Place::Settings && s.scene.place() != Place::Sound && s.scene.place() != Place::Who)
                s.key(Qt::Key_Return);
            else if (what == 3)
                s.scene.write("midnight");
            else if (what == 4)
                s.scene.act({0, Act::Go, int(Place::Keys)});
            else if (what == 5)
                s.key(Qt::Key_Escape);
            else if (what == 6)
                s.invented.to(s.invented.at + 1);
            else if (what == 7)
                s.scene.act({0, Act::Artist});
            else
                for (int k = 0; k < 3; ++k)
                    s.key(Qt::Key_Down);
            s.run(.4);
            for (int k = 0; k < 100 && s.scene.place() == Place::Search && !s.player.found().done; ++k) { // it answers in its own time
                QThread::msleep(20);
                s.run(.1);
            }
            const Place was = s.scene.place();
            const auto hand = [&] { return s.scene.inHand() && was != Place::Next && was != Place::Words ? s.scene.inHand()->name : QString(); };
            const auto called = [&] { return s.spot(Act::PlayAll) ? s.spot(Act::PlayAll)->name : QString(); };
            const QString row = hand(), name = called();
            const auto asked = s.asked("open").size();
            s.scene.act({0, Act::Artist});
            s.run(.4);
            if (s.asked("open").size() == asked) // one is there already
                continue;
            s.key(Qt::Key_Escape);
            s.run(.5);
            if (s.scene.place() != was || hand() != row || called() != name) {
                check(false, "back from an artist is elsewhere, after " + way + ": " + std::to_string(int(s.scene.place())) + " for " + std::to_string(int(was)) + ", " + hand().toStdString() + " for " + row.toStdString() + ", " + called().toStdString() + " for " + name.toStdString());
                break;
            }
        }
        int steps = 0;
        for (; s.scene.place() != Place::Home && steps < 60; ++steps) {
            s.key(Qt::Key_Escape);
            s.run(.1);
        }
        check(s.scene.place() == Place::Home, "esc never comes to the song, after " + way);
    }
    { // looked for by name
        Stage s(260);
        s.scene.write("nine lamps");
        s.run(1);
        QThread::msleep(320);
        s.run(1);
        for (int i = 0; i < 3; ++i)
            s.key(Qt::Key_Down);
        s.run(1);
        check(s.scene.inHand() && s.scene.inHand()->name == "Nine Lamps, Artist  ·  SoundCloud", "the artist isn't among what was found: " + (s.scene.inHand() ? s.scene.inHand()->name.toStdString() : "nothing"));
        s.key(Qt::Key_Return);
        s.run(1);
        check(s.last("open", "soundcloud:@nine-lamps") && s.spot(Act::PlayAll) && s.spot(Act::PlayAll)->name == "Play Nine Lamps", "it doesn't open from there");
        s.key(Qt::Key_Escape);
        s.run(1);
        check(s.scene.place() == Place::Search && s.scene.inHand() && s.scene.inHand()->name == "Nine Lamps, Artist  ·  SoundCloud", "the way back doesn't lead to what was found");
    }
    for (const auto [w, h] : {std::pair{1280, 760}, {480, 900}, {960, 420}, {1366, 768}, {1920, 1080}, {2560, 1440}}) { // why there is nothing stands below the name
        Stage s(260, w, h);
        s.invented.why = "SoundCloud can't be reached.";
        s.run(1);
        s.press(Act::Artist);
        s.run(1.5);
        const auto &all = s.scene.things();
        const auto name = all.find(headId), note = all.find(noteId);
        check(name != all.end() && note != all.end() && note->second.Y - note->second.letters / 2 > name->second.Y + name->second.letters * .3f && note->second.Y + note->second.letters / 2 < h, "the note lies on the name or outside at " + std::to_string(w) + "x" + std::to_string(h));
    }
    // One that has no page, and one that can't be read.
    Stage s(260);
    s.invented.why = "SoundCloud can't be reached.";
    s.run(1);
    s.press(Act::Artist);
    s.run(1);
    check(s.scene.place() == Place::Inside && !s.scene.inHand() && !s.spot(Act::Keep) && !s.spot(Act::PlayAll), "what can't be read is kept or played");
    s.key(Qt::Key_Escape);
    s.run(1);
    s.invented.apart = {s.invented.queue[s.invented.at]};
    s.invented.rename(s.invented.queue[s.invented.at], "Somebody's own");
    s.run(1);
    const auto asked = s.asked("open").size();
    check(!s.spot(Act::Artist), "a song that only this computer knows leads to a page");
    s.scene.act({0, Act::Artist});
    s.run(.3);
    check(s.scene.place() == Place::Home && s.asked("open").size() == asked, "it is asked for all the same");
}

// A song's title is whole while smaller letters would make it so, and no line of it is empty.
void titles()
{
    const QString all[] = {"Marble Orchard (feat. Hanna Sommerfeld)", "Rainfall (feat. Elisabeth Fenner)", "GENTLE FOX 41 KLM - Slower (NN.sofa Redo)", "Midnight trains over the northern harbour lights", "Unanswered Telegram (2012 Mix/Master) (feat. Klara Nilsen)", QString::fromUtf8("Überlandleitungsträumereien im Spätsommer"), "Slow Harbour",
                           "Nocturne No. 2 in E-flat major, Op. 9 No. 2", QString(30, 'W'), QString::fromUtf8("春の海 — 夕暮れの港にて(二〇一二年六月三日 録音)"), QString::fromUtf8("🌊🌙 late swim 🌙🌊 (one more time before the summer is over) 🏖️")};
    for (const QString &title : all)
        for (const Place place : {Place::Home, Place::Mine, Place::Next}) {
            Stage s(20);
            s.invented.rename(s.invented.queue[s.invented.at], title);
            const bool home = place == Place::Home;
            if (!home)
                s.key(Qt::Key_Tab);
            if (place == Place::Next)
                s.key(Qt::Key_Tab);
            for (const auto [w, h] : {std::pair{480, 300}, {480, 700}, {610, 760}, {700, 1000}, {740, 760}, {900, 380}, {960, 540}, {1024, 640}, {1180, 760}, {1280, 720}, {1280, 760}, {1366, 768}, {1500, 900}, {1650, 540}, {1650, 1062}, {1700, 1000}, {1902, 1062}, {1920, 1080}, {2560, 1440}}) {
                s.scene.resize(w, h);
                s.run(.6);
                const Thing *lines[2] = {}, *sign = nullptr;
                for (const auto &[id, t] : s.scene.things())
                    if (t.wanted && id >= titleId && id < titleId + 2900 && id % 4 % 2 == 0)
                        lines[id % 4 / 2] = &t;
                    else if (t.wanted && (id == verseId || id == verseId + aside))
                        sign = &t;
                const std::string where = title.toStdString() + " at " + std::to_string(w) + "x" + std::to_string(h) + (home ? "" : place == Place::Mine ? ", in the strip" : ", beside a list");
                if (!lines[0] || !sign) {
                    check(false, "no title: " + where);
                    continue;
                }
                const Layout l = place == Place::Mine ? playlists(float(w), float(h), 1) : layoutOf(float(w), float(h), home);
                const float size = lines[0]->letters / 1.4f;
                // Whether a line shows all of this text: measured as it is drawn, so that one that just doesn't fit counts as cut.
                const auto shows = [&](const Thing *line, const QString &text) {
                    Face face{Face::Serif, size, 500, false, .035f};
                    qreal room = l.title.w - (line == lines[1] || !lines[1] ? 15 * l.s : 0);
                    const qreal larger = fitted(face, room), all = wide(text.trimmed(), face);
                    return all <= room && std::abs(line->w / larger - 10 - all) < .5;
                };
                const bool smallest = size < std::max(l.leastTitle, l.artistSize + 2 * l.s) + .01f;
                if (!lines[1]) {
                    check(smallest || shows(lines[0], title), "cut on its one line: " + where);
                    continue;
                }
                bool first = false, second = false;
                for (qsizetype i = 1; i < title.size(); ++i)
                    if (shows(lines[0], title.left(i))) {
                        first = true;
                        second = second || shows(lines[1], title.mid(i));
                    }
                check(first, "its first line is cut, or its second empty: " + where);
                check(!first || second || smallest, "its second line is cut: " + where);
            }
        }
}

// Likes and lists of several sources, as somebody has them after a while.
void fromAll(Stage &s, bool only = false)
{
    QJsonArray songs, likes;
    for (int i = 0; i < 60; ++i) {
        const QString key = (only || i % 7 < 3 ? "soundcloud:" : i % 7 < 5 ? "youtube:" : i % 7 < 6 ? "file:///music/" : "server:1/") + QString::number(i);
        songs << QJsonObject{{"key", key}, {"title", s.invented.songs[i].title}, {"artist", s.invented.songs[i].artist}, {"length", 200}, {"liked", true}};
        likes << key;
    }
    s.invented.say({{"songs", songs}});
    s.invented.say({{"likes", likes}});
    const auto some = [&](int from, int n) { QJsonArray a; for (int i = 0; i < n; ++i) a << likes[(from + i) % 60]; return a; };
    QJsonArray lists;
    for (const auto &[id, title, from, n] : {std::tuple{"downloads", "Downloads", 4, 14}, {"youtube:PL1", "Kitchen", 3, 22}, {"soundcloud:12", "Driving home", 0, 48}, {"from-file:1", "Songs for Mira", 7, 31}, {"soundcloud:13", "Slow light, and everything else that is good to hear after midnight in the kitchen", 20, 7}, {"server:1/2", "Sundays", 9, 1}, {"gone:4", "Unsorted", 11, 5}})
        lists << QJsonObject{{"id", id}, {"title", title}, {"keys", some(from, n)}, {"kept", false}};
    s.invented.say({{"lists", lists}});
    s.run(1);
}

// The count stands beside every list's name and before the covers, and a longer name can be read whole.
void beside()
{
    Stage s;
    s.scene.still = true;
    s.invented.lists = {{"Rain on the window", QList<int>(1200, 1)}, {"Everything for the long way", {4, 5}}, {"Sea", {6}}};
    s.invented.tellLists();
    s.key(Qt::Key_Tab);
    s.run(1);
    for (const auto [w, h] : {std::pair{1000, 700}, {1280, 720}, {1366, 768}, {1920, 1080}}) {
        s.scene.resize(w, h);
        s.run(1);
        int seen = 0;
        float rain = 0, cut = 0; // how long they are for their height
        for (const auto &q : s.scene.spots()) {
            if (q.act != Act::Row)
                continue;
            const auto name = s.scene.things().find(q.id), count = s.scene.things().find(q.id - Name + Below);
            if (name == s.scene.things().end() || count == s.scene.things().end())
                continue;
            const std::string which = q.name.toStdString() + " at " + std::to_string(w);
            const bool longer = q.name.startsWith("Everything");
            (longer ? cut : rain) = q.name.startsWith("Sea") ? rain : name->second.w / name->second.h;
            check(count->second.x >= name->second.x + name->second.w * .9f && count->second.x + count->second.w < w * .39f, "the count isn't beside " + which);
            ++seen;
        }
        check(cut > 1.3f * rain, "a longer name is cut at " + std::to_string(w) + ": " + std::to_string(cut / rain));
        check(seen >= 3, "only " + std::to_string(seen) + " names at " + std::to_string(w));
    }
    // Where lists are from is said as well: beside the name, or below it in fewer words, and the name is always there.
    fromAll(s, false);
    for (const auto [w, h] : {std::pair{480, 300}, {420, 900}, {800, 600}, {1000, 700}, {1366, 768}}) {
        s.scene.resize(w, h);
        s.key(Qt::Key_Home);
        s.run(1);
        for (int down = 0; down < 3; ++down, s.key(Qt::Key_Down), s.run(1)) {
            const float first = std::max(.39f * float(w), std::min(.58f * float(w), 310.f)); // where the covers begin
            int seen = 0;
            for (const auto &q : s.scene.spots()) {
                if (q.act != Act::Row)
                    continue;
                const auto name = s.scene.things().find(q.id), count = s.scene.things().find(q.id - Name + Below);
                if (name == s.scene.things().end() || count == s.scene.things().end())
                    continue;
                const std::string which = q.name.toStdString() + " at " + std::to_string(w) + "x" + std::to_string(h);
                const Thing &n = name->second, &c = count->second;
                const float letters = n.w / n.h;
                check(letters > (q.name.startsWith("Likes") ? .6f : .3f), "no name: " + which + ", " + std::to_string(letters));
                check(c.x + c.w < first && n.x + n.w < first, "over the covers: " + which + ", to " + std::to_string(c.x + c.w) + " of " + std::to_string(first));
                check(c.x >= n.x + n.w * .9f || c.y > n.y + 8, "the count lies on " + which);
                ++seen;
            }
            check(seen > 1, "no lists");
        }
    }
}

// Every list says where it is from, and the likes from where they are.
void whence()
{
    for (const auto [w, h, bends] : {std::tuple{1902, 1062, false}, {1366, 768, false}, {480, 900, false}, {390, 780, false}, {1902, 1062, true}, {390, 780, true}}) {
        const std::string at = " at " + std::to_string(w) + "x" + std::to_string(h) + (bends ? ", on the bend" : "");
        Stage s(60, w, h);
        s.scene.bends = bends;
        fromAll(s);
        s.scene.act({0, Scene::Act::Go, int(Place::Mine)});
        s.settle();
        const QStringList all{"Likes, 60 songs  ·  SoundCloud, YouTube, this computer and Home server", "Played, 13 songs", "Downloads, 14 songs  ·  this computer", "Kitchen, 22 songs  ·  YouTube", "Driving home, 48 songs  ·  SoundCloud", "Songs for Mira, 31 songs  ·  from a file",
            "Slow light, and everything else that is good to hear after midnight in the kitchen, 7 songs  ·  SoundCloud", "Sundays, 1 song  ·  Home server", "Unsorted, 5 songs"};
        for (const QString &name : all) {
            check(s.scene.inHand() && s.scene.inHand()->name == name, "not " + name.toStdString() + ", but " + (s.scene.inHand() ? s.scene.inHand()->name.toStdString() : "nothing") + at);
            if (!bends) // beside its name, and whole
                for (const auto &[id, t] : s.scene.things())
                    if (t.wanted && id == s.scene.inHand()->id / 8 * 8 + Below)
                        check(t.x + t.w < float(w), "where it is from goes over the edge: " + name.toStdString() + at);
            if (bends && s.scene.inHand()) { // clear of every cover beside it
                const auto its = s.scene.things().find(s.scene.inHand()->id / 8 * 8 + Below);
                for (const auto &[id, t] : s.scene.things())
                    check(its == s.scene.things().end() || !t.wanted || t.kind != Want::Picture || t.show < .05f || std::abs(t.y - its->second.y) > t.h / 2 || t.x > its->second.x + its->second.w - 2 || t.x + t.w < its->second.x,
                        "where it is from lies over a cover: " + name.toStdString() + at);
            }
            s.key(Qt::Key_Down);
            s.run(.6);
        }
        s.scene.act({0, Scene::Act::Go, int(Place::Likes)}); // its heading says so too
        s.settle();
        for (const auto &[id, t] : s.scene.things())
            check(!t.wanted || t.letters == 0 || t.x + t.w < float(w) + 1, "something written goes over the edge among the likes" + at);
    }
    Stage s(60, 1366, 768);
    fromAll(s, true);
    s.scene.act({0, Scene::Act::Go, int(Place::Mine)});
    s.run(1);
    check(s.scene.inHand() && s.scene.inHand()->name == "Likes, 60 songs  ·  SoundCloud", "likes of one source: " + (s.scene.inHand() ? s.scene.inHand()->name.toStdString() : "nothing"));

    // What was found says it too, in fewer words where there is less room.
    for (const auto [w, h, bends] : {std::tuple{1902, 1062, false}, {480, 900, false}, {300, 780, false}, {1902, 1062, true}, {390, 780, true}}) {
        const std::string at = " at " + std::to_string(w) + "x" + std::to_string(h) + (bends ? ", on the bend" : "");
        Stage f(60, w, h);
        f.scene.bends = bends;
        f.scene.write("harbour");
        f.run(1);
        QThread::msleep(320);
        f.run(1);
        const auto list = [](const char *id, const char *title, const char *by, int n) { return QJsonObject{{"key", QString("list:") + id}, {"id", id}, {"title", title}, {"by", by}, {"count", n}, {"artist", !*by}}; };
        f.invented.say({{"found", QJsonObject{{"for", "harbour"}, {"keys", QJsonArray{"list:youtube:PL7", "list:soundcloud:70", "list:soundcloud:oda"}}, {"done", true},
            {"lists", QJsonArray{list("youtube:PL7", "Harbour evenings", "Oda Vester and all who sang with her that summer", 24), list("soundcloud:70", "Harbour", "Ana", 1), list("soundcloud:oda", "Harbour Lights", "", 0)}}}}});
        f.run(1);
        f.key(Qt::Key_Home);
        for (const char *said : {"Harbour evenings, Playlist by Oda Vester and all who sang with her that summer  ·  24 songs  ·  YouTube", "Harbour, Playlist by Ana  ·  1 song  ·  SoundCloud", "Harbour Lights, Artist  ·  SoundCloud"}) {
            const QString name = said;
            f.run(.8);
            if (w >= 390 && name.contains("Oda Vester") && f.scene.inHand()) { // at least the beginning of a long name, where a word more fits at all
                const auto its = f.scene.things().find(f.scene.inHand()->id / 8 * 8 + Below);
                check(its != f.scene.things().end() && its->second.w > wide("Playlist by Oda Vester  ·  YouTube", plain(its->second.letters / 1.4f)), "it isn't said whose it is" + at);
            }
            const auto hand = f.scene.inHand();
            check(hand && hand->name == name, "not " + name.toStdString() + ", but " + (hand ? hand->name.toStdString() : "nothing") + at);
            if (!hand)
                continue;
            const auto its = f.scene.things().find(hand->id / 8 * 8 + Below);
            check(its != f.scene.things().end() && its->second.x + its->second.w < float(w), "where it is from goes over the edge: " + name.toStdString() + at);
            f.key(Qt::Key_Down);
        }
    }
}

std::pair<float, float> within(const world::Box &b) { return {b.x + b.w * .4f, b.y + b.h / 2}; }

// A finger comes down where nothing was before: no picture lies between its coming and its press.
void taps()
{
    Stage s;
    s.scene.act({0, Act::Go, int(Place::Likes)});
    s.run(1.5);
    const auto tap = [&](const world::Box &b) {
        const auto [x, y] = within(b);
        s.scene.point(x, y);
        s.scene.press();
        s.scene.release();
    };
    const Scene::Spot a = *s.spot(Act::Row, 1), b = *s.spot(Act::Row, 3);
    tap(a.box);
    s.run(1);
    check(s.last("play", "\"n\":1"), "the first tap plays nothing");
    tap(b.box);
    s.run(.3);
    check(s.last("play", "\"n\":3"), "a tap on row 3 plays row " + std::to_string(s.invented.at));
    const auto had = s.asked("toggle").size();
    tap(s.spot(Act::Toggle)->box);
    s.run(.3);
    check(s.asked("toggle").size() == had + 1, "a tap on Pause doesn't pause");
}

// The line is held while its song ends: the next one isn't moved.
void ends()
{
    Stage s;
    s.run(1);
    const world::Box l = layoutOf(1280, 760, true).line;
    s.scene.point(l.x + l.w * .9f, l.y + l.h / 2);
    s.run(.1);
    s.scene.press();
    s.run(.2);
    s.invented.to(s.invented.at + 1);
    s.run(.6);
    s.scene.release();
    s.run(.2);
    check(s.asked("seek").isEmpty(), "the next song is sent to " + std::to_string(s.invented.position));
}

// One goes down among one's own songs, and the sources answer: the song in hand stays that one, wherever it lies now.
void answers()
{
    Stage s;
    s.invented.deaf = true;
    s.scene.write("so");
    s.run(.1);
    const auto found = [&](const QList<int> &all, bool done) {
        QJsonArray k;
        for (int i : all)
            k << Invented::key(i);
        s.invented.say({{"found", QJsonObject{{"for", "so"}, {"keys", k}, {"lists", QJsonArray{}}, {"done", done}, {"whole", false}, {"note", ""}, {"profile", ""}}}});
    };
    QList<int> own;
    for (int i = 0; i < 40; ++i)
        own << i;
    QList<int> then = own.first(12);
    for (int i = 0; i < 30; ++i)
        then << 100 + i;
    then += own.mid(12);
    found(own, false);
    s.run(.3);
    for (int i = 0; i < 20; ++i)
        s.key(Qt::Key_Down);
    s.run(.5);
    found(then, true);
    s.run(.5);
    s.key(Qt::Key_Return);
    s.run(.2);
    check(s.last("playnow", "\"invented:20\""), "song 20 was in hand, Enter plays " + s.asked("playnow").value(0).toStdString());
}

// The words are those of the song that plays, and none till they are there.
void turns()
{
    {
        Stage s;
        s.scene.act({0, Act::Go, int(Place::Words)});
        s.run(1);
        s.invented.late = 60;
        s.key(Qt::Key_Right);
        s.run(2);
        check(!s.spot(Act::Row, 0) && !s.spot(Act::Row, 1) && !s.spot(Act::Row, 2), "another song plays, and the words of the last one stand there");
        s.key(Qt::Key_Down);
        s.key(Qt::Key_Return);
        check(s.asked("seek").isEmpty(), "a line of the last song moves this one");
    }
    Stage s; // without times they begin at the top, wherever one was in the last ones
    s.invented.deaf = true;
    const auto words = [&](int song) {
        QJsonArray l;
        for (int i = 0; i < 40; ++i)
            l << QJsonObject{{"at", -1}, {"text", QString("song %1 line %2").arg(song).arg(i)}};
        s.invented.say({{"words", QJsonObject{{"key", Invented::key(s.invented.queue[s.invented.at])}, {"lines", l}, {"note", ""}, {"from", ""}}}});
    };
    s.scene.act({0, Act::Go, int(Place::Words)});
    s.run(.2);
    words(1);
    s.run(1);
    for (int i = 0; i < 30; ++i)
        s.key(Qt::Key_Down);
    s.run(.5);
    s.invented.to(s.invented.at + 1);
    s.run(.5);
    words(2);
    s.run(6);
    check(s.scene.inHand() && s.scene.inHand()->n == 0, "the next song's words begin at line " + std::to_string(s.scene.inHand() ? s.scene.inHand()->n : -1));
}

// The player goes while something is looked for, and is back: it is asked again.
void returns()
{
    const auto back = [](Stage &s) {
        s.player.open(s.invented.socket());
        for (int i = 0; i < 6; ++i)
            s.run(1), QThread::msleep(50);
    };
    for (const bool before : {true, false}) {
        Stage s;
        if (before) {
            s.scene.write("sun");
            s.run(.7);
            check(s.asked("search").size() == 1, "nothing was looked for");
        }
        s.invented.leave();
        s.run(.2);
        if (!before) {
            s.scene.write("sun");
            s.run(.7);
        }
        QThread::msleep(400);
        s.run(.1);
        const auto had = s.asked("search").size();
        back(s);
        check(s.asked("search").size() == had + 1 && s.player.found().done, std::string(before ? "asked before the player went" : "written while it was gone") + ": asked again " + std::to_string(s.asked("search").size() - had) + " times");
    }
    Stage s;
    s.invented.slow = 60;
    s.run(1);
    s.press(Act::Artist);
    s.run(.5);
    check(s.asked("open").size() == 1 && !s.player.openedList().done, "the artist's page is there at once");
    s.invented.leave();
    s.run(.2);
    s.invented.slow = 0;
    back(s);
    check(s.asked("open").size() == 2 && s.player.openedList().done, "the artist's page looks for ever");
}

// The second press of a double click on a list takes no song of what the first one opened.
void twice()
{
    for (const auto &[w, h] : {std::pair{1280, 760}, {1902, 1062}, {480, 700}})
        for (const double gap : {.2, .45}) {
            Stage s(260, w, h);
            s.scene.act({0, Act::Go, int(Place::Mine)});
            s.run(1.5);
            const auto [x, y] = within(s.spot(Act::Row, 4)->box);
            s.scene.point(x, y);
            s.run(.3);
            for (const double wait : {gap - .06, .3}) {
                s.scene.press();
                s.run(.06);
                s.scene.release();
                s.run(wait);
            }
            check(s.scene.place() == Place::Inside && s.asked("play").isEmpty(), "a double click on a list plays song " + std::to_string(s.invented.at) + " of it, " + std::to_string(gap) + " s, " + std::to_string(w) + "x" + std::to_string(h));
        }
}

// Whoever hears the window is told what others read there.
void spoken()
{
    Stage s;
    const auto told = [&](const QString &what) {
        const auto &all = s.scene.spots();
        check(std::any_of(all.begin(), all.end(), [&](const Scene::Spot &q) { return q.name.contains(what) && q.box.w > 1 && q.box.h > 1; }), "nobody hears: " + what.toStdString());
        std::set<int64_t> ids;
        for (const Scene::Spot &q : all)
            if (!q.name.isEmpty())
                check(ids.insert(q.id).second, "two are number " + std::to_string(q.id) + ": " + q.name.toStdString());
    };
    s.scene.write("qqqqzz");
    s.run(1);
    told("Looking");
    told("qqqqzz");
    QThread::msleep(400);
    s.run(1);
    told("Nothing by that name");
    s.key(Qt::Key_Escape);
    s.run(1);
    s.invented.tellNow("This song can't be played: SoundCloud can't be reached.");
    s.run(.5);
    told("can't be reached");
    s.run(8);
    s.invented.leave();
    s.run(.5);
    told("has gone");
}

// Words that are only to be read are water to the hand: they stay as they are under it, and a press goes through them.
void words()
{
    for (const auto &[w, h] : {std::pair{1366, 768}, {1920, 1080}, {480, 900}, {900, 400}, {480, 300}}) {
        const std::string at = " at " + std::to_string(w) + "x" + std::to_string(h);
        Stage s(260, w, h);
        const auto under = [&](const char *what) { // the hand, for a while; how much larger that gets
            const auto &all = s.scene.spots();
            const auto q = std::find_if(all.begin(), all.end(), [](const Scene::Spot &o) { return o.act == Act::None && !o.name.isEmpty(); });
            const auto it = q == all.end() ? s.scene.things().end() : s.scene.things().find(q->id);
            if (it == s.scene.things().end())
                return check(false, std::string("nothing to read: ") + what + at);
            const int64_t id = q->id;
            const float was = it->second.S;
            s.scene.point(q->box.x + 20, q->box.y + q->box.h / 2);
            s.run(.6);
            const auto now = s.scene.things().find(id);
            check(now != s.scene.things().end() && std::abs(now->second.S - was) < was * .01f && now->second.L < .05f, std::string("it changes under the hand: ") + what + at);
            s.scene.leave();
        };
        s.scene.write("harbour lights");
        s.run(1);
        under("what is written");
        s.key(Qt::Key_Escape);
        s.run(1);
        if (s.scene.place() != Place::Home)
            s.key(Qt::Key_Escape);
        s.run(1);
        s.invented.tellNow("Added to your likes");
        s.run(.6);
        under("what is said");
        // A press on the water beside the settings leads back to the song, also where something is said.
        s.scene.act({0, Act::Go, int(Place::Settings)});
        s.run(1);
        s.invented.tellNow("Added to your likes");
        s.run(.6);
        const Layout l = layoutOf(float(w), float(h), true);
        if (l.threads) {
            s.scene.point(l.note.x + 30, l.note.y + l.note.h / 2);
            s.run(.1);
            s.scene.press();
            s.scene.release();
            s.run(.3);
            check(s.scene.place() == Place::Home, "a press on what is said doesn't lead back" + at);
        }
        // Nor does it cover the way to one's music from a list.
        s.scene.act({0, Act::Go, int(Place::Likes)});
        s.run(1);
        s.invented.tellNow("Taken out of your likes");
        s.run(.6);
        const auto all = s.scene.spots();
        for (const Scene::Spot &q : all)
            for (const Scene::Spot &o : all) {
                const float x = std::max(q.box.x, o.box.x) + 1, y = std::max(q.box.y, o.box.y) + 1;
                if (!q.name.startsWith("Your music") || o.act != Act::None || s.scene.place() != Place::Likes || x >= std::min({q.box.x + q.box.w, o.box.x + o.box.w, float(w)}) || y >= std::min({q.box.y + q.box.h, o.box.y + o.box.h, float(h)}))
                    continue;
                s.scene.point(x, y);
                s.scene.press();
                s.scene.release();
                s.run(.2);
                check(s.scene.place() != Place::Likes, "a press on “" + q.name.toStdString() + "” is taken by “" + o.name.toStdString() + "”" + at);
            }
    }
}

// Enter behind the last letter looks at once.
void enters()
{
    Stage s(0);
    s.scene.write("midnight");
    s.run(.1);
    s.key(Qt::Key_Return);
    s.run(.1);
    check(s.asked("search").size() == 1, "Enter right behind what was written does nothing");
    s.run(1);
    check(s.asked("search").size() == 1, "it is looked for twice");
}

// Once the paper is closed the keys are the player's, however long it takes to roll up.
void rolls()
{
    Stage s;
    s.run(1);
    s.scene.act({0, Act::Bottle, 0});
    s.run(8);
    check(s.scene.afloat().phase == Scene::Afloat::Writes, "the paper isn't open");
    s.key(Qt::Key_Escape);
    s.run(.4);
    s.key(Qt::Key_Space, " ");
    check(s.asked("toggle").size() == 1, "Space doesn't pause");
    s.scene.write("abba");
    s.run(.8);
    const auto &all = s.scene.spots();
    check(s.scene.place() == Place::Search && std::any_of(all.begin(), all.end(), [](const Scene::Spot &q) { return q.name == "abba"; }), "what is written then isn't there");
}

// A window is laid out the same on a screen of any scale, only finer.
void scaled()
{
    for (const auto &[w, h] : {std::pair{480, 300}, {960, 640}, {1280, 760}, {1902, 1062}, {2560, 1440}})
        for (const float by : {1.25f, 1.5f, 2.f})
            for (const bool home : {true, false}) {
                const Layout a = layoutOf(float(w), float(h), home), b = layoutOf(w * by, h * by, home, by);
                const auto same = [&](float x, float y) { return std::abs(x * by - y) < 2.5f * by; };
                check(same(a.small, b.small) && same(a.artistSize, b.artistSize) && same(a.titleSize, b.titleSize) && same(a.gear.h, b.gear.h) && same(a.rows.y, b.rows.y) && same(a.rows.x, b.rows.x) && same(a.line.w, b.line.w),
                    std::to_string(w) + "x" + std::to_string(h) + " at " + std::to_string(by) + ": the artist's name is " + std::to_string(b.artistSize / by) + " high, not " + std::to_string(a.artistSize));
            }
    Stage s(60, 1920, 1280); // it goes over to a finer screen of the same size
    s.run(1);
    s.scene.scale = 2;
    s.scene.resize(1920, 1280);
    s.run(1);
    float title = 0, artist = 0;
    for (const auto &[id, t] : s.scene.things()) {
        if (id >= titleId && id < flyingId && (id - titleId) % 4 == 0 && t.V > .5f)
            title = std::max(title, t.y);
        if (const Scene::Spot *q = s.spot(Act::Artist))
            artist = q->box.y;
    }
    check(title > 0 && artist > title + 40, "the title lies at " + std::to_string(title) + ", whose it is at " + std::to_string(artist));
}

// Playlists of the listener's own: a song goes into one, by keys, by the hand and by a finger, and each of it is taken back.
struct OwnStage : Stage {
    explicit OwnStage(int w = 1280, int h = 760, bool any = true) : Stage(260, w, h)
    {
        if (any) {
            invented.own("Slow evenings", {4, 9, 14});
            invented.own("Kitchen dancing", {3, 8, 13, 21, 34, 55, 89, 100, 101, 102, 103, 104, 105, 106});
        }
        invented.tellLists();
        run(.5);
    }
    void held(int k, Qt::KeyboardModifiers m) { check(scene.shortcut(k, int(m)), "keys aren't taken"); run(.1); }
    const Invented::List &list(const QString &name)
    {
        for (const auto &l : invented.lists)
            if (l.title == name)
                return l;
        check(false, "there is no list called " + name.toStdString());
        static const Invented::List none{};
        return none;
    }
    void open(const QString &name) // one of the own
    {
        scene.act({0, Act::Go, int(Place::Mine)});
        run(1);
        for (size_t i = 0; i < player.lists().size(); ++i)
            if (player.lists()[i].title == name) {
                for (int k = 0; k < 60 && !row(name); ++k)
                    key(Qt::Key_Down), run(.05);
                run(.6);
                press(row(name), name.toStdString());
                run(1);
                return check(scene.place() == Place::Inside, "it isn't open: " + name.toStdString());
            }
        check(false, "no list " + name.toStdString());
    }
    QString under(Act a, const QString &begins) const // is there such a sign?
    {
        for (const Scene::Spot &q : scene.spots())
            if (q.act == a && q.name.startsWith(begins))
                return q.name;
        return {};
    }
};

void ownKeys()
{
    OwnStage s;
    const int plays = s.invented.queue[s.invented.at];
    // The song that plays, into the one that was changed last: three keys.
    s.held(Qt::Key_L, Qt::ControlModifier);
    check(s.scene.place() == Place::Into, "Ctrl L doesn't ask into which one");
    s.run(.6);
    s.key(Qt::Key_Return);
    s.run(.6);
    check(s.scene.place() == Place::Home, "the river doesn't go on after a song went into a list");
    check(s.list("Kitchen dancing").songs.last() == plays, "the song that plays isn't in it");
    check(s.scene.said().contains("Kitchen dancing"), "nothing is said: " + s.scene.said().toStdString());
    check(s.spot(Act::Undo), "there is no way beside it to take that back");
    // Once more: it is there, and goes in again only if it is wanted.
    s.held(Qt::Key_L, Qt::ControlModifier);
    s.key(Qt::Key_Return);
    s.run(.6);
    check(s.list("Kitchen dancing").songs.count(plays) == 1, "it is in the list twice");
    s.press(Act::Twice);
    s.run(.4);
    check(s.list("Kitchen dancing").songs.count(plays) == 2, "it can't be put in again");
    s.held(Qt::Key_Z, Qt::ControlModifier);
    s.run(.3);
    s.held(Qt::Key_Z, Qt::ControlModifier);
    s.run(.3);
    check(!s.list("Kitchen dancing").songs.contains(plays), "Ctrl Z doesn't take it out");
    // A name that begins one is that one, another name is a new one.
    s.held(Qt::Key_L, Qt::ControlModifier);
    s.scene.write("slow");
    s.run(.3);
    s.key(Qt::Key_Return);
    s.run(.5);
    check(s.list("Slow evenings").songs.last() == plays, "written letters don't find a list");
    s.held(Qt::Key_L, Qt::ControlModifier);
    for (const QChar c : QString("Rain, at 4 a.m.")) {
        c == ' ' ? s.key(Qt::Key_Space, " ") : s.scene.write(QString(c));
        s.run(.05);
    }
    s.key(Qt::Key_Return);
    s.run(.5);
    check(s.list("Rain, at 4 a.m.").songs == QList<int>{plays}, "a new list hasn't the song");
    check(s.asked("find").isEmpty() && s.asked("search").isEmpty(), "what a list is called is looked for elsewhere");
    // From every page: where no song is in hand it is the one that plays, and what is written then is a name.
    for (const Place p : {Place::Mine, Place::Settings, Place::Keys, Place::Sources, Place::Words, Place::Search}) {
        s.scene.act({0, Act::Go, int(p)});
        s.run(.4);
        s.held(Qt::Key_L, Qt::ControlModifier);
        const std::string where = " from page " + std::to_string(int(p));
        check(s.scene.place() == Place::Into, "Ctrl L does nothing" + where);
        s.scene.write("slow");
        s.run(.3);
        check(s.asked("search").isEmpty(), "a playlist's name is searched for" + where);
        s.key(Qt::Key_Escape);
        s.run(.3);
        check(s.scene.place() == p, "one is elsewhere afterwards" + where);
        s.scene.act({0, Act::Go, int(Place::Home)});
        s.run(.3);
    }
    // Another window changes a list meanwhile: the one in hand stays in hand.
    s.held(Qt::Key_L, Qt::ControlModifier);
    s.key(Qt::Key_Down);
    s.key(Qt::Key_Down);
    s.run(.4);
    s.invented.lists[2].since = 5000;
    const QString hand = s.scene.inHand() ? s.scene.inHand()->name : QString();
    s.invented.tellLists();
    s.run(.4);
    check(!hand.isEmpty() && s.scene.inHand() && s.scene.inHand()->name == hand, "the hand holds another list now: " + hand.toStdString());
    s.invented.lists[2].since = 0;
    s.invented.tellLists();
    s.key(Qt::Key_Escape);
    s.run(.4);
    // A new one is in sight, however small the window is.
    for (const auto &[w, h] : {std::pair{1366, 768}, {900, 400}, {480, 700}, {480, 300}}) {
        OwnStage t(w, h);
        t.held(Qt::Key_L, Qt::ControlModifier);
        t.run(.8);
        const Scene::Spot *fresh = t.row("New playlist");
        check(fresh && fresh->box.y >= 0 && fresh->box.y + fresh->box.h * .6f < h, "no new playlist to be seen at " + std::to_string(w) + "x" + std::to_string(h));
    }
    // Esc: nothing happened.
    const int before = int(s.invented.asked.size());
    s.held(Qt::Key_L, Qt::ControlModifier);
    s.scene.write("nothing");
    s.key(Qt::Key_Escape);
    s.run(.5);
    check(s.scene.place() == Place::Home && s.scene.typed().isEmpty(), "Esc doesn't lead back to the song");
    for (int i = before; i < s.invented.asked.size(); ++i)
        check(s.invented.asked[i]["do"] != "make" && s.invented.asked[i]["do"] != "putin", "Esc puts it in");
    // What the search holds is there again afterwards.
    s.scene.write("midnight");
    s.run(.8);
    QThread::msleep(350);
    s.run(.5);
    s.key(Qt::Key_Down);
    s.run(.5);
    s.held(Qt::Key_L, Qt::ControlModifier);
    check(s.scene.place() == Place::Into, "a song that was found goes nowhere");
    s.key(Qt::Key_Return);
    s.run(.6);
    check(s.scene.place() == Place::Search && s.scene.typed() == "midnight", "the search is gone: " + s.scene.typed().toStdString());
    check(s.list("Rain, at 4 a.m.").songs.size() == 2, "what was found isn't in the list");
}

void ownChange()
{
    for (const auto &[w, h] : {std::pair{1902, 1062}, {1366, 768}, {480, 700}, {480, 300}}) {
        const std::string at = " at " + std::to_string(w) + "x" + std::to_string(h);
        OwnStage s(w, h);
        s.open("Kitchen dancing");
        const QList<int> was = s.list("Kitchen dancing").songs;
        // Keys carry a song, and it is laid down once they rest.
        s.held(Qt::Key_Down, Qt::ShiftModifier);
        s.held(Qt::Key_Down, Qt::ShiftModifier);
        check(s.scene.carrying(), "Shift and an arrow don't take a song up" + at);
        s.run(1.4);
        QList<int> now = was;
        now.move(0, 2);
        check(!s.scene.carrying() && s.list("Kitchen dancing").songs == now, "keys don't move a song" + at);
        check(s.asked("shift").size() == 1, "one move is told " + std::to_string(s.asked("shift").size()) + " times" + at);
        s.held(Qt::Key_Z, Qt::ControlModifier);
        s.run(.4);
        check(s.list("Kitchen dancing").songs == was, "a move isn't taken back" + at);
        // Shift is let go between two steps, and the answer to one change comes after the next one has begun.
        s.held(Qt::Key_Down, Qt::ShiftModifier);
        s.scene.key(Qt::Key_Shift, {});
        s.held(Qt::Key_Down, Qt::ShiftModifier);
        s.key(Qt::Key_Down);
        s.scene.shortcut(Qt::Key_Down, int(Qt::ShiftModifier));
        s.run(1.4);
        now = was;
        now.move(0, 2);
        now.move(3, 4);
        check(s.list("Kitchen dancing").songs == now && !s.scene.said().contains("wasn't moved"), "quick moves go wrong" + at + ": " + s.scene.said().toStdString());
        for (int i = 0; i < 20; ++i)
            s.key(Qt::Key_Up);
        s.key(Qt::Key_Delete);
        s.key(Qt::Key_Delete);
        s.key(Qt::Key_Delete);
        s.run(.5);
        check(s.list("Kitchen dancing").songs == now.mid(3), "Del three times takes " + std::to_string(now.size() - s.list("Kitchen dancing").songs.size()) + " out" + at);
        for (int i = 0; i < 5; ++i)
            s.held(Qt::Key_Z, Qt::ControlModifier);
        s.run(.5);
        check(s.list("Kitchen dancing").songs == was, "five changes aren't taken back" + at);
        // Esc in between: as if nothing had been.
        s.held(Qt::Key_Down, Qt::ShiftModifier);
        s.key(Qt::Key_Escape);
        s.run(1.2);
        check(s.scene.place() == Place::Inside && s.list("Kitchen dancing").songs == was, "Esc doesn't put a song back" + at);
        for (int i = 0; i < 20; ++i)
            s.key(Qt::Key_Up);
        s.run(.5);
        s.key(Qt::Key_Delete);
        s.run(.4);
        check(s.list("Kitchen dancing").songs == was.mid(1), "Del doesn't take the song out" + at);
        s.held(Qt::Key_Z, Qt::ControlModifier);
        s.run(.4);
        // The pen, and its name. Nothing of what is written is looked for.
        const Scene::Spot *pen = s.spot(Act::Change);
        if (!pen)
            continue;
        s.press(Act::Change);
        s.run(.4);
        check(s.scene.changing(), "the pen changes nothing" + at);
        for (int i = 0; i < 7; ++i)
            s.key(Qt::Key_Backspace);
        s.scene.write("cooking");
        s.run(.3);
        s.key(Qt::Key_Return);
        s.run(.5);
        check(!s.scene.changing() && s.list("Kitchen cooking").songs == was, "it isn't called what was written" + at);
        check(s.asked("find").isEmpty() && s.scene.place() == Place::Inside, "a name is looked for" + at);
        s.key(Qt::Key_F2);
        s.scene.write("!!");
        s.key(Qt::Key_Escape);
        s.run(.4);
        check(!s.scene.changing() && s.list("Kitchen cooking").own && s.asked("rename").size() == 1, "Esc keeps what was written" + at);
        // By the hand: held at its sign and pulled, and pressed where it belongs.
        s.press(Act::Change);
        s.run(.6);
        const auto grip = [&]() -> const Scene::Spot * {
            for (const Scene::Spot &q : s.scene.spots())
                if (q.act == Act::Grip && q.n == 0)
                    return &q;
            return nullptr;
        };
        const auto shifts = s.asked("shift").size();
        if (const Scene::Spot *g = grip()) {
            const float x = g->box.x + g->box.w / 2, y = g->box.y + g->box.h / 2;
            s.scene.point(x, y);
            s.run(.1);
            s.scene.press();
            const float far = std::min(150.f, h - 60 - y);
            for (int i = 1; i <= 30; ++i) {
                s.scene.point(x, y + far * i / 30);
                s.run(1 / 60.);
            }
            s.run(.3);
            check(s.scene.carrying(), "the hand doesn't carry" + at);
            s.scene.release();
            s.run(.5);
            const int to = int(s.list("Kitchen cooking").songs.indexOf(was[0]));
            check(to > 0 && s.asked("shift").size() == shifts + 1, "a pulled song lies at " + std::to_string(to) + at);
            s.held(Qt::Key_Z, Qt::ControlModifier);
            s.run(.4);
        } else
            check(false, "nothing to hold a song by" + at);
        if (const Scene::Spot *g = grip()) { // without a pull
            s.press(g, "the grip");
            check(s.scene.carrying(), "a press doesn't take a song up" + at);
            s.key(Qt::Key_Down);
            s.key(Qt::Key_Down);
            s.key(Qt::Key_Down);
            s.run(1.5);
            check(s.scene.carrying(), "it is laid down by itself" + at);
            s.key(Qt::Key_Return);
            s.run(.4);
            now = was;
            now.move(0, 3);
            check(s.list("Kitchen cooking").songs == now, "Enter doesn't lay it down" + at);
        } else
            check(false, "the first song can't be taken up" + at);
        // Gone, and back.
        s.press(Act::Discard);
        s.run(.6);
        check(s.scene.place() == Place::Mine && !s.row("Kitchen cooking"), "a deleted list is still open" + at);
        check(s.scene.said().contains("Deleted"), "nothing is said of it" + at);
        s.scene.write("abc");
        s.run(.1);
        s.held(Qt::Key_Z, Qt::ControlModifier);
        s.run(.4);
        check(s.list("Kitchen cooking").songs == now, "a deleted list doesn't come back" + at + ": " + std::to_string(s.asked("undo").size()) + " undos, " + std::to_string(s.invented.before.size()) + " left, first song " + std::to_string(s.list("Kitchen cooking").songs.value(0)));
    }
}

// What isn't the listener's own stays as it is, and leads to one that is.
void ownOthers()
{
    OwnStage s;
    s.open("Sundays");
    const auto lists = s.invented.lists.size();
    s.key(Qt::Key_Delete);
    s.held(Qt::Key_Down, Qt::ShiftModifier);
    s.key(Qt::Key_F2);
    check(!s.scene.changing() && !s.scene.carrying() && s.asked("takeout").isEmpty() && s.asked("shift").isEmpty(), "a list of somebody else is changed");
    check(!s.spot(Act::Change) && s.spot(Act::GiveAll), "it has a pen");
    s.press(Act::GiveAll);
    s.run(.5);
    check(s.scene.place() == Place::Into, "all of it goes nowhere");
    for (int i = 0; i < 5; ++i)
        s.key(Qt::Key_Up);
    s.run(.3);
    s.key(Qt::Key_Return);
    s.run(.6);
    check(s.invented.lists.size() == lists + 1 && s.invented.lists[0].own && s.invented.lists[0].title == "Sundays" && s.scene.place() == Place::Inside, "no list of one's own came of it: " + s.invented.lists[0].title.toStdString());
    // One that came from a file is the listener's from the first change on, and stays open.
    s.invented.lists.prepend({"From a file", {1, 2, 3, 4}, false, true, "from-file:abc", {}, 2000});
    s.invented.tellLists();
    s.run(.3);
    s.open("From a file");
    s.key(Qt::Key_Delete);
    s.run(.5);
    check(s.scene.place() == Place::Inside && s.spot(Act::Change) && s.spot(Act::Change)->name == "Change From a file" && s.invented.lists[0].songs.size() == 3, "the list is lost once it goes by another name");
    s.key(Qt::Key_Delete);
    s.run(.5);
    check(s.invented.lists[0].songs.size() == 2, "the second change doesn't reach it");
    // Enter behind a move lays the song down, and plays nothing.
    s.held(Qt::Key_Up, Qt::ShiftModifier);
    s.held(Qt::Key_Down, Qt::ShiftModifier);
    s.held(Qt::Key_Down, Qt::ShiftModifier);
    s.key(Qt::Key_Return);
    s.run(.3);
    check(!s.scene.carrying() && s.asked("play").isEmpty() && s.scene.place() == Place::Inside, "Enter behind a move plays a song");
    // While a list is changed a press plays nothing, so no service is asked for a song in it.
    {
        OwnStage t;
        t.open("Kitchen dancing");
        t.key(Qt::Key_F2);
        t.run(.3);
        const auto before = t.asked("point").size();
        t.key(Qt::Key_Down);
        t.run(1);
        t.held(Qt::Key_Down, Qt::ShiftModifier);
        t.run(1.5);
        check(t.scene.changing() && t.asked("point").size() == before, "a song is made ready while its list is changed");
        t.key(Qt::Key_Escape);
        t.key(Qt::Key_Down);
        t.run(1);
        check(t.asked("point").size() > before, "none is made ready afterwards");
    }
    // Without the player nothing is shown that didn't happen.
    {
        OwnStage t;
        t.open("Kitchen dancing");
        const auto rows = [&] { return std::count_if(t.scene.spots().begin(), t.scene.spots().end(), [](const Scene::Spot &q) { return q.act == Act::Row; }); };
        const auto first = t.scene.inHand()->name;
        const auto before = rows();
        t.invented.leave();
        t.run(.5);
        t.key(Qt::Key_Delete);
        t.held(Qt::Key_Down, Qt::ShiftModifier);
        t.run(1.5);
        check(rows() == before && t.scene.inHand() && t.scene.inHand()->name == first, "a song seems to be gone or moved, and isn't: " + (t.scene.inHand() ? t.scene.inHand()->name.toStdString() : ""));
    }
    s.invented.asked.clear();
    // A list that changes under a song in the hand: nothing goes to a wrong place.
    s.held(Qt::Key_Down, Qt::ShiftModifier);
    s.invented.lists[0].songs = {9, 8, 7};
    s.invented.tellLists();
    s.run(1.5);
    check(s.asked("shift").isEmpty() && !s.scene.carrying() && s.invented.lists[0].songs == QList<int>{9, 8, 7}, "a song is moved in a list that is another one now");
}

// The first of all, from nothing: made, opened, filled.
void ownFirst()
{
    for (const auto &[w, h] : {std::pair{1366, 768}, {480, 700}}) {
        const std::string at = " at " + std::to_string(w) + "x" + std::to_string(h);
        OwnStage s(w, h, false);
        s.scene.act({0, Act::Go, int(Place::Mine)});
        s.run(1);
        s.press(Act::Fresh);
        s.run(.6);
        check(s.scene.place() == Place::Into, "a new list can't be made" + at);
        s.scene.write("Mine");
        s.key(Qt::Key_Return);
        s.run(1);
        check(s.scene.place() == Place::Inside && s.list("Mine").songs.isEmpty(), "a new list isn't open" + at);
        check(s.spot(Act::Change), "an empty list can't be changed" + at);
        s.scene.write("midnight");
        s.run(.8);
        QThread::msleep(350);
        s.run(.6);
        const Scene::Spot *give = nullptr;
        for (const Scene::Spot &q : s.scene.spots())
            if (q.act == Act::Give && isRow(q.id))
                give = &q;
        if (!give)
            s.scene.point(w * .5f, h * .5f), s.run(.5);
        for (const Scene::Spot &q : s.scene.spots())
            if (q.act == Act::Give && isRow(q.id))
                give = &q;
        s.press(give, "a song that was found into a list" + at);
        s.run(.6);
        check(s.scene.place() == Place::Into, "the sign of a song that was found does nothing" + at);
        s.key(Qt::Key_Return);
        s.run(.8);
        check(s.list("Mine").songs.size() == 1, "it isn't in the list" + at);
        // Without any list the song in hand still has a way: a new one.
        OwnStage t(w, h, false);
        t.press(Act::Give);
        t.run(.5);
        t.key(Qt::Key_Return);
        t.run(.5);
        check(t.invented.lists[0].own && t.invented.lists[0].songs.size() == 1, "the first list doesn't come of a song" + at);
    }
}

// A finger: what it does, a mouse does.
void ownFinger()
{
    using Finger = Scene::Finger;
    OwnStage s(480, 900);
    s.open("Kitchen dancing");
    const QList<int> was = s.list("Kitchen dancing").songs;
    s.press(Act::Change);
    s.run(.6);
    const Scene::Spot *g = nullptr;
    for (const Scene::Spot &q : s.scene.spots())
        if (q.act == Act::Grip && q.n == 0)
            g = &q;
    if (!g)
        return check(false, "nothing to hold");
    const float x = g->box.x + g->box.w / 2, y = g->box.y + g->box.h / 2;
    double at = 1;
    s.scene.finger(Finger::Comes, x, y, at);
    s.run(.1);
    for (int i = 1; i <= 30; ++i) {
        s.scene.finger(Finger::Moves, x, y + 5 * i, at += 1 / 60.);
        s.run(1 / 60.);
    }
    check(s.scene.carrying(), "a finger doesn't carry");
    s.scene.finger(Finger::Lost, x, y + 150, at);
    s.run(.3);
    check(!s.scene.carrying() && s.list("Kitchen dancing").songs == was, "a finger the system took away moves a song");
    s.scene.finger(Finger::Comes, x, y, at += 1);
    for (int i = 1; i <= 30; ++i) {
        s.scene.finger(Finger::Moves, x, y + 5 * i, at += 1 / 60.);
        s.run(1 / 60.);
    }
    s.scene.finger(Finger::Goes, x, y + 150, at);
    s.run(.5);
    check(s.list("Kitchen dancing").songs.indexOf(was[0]) > 0, "a finger doesn't move a song");
}

int main(int n, char **a)
{
    qputenv("QT_QPA_PLATFORM", "offscreen");
    QGuiApplication app(n, a);
    if (!card()) {
        std::puts("no graphics card with OpenGL ES 3 here");
        return 1;
    }
    const std::pair<const char *, void (*)()> all[] = {{"layouts", layouts}, {"hears", hears}, {"keys", keys}, {"shortcuts", shortcuts}, {"loud", loud}, {"stands", stands}, {"stays", stays}, {"below", below}, {"steps", steps}, {"fingers", fingers}, {"keeps", keeps}, {"looks", looks}, {"arrives", arrives}, {"many", many}, {"connects", connects}, {"signin", signsIn}, {"brought", brought}, {"hand", hand}, {"stirs", stirs}, {"sings", sings}, {"drifting", drifting}, {"carried", carried}, {"fullSize", fullSize}, {"quick", quick}, {"reading", reading}, {"sung", sung}, {"equaliser", equaliser}, {"itself", itself}, {"settings", settings}, {"threads", threads}, {"sources", sources}, {"adds", adds}, {"server", server}, {"upkeep", upkeep}, {"waiting", waiting}, {"imports", imports}, {"nothing", nothing}, {"early", early}, {"submerged", submerged}, {"rests", rests}, {"light", light}, {"covers", covers}, {"titles", titles}, {"artists", artists}, {"told", told}, {"reads", reads}, {"currents", currents}, {"beside", beside}, {"destinations", destinations}, {"peeks", peeks}, {"meant", meant}, {"lines", lines}, {"lit", lit}, {"heard", heard}, {"wave", wave}, {"pulls", pulls}, {"versions", versions}, {"headed", headed}, {"evenly", evenly}, {"finds", finds}, {"whys", whys}, {"flies", flies}, {"ways", ways}, {"sinks", sinks}, {"bottles", bottles}, {"drafts", drafts}, {"notes", notes}, {"anything", anything}, {"whence", whence}, {"taps", taps}, {"ends", ends}, {"answers", answers}, {"turns", turns}, {"returns", returns}, {"twice", twice}, {"spoken", spoken}, {"words", words}, {"enters", enters}, {"rolls", rolls}, {"scaled", scaled}, {"ownKeys", ownKeys}, {"ownChange", ownChange}, {"ownOthers", ownOthers}, {"ownFirst", ownFirst}, {"ownFinger", ownFinger}, {"ready", ready}};
    const std::string only = n > 1 ? a[1] : "";
    bool ran = false;
    for (const auto &[name, test] : all) {
        if (only == "list")
            std::puts(name);
        if (n > 1 && only != name)
            continue;
        ran = true;
        std::printf("%s\n", name);
        const int before = ::things();
        test();
        check(::things() == before, std::to_string(::things() - before) + " things are left on the card");
        for (GLenum e = glGetError(); e; e = glGetError())
            check(false, "the card says " + std::to_string(e));
    }
    if (only != "list") {
        check(ran, "unknown test: " + only);
        std::puts(failed ? "failed" : "passed");
    }
    return failed ? 1 : 0;
}
