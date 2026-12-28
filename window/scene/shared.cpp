#include "shared.h"
#include <QPainter>
#include <algorithm>
#include <cmath>

// Letters are painted as large as they are shown wherever that goes, so that they are sharp. face: how large they are painted;
// room: how wide they may get, as painted; scale: how large that is shown. y: the line's middle.
Want &Shared::line(int64_t id, const QString &text, Face face, float x, float y, float room, float scale, float deep, float show)
{
    qreal most = room;
    scale *= float(fitted(face, most));
    room = float(most);
    const float size = float(face.size);
    Want w;
    w.id = id;
    w.ink = things_.inks.get("t" + num(size) + num(room) + num(float(face.kind)) + num(float(face.weight)) + num(float(face.spread) * 1000) + (face.italic ? "i" : "") + text, [&](QPainter &p) { return letters(p, text, 2, Inks::height / 2. + lower(face), face, room); });
    w.x = std::round(x) - 2 * scale;
    w.y = scale == 1 ? std::round(y) : y;
    w.w = w.ink.w * scale;
    w.h = Inks::height * scale;
    w.letters = 1.4f * size * scale;
    w.deep = deep;
    w.show = show;
    w.over = 1;
    tint(w, ink_);
    return wants_.emplace_back(w);
}

// Whose it is and, smaller and quieter after it, which version.
Want &Shared::byline(int64_t id, const Player::Song &s, Face face, float x, float y, float room, float scale, float deep, float show)
{
    if (s.version.isEmpty() || s.artist.isEmpty())
        return line(id, s.artist + s.version, face, x, y, room, scale, deep, show);
    qreal most = room;
    scale *= float(fitted(face, most)); // drawn in whole pixels, as line does it
    room = float(most);
    Want &w = line(id, {}, face, x, y, room, scale, deep, show);
    w.ink = things_.inks.get("b" + num(float(face.size)) + num(room) + num(float(face.kind)) + s.artist + '\n' + s.version, [&](QPainter &p) {
        Face less = face;
        less.size = std::round(std::max(8., face.size * .87));
        const qreal gap = face.size * .75, base = Inks::height / 2. + lower(face), needs = std::min(wide(s.version, less) + 1, std::max(room * .6, room - gap - wide(s.artist, face)));
        const qreal to = letters(p, s.artist, 2, base, face, room - gap - needs);
        return letters(p, s.version, to + gap, base, less, needs, .82);
    });
    w.w = w.ink.w * scale;
    return w;
}

// x, y: its middle; size: of the square it lies in.
Want &Shared::sign(int64_t id, signs::Sign what, float x, float y, float size, float show)
{
    const float box = std::clamp(std::round(size), 10.f, 88.f), scale = size / box;
    Want w;
    w.id = id;
    w.ink = things_.inks.get("s" + num(box) + num(float(what)), [&](QPainter &p) {
        p.translate(box / 2 + 8, Inks::height / 2.);
        p.scale(box / 24, box / 24);
        p.translate(-12, -12);
        p.fillPath(signs::path(what), Qt::white);
        return box + 8;
    });
    w.w = w.ink.w * scale;
    w.h = Inks::height * scale;
    w.x = std::round(x - w.w / 2);
    w.y = std::round(y);
    w.letters = size * .8f;
    w.show = show;
    w.over = 1;
    w.swell = .10f;
    tint(w, ink_);
    return wants_.emplace_back(w);
}

// x, y: its middle. Its picture is asked for once it has stayed a moment, not while a list flies by.
Want &Shared::cover(int64_t id, const QString &song, float x, float y, float side, float deep, float show)
{
    Want w;
    w.id = id;
    w.kind = Want::Picture;
    w.path = player_.cover(song, false);
    if (w.path.isEmpty()) {
        auto &[from, last] = stays_[song];
        if (time_ - last > .1)
            from = time_;
        last = time_;
        if (time_ - from >= .12)
            player_.cover(song);
        if (stays_.size() > 2000)
            stays_.clear();
    }
    w.seed = uint32_t(qHash(song, 0)) * 2654435761u;
    w.x = x - side / 2;
    w.y = y;
    w.w = w.h = side;
    w.deep = deep;
    w.show = show;
    w.edge = 210 * l_.s;
    return wants_.emplace_back(w);
}

// A plain stroke.
Want &Shared::bar(int64_t id, float x, float y, float w_, float h_)
{
    Want w;
    w.id = id;
    w.ink = things_.inks.get("|", [](QPainter &p) {
        p.fillRect(QRectF(0, 0, Inks::width, Inks::height), Qt::white);
        return 40.;
    });
    w.x = x;
    w.y = y + h_ / 2;
    w.w = w_;
    w.h = h_;
    w.letters = 1;
    w.swell = 0;
    tint(w, ink_);
    w.over = 2;
    return wants_.emplace_back(w);
}

void Shared::spot(const Want &w, Act act, int n, const QString &name, const world::Box &box) { spots_.push_back({w.id, act, n, 0, box, name}); }

QString named(const Player::Song &s)
{
    QStringList all{s.title, s.version, s.artist};
    all.removeAll(QString());
    return all.join(", ");
}
