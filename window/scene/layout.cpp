#include "layout.h"
#include "../world/folds.h"
#include <algorithm>
#include <cmath>
#include <utility>

using world::Box;
using world::ramp;

namespace {

struct Deck { int title = 23, titleLine = 29, least = 17, artist = 14, creditLine = 19, small = 11, side = 32, play = 40, gap = 5, sign = 17, volume = 106; };
enum class Form { Best, Beside, Below };

// In whole pixels, as it was.
Layout reflow(int w, int h, bool open, Form form)
{
    if (!open && form == Form::Best) {
        const Layout below = reflow(w, h, false, Form::Below);
        if (w < 480)
            return below;
        const Layout beside = reflow(w, h, false, Form::Beside);
        return beside.art.w * 1.15f >= below.art.w ? beside : below;
    }
    Layout l;
    Deck d;
    const auto box = [](int x, int y, int w, int h) { return Box{float(x), float(y), float(w), float(h)}; };
    const bool tiny = h < 440;
    const int edge = std::clamp(w / 23, 12, 72), top = std::clamp(h / 24, 9, 36), lineTop = 8, gear = tiny ? 32 : 39;
    int gearX = w - gear - 12, x, dw, titleX, titleW, titleY, ribbon, timeH, keyY, roof = 0;
    int px = 0, py = 0, pw = 0; // the page a list lies on
    l.folded = open && w < 720;
    l.beside = open ? !l.folded : form == Form::Beside;
    if (l.folded) {
        const int e = std::clamp(w / 28, 12, 24), side = std::clamp(std::min(w / 5, h / 8), 38, 104), y = tiny ? 10 : std::clamp(h / 28, 19, 30);
        l.art = box(e, y, side, side);
        x = e;
        dw = w - 2 * e;
        titleX = e + side - 1 + std::clamp(side / 4, 13, 25);
        const int cue = w >= 640 ? 142 : 32;
        titleW = (y <= lineTop + gear + 3 ? gearX - 2 - cue - 3 : w - e) - titleX - 25;
        d.title = std::clamp(std::min(titleW / 7, side / 2), 17, 34);
        d.least = 15;
        d.titleLine = d.title * 6 / 5;
        d.artist = tiny ? 11 : 14;
        d.creditLine = d.artist + 4;
        d.small = tiny ? 10 : 12;
        d.play = tiny ? 29 : 38;
        d.side = tiny ? 25 : 31;
        d.gap = tiny ? 3 : 6;
        d.sign = tiny ? 14 : 17;
        d.volume = std::clamp(dw / 3, 75, 142);
        titleY = y + std::max(0, (side - d.titleLine - d.creditLine) / 2);
        ribbon = tiny ? 16 : std::clamp(h / 15, 31, 56);
        timeH = d.small + 3;
        const int at = y + side + (tiny ? 4 : 9);
        l.line = box(x, at, dw, ribbon);
        keyY = at + ribbon + timeH + (tiny ? 0 : 3);
        px = e;
        py = keyY + d.play + (tiny ? 20 : 24);
        pw = dw;
        roof = titleY;
    } else {
        const int most = std::min(w - 2 * edge, 1900), gap = std::clamp(most / 10, 28, 190);
        int ox = (w - most) / 2, side = 0;
        if (l.beside && !open) {
            side = std::max(82, std::min({h * 69 / 100, w * 42 / 100, most - gap - 270, 900}));
            dw = std::clamp(most - side - gap, 120, 735);
            ox = (w - side - gap - dw) / 2;
            x = ox + side + gap;
            d.title = std::clamp(std::min({dw / 7, w / 17, h / 10}), 26, 84);
            d.play = std::clamp(std::min(w / 20, h / 10), 36, 74);
            d.side = std::clamp(dw / 12, 27, 45);
            ribbon = std::clamp(std::min(dw / 4, h / 7), 35, 138);
            l.art = box(ox, (h - side) / 2, side, side);
        } else if (open) { // the cover stays at its left edge and the list takes the column the words had
            const Layout home = reflow(w, h, false, Form::Best);
            const int between = std::clamp(most / 14, 39, 100), homeX = int(home.art.x), homeWords = int(home.title.x);
            dw = std::clamp(most * 38 / 100, 276, 640);
            if (home.beside) {
                dw = std::clamp(homeWords - 9 - between - homeX, 276, dw);
                ox = std::clamp(homeX, ox, std::max(ox, w - edge - 290 - between - dw));
            }
            x = ox;
            const int least = x + dw + between;
            px = home.beside ? std::max(least, std::min(homeWords - 9, w - edge - 440)) : least;
            py = lineTop + gear + (tiny ? 3 : 10);
            pw = std::min(735 + 18, w - edge + 9 - px);
            d.title = std::clamp(std::min(dw / 9, h / 17), 20, 47);
            d.play = std::clamp(h / 16, 32, 58);
            d.side = std::clamp(dw / 12, 26, 38);
            ribbon = std::clamp(h / 10, 26, 98);
            gearX = px + pw + 1 - gear;
            l.search = box(px, lineTop, pw - gear - 4, gear);
        } else {
            dw = std::min(w - 2 * edge, 540);
            x = (w - dw) / 2;
            d.title = std::clamp(std::min(dw / 11, h / 19), 18, 47);
            d.play = std::clamp(h / 14, 29, 60);
            d.side = std::clamp(dw / 12, 25, 39);
            ribbon = std::clamp(h / 10, 20, 104);
        }
        d.side = std::min(d.side, d.play);
        d.titleLine = d.title * 6 / 5;
        d.least = std::min(d.title, std::max(16, d.title / 2));
        d.artist = std::clamp(d.title * 43 / 100, 12, 25);
        d.creditLine = d.artist + 6;
        d.small = std::clamp(d.title / 4, 11, 15);
        timeH = d.small + 5;
        d.gap = std::clamp(dw / 47, 4, 14);
        d.sign = std::clamp(d.side * 5 / 9, 15, 24);
        d.volume = std::clamp(dw / 3, 78, 158);
        const int toRibbon = std::clamp(h / 78, 4, 15), toKeys = tiny ? 1 : 7, block = d.titleLine + d.creditLine + toRibbon + ribbon + timeH + toKeys + d.play;
        if (l.beside && !open) {
            titleY = (h - block) / 2;
            gearX = x + dw + 10 - gear;
            roof = lineTop + gear + 11;
        } else {
            const int deckGap = tiny ? 6 : std::clamp(h / 34, 12, 29), reserved = block + deckGap + 3 + 2 * (d.small + 5);
            side = std::clamp(h - 2 * top - reserved, 36, open ? dw : std::min(dw, 585));
            int y = std::max(top, (h - side - reserved) / 2);
            if (const int ax = x + (dw - side) / 2; !open && ax + side > gearX - 4 && y < lineTop + gear + 4) { // not under the line at the top
                const int cap = lineTop + gear + 6;
                side = std::min(side, std::max(36, h - cap - top - reserved));
                y = std::max(cap, (h - side - reserved) / 2);
            }
            l.art = box(open ? x : x + (dw - side) / 2, y, side, side);
            titleY = y + side + deckGap;
            roof = y + side + std::clamp(d.titleLine / 4, 4, 12);
        }
        titleX = x;
        titleW = dw - 32;
        const int at = titleY + d.titleLine + d.creditLine + toRibbon;
        l.line = box(x, at, dw, ribbon);
        keyY = at + ribbon + timeH + toKeys;
    }
    l.gear = box(gearX, lineTop, gear, gear);
    l.title = box(titleX, titleY, titleW, d.titleLine);
    l.artist = box(titleX, titleY + d.titleLine, titleW, d.creditLine);
    l.heart = box(titleX + titleW + 2, titleY, 23, d.titleLine + d.creditLine);
    const int times = int(l.line.y) + ribbon;
    l.elapsed = box(x, times, dw / 2, timeH);
    l.total = box(x + dw / 2, times, dw - dw / 2, timeH);
    int kx = x;
    const auto key = [&](int i, int left, int side) { l.signs[size_t(i)] = box(left, keyY + (d.play - side) / 2, side, side); };
    for (int i : {Layout::Back, Layout::Play, Layout::Forth}) {
        const int side = i == Layout::Play ? d.play : d.side;
        key(i, kx, side);
        kx += side + d.gap;
    }
    const int volume = std::min(d.volume, x + dw - kx - 2 * d.side - 8), lead = volume < 110 ? 22 : 28;
    l.volume = box(x + dw - volume, keyY + (d.play - 26) / 2, volume, 26);
    l.rail = box(x + dw - volume + lead, keyY + (d.play - 26) / 2 + 11, std::max(1, volume - lead), 3);
    const int air = std::clamp(x + dw - kx - volume - 2 * d.side - 8, 0, 14), repeat = x + dw - volume - 4 - air / 3 - d.side;
    key(Layout::Repeat, repeat, d.side);
    key(Layout::Shuffle, repeat - 2 - (air - air / 3) - d.side, d.side);
    l.note = box(x, keyY + d.play + 3, dw, d.small + 5);
    l.titleSize = float(d.title);
    l.leastTitle = float(d.least);
    l.artistSize = float(d.artist);
    l.small = float(d.small);
    l.sign = float(d.sign);
    l.room = float(roof);
    if (open) {
        const int head = tiny ? 26 : std::clamp(h / 22, 34, 46), y = l.folded ? py + head + (tiny ? 3 : 10) : py;
        if (l.folded) // the search lies above the list, as wide as it
            l.search = box(px, py, pw, head);
        l.narrow = pw - 9 < 520;
        l.rows = box(px, y, pw - 9, std::max(1, h - y));
        if (l.rows.h >= 225) {
            const float more = l.narrow ? 7 : 16;
            l.rows.y += more;
            l.rows.h -= more;
        }
    } else { // where there is room for it; alone a sign is enough
        const auto free = [&](const Box &r) {
            for (const Box *b : {&l.gear, &l.art, &l.title, &l.artist, &l.heart, &l.line, &l.note})
                if (r.x < b->x + b->w + 2 && b->x < r.x + r.w + 2 && r.y < b->y + b->h + 2 && b->y < r.y + r.h + 2)
                    return false;
            return r.x >= 0;
        };
        for (const int wide : {142, 32}) {
            for (const int left : {l.beside ? x - 9 : (w - wide) / 2, edge, gearX - 8 - wide})
                if (const Box cue = box(left, lineTop, wide, gear); l.search.w <= 1 && free(cue))
                    l.search = cue;
        }
        if (l.search.w <= 1)
            l.search = box(gearX - 34, lineTop, 32, gear);
    }
    l.wideSearch = l.search.w > 45;
    return l;
}

} // namespace

