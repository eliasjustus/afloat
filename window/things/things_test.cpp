// What lies in the river: does it come up where it is wanted, sink when it isn't, and is what it shows right?
#include "../world/testing.h"
#include "things.h"
#include <QGuiApplication>
#include <QPainter>
#include <QTemporaryDir>
#include <thread>

namespace {

constexpr int W = 960, H = 600;

struct Desk {
    World world;
    Things things;
    Wants wants;

    bool open()
    {
        const std::string a = world.open(W, H, {80, 180, 240, 240}), b = things.open();
        check(a.empty() && b.empty(), a + b);
        world.bring(sunset());
        world.finish();
        return a.empty() && b.empty();
    }
    void close()
    {
        things.close();
        world.close();
    }
    void run(double seconds)
    {
        for (int k = 0; k < std::lround(seconds * 60); ++k) {
            world.advance(1 / 60., true);
            things.advance(1 / 60., wants, world.river(), 1);
        }
    }
    Picture seen()
    {
        return picture(W, H, [&] {
            world.paint();
            things.paint(world);
        });
    }
    Picture water() { return picture(W, H, [&] { world.paint(); }); }
    // How much is drawn over the water in a box.
    double over(Box b)
    {
        const Picture p = seen(), q = water();
        double s = 0;
        for (int y = int(b.y); y < b.y + b.h; ++y)
            for (int x = int(b.x); x < b.x + b.w; ++x)
                s += std::abs(p.at(x, y, 1) - q.at(x, y, 1));
        return s / (b.w * b.h);
    }
    Want word(int64_t id, const QString &text, float x, float y)
    {
        Want w;
        w.id = id;
        w.ink = things.inks.get(text, [&](QPainter &p) { return letters(p, text, 2, 71, {Face::Serif, 44, 500}, 900); });
        w.x = x;
        w.y = y;
        w.w = w.ink.w;
        w.h = Inks::height;
        return w;
    }
};

void words()
{
    QImage paper(Inks::width, Inks::height, QImage::Format_ARGB32_Premultiplied);
    const auto width = [&](const QString &text, qreal widest = 900) {
        paper.fill(Qt::transparent);
        QPainter p(&paper);
        return letters(p, text, 2, 71, {Face::Serif, 44}, widest) - 2;
    };
    const auto ink = [&](int from, int to) {
        long n = 0;
        for (int y = 0; y < paper.height(); ++y)
            for (int x = from; x < to; ++x)
                n += qAlpha(paper.pixel(x, y)) > 100;
        return n;
    };
    const qreal some = width("Midnight Drive");
    check(some > 150 && some < 500 && ink(0, 500) > 1000 && ink(int(some) + 12, Inks::width) == 0, "a title is " + std::to_string(some) + " wide");
    check(width(QString(5000, 'm')) <= 905 && ink(915, Inks::width) == 0, "a long title goes on too far");
    check(width("Midnight Drive", 100) <= 105, "it isn't cut where it should be");
    for (const char *text : {"夜に駆ける", "Полночь", "ليلة سعيدة", "עוד לילה", "Ünïcödé é", "🎵 emoji 🎶", "ไทย"}) {
        const qreal w = width(QString::fromUtf8(text));
        check(w > 40 && ink(0, int(w) + 10) > 200, std::string(text) + " isn't there");
    }
    const Face f{Face::Serif, 44};
    check(broken("Midnight Drive", f, 900) == 14 && broken("Midnight Drive", f, some * .8) == 9, "it isn't broken between its words");
    check(broken("Midnightdrivewithoutanend", f, 200) > 3 && broken("m", f, 1) == 1 && broken("", f, 100) == 0, "one long word isn't broken");
    check(broken(QString::fromUtf8("👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧"), f, 150) % 8 == 0, "a sign is torn apart");
    // What is broken at a width isn't cut there when it is drawn, at whatever size.
    const QString some_words = "Sign in, and your likes, playlists and mixes come here. Or type your name above, then your public ones come, without a password.";
    for (qreal size = 11; size < 60; size += 1.37) {
        for (const auto kind : {Face::Small, Face::Serif}) {
          for (qreal far = 18; far < 40; far += .6) {
            const Face at{kind, size, 400, false, kind == Face::Serif ? .015 : 0};
            const qreal most = far * size;
            for (QString rest = some_words; !rest.isEmpty();) {
                const QString part = rest.left(broken(rest, at, most));
                rest = rest.mid(part.size());
                Face drawn = at;
                qreal room = most;
                fitted(drawn, room);
                if (wide(part, drawn) > room)
                    return check(false, "it is cut at " + std::to_string(size) + ": " + part.toStdString());
            }
          }
        }
    }
    // Nor is a line that has the room it was measured to need.
    for (const char *text : {"from lrclib.net", "Message in a bottle", "Search your music, SoundCloud or YouTube", "1:02:45"})
        for (const Face::Kind kind : {Face::Small, Face::Serif, Face::Mono})
            for (qreal size = 9; size < 90; size += .25)
                if (const Face at{kind, size}; !whole(text, at, wide(text, at) + .01))
                    return check(false, std::string("it is cut in its own room at ") + std::to_string(size) + ": " + text);
    check(width("") == 0 && width("a\nb\tc") > 0, "an empty title");
}

void comeAndGo()
{
    Desk d;
    if (!d.open())
        return;
    d.run(3);
    const Box there{500, 260, 300, 60};
    check(d.over(there) < .1, "something is there before it is wanted");
    d.wants = {d.word(1, "Midnight Drive", 500, 290)};
    d.run(.05);
    const double begun = d.over(there);
    d.run(2);
    const double up = d.over(there);
    check(begun < up * .5 && up > 8, "it doesn't come up: " + std::to_string(begun) + ", " + std::to_string(up));
    const Thing &t = d.things.all().at(1);
    check(std::abs(t.X - 500) < 1 && std::abs(t.Y - 290) < 1 && t.D < .05 && t.V > .95 && !d.things.moves(), "it isn't where it is wanted");

    d.wants[0].x = 200; // it swims there
    d.run(.1);
    check(t.X < 499 && t.X > 201 && d.things.moves(), "it jumps");
    d.run(2);
    check(std::abs(t.X - 200) < 1, "it doesn't arrive");
    d.wants[0].quick = 200;
    d.wants[0].x = 500;
    d.run(1 / 60.);
    check(t.X == 500, "at once isn't at once");
    d.wants[0].quick = 14;

    d.wants[0].deep = .8f;
    d.run(3);
    check(d.over(there) < up * .5, "a sunk word is as clear as before");
    d.wants[0].lit = true;
    d.run(1);
    check(d.over(there) > up * .5 && t.S > t.h * 1.05, "the hand doesn't bring it up");
    d.wants[0].lit = false;
    d.wants[0].deep = 0;
    d.run(3);

    d.wants.clear();
    d.run(.2);
    check(d.things.all().size() == 1 && d.things.all().at(1).D > .3, "it is gone at once");
    d.run(4);
    check(d.things.all().empty() && d.over({0, 0, W, H}) == 0, "something is left of it");
    d.close();
}

void waits()
{
    Desk d;
    if (!d.open())
        return;
    d.wants = {d.word(1, "later", 500, 290)};
    d.wants[0].wait = 1;
    d.run(.9);
    check(d.things.all().at(1).V == 0, "it doesn't wait");
    d.run(1);
    check(d.things.all().at(1).V > .9, "it waits too long");
    d.close();
}

// What lies in the river doesn't change it.
void water()
{
    Picture p[2];
    for (int i : {0, 1}) {
        Desk d;
        if (!d.open())
            return;
        for (int k = 0; k < 180; ++k) {
            if (i)
                d.wants = {d.word(1, "Midnight Drive", 500, 290), d.word(2 + k / 20, "goes", 300, 90)};
            d.run(1 / 60.);
            i ? d.seen() : d.water();
        }
        p[i] = d.water();
        d.close();
    }
    check(p[0].light() > 5 && p[0].px == p[1].px, "the water is " + std::to_string(apart(p[0], p[1])) + " apart");
}

// Pictures in lists, one large one, one that can't be read and one that isn't there.
void pictures()
{
    QTemporaryDir dir;
    const auto save = [&](const QString &name, int w, int h, QColor c) {
        QImage i(w, h, QImage::Format_RGB32);
        i.fill(c);
        i.save(dir.filePath(name));
        return dir.filePath(name);
    };
    const QString red = save("red.png", 900, 900, QColor(220, 20, 20)), wide = save("wide.jpg", 400, 100, QColor(20, 200, 20));
    QFile bad(dir.filePath("bad.jpg"));
    check(bad.open(QIODevice::WriteOnly) && bad.write("no picture") > 0, "no file");
    bad.close();
    Desk d;
    if (!d.open())
        return;
    const auto put = [&](int64_t id, const QString &path, float x, float side) {
        Want w;
        w.id = id;
        w.kind = Want::Picture;
        w.path = path;
        w.seed = uint32_t(id);
        w.x = x;
        w.y = 300;
        w.w = w.h = side;
        w.edge = 200;
        d.wants.push_back(w);
    };
    put(1, red, 400, 240);
    put(2, wide, 700, 60);
    put(3, bad.fileName(), 780, 60);
    put(4, {}, 860, 60);
    for (int i = 0; i < 200 && (i < 5 || d.things.pictures.busy()); ++i) {
        d.run(1 / 60.);
        d.seen();
        std::this_thread::sleep_for(std::chrono::milliseconds(5));
    }
    for (int i = 0; i < 120; ++i) {
        d.run(1 / 60.);
        d.seen();
    }
    const Picture p = d.seen();
    check(p.at(520, 300, 0) > 200 && p.at(520, 300, 1) < 40, "the red picture isn't red");
    check(p.at(730, 300, 1) > 180 && p.at(730, 300, 0) < 40, "the wide picture isn't there");
    check(d.things.pictures.failed(bad.fileName()) && !d.things.pictures.failed(red), "which can be read?");
    for (int x : {810, 890})
        check(p.at(x, 300, 0) < 120 && p.at(x, 300, 1) < 120, "a missing picture isn't dark");
    const auto cover = d.things.pictures.cover(red);
    check(cover && cover->side >= 64 && std::abs(cover->r[1000] - 220 / 255.f) < .02f, "the river gets no cover");
    const auto c = d.things.pictures.colour(red);
    check(c[0] > .9f && c[1] > .4f && c[1] < .95f, "its colour can't be read on it");
    Pictures &images = d.things.pictures;
    const auto wait = [&] {
        for (int i = 0; i < 500 && images.busy(); ++i) {
            std::this_thread::sleep_for(std::chrono::milliseconds(3));
            images.take();
        }
        check(!images.busy(), "reading never ends");
    };
    const int layer = images.find(wide, false).layer;
    QFile::remove(wide);
    images.find(wide, true);
    wait();
    check(images.failed(wide) && layer >= 0 && images.find(wide, false).layer == layer, "a missing large picture took the small one with it");
    for (int i = 0; i < 30; ++i) {
        images.take();
        images.find(wide, true);
    }
    check(!images.busy(), "a missing picture is asked for over and over");
    save("wide.jpg", 400, 100, QColor(20, 200, 20));
    for (int i = 0; i < 300; ++i)
        images.take();
    images.find(wide, true);
    wait();
    check(!images.failed(wide) && images.cover(wide) && images.find(wide, false).layer == layer, "a missing large picture never comes back");
    images.find(bad.fileName(), true);
    wait();
    check(images.failed(bad.fileName()), "an unreadable cover seems to have arrived");
    for (int i = 0; i < 1500; ++i)
        images.take();
    check(!images.failed(bad.fileName()), "an unused failed cover stays for ever");
    d.close();
}

// A long list flies by: more words and pictures than there is room for.
void flies()
{
    QTemporaryDir dir;
    for (int i = 0; i < 300; ++i) {
        QImage p(40, 40, QImage::Format_RGB32);
        p.fill(QColor::fromHsv(i * 7 % 360, 200, 200));
        p.save(dir.filePath(QString::number(i) + ".png"));
    }
    Desk d;
    if (!d.open())
        return;
    const auto list = [&](int from) {
        d.wants.clear();
        for (int i = 0; i < 14; ++i) {
            const int n = from + i;
            Want w = d.word(1000 + n * 2, "Song " + QString::number(n), 560, 40 + 38.f * i);
            w.h = 40;
            w.w = w.w * 40 / Inks::height;
            d.wants.push_back(w);
            Want p;
            p.id = 1001 + n * 2;
            p.kind = Want::Picture;
            p.path = dir.filePath(QString::number(n % 300) + ".png");
            p.x = 510;
            p.y = w.y;
            p.w = p.h = 32;
            d.wants.push_back(p);
        }
    };
    for (int i = 0; i < 900; ++i) {
        list(i);
        d.run(1 / 60.);
        d.seen();
        for (const Want &w : d.wants)
            check(w.kind == Want::Picture || w.ink.layer >= 0, "no room for a word");
        // Two that are seen never share a layer.
        std::map<int, QString> layers;
        for (const auto &[id, t] : d.things.all())
            if (t.kind == Want::Word && !layers.emplace(t.ink.layer, QString::number(id)).second)
                check(false, "a word shows another one's letters");
        if (failed)
            break;
    }
    check(d.things.all().size() < 400, std::to_string(d.things.all().size()) + " things are left");
    d.close();
}

} // namespace

int main(int n, char **a)
{
    qputenv("QT_QPA_PLATFORM", "offscreen");
    QGuiApplication app(n, a);
    if (!card()) {
        std::puts("no graphics card with OpenGL ES 3 here");
        return 1;
    }
    for (const auto &[name, test] : {std::pair{"words", words}, {"comeAndGo", comeAndGo}, {"waits", waits}, {"water", water}, {"pictures", pictures}, {"flies", flies}}) {
        std::printf("%s\n", name);
        const int before = ::things();
        test();
        check(::things() == before, std::to_string(::things() - before) + " things are left on the card");
        for (GLenum e = glGetError(); e; e = glGetError())
            check(false, "the card says " + std::to_string(e));
    }
    std::puts(failed ? "failed" : "passed");
    return failed ? 1 : 0;
}