Layout layoutOf(float w, float h, bool home, float scale)
{
    const float s = std::max(scale, std::min(w / 1902, h / 1062));
    Layout l = reflow(int(w / s), int(h / s), !home, Form::Best);
    l.w = w;
    l.h = h;
    l.s = s;
    l.k = std::clamp(std::min(w / 1902, h / 1062) * (l.folded ? 1.6f : 1), .6f * scale, s);
    for (Box *b : {&l.art, &l.title, &l.artist, &l.heart, &l.line, &l.elapsed, &l.total, &l.signs[0], &l.signs[1], &l.signs[2], &l.signs[3], &l.signs[4], &l.volume, &l.rail, &l.note, &l.search, &l.gear, &l.rows}) {
        b->x *= s;
        b->y *= s;
        b->w *= s;
        b->h *= s;
    }
    for (float *v : {&l.titleSize, &l.leastTitle, &l.artistSize, &l.small, &l.sign, &l.room})
        *v *= s;
    // Below the song four lines of it, above a title of two lines two, beside each other the widest pair.
    l.threads = home && l.beside && l.line.w >= 440 * s && l.h - 30 * s - (l.note.y + l.note.h + 24 * s) >= 3 * 30 * s && l.title.y + l.title.h - 2.3f * l.titleSize - (l.gear.y + l.gear.h + 36 * s) >= 30 * s;
    l.bends = !home && l.h - l.rows.y > (206 + 380 + 190) * l.k;
    return l;
}

namespace {

// Hardly anything changes near the one in hand, and then more and more: as a bell, or steeply, each step by as much again.
float into(float away, float far, bool steep)
{
    const float x = std::abs(away) / far;
    return steep ? std::expm1(4.2f * std::min(1.f, x)) / std::expm1(4.2f) : 1 - std::exp(-std::pow(x, 2.6f));
}
double opens(double d)
{
    const auto s = [](double r, double x) {
        x = std::clamp((x + r) / (2 * r), 0., 1.);
        return x * x * (3 - 2 * x);
    };
    return .76 * s(1.16, d) + .24 * s(2.2, d);
}

} // namespace

void Ladder::set(float pitch, float more, float up, float down, float step, bool steep)
{
    pitch_ = pitch;
    more_ = more;
    const bool same = std::exchange(steep_, steep) == steep;
    for (const auto &[side, far] : {std::pair{&up_, up}, {&down_, down}}) {
        if (same && side->far == far && side->step == step)
            continue;
        side->far = far;
        side->step = step;
        for (size_t i = 1; i < side->way.size(); ++i)
            side->way[i] = side->way[i - 1] + step * (1 - .62f * into(side->way[i - 1], far, steep));
    }
}

float Ladder::deep(float y) const { return into(y, y < 0 ? up_.far : down_.far, steep_); }

float Ladder::at(double away) const
{
    const double y = away * pitch_ + more_ * (opens(away - .5) + opens(away + .5) - 1);
    const Side &side = y < 0 ? up_ : down_;
    const double a = std::abs(y) / side.step;
    const size_t i = size_t(std::min(a, double(side.way.size() - 2)));
    const double to = side.way[i] + (side.way[i + 1] - side.way[i]) * (a - double(i));
    return float(y < 0 ? -to : to);
}

float smaller(float deep) { return 1 - .34f * deep; }
float opened(double away) { return 1 - ramp(0, 1.3f, float(std::abs(away))); }

Dive diveOf(const Layout &l, double further, bool heading)
{
    Dive d;
    const float s = l.s, top = l.rows.y, high = l.rows.h;
    const bool flat = high < 330 * s; // no room for a large heading
    d.unit = std::clamp(std::min(high / (987 * s), l.rows.w / (700 * s)), .5f, 1.15f) * s;
    d.open = flat && heading ? 1 : ramp(0, 4, float(further));
    d.focus = top + high * (heading ? .33f + .14f * d.open : .157f + .273f * d.open);
    if (flat)
        d.focus = std::max(d.focus, top + (heading ? 92 : 44) * s);
    d.words = l.rows.x + (l.narrow ? 66 : 120) * s;
    d.cover = d.words - (l.narrow ? 12 : 30) * s;
    d.right = l.rows.x + l.rows.w;
    d.name = (75 + (43 - 75) * d.open) * d.unit;
    d.about = std::min(top + d.unit * (199 + (68 - 199) * d.open), d.focus - 58 * s); // the row in hand begins below it
    d.base = d.about - 26 * d.unit;
    d.signs = d.base - .35f * std::max(d.name, 34 * d.unit);
    return d;
}

Chart chartOf(const Layout &l, int lines)
{
    const float s = l.s, gaps = float(std::max(1, lines - 1)), large = l.narrow ? 18 : 23;
    Chart a;
    a.first = l.rows.y + (l.folded ? 30 : 62) * s;
    a.last = l.h - 24 * s;
    a.apart = std::floor(std::min((a.last - a.first) / gaps, 1.7f * large * s)); // on whole pixels, or they look uneven
    if (a.apart < 22.2f * s) { // too close to be read
        a.apart = std::round(32 * s);
        a.last = l.h - 40 * s; // the next one shows that there is more
        a.over = std::max(0.f, gaps * a.apart - (a.last - a.first));
    }
    a.size = std::min(a.apart / s / 1.58f, large) * s;
    return a;
}

Berth bend(const Layout &l, double away)
{
    const float k = l.k, r = std::abs(float(away)), large = 250 * k, usual = 134 * k;
    const float x0 = l.rows.x + 128 * k, y0 = l.rows.y + 206 * k, y1 = std::max(y0 + 250 * k, std::min(y0 + 520 * k, l.h - 190 * k));
    const float radius = (y1 - y0) / 2, turn = std::max(x0 + 60 * k, l.rows.x + l.rows.w - radius - 48 * k);
    const float d = (r * 184 + 116 * (1 - std::exp(-r * r * .9f))) * k, near = std::exp(-r * r * 1.1f), sway = 20 * k * std::sin(d / (150 * k)) * (1 - near);
    Berth b;
    b.side = usual + (large - usual) * near;
    if (away < 0) {
        b.x = x0 - d * .9f;
        b.y = y0 - d * .16f;
        b.deep = std::min(.95f, r * .62f);
        b.show = 1 - ramp(1.2f, 2.4f, r);
        return b;
    }
    // Further apart in the bend, where one lies above the next with its name between.
    const float pi = 3.14159265f, straight = turn - x0, arc = pi * radius * .76f;
    if (d < straight) {
        b.x = x0 + d;
        b.y = y0 + sway;
    } else if (d < straight + arc) {
        const float a = pi * (d - straight) / arc;
        b.x = turn + std::sin(a) * (radius + sway * .4f);
        b.y = y0 + radius - std::cos(a) * (radius + sway * .4f);
    } else {
        b.x = turn - (d - straight - arc);
        b.y = y1 + sway;
    }
    b.deep = std::min(.93f, 1 - std::exp(-std::pow(r / 11, 1.7f)));
    b.side *= 1 - .28f * b.deep;
    b.show = ramp(l.rows.x - 60 * k, l.rows.x + 60 * k, b.x);
    return b;
}

Layout playlists(float w, float h, float scale)
{
    Layout l;
    l.w = w;
    l.h = h;
    l.s = std::min({std::max(scale, std::min(w / 1902, h / 1062)), w / 400, h / 275});
    l.k = std::clamp(std::min(w / 1280, h / 720), .6f * l.s, 1.5f * l.s);
    l.beside = l.bends = false;
    const float s = l.s, u = l.k, e = 44 * u, right = w - e;
    l.narrow = w < 850 * s;
    l.search = {e, 10 * s, std::min(420 * s, w - 2 * e - 52 * s), 34 * s};
    l.gear = {right - 32 * s, 10 * s, 32 * s, 34 * s};
    // At small sizes put the transport and volume under the names and seek,
    // keeping finger targets large enough for each independently.
    const bool two = l.narrow;
    const float unit = two ? s : std::max(u, .85f * s);
    const float y = h - (two ? 93 * s : 78 * unit), side = (two ? 54 : 92) * unit;
    const float keys = two ? h - 36 * s : y;
    const float v = right - (two ? std::min(144 * s, w * .27f) : 128 * unit);
    const float stop = v - 84 * unit;
    const float start = e + side + (two ? 16 : 24) * unit;
    const float title = two ? std::min(.34f * w, w - start - e - 160 * s) : std::min(.24f * w, 270 * unit);
    l.art = {e, y - side / 2, side, side};
    l.title = {start, y - 28 * unit, title, 30 * unit};
    l.artist = {start, y + 3 * unit, title, 21 * unit};
    l.heart = {start + title + 7 * unit, y - 24 * unit, 22 * unit, 48 * unit};
    l.titleSize = (two ? 20 : 25) * unit;
    l.artistSize = std::max(12 * s, 14 * unit);
    l.leastTitle = 15 * unit;
    l.small = std::max(10 * s, 11 * unit);
    l.sign = 15 * unit;
    l.room = l.title.y;
    const float b = two ? e : l.heart.x + 52 * unit;
    l.signs[Layout::Back] = {b, keys - 16 * unit, 32 * unit, 32 * unit};
    l.signs[Layout::Play] = {b + 40 * unit, keys - 22 * unit, 44 * unit, 44 * unit};
    l.signs[Layout::Forth] = {b + 92 * unit, keys - 16 * unit, 32 * unit, 32 * unit};
    l.signs[Layout::Shuffle] = {stop, keys - 15 * unit, 30 * unit, 30 * unit};
    l.signs[Layout::Repeat] = {v - 44 * unit, keys - 15 * unit, 30 * unit, 30 * unit};
    l.volume = {v, keys - 13 * unit, right - v, 26 * unit};
    l.rail = {v + 28 * s, keys - 1.5f * s, right - v - 28 * s, 3 * s};
    const float a = two ? l.heart.x + 45 * s : b + 150 * unit;
    const float length = (two ? right : stop - 26 * unit) - a;
    l.line = {a, y - 27 * unit, length, (two ? 36 : 46) * unit};
    l.elapsed = {a, y + (two ? 11 : 23) * unit, length / 2, 14 * unit};
    l.total = {a + length / 2, l.elapsed.y, length / 2, l.elapsed.h};
    l.note = two ? Box{e, h - 15 * s, w - 2 * e, 14 * s} : Box{start, y + 29 * unit, a - start - 8 * s, 16 * unit};
    const float top = 48 * s;
    l.rows = {e, top, w - 2 * e, l.art.y - top - 8 * s};
    return l;
}
