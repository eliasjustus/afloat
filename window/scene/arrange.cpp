// Where everything lies, said anew for every picture. The numbers are those of the player before Afloat.
#include "ids.h"
#include "scene.h"
#include <QPainter>
#include <algorithm>
#include <cmath>

using world::Box;
using world::ease;
using world::ramp;

namespace {

constexpr float titleEnd = 15; // of a title's last line, for the small sign after it

// The first of these that has the room, or the last.
QString fitting(const QStringList &all, const Face &face, float room)
{
    const auto fits = std::find_if(all.begin(), all.end(), [&](const QString &t) { return float(wide(t, face)) + 3 <= room; });
    return fits == all.end() ? all.value(all.size() - 1) : *fits;
}
} // namespace

// In as many lines as it takes, up to six; a question is read to its end where there is room for it.
float Scene::quietly(const QString &text, bool tight, float below)
{
    const float s = l_.s, size = (tight ? 14 : l_.narrow ? 17 : 21) * s, x = dive_.words, room = std::min((tight ? 760 : 640) * s, l_.w - x - 12 * s);
    const float y = l_.rows.h < 330 * s ? l_.rows.y + (tight ? 10 : 24) * s : l_.rows.y + l_.rows.h * .157f;
    const bool headed = place_ == Place::Likes || place_ == Place::Inside; // where else it says how many songs there are
    const float pitch = size * (tight ? 1.36f : 1.5f);
    const int lines = below > 0 ? std::clamp(int((l_.h - below - y) / pitch), 1, 12) : 6;
    return broad(text, size, x, headed ? std::max(y, dive_.about + size * .35f) : y, room, pitch, lines);
}

float Scene::broad(const QString &text, float size, float x, float y, float room, float pitch, int most, int64_t id)
{
    QString rest = text;
    for (int i = 0; i < most && !rest.isEmpty(); ++i, y += pitch) {
        const QString part = i == most - 1 ? rest : rest.left(broken(rest, plain(size), room));
        rest = rest.mid(part.size());
        line(id ? id + i : i ? noteMoreId + i : noteId, part, plain(size), x, y, room, 1, 0, .9f);
    }
    return y;
}

bool Scene::leads(Act what) { return what == Act::Add || what == Act::SignIn || what == Act::Pasted || what == Act::Folder || what == Act::Take || what == Act::Pick || what == Act::GoOn || what == Act::Again || what == Act::TurnOn || what == Act::AddAll || what == Act::Ask; }

float Scene::press(int n, const Offer &o, float x, float y, bool tight)
{
    const float s = l_.s;
    const Look look = o.look != Look::Usual ? o.look : leads(o.act) ? Look::First : Look::Link;
    const bool button = look != Look::Link, filled = look == Look::First, held = over_ == whoId + n || offered_ == n;
    std::array<float, 3> light = colour_;
    if (filled && held)
        for (float &c : light)
            c += (1 - c) * .35f;
    const Face face = plain((button ? tight ? 15 : 18 : tight ? 14 : 16) * s, button ? 600 : 400);
    const float words = float(wide(o.text, face)) + 4, high = (tight ? button ? 30 : 22 : 46) * s, side = button ? (tight ? 16 : 24) * s : 0, w = std::min(words + 2 * side, l_.w - x - 12 * s);
    const float fits = std::min(1.f, (w - 2 * side) / words);
    Want &t = line(pressId + n, o.text, face, x + side + (button ? 2 * s : 0), y, 1000, fits);
    if (button)
        t.over = 2;
    if (filled) {
        const auto lin = [](float c) { return c <= .04045f ? c / 12.92f : std::pow((c + .055f) / 1.055f, 2.4f); };
        const float bright = .2126f * lin(light[0]) + .7152f * lin(light[1]) + .0722f * lin(light[2]);
        tint(t, bright > .185f ? std::array{.06f, .05f, .08f} : std::array{1.f, 1.f, 1.f}); // whichever is read better there
    } else if (held)
        tint(t, colour_);
    t.quick = 9;
    t.swell = button ? .05f : 0;
    Want p;
    p.id = whoId + n;
    const float drawn = std::min({1.f, 100 / high, 1000 / w}), wd = w * drawn, hd = button ? high * drawn : std::max(1.f, std::round((held ? 2 : 1) * s * drawn));
    p.ink = things_.inks.get((filled ? "p" : button ? "r" : "u") + num(wd) + num(hd), [&](QPainter &q) {
        q.setRenderHint(QPainter::Antialiasing);
        q.setPen(Qt::NoPen);
        q.setBrush(Qt::white);
        const qreal r = button ? hd / 2. : 0, edge = filled ? 0 : button ? 1.6 * s * drawn : 0;
        if (edge > 0) {
            q.setPen(QPen(Qt::white, edge));
            q.setBrush(QColor(255, 255, 255, 16));
        }
        q.drawRoundedRect(QRectF(2, Inks::height / 2. - hd / 2., wd, hd).adjusted(edge / 2, edge / 2, -edge / 2, -edge / 2), r, r);
        return wd + 4.;
    });
    p.x = std::round(x) - 2 / drawn;
    p.y = button ? std::round(y) : std::round(y + face.size * .72f * fits);
    p.w = p.ink.w / drawn;
    p.h = Inks::height / drawn;
    p.letters = high;
    p.over = 1;
    p.quick = 9;
    p.swell = t.swell;
    p.show = button || held ? 1 : .5f;
    tint(p, button ? light : held ? colour_ : ink_);
    wants_.push_back(p);
    const float round = button ? 0 : 10 * s;
    spot(p, o.act, o.n, o.text, {x - round, y - high / 2, w + 2 * round, high});
    return x + w;
}

// What there is to say on a source's page and to press below it: one thing large, and before an offer what it is for.
float Scene::offers(const QString &large, const QString &about, const std::vector<Offer> &all, bool tight, bool draws)
{
    const float s = l_.s, x = dive_.words, size = (tight ? 14 : l_.narrow ? 17 : 21) * s, pitch = size * (tight ? 1.36f : 1.5f), room = std::min((tight ? 760 : 640) * s, l_.w - x - 12 * s);
    const float high = (tight ? 27 : 46) * s, gap = (tight ? large.isEmpty() ? 16 : about.isEmpty() ? 14 : 10 : 34) * s;
    float y = l_.rows.h < 330 * s ? l_.rows.y + (tight ? 10 : 24) * s : l_.rows.y + l_.rows.h * .157f, end = y;
    int used = !large.isEmpty() && about.isEmpty(); // lines; the first one is what the page says
    const auto says = [&](const QString &text) {
        const float under = all.empty() ? 0 : gap + high * .5f; // what there is to press stays in the view, however much there is to say
        const int most = std::min(10, used + (draws ? std::max(1, int((l_.h - under - y) / pitch)) : 10));
        for (QString rest = text; !rest.isEmpty() && used < most; y += pitch) {
            const QString part = used == most - 1 ? rest : rest.left(broken(rest, plain(size), room));
            rest = rest.mid(part.size());
            if (draws)
                line(used ? noteMoreId + used : noteId, part, plain(size), x, y, room, 1, 0, .9f);
            ++used;
            end = y + pitch * .5f;
        }
    };
    const auto reads = [&](int64_t id, float top, const QString &text, int before = 0) { // for whoever hears it, before that offer
        if (draws && !text.isEmpty())
            spots_.push_back({id, Act::None, before, 0, {x, top, l_.w - x, end - top}, text});
    };
    if (!large.isEmpty()) {
        const float big = (tight ? 19 : l_.narrow ? 25 : 34) * s;
        if (draws)
            line(largeId, large, serif(big), x, y, 1000 * s, std::min(1.f, room / (float(wide(large, serif(big))) + 4)));
        end = y + big * .7f;
        y += big * .7f + (tight ? 2 : 10) * s + size * .7f;
    }
    if (about.isEmpty())
        y -= size * .7f + (tight ? 2 : 10) * s;
    else
        says(about);
    reads(noteId, l_.rows.y, (large + ' ' + about).trimmed());
    y += gap;
    float at = x;
    for (size_t i = 0; i < all.size(); ++i) {
        const Offer &o = all[i];
        const bool button = o.look == Look::First || o.look == Look::Second || (o.look == Look::Usual && leads(o.act)), turns = o.act == Act::TurnOff || o.act == Act::TurnOn;
        const float w = float(wide(o.text, plain((button ? tight ? 15 : 18 : tight ? 14 : 16) * s, button ? 600 : 400))) + 4 + (button ? tight ? 32 : 48 : 0) * s;
        if (i && !o.before.isEmpty()) {
            y += high * .5f + (tight ? 4 : 18) * s + size * .7f;
            const float top = y - pitch * .5f;
            const int64_t id = used ? noteMoreId + used : noteId;
            says(o.before);
            reads(id, top, o.before, int(i));
            y += (tight ? 8 : 24) * s, at = x;
        } else if (i && (at + w > l_.w - 12 * s || (!tight && (place_ != Place::Who || button || turns)))) // side by side where they belong together, or where it is low
            y += high + (button || (!tight && i == 1 && leads(all[0].act)) ? 8 * s : 0), at = x;
        if (draws)
            press(int(i), o, at, y, tight);
        at += w + 24 * s;
        end = y + high * .5f;
    }
    return end;
}

// The covers of the likes, on the water below what there is to read, as far as the wave that brings them has come.
void Scene::swim(float from)
{
    // Before the first song from side to side, where they have room between the sources and what is said at the lower left; else below the page alone.
    const float s = l_.s;
    float top = from;
    for (const Spot &p : spots_)
        if (p.act == Act::Origin)
            top = std::max(top, p.box.y + p.box.h);
    const bool all_ = turn_.key.isEmpty() && l_.beside && l_.raised && l_.note.y - top - 4 * s > 110 * s;
    const float floor_ = all_ ? l_.note.y + 10 * s : l_.h, room = floor_ - (all_ ? top : from) - 14 * s, side = std::min(150 * s, room * .74f), left = all_ || l_.folded ? 0 : dive_.words, wide_ = l_.w - left;
    if (side < 54 * s)
        return;
    const QStringList &all = player_.likes();
    const int most = std::min(20, int(wide_ / (side * .9f)) + 1);
    const float step = wide_ / (float(most) - .4f), level = floor_ - 14 * s - side * .56f - 4 * s - std::max(0.f, room - side * 1.15f) * .45f, t = still ? 0 : float(std::fmod(time_, 10000));
    for (int i = 0; i < std::min(most, int(all.size())); ++i) {
        const bool far = i % 2;
        const float x = left + step * (float(i) + .42f), n = float(i);
        if (x > front_)
            break;
        Want &c = cover(afloatId + i, all[i], x, level + (far ? -.12f : .06f) * side + 4 * s * std::sin(t * .8f + n * 1.7f), side * (far ? .76f : 1), far ? .22f : .06f, 1);
        if (c.path.isEmpty() && front_ < 1e8f) { // what the wave brings has a picture
            wants_.pop_back();
            continue;
        }
        c.over = far ? -2 : -1;
        // One that lies behind is pressed where it is seen: between those before it.
        const float a = std::max(0.f, far ? std::max(c.x, x - step + side / 2) : c.x), b = std::min(float(l_.w), far && i + 1 < std::min(most, int(all.size())) ? std::min(c.x + c.w, x + step - side / 2) : c.x + c.w);
        if (b > a)
            spot(c, Act::Liked, i, "Play " + named(player_.song(all[i])), {a, c.y - c.h / 2, b - a, c.h});
    }
}

// Something to press that is said in words.
void Scene::offer(Act what, const QString &text, float x, float y, float wait, int64_t id, float most)
{
    const float s = l_.s, size = std::min(l_.narrow ? 24.f : 32.f, most) * s;
    Want &w = line(id ? id : offerId, text, serif(size), x, y, 1000, std::min(1.f, (l_.w - x - 16 * s) / float(wide(text, serif(size)) + 4)));
    w.quick = 9;
    w.wait = wait;
    w.swell = .06f;
    tint(w, colour_);
    spot(w, what, 0, text, {x - 14 * s, y - size * .8f, std::min(w.w + 28 * s, l_.w - x + 14 * s), size * 1.6f});
}

void Scene::arrange()
{
    wants_.clear();
    spots_.clear();
    const double free = 4 * std::abs(scroll_ - easedAt_); // what was held is let go within a row
    easedAt_ = scroll_;
    eased_ -= std::clamp(eased_, -free, free);
    further_ = std::clamp(std::clamp(lineOf(scroll_), 0., 4.) + eased_, 0., 4.);
    dive_ = diveOf(l_, onBend() ? 9 : further_, place_ == Place::Likes || place_ == Place::Inside);
    arrangeSong();
    peeks_.arrange(beside(), gone_.isEmpty() && !warns() && time_ - saidAt_ > 2.4 + said_.size() * .03);
    arrangeTop();
    if (turn_.key.isEmpty() && (starting() || l_.raised))
        arrangeNames();
    if (streams())
        arrangeSources();
    else if (!atHome()) {
        arrangeHeading();
        arrangeNotes();
        arrangeRows();
    } else if (inSong())
        arrangeSettings();
    if (place_ == Place::Home) // the settings need its room
        sung_.arrange();

    for (const Flying &g : flying_) { // to the song that plays: behind it they wait
        const float t = float(std::min(1., (time_ - g.at) / .62)), e = ease(t), toX = source_.x + source_.w * .5f, toY = middle(source_);
        Want &w = cover(g.id, g.key, g.x + (toX - g.x) * e, g.y + (toY - g.y) * e - 90 * l_.k * std::sin(3.1416f * e) * (1 - e), g.side * (1 - .5f * e), .55f * e * e);
        w.quick = 60;
        w.over = 2;
    }
    const float size = std::max(l_.small, 12 * l_.s), room = std::min(l_.note.w * (l_.beside ? 1.3f : 1), l_.w - l_.note.x - 8 * l_.s);
    if (!gone_.isEmpty())
        line(goneId, gone_, plain(size, 500), l_.note.x, middle(l_.note), room);
    else if (warns()) {
        const QString text = "This is as loud as is safe for your ears. Allow more?";
        const Face face = plain(size, 500);
        Want &w = line(offerId + 2, text, face, l_.note.x, middle(l_.note), 1000, std::min(1.f, room / float(wide(text, face) + 6)));
        w.quick = 9;
        w.swell = .04f;
        tint(w, colour_);
        spot(w, Act::Louder, 0, text, {l_.note.x - 8 * l_.s, middle(l_.note) - 15 * l_.s, w.w + 16 * l_.s, 30 * l_.s});
    } else if (time_ - saidAt_ < 2.4 + said_.size() * .03)
        line(saidId + sayings_ % 90, said_, plain(size, 500), l_.note.x, middle(l_.note), room).quick = 9;
    else if (bottle_.offered()) { // once the reason was there to read
        const QString text = "A song couldn't be played. Tell us about it";
        const Face face = plain(size, 500);
        Want &w = line(bottleId + 5, text, face, l_.note.x, middle(l_.note), 1000, std::min(1.f, room / float(wide(text, face) + 6)));
        w.quick = 9;
        w.swell = .04f;
        tint(w, colour_);
        spot(w, Act::Bottle, 2, text, {l_.note.x - 8 * l_.s, middle(l_.note) - 15 * l_.s, w.w + 16 * l_.s, 30 * l_.s});
    } else if (const Player::Now &now = player_.now(); now.waiting && !now.note.isEmpty()) // as long as one waits it says for what
        line(waitsId, now.note.simplified(), plain(size, 500), l_.note.x, middle(l_.note), room).quick = 9;
    else if (const QString far = readSoFar(); !far.isEmpty()) {
        Want &w = line(readsId, far, plain(size), l_.note.x, middle(l_.note), room, 1, 0, .8f);
        w.quick = 100; // the number changes in its place
    } else if (now.guess && place_ == Place::Home && here()) { // it was found by its name
        const QString text = "Not this song?";
        Want &w = line(wrongId, text, plain(size), l_.note.x, middle(l_.note), room, 1, 0, .7f);
        w.swell = .04f;
        spot(w, Act::Wrong, 0, "This isn't the right song: look for another", {l_.note.x - 8 * l_.s, middle(l_.note) - 15 * l_.s, w.w + 16 * l_.s, 30 * l_.s});
    } else if (!streams() && (place_ == Place::Sources || (starting() && rows_.size() < 2))) { // else it stands by them
        QString all = goesTo();
        const float most = l_.w - l_.note.x - 8 * l_.s;
        if (float(wide(all, plain(size))) * .85f > most)
            all = QString("What you search for goes to %1 sources.").arg(std::count_if(player_.sources().begin(), player_.sources().end(), [](const Player::Source &o) { return o.asked; }));
        line(noteId, all, plain(size), l_.note.x, middle(l_.note), 1000, std::min(1.f, most / float(wide(all, plain(size)) + 4)), 0, quiet);
        spots_.push_back({noteId, Act::None, 0, 0, {l_.note.x, middle(l_.note) - size, most, 2 * size}, goesTo()}); // for whoever hears it
    }
    bottle_.arrange();
}

// As large as it goes on one line, and on two where it would get small. It is cut only where the smallest letters are too large.
Scene::Heading Scene::heading(const QString &title) const
{
    static constexpr float spread = .035f;
    const float s = l_.s, room = l_.title.w - titleEnd * s, least = std::max(l_.leastTitle, l_.artistSize + 2 * s), usual = l_.titleSize;
    Heading h{title, l_.title, usual, title.size()};
    const auto shrinks = [&](float from, float to, auto fits) {
        for (float size = from; size >= to; size -= s)
            if (fits(size)) {
                h.size = size;
                return true;
            }
        return false;
    };
    const auto one = [&](float size) { return whole(title, serif(size, spread), room); };
    if (shrinks(usual, std::max(least, usual * .71f), one))
        return h;
    const float bottom = l_.title.y + l_.title.h, high = std::min(l_.title.h, (bottom - l_.room) / 2);
    if (high >= 21 * s && 2 * high >= l_.title.h) {
        const float large = std::min(std::max(least, usual * .91f), high * .8f);
        h.lines = 2;
        const auto two = [&](float size) {
            h.split = broken(title, serif(size, spread), l_.title.w);
            return whole(title.mid(h.split).trimmed(), serif(size, spread), room);
        };
        if (!shrinks(large, least, two))
            two(h.size = least);
        if (h.split >= title.size()) { // on one line but for the sign after it, which would stand below alone
            if (const Heading was = h; shrinks(h.size, least, one)) {
                h.lines = 1;
                h.box = l_.title;
            } else
                h = was, h.split = broken(title, serif(h.size, spread), room);
        }
        if (h.lines == 2) {
            h.box.h = 2 * std::min(high, h.size * 1.24f);
            h.box.y = bottom - h.box.h;
        }
        return h;
    }
    if (!shrinks(usual, least, one))
        h.size = least;
    return h;
}

// The song that plays: its cover, its names, its line and the signs under it.
void Scene::arrangeSong()
{
    const bool home = atHome(), none = turn_.key.isEmpty();
    const Player::Song &song = player_.song(turn_.key);
    const Player::Now &now = player_.now();
    const bool plays = now.playing || now.waiting;
    const float s = l_.s, awake = here() ? 1 : 0;
    const int64_t there = home ? 0 : aside;
    const float after = (home ? .10f : .30f) + (time_ - landing_ < .7 ? .16f : 0);

    if (!none) {
        Want &c = cover(coverId + songs_ % 90, turn_.key, source_.x + source_.w / 2, middle(source_), source_.w, 0);
        c.quick = 7.5f;
        c.shine = plays ? 1 : .74f;
        c.swell = 0;
        c.rise = 0;
        c.over = turn_.flown ? 0 : 2;
        home ? spot(c, Act::Go, int(Place::Next), "Up next", source_) : spot(c, Act::Up, 0, "Back to the song", source_);
    }

    if (starting())
        return arrangeStart();
    if (none && l_.raised) // where it may come from lies there
        return;

    const int64_t names = titleId + (songs_ * 8 + (home ? 0 : 4)) % 2900;
    const QString title = none ? "Afloat" : song.title.left(400).simplified();
    if (head_.text != title || head_.of != std::pair{l_.w, l_.h} || head_.home != home) {
        head_ = heading(title);
        head_.of = {l_.w, l_.h};
        head_.home = home;
    }
    const float high = head_.box.h / float(head_.lines);
    float end = 0, y = 0;
    for (int i = 0; i < head_.lines; ++i) {
        const bool last = i == head_.lines - 1;
        y = head_.box.y + high * (float(i) + .5f);
        Want &t = line(names + (i ? 2 : 0), head_.lines == 1 ? title : i ? title.mid(head_.split).trimmed() : title.left(head_.split).trimmed(), serif(head_.size, .035f), l_.title.x, y, l_.title.w - (last ? titleEnd * s : 0));
        t.quick = 9;
        t.wait = after;
        t.swell = 0;
        end = t.x + t.w;
        if (none)
            spot(t, Act::Up, 0, "Back to the start", {l_.title.x - 8 * s, head_.box.y, std::min(t.w + 16 * s, l_.title.w), head_.box.h});
        else if (!i)
            spot(t, Act::Go, int(Place::Words), "Words", {l_.title.x, head_.box.y, l_.title.w, head_.box.h + (song.by.isEmpty() ? l_.artist.h : 0)});
    }
    const float below = middle(l_.artist);
    Player::Song who = song;
    if (none) {
        who = {};
        who.artist = types() ? "" : "Type to look for a song";
    }
    Want &a = byline(names + 1, who, {Face::Sans, l_.artistSize}, l_.artist.x, below, l_.artist.w, 1, 0, quiet);
    a.quick = 9;
    a.wait = after + .06f;
    if (!none && !who.by.isEmpty() && !who.artist.isEmpty())
        spot(a, Act::Artist, 0, "Songs by " + who.artist.left(300).simplified(), {l_.artist.x, l_.artist.y, std::min(a.w + 12 * s, l_.artist.w), l_.artist.h});
    if (none) {
        if (home) // there is a way back to be seen, as nothing else leads there by hand
            spot(sign(outId, signs::Back, l_.beside ? l_.art.x + 8 * s : std::min(l_.title.x, l_.search.x - 24 * s), middle(l_.gear), 17 * s), Act::Return, 0, "Back", {(l_.beside ? l_.art.x + 8 * s : std::min(l_.title.x, l_.search.x - 24 * s)) - 20 * s, middle(l_.gear) - 20 * s, 40 * s, 40 * s});
        return;
    }
    Want &verse = sign(verseId + there, signs::Words, std::min(end + 5 * s, l_.title.x + l_.title.w - 5 * s), y + 2 * s, 12 * s, .8f * awake); // that its words are there
    verse.quick = 20;
    verse.wait = after;

    const Box heartBox{l_.heart.x, head_.box.y, l_.heart.w, l_.artist.y + l_.artist.h - head_.box.y};
    const float large = std::clamp(std::floor(l_.titleSize / s / 2) + 5, 17.f, 26.f) * s;
    Want &heart = sign(heartId + there, song.liked ? signs::Liked : signs::Heart, heartBox.x + heartBox.w / 2, middle(heartBox), large, song.liked ? 1 : .75f);
    if (song.liked)
        tint(heart, colour_);
    heart.swell = .16f;
    heart.wait = after;
    spot(heart, Act::Like, 0, (song.liked ? "Unlike " : "Like ") + song.title, {heartBox.x - 8 * s, middle(heartBox) - 20 * s, heartBox.w + 16 * s, 40 * s});

    // The line of the song is drawn by itself; its two times are words. Under the hand the time stands in it.
    const float up = 1 - lineDeep_, small_ = (.75f + .25f * world_.day().dark) * up;
    if (now.length > 0 && crest_.hand() > 0) {
        const QString text = clockTime(crest_.spot() * now.length);
        const Face how = plain(l_.small, 600);
        const float x = std::clamp(line_.x + float(crest_.spot()) * line_.w, line_.x + 34 * s, line_.x + line_.w - 34 * s);
        line(handId + there, text, how, x - float(wide(text, how)) / 2, middle(line_), 200 * s, 1, 0, float(crest_.hand()) * up).quick = 200;
    }
    line(elapsedId + there, clockTime(player_.position()), plain(l_.small), l_.elapsed.x, middle(l_.elapsed), 200 * s, 1, 0, small_).quick = 200;
    if (now.length > 0) {
        Want &w = line(lengthId + there, clockTime(now.length), plain(l_.small), l_.total.x, middle(l_.total), 200 * s, 1, 0, small_);
        w.x = std::round(l_.total.x + l_.total.w - w.w + 6 * s);
        w.quick = 200;
    }

    const auto press = [&](int which, signs::Sign what, float size, Act act, const QString &name, bool off = false) -> Want & {
        const Box &b = l_.signs[size_t(which)];
        Want &w = sign(signId + which + there, what, b.x + b.w / 2, middle(b), size, off ? .6f : 1);
        w.quick = 10;
        w.wait = after + .1f;
        spot(w, act, 0, name, {b.x - 3 * s, b.y - 3 * s, b.w + 6 * s, b.h + 6 * s});
        return w;
    };
    const float play = l_.signs[Layout::Play].h, small = l_.sign;
    const bool one = now.repeat == "one";
    press(Layout::Back, signs::Previous, small * 2.05f, Act::Back, "Previous song");
    press(Layout::Play, plays ? signs::Pause : signs::Play, std::min(play * .95f, std::max(play * .65f, small * 1.75f)), Act::Toggle, plays ? "Pause" : "Play");
    press(Layout::Forth, signs::Next, small * 2.05f, Act::Forth, "Next song");
    const std::tuple<int, signs::Sign, Act, bool, QString> two[] = {{Layout::Shuffle, signs::Shuffle, Act::Shuffle, now.shuffle, now.shuffle ? "Shuffle, on" : "Shuffle, off"},
                                                                    {Layout::Repeat, one ? signs::RepeatOne : signs::Repeat, Act::Repeat, now.repeat != "off", one ? "Repeat, this song" : now.repeat == "all" ? "Repeat, all" : "Repeat, off"}};
    for (const auto &[which, what, act, on, name] : two) {
        Want &w = press(which, what, small * 1.8f, act, name, !on);
        if (!on)
            continue;
        tint(w, colour_);
        const Box &b = l_.signs[size_t(which)]; // on is told from off without the colour too
        Want &under = bar(onId + (which == Layout::Repeat) + there, b.x + b.w / 2 - 4 * s, std::min(middle(b) + small * .9f, b.y + b.h - 3 * s), 8 * s, 2 * s);
        tint(under, colour_);
    }

    // How loud: a slim wedge, filled as far as the needle.
    const Box &r = l_.rail;
    const float at = r.w * std::min(1.f, float(now.volume) / float(most_));
    const auto rail = [&](int64_t id, const char *name, bool volume, const std::function<void(QPainter &, qreal)> &draw) -> Want & {
        Want w;
        w.id = id + there;
        w.ink = things_.inks.get(name + num(r.w) + num(s * 10) + (volume ? QString::number(now.volume) + "/" + QString::number(most_) : QString()), [&](QPainter &p) {
            p.translate(2, Inks::height / 2.);
            p.setPen(Qt::NoPen);
            p.setBrush(Qt::white);
            draw(p, 5 * s);
            return double(r.w) + 4;
        });
        w.x = r.x - 2;
        w.y = middle(r);
        w.w = w.ink.w;
        w.h = Inks::height;
        w.letters = 8 * s;
        w.quick = 30;
        w.swell = 0;
        w.wait = after + .1f;
        w.over = 1;
        tint(w, ink_);
        return wants_.emplace_back(w);
    };
    const auto high_ = [&](qreal u, qreal most) { return .8 * s + (most - .8 * s) * u / r.w; };
    const auto part = [&](QPainter &p, qreal a, qreal b, qreal most) {
        const QPointF q[] = {{a, -high_(a, most)}, {b, -high_(b, most)}, {b, high_(b, most)}, {a, high_(a, most)}};
        p.drawPolygon(q, 4);
    };
    rail(volumeId + 1, "r", true, [&](QPainter &p, qreal most) { part(p, at, r.w, most); }).show = .34f;
    Want &full = rail(volumeId, "f", true, [&](QPainter &p, qreal most) { part(p, 0, at, most); });
    tint(full, colour_);
    spot(full, Act::Volume, 0, "Volume " + QString::number(now.volume) + (now.volume > 100 ? ", more than is safe for your ears" : ""), {r.x - 5 * s, middle(r) - 16 * s, r.w + 14 * s, 32 * s});
    Want &needle = bar(volumeId + 2 + there, r.x + at - .9f * s, middle(r) - 9 * s, 1.8f * s, 18 * s);
    if (world_.day().dark < .5f)
        tint(needle, {1, .97f, .91f});
    needle.quick = 30;
    if (most_ > 100) // so far it is safe
        bar(markId + there, r.x + r.w * 100 / float(most_) - .6f * s, middle(r) - 7 * s, 1.2f * s, 14 * s).show = .6f;
    Want &speaker = sign(speakerId + there, now.volume ? signs::Volume : signs::Muted, l_.volume.x + 11 * s, middle(l_.volume), std::min(22 * s, small), .8f);
    speaker.wait = after + .1f;
    spot(speaker, Act::Mute, 0, now.volume ? "Mute" : "Unmute", {l_.volume.x - 3 * s, middle(l_.volume) - 16 * s, 25 * s, 32 * s});
}

// As far to the right as the next songs' covers may look out.
float Scene::beside() const { return atHome() ? l_.beside ? l_.title.x : l_.w : l_.folded ? l_.title.x : l_.rows.x - 14 * l_.s; }

// The line at the top: what one looks for, and the settings.
void Scene::arrangeTop()
{
    const bool typing = types(), home = atHome(), large = l_.raised;
    if (starting()) { // the search lies below
        Want &gear = sign(gearId, signs::Settings, l_.gear.x + l_.gear.w / 2, middle(l_.gear), std::min(l_.gear.h - 4 * l_.s, 21 * l_.s), quiet);
        return spot(gear, Act::Go, int(Place::Settings), "Settings", l_.gear);
    }
    const float s = l_.s, seen = home && !here() ? 0 : 1, y = middle(l_.search);
    const bool words = l_.wideSearch || typing;
    const float x = l_.search.x + (large ? 2 : 32) * s, room = l_.search.w - (large ? 8 : 36) * s, size = large ? 30 * s : home ? 13 * s : std::clamp(l_.h / s / (l_.folded ? 52 : 59), 14.f, l_.folded ? 21.f : 18.f) * s;
    const auto shown = [&](const QString &t) { return hides() ? QString(std::min<qsizetype>(t.size(), 40), QChar(0x2022)) : t; };
    const QString typed = shown(typed_), composed = shown(composing_), text = typed + composed;
    const QString hint = place_ == Place::Another ? asksOther() ? "" : "Address or path of a source" : leaves_ ? "" : place_ == Place::Server ? !server() || connecting() ? "" : entering_ == 3 ? "Your password there" : entering_ == 2 ? "Your name there" : server()->address.isEmpty() || entering_ ? "Address of your server" : "Another server's address" : pasting_ ? pasting_ == 1 ? "oauth_token" : "oauth_refresh_token" : place_ == Place::Folder ? asks() || player_.offer().busy ? "" : "Or type a folder's path" : place_ == Place::Who && names_ ? !player_.account().step.isEmpty() || (!player_.account().name.isEmpty() && !player_.account().ended) || (source(ofPage()) && !source(ofPage())->on) ? "" : "Your name on SoundCloud" : home ? "Type to search" : looksIn();
    const bool nothing = typing && text.isEmpty() && hint.isEmpty(); // to write
    if (large) {
        const float under = y + .92f * size;
        ties_.tie(field_, {l_.search.x - 12 * s, under, 1, 0}, {l_.search.x + l_.search.w, under, -1, 0}, nothing ? .3f : .8f);
    } else {
        Want &look = sign(searchId, signs::Search, l_.search.x + (words ? 17 * s : l_.search.w / 2), y, (home ? 17 : 20) * s, nothing ? 0 : .9f * seen);
        if (!typing && place_ != Place::Mine)
            spot(look, Act::Go, int(Place::Mine), "Your music", l_.search);
    }
    if (text.isEmpty()) {
        if (words && !hint.isEmpty())
            line(typedId + (home ? 5 : 0), hint, plain(size), x, y, large ? 2000 * s : room, large ? std::min(1.f, room / float(wide(hint, plain(size)) + 4)) : 1, 0, (typing ? .6f : .8f) * seen).quick = 20;
        if (large && !typing && !hint.isEmpty())
            spot(wants_.back(), Act::Type, 0, hint, l_.search);
        caretX_ = x - (large ? 5 * s : 0);
    } else {
        const Face f = plain(size);
        const float most = std::min(room, 980.f);
        Want &w = line(typedId, {}, f, x, y, most);
        w.ink = things_.inks.get("q" + num(size) + num(most) + typed + "\n" + composed, [&](QPainter &p) {
            QString shown = text; // its end is what one is writing
            while (shown.size() > 1 && wide(shown, f) > most)
                shown.remove(0, shown[0].isHighSurrogate() ? 2 : 1);
            const qreal base = Inks::height / 2. + lower(f), end = letters(p, shown, 2, base, f, most + 10);
            if (!composed.isEmpty()) {
                const qreal from = std::max(2., end - wide(composed, f));
                p.fillRect(QRectF(from, base + size * .2, end - from, std::max(1.f, s)), Qt::white);
            }
            return end;
        });
        w.w = w.ink.w;
        w.quick = 200;
        caretX_ = w.x + w.w - 6;
    }
    caretY_ = y;
    if ((typing || (large && !hint.isEmpty())) && !nothing && std::fmod(time_ - typedAt_, 1.06) < .6)
        bar(large ? fieldCaretId : typedId + 6, caretX_, y - size * .62f, std::max(1.f, 1.3f * s), size * 1.24f).quick = 200;

    Want &gear = sign(gearId, signs::Settings, l_.gear.x + l_.gear.w / 2, middle(l_.gear), std::min(l_.gear.h - 4 * s, 21 * s), seen);
    if (sheet())
        tint(gear, colour_);
    spot(gear, Act::Go, int(Place::Settings), "Settings", l_.gear);
}

// Whose songs these are, large above them, and small at the top once one is further down.
void Scene::arrangeHeading()
{
    const float s = l_.s;
    if (place_ == Place::Who && !rows_.empty() && l_.rows.h > 330 * s)
        line(headId, "Which one is you?", plain(17 * s), dive_.words, l_.rows.y + 24 * s, 600 * s, 1, 0, quiet);
    if (place_ == Place::Folder || place_ == Place::Source || place_ == Place::Server || place_ == Place::Another || (place_ == Place::Who && rows_.empty())) { // the page of a source
        const bool low = l_.rows.h <= 330 * s;
        const Player::Source *o = source(ofPage());
        const float y = l_.rows.y + (low ? 10 : 24) * s;
        if (o && !low)
            line(headId, called(o->name), plain(17 * s), dive_.words, y, 600 * s, 1, 0, quiet);
        spot(sign(outId, signs::Back, dive_.words - 24 * s, y, 15 * s), Act::Return, 0, "Back", {dive_.words - 44 * s, y - 20 * s, 40 * s, 40 * s});
    }
    if ((place_ == Place::Sound || place_ == Place::Keys || place_ == Place::Self) && !l_.folded)
        line(headId, place_ == Place::Sound ? "Equaliser" : place_ == Place::Self ? "Afloat" : "Keys", plain(17 * s), dive_.words, l_.rows.y + 24 * s, 600 * s, 1, 0, quiet);
    if (const Box o = origin(); o.w > 0)
        line(originId, "from " + player_.words().from, plain((l_.narrow ? 13 : 15) * s), o.x, o.y + o.h / 2, o.w + 2, 1, 0, quiet);
    if (place_ != Place::Likes && place_ != Place::Inside)
        return;
    QString name = "Likes";
    const Player::List *list = nullptr;
    if (place_ == Place::Inside) {
        list = player_.list(list_);
        if (!list)
            return;
        name = list->title.left(300).simplified();
    }
    const Dive &d = dive_;
    const bool narrow = l_.narrow;
    const float shuffle = d.right - (narrow ? 15 : 22) * s, step = (narrow ? 42 : 55) * s, play = shuffle - step, keeps = play - step;
    const bool others = list && list == &player_.openedList().list, keepable = list && (others ? player_.openedList().done && !list->keys.isEmpty() : list->kept);
    const float room = (keepable ? keeps : play) - (narrow ? 24 : 36) * s - d.words, most = 75 * d.unit;
    const float share = std::clamp(room / float(wide(name, serif(most)) + 4), .42f, 1.f), large = most * share, small = std::min(43 * d.unit, large), size = large + (small - large) * d.open;
    // It is painted once and only shown smaller further down.
    Want &w = line(headId, name, serif(large), d.words, d.base - .36f * size, room * large / size, size / large);
    w.quick = 40;
    w.swell = 0;
    Want &back = sign(outId, signs::Back, d.words - (narrow ? 44 : 43) * s, d.signs, (narrow ? 15 : 20) * s);
    back.quick = 40;
    spot(back, Act::Out, 0, !came_.empty() ? came_.back().place == Place::Home ? "Back to the song" : "Back to where you were" : looked_.isEmpty() ? "Back to your music" : "Back to what was found", {d.words - 64 * s, d.signs - 22 * s, 44 * s, 44 * s});
    const int n = int(rows_.size());
    if (!n)
        return;
    const QString of = list ? list->id : QString(), from = originOf(of), brief = originOf(of, true), many = n == 1 ? "1 song" : QString::number(n) + " songs";
    const float sub = (narrow ? 13 : 17) * s, along = std::clamp(2 * float(scroll_), 0.f, 1.f); // from the first song
    const auto say = [&](int64_t id, const QString &text, float show) { line(id, text, plain(sub), d.words, d.about - sub * .25f, std::min(600 * s, l_.w - d.words - 14 * s), 1, 0, quiet * show).quick = 40; };
    if (along < .5f || n < 2) // one after the other, never both
        say(aboutId, from.isEmpty() ? many : fitting({many + "  ·  " + from, many + "  ·  " + brief, QString::number(n) + "  ·  " + brief}, plain(sub), std::min(600 * s, l_.w - d.words - 14 * s)), n < 2 ? 1 : 1 - 2 * along);
    else
        say(aboutId + 5, QString("%1 of %2").arg(std::clamp(int(std::lround(scroll_)) + 1, 1, n)).arg(n), 2 * along - 1);
    const float half = (narrow ? 20 : 24) * s;
    if (keepable) {
        Want &k = sign(allId + 5, list->kept ? signs::Liked : signs::Heart, keeps, d.signs, (narrow ? 19 : 25) * s);
        k.quick = 40;
        if (list->kept)
            tint(k, colour_);
        spot(k, Act::Keep, 0, (list->kept ? "No longer keep " : "Keep ") + name, {keeps - half, d.signs - half, 2 * half, 2 * half});
    }
    for (const bool shuffled : {false, true}) {
        const float x = shuffled ? shuffle : play;
        Want &g = sign(allId + shuffled, shuffled ? signs::Shuffle : signs::Play, x, d.signs, (narrow ? 22 : 30) * (shuffled ? .95f : .72f) * s);
        g.quick = 40;
        spot(g, shuffled ? Act::ShuffleAll : Act::PlayAll, 0, (shuffled ? "Shuffle " : "Play ") + name, {x - half, d.signs - half, 2 * half, 2 * half});
    }
}

// What there is to say where nothing lies.
void Scene::arrangeNotes()
{
    const float x = dive_.words, down = 34 * l_.s;
    if (place_ == Place::Who || place_ == Place::Folder || place_ == Place::Source || place_ == Place::Server || place_ == Place::Another || asksMore()) {
        const Player::People &p = player_.people();
        if (waits())
            quietly("Reading the likes and lists of " + reading_ + "…");
        else if (place_ != Place::Who || pasting_ || typed_.trimmed().isEmpty()) {
            const std::vector<Offer> all = offers();
            const QString about = place_ == Place::Search ? aboutMore() : place_ == Place::Another ? aboutOthers() : place_ == Place::Who && !leaves_ ? aboutAccount() : place_ == Place::Server ? aboutServer() : aboutSource();
            // Smaller where not all of it would fit.
            const QString large = place_ == Place::Who && !leaves_ ? largeAccount() : QString();
            const bool tight = l_.rows.h < 330 * l_.s || (all.size() > 1 && offers(large, about, all, false, false) > l_.h);
            const float end = offers(large, about, all, tight, true);
            if (place_ == Place::Who && !leaves_ && !mine().isEmpty() && player_.account().step.isEmpty())
                swim(end);
        } else if (rows_.empty())
            quietly(searched_ != typed_ && typed_.trimmed().size() < 2 ? "Type on, or press Enter" : p.text != typed_ || searched_ != typed_ ? "Looking…" : !p.note.isEmpty() ? p.note : "Nobody by that name. The address of your page works too.");
        return;
    }
    if (place_ == Place::Search) {
        const Player::Found &f = player_.found();
        const bool answered = f.text == typed_ && f.done && searched_ == typed_;
        if (waits())
            quietly("Reading the likes and lists of " + reading_ + "…");
        else if (rows_.empty() && !typed_.isEmpty())
            quietly(answered && !f.profile.isEmpty() ? "Enter reads the likes and lists of " + f.profile : answered && !f.note.isEmpty() ? f.note : typed_.size() > 1 && !answered ? "Looking…" : "Nothing by that name");
        return;
    }
    if (!rows_.empty())
        return;
    switch (place_) {
    case Place::Mine: {
        const float y = quietly(!reading_.isEmpty() ? "Reading the likes and lists of " + reading_ + "…" : "No liked songs and no lists yet");
        if (canConnect())
            offer(Act::Connect, "Sign in to SoundCloud", x, y + down);
        else if (lacks())
            offer(Act::ToSources, "Choose where music comes from", x, y + down);
        break;
    }
    case Place::Likes:
        quietly("No liked songs yet");
        break;
    case Place::Inside: {
        const Player::Opened &o = player_.openedList();
        const bool others = player_.list(list_) == &o.list;
        quietly(others && !o.done ? "Looking…" : others && !o.note.isEmpty() ? o.note : list_.startsWith("soundcloud:@") ? "No public songs" : "Nothing in this list");
        break;
    }
    case Place::Next:
        quietly("Nothing is waiting. Type to look for a song");
        break;
    case Place::Words:
        if (const float y = quietly(turn_.key.isEmpty() ? "No song plays" : player_.words().key != turn_.key ? "Looking for the words…" : player_.words().note.isEmpty() ? "No words for this song" : player_.words().note);
            !turn_.key.isEmpty() && player_.words().key == turn_.key)
            offer(Act::File, "Use an .lrc file of your own", x, y + down * .8f, 0, 0, l_.narrow ? 15 : 17);
        break;
    default:
        break;
    }
}

// What is waiting has a heading before the song that plays, and one wherever another reason to be there begins.
void Scene::headRows()
{
    heads_.clear();
    const auto &q = player_.queue();
    const int at = player_.at();
    if (place_ != Place::Next || at < 0)
        return;
    heads_.push_back({at, -1, 0});
    std::array<int, 4> times{};
    for (int i = at + 1, was = -1; i < int(q.size()); ++i)
        if (const int kind = q[size_t(i)].why == Player::Passed ? int(Player::Added) : q[size_t(i)].why; kind != was) // one stepped back from is still added
            heads_.push_back({i, was = kind, times[size_t(kind)]++});
}

QString Scene::withoutBrackets(QString title)
{
    for (qsizetype i; title.endsWith(')') && (i = title.lastIndexOf(" (")) > 0;)
        title.truncate(i);
    return title;
}

QString Scene::why(int kind) const
{
    const QString from = player_.from().simplified(), like = player_.like().isEmpty() ? QString() : withoutBrackets(player_.song(player_.like()).title.simplified());
    switch (kind) {
    case Player::Added:
        return "Added by you";
    case Player::Similar:
        return player_.ownFollow() ? "Your files" : !like.isEmpty() ? "Like " + like : from == "Likes" ? "Like your likes" : !from.isEmpty() ? "Like " + from : "More like it";
    case Player::Chosen:
        return from.isEmpty() ? "Up next" : "From " + from;
    }
    return "Playing";
}

// Where a row lies in lines, with the headings.
double Scene::lineOf(double row) const
{
    double line = row;
    for (const Head &h : heads_)
        line += std::clamp(row - h.before + 1, 0., 1.);
    return line;
}

// The row in hand stands as high as it was last seen, until the listener moves along the list.
void Scene::hold()
{
    eased_ = further_ - std::clamp(lineOf(scroll_), 0., 4.);
    easedAt_ = scroll_;
}

void Scene::arrangeRows()
{
    const int n = int(rows_.size());
    if (!n)
        return;
    const float s = l_.s, far = std::clamp(l_.rows.h / (987 * s), .55f, 1.2f) * s, narrow = l_.narrow;
    const bool settings = sheet(), flat = l_.rows.h < 225 * s;
    const float pitch = flat ? std::clamp(l_.rows.h / s / 3, 35.f, 46.f) : place_ == Place::Mine ? narrow ? 60 : 78 : settings ? narrow ? 40 : 54 : narrow ? 56 : 68;
    // Nothing is left of it at the edge of the view and below what stands above the list, wherever the row in hand stands.
    const bool headed = place_ == Place::Likes || place_ == Place::Inside;
    const float least = 1.6f * pitch * s, sheets = std::min(430 * far, .74f * std::max(l_.h - dive_.focus, 180 * s)); // of keys and settings many are to be seen at once
    ladder_.set(pitch * s, pitch * s * (settings ? .3f : .85f), settings ? sheets : std::max(dive_.focus - (headed ? dive_.about + 14 * dive_.unit : l_.rows.y - 40 * dive_.unit), least), settings ? sheets : std::max(l_.h - dive_.focus - 16 * s, least), 10 * far, !settings);
    const int in = std::clamp(int(std::lround(scroll_)), 0, n - 1);
    const auto one = [&](int i) {
        if (place_ == Place::Words) {
            sungLine(i);
            return std::abs(i - scroll_) < 12;
        }
        if (settings) {
            setting(i);
            return true;
        }
        if (onBend()) {
            rowOnBend(i);
            return std::abs(i - scroll_) < 24;
        }
        return rowInColumn(i);
    };
    for (int i = in; i < n && one(i); ++i) {}
    for (int i = in - 1; i >= 0 && one(i); --i) {}

    const Face over = serif((narrow ? 17 : 23) * s);
    const auto wayBack = [&](float y, float most, float z, float show) { // gives how wide it is
        const QString text = "Back to " + (player_.left()->isEmpty() ? QString("the list") : player_.left()->simplified());
        const float w = std::min(float(wide(text, over)) + 4, most), x = dive_.right - w;
        Want &back = line(rejoinId, text, over, x, y, w, 1, z, show);
        back.quick = 60;
        back.swell = .06f;
        tint(back, colour_);
        if (show > .3f)
            spot(back, Act::Rejoin, 0, text, {x - 12 * s, y - 20 * s, w + 24 * s, 40 * s});
        return w;
    };
    if (onBend() && place_ == Place::Next && player_.left())
        wayBack(l_.rows.y + 14 * s, .4f * l_.rows.w, 0, 1);
    const size_t beside = std::min<size_t>(1, heads_.empty() ? 0 : heads_.size() - 1); // the way back is beside what follows, which every window shows
    for (const Head &h : heads_) {
        const float down = ladder_.at(lineOf(h.before) - 1 - lineOf(scroll_)), z = ladder_.deep(down), y = dive_.focus + down, show = fades(y);
        if (onBend() || h.nth > 6 || y < -40 * s || y > l_.h + 40 * s)
            continue;
        const QString text = why(h.kind);
        float room = dive_.right - dive_.words;
        if (const float gap = (narrow ? 18 : 28) * s, rest = room - gap; &h == &heads_[beside] && player_.left())
            room = rest - wayBack(y, std::max(rest - float(wide(text, over)) - 4, .5f * rest), z, show);
        line(headsId + (h.kind + 1) + 4 * h.nth, text, over, dive_.words, y, room, smaller(z), z, quiet * show).quick = 60;
    }

    // The cover of the row one is at lies large below; it comes up once the list is there.
    if (const float much = still ? 1 : .92f * ramp(0, .3f, float(time_ - opened_)); much > .01f && !onBend() && place_ != Place::Words && !settings && place_ != Place::Who) {
        const float side = 700 * std::clamp(l_.rows.h / (987 * s), .45f, 1.1f) * (narrow ? .62f : 1) * s;
        const Row &row = rows_[size_t(in)];
        const int64_t id = -1 - int64_t(qHashMulti(0, row.id, row.key) & ((size_t(1) << 50) - 1)); // the same one wherever its row goes
        Want &c = cover(id, row.key, dive_.words + (narrow ? 70 : 175) * s, dive_.focus + float(in - scroll_) * 150 * s, side, .62f, much);
        c.edge = 0;
        c.quick = 60;
        c.leaves = 14; // the next one is seen as soon as one is there
        c.over = -90;
        c.swell = 0;
        if (c.path.isEmpty())
            wants_.pop_back();
    }
}

// Names stay clear of what stands above them, and nothing reaches the lower edge.
float Scene::sinks(float y) const
{
    return 1 - ramp(l_.h - std::clamp(.45f * (l_.h - dive_.focus), 40 * l_.s, 100 * l_.s), l_.h - 24 * l_.s, y);
}

float Scene::fades(float y) const
{
    const float s = l_.s, top = l_.rows.y, u = dive_.unit, end = sinks(y);
    if (place_ == Place::Likes || place_ == Place::Inside) { // clear of the heading, as these rows are as bright as it is, and the one in hand is always seen
        const float whole = std::min(dive_.about + std::max(62 * u, 42 * s), dive_.focus - 14 * s);
        return end * ramp(whole - 36 * u, whole, y);
    }
    return end * (l_.folded ? ramp(top - 6 * s, top + 44 * s, y) : ramp(top - 37 * u, top + 35 * u, y));
}

Scene::Told Scene::told(int i) const
{
    const Row &r = rows_[size_t(i)];
    if (place_ == Place::Search && r.list == "+")
        return {"Look on " + namesOf(addable()) + (addable().size() > 1 ? ", too" : " too"), addable().size() > 1 ? "They aren't searched yet" : "It isn't searched yet"};
    const auto songs = [](qsizetype n) { return n == 1 ? QString("1 song") : QString::number(n) + " songs"; };
    const auto one = [&](const QString &title, qsizetype n, const QString &list) -> Told {
        const QString all = originOf(list), brief = originOf(list, true), many = QString::number(n);
        if (all.isEmpty())
            return {title, songs(n), int(n), false, {many}};
        return {title, songs(n) + "  ·  " + all, int(n), false, {many + "  ·  " + all, many + "  ·  " + brief, brief}};
    };
    if (place_ == Place::Mine) {
        if (r.n == signsIn)
            return {"Sign in to SoundCloud", "your likes, playlists and mixes", -1};
        if (r.n < 0)
            return one("Likes", player_.likes().size(), {});
        const Player::List &l = player_.lists()[size_t(r.n)];
        return one(l.title.left(300).simplified(), l.keys.size(), l.id);
    }
    if (place_ == Place::Who) {
        const auto &all = player_.people().all;
        if (size_t(r.n) >= all.size())
            return {};
        const Player::Person &p = all[size_t(r.n)];
        const auto many = [](int n, const char *one) { return (n ? QString::number(n) : "no") + " " + one + (n == 1 ? "" : "s"); };
        return {p.name, many(p.likes, "like") + "  ·  " + many(p.lists, "playlist")};
    }
    if (const Player::Set *l = r.list.isEmpty() ? nullptr : player_.foundList(r.key))
        return {l->title.left(300).simplified(), l->artist ? QString("Artist") : "Playlist" + (l->by.isEmpty() ? QString() : " by " + l->by.simplified()) + (l->count ? "  ·  " + songs(l->count) : QString())};
    const Player::Song &s = player_.song(r.key);
    return {s.title.left(300).simplified(), named(s), 0, place_ == Place::Next ? i == player_.at() : r.key == turn_.key};
}

// What one can do with a song in a list. x: the right one's middle.
void Scene::handles(int i, float x, float y, float dx, float dy, float show)
{
    const Row &r = rows_[size_t(i)];
    const Player::Song &s = player_.song(r.key);
    const float u = l_.s, half = 15 * u;
    const bool less = place_ == Place::Next;
    if (!less || i != player_.at()) {
        Want &m = sign(r.id + More, less ? signs::Less : signs::More, x, y, 17 * u, quiet * show);
        m.swell = .2f;
        spot(m, Act::MoreRow, i, (less ? "Take out " : "Play next: ") + s.title, {x - half, y - half, 2 * half, 2 * half});
    }
    Want &h = sign(r.id + Heart, s.liked ? signs::Liked : signs::Heart, x + dx, y + dy, 17 * u, (s.liked ? 1 : quiet) * show);
    if (s.liked)
        tint(h, colour_);
    h.swell = .2f;
    spot(h, Act::LikeRow, i, (s.liked ? "Unlike " : "Like ") + s.title, {x + dx - half, y + dy - half, 2 * half, 2 * half});
}

// How much of its names a list shows: one that flies by has only its covers, or they would lie in heaps.
float Scene::legible() const { return 1 - ramp(4, 11, float(std::abs(aim_ - scroll_))); }

void Scene::rowOnBend(int i)
{
    const double away = i - scroll_;
    Berth b = bend(l_, away);
    if (b.show <= .01f)
        return;
    const Row &row = rows_[size_t(i)];
    const Told t = told(i);
    const float k = l_.k, r = std::abs(float(away)), near = std::exp(-r * r * 1.1f), slow = float(std::fmod(time_, 10000));
    b.x += std::sin(slow * .43f + float(i) * 2.1f) * 5 * k * (1 - near);
    b.y += std::sin(slow * .57f + float(i) * 1.3f) * 7 * k * (1 - near);
    const float half = std::max(b.side / 2, 62 * k), quick = time_ - opened_ < 1.2 || types() ? 9 : 46, wait = std::abs(aim_ - scroll_) > 1.5 ? 0 : std::min(.6f, .045f * r);
    const Box box{b.x - half, b.y - b.side / 2, 2 * half, b.side + 62 * k};
    Want &c = cover(row.id, row.key, b.x, b.y, b.side, b.deep, row.list == "+" ? 0 : b.show);
    c.quick = quick;
    c.wait = wait;
    c.swell = .10f;
    c.over = -1 - int(r + .5f);
    spot(c, Act::Row, i, {}, box);
    if (r > 9.5f || (legible() < .05f && !things_.has(row.id + Name)))
        return;

    const bool full = r < .5f, song = place_ != Place::Mine && place_ != Place::Who && row.list.isEmpty();
    const float size = std::max(full ? 32 * k : 21 * k, 12 * l_.s), foot = std::max(size * (full ? .56f : .74f), 10.5f * l_.s);
    float most = (full ? 700 : 256) * (full ? .96f : .66f) * k;
    if (const Berth one = bend(l_, 0), next = bend(l_, 1); full && next.y + next.side / 2 + 62 * k > one.y + one.side / 2 + 40 * k) // in small views the next one lies beside the name
        most = std::clamp(next.x - next.side / 2 - one.x + one.side / 2 - 16 * k, 150 * k, most);
    QString below = t.below;
    if (!t.briefer.isEmpty()) {
        float room = most;
        const Berth it = bend(l_, 0);
        const float at = it.y + it.side / 2 + 10 * k + size * 1.32f + foot * .7f; // on this height a cover may lie beside it
        for (int n = 1; full && n < 4; ++n)
            if (const Berth o = bend(l_, n); std::abs(o.y - at) < o.side / 2 + foot && o.x > it.x)
                room = std::min(room, o.x - o.side / 2 - it.x + it.side / 2 - 12 * k);
        below = fitting(QStringList(t.below) + t.briefer, plain(foot), room);
    }
    const float show = b.show * (1 - ramp(8, 9.5f, r)) * (away < 0 ? 1 - ramp(.5f, 1, r) : 1) * legible(), x = b.x - b.side / 2;
    const Face face = serif(size, .01f);
    const qsizetype at = broken(t.title, face, most);
    const auto like = [&](Want &w) {
        w.quick = quick;
        w.wait = wait;
        w.swell = .02f;
        w.rise = c.rise;
    };
    float y = b.y + b.side / 2 + 10 * k + size * .7f;
    Want &w = line(row.id + Name, t.title.left(at).trimmed(), face, x, y, most, 1, b.deep, show);
    like(w);
    if (t.plays || (place_ == Place::Mine && row.n == signsIn))
        tint(w, colour_);
    spot(w, Act::Row, i, !song ? t.title + ", " + t.below : t.below, box);
    if (at < t.title.size())
        like(line(row.id + Second, t.title.mid(at).trimmed(), face, x, y += size * 1.2f, most, 1, b.deep, show));
    y += size * .62f + foot * .7f;
    if (!song)
        like(line(row.id + Below, below, plain(foot), x, y, most, 1, b.deep, show * quiet));
    else
        like(byline(row.id + Below, player_.song(row.key), plain(foot), x, y, most, 1, b.deep, show * quiet));
    if (song && std::abs(aim_ - scroll_) < 1 && (inside_ ? over_ / 8 == row.id / 8 : full))
        handles(i, b.x + b.side / 2 + 20 * k, b.y - b.side / 2 + 74 * k, 0, -50 * k, b.show);
}

// Says whether the next one is still in the view.
bool Scene::rowInColumn(int i)
{
    const bool lists = place_ == Place::Mine, song = !lists && place_ != Place::Who && rows_[size_t(i)].list.isEmpty(), narrow = l_.narrow;
    const float s = l_.s;
    const double at = lineOf(i) - lineOf(scroll_), away = i - scroll_;
    const float down = ladder_.at(at), y = dive_.focus + down, z = ladder_.deep(down), size = smaller(z), open = opened(at), r = std::abs(float(away));
    if (y < -60 * s || y > l_.h + 40 * s)
        return false;
    const Row &row = rows_[size_t(i)];
    const Told t = told(i);
    const bool lying = time_ - opened_ < .9, full = r < .5f;
    const float quick = lying ? 12 : 70, wait = std::abs(aim_ - scroll_) > 1.5 || !lying ? 0 : std::min(.4f, .03f * r);
    const float from = (ladder_.at(at - 1) + down) / 2, to = (ladder_.at(at + 1) + down) / 2;
    const Box box{l_.rows.x - 14 * s, dive_.focus + from, l_.rows.w + 28 * s, std::max(1.f, to - from)};
    const float side = std::min((lists ? 66 + 46 * open : 58 + 44 * open) * (narrow ? .74f : 1) * size * s, dive_.cover - 4 * s);
    const bool headed = place_ == Place::Likes || place_ == Place::Inside; // nothing lies under what one can press
    const float searched = l_.search.y + l_.search.h;
    const float above = headed ? fades(y) : sinks(y) * (l_.folded ? ramp(l_.rows.y - 6 * s, l_.rows.y + 44 * s, y) : ramp(searched - 4 * s, searched + 22 * s, y - side / 2));
    const auto like = [&](Want &w) {
        w.quick = quick;
        w.wait = wait;
        w.swell = .02f;
        w.rise = .6f;
    };
    const bool way = (lists && row.n == signsIn) || row.list == "+"; // no list, but something to press
    Want &c = cover(row.id, row.key, dive_.cover - side / 2, y, side, z, way ? 0 : above);
    like(c);
    c.over = -1 - int(r + .5f);
    spot(c, Act::Row, i, {}, box);
    if (legible() < .05f && !things_.has(row.id + Name))
        return true;

    const bool handy = song && std::abs(aim_ - scroll_) < 1 && (inside_ ? over_ / 8 == row.id / 8 : full);
    const float seen = fades(y) * legible(), room = dive_.right - dive_.words - (song ? 106 : 8) * s;
    if (lists) { // by name; how many are in it, and where it is from, small beside it, or below where the name needs the room
        const float large = (narrow ? 25 : 40) * s, scale = (narrow ? 19 + 6 * open : 27 + 13 * open) * size * s / large, count = (narrow ? 13 : 16) * s;
        QString small = t.briefer.value(0);
        const float beside = t.many < 0 ? 0 : std::max(60 * s, float(wide(small, plain(count))) + 14 * s);
        const bool under = !way && float(wide(t.title, serif(large))) + beside > room;
        if (under)
            small = fitting(t.briefer, plain(count), room);
        const float fits = way ? std::min(1.f, room / float(wide(t.title, serif(large)) + 4)) : 1; // the way in is smaller rather than cut
        Want &w = line(row.id + Name, t.title, serif(large), dive_.words, under ? y - count * size * .62f : y, way ? 1000 : std::min(under ? room : room - beside, 1000.f), scale * fits, z, seen);
        like(w);
        if (way)
            tint(w, colour_);
        spot(w, Act::Row, i, t.title + ", " + t.below, box);
        const float x = under ? dive_.words : w.x + w.w + (narrow ? 4 : 9) * s, at = under ? y + large * scale * .5f + count * size * .22f : y - large * scale * .2f; // before wants_ grows
        if (t.many >= 0)
            like(line(row.id + Below, small, plain(count), x, at, under ? room : 1000, size, z, seen * quiet));
        return true;
    }
    // The one in hand shows a long name whole, on two lines.
    const float large = (narrow ? 21 : 32) * s, px = (narrow ? 16 + 5 * open : 21 + 11 * open) * size * s, foot = (narrow ? 14 : 17) * s, below = (narrow ? 13 + open : 15 + 2 * open) * size * s;
    const float usual = (narrow ? 16 : 21) * s;
    float scale = px / large;
    qsizetype cut = t.title.size();
    const bool two = full && float(wide(t.title, serif(large))) > room;
    if (two) {
        if (float(wide(t.title, serif(large))) > room * 1.9f)
            scale *= .75f;
        cut = broken(t.title, serif(large * scale * large / px), room);
    }
    const float line_ = large * scale * 1.3f, high = line_ * (two ? 2 : 1) + below * 1.5f, inked = two ? room * large / px / (scale * large / px) : full ? room : room * large / usual;
    const float shown = place_ == Place::Who && l_.rows.h > 330 * s ? seen * ramp(l_.rows.y + 30 * s, l_.rows.y + 44 * s, y) : seen;
    for (int n = 0; n < (two ? 2 : 1); ++n) {
        Want &w = line(row.id + (n ? Second : Name), two ? n ? t.title.mid(cut).trimmed() : t.title.left(cut).trimmed() : t.title, serif(large), dive_.words, y - high / 2 + line_ * (float(n) + .5f), inked, scale, z, shown);
        like(w);
        if (!n)
            spot(w, Act::Row, i, song ? t.below : t.title + ", " + t.below, box);
    }
    const float under = y + high / 2 - below * .75f, footRoom = room * foot / below;
    // How much room it has changes with every picture: a few steps are enough.
    const float steps = std::round(footRoom / (40 * s)) * 40 * s;
    like(song ? byline(row.id + Below, player_.song(row.key), plain(foot), dive_.words, under, steps, below / foot, z, shown * quiet) : line(row.id + Below, t.below, plain(foot), dive_.words, under, steps, below / foot, z, shown * quiet));
    if (t.plays) {
        const bool plays = player_.now().playing || player_.now().waiting;
        Want &w = sign(row.id + Plays, plays ? signs::Play : signs::Pause, dive_.right - (handy ? 78 : 13) * s, y, 15 * s, shown);
        w.deep = z;
        like(w);
        tint(w, colour_);
    }
    if (handy)
        handles(i, dive_.right - 13 * s, y, -32 * s, 0, shown);
    return true;
}

// A line of the words, on two where it is long. most: how large it may be; y: its middle.
void Scene::verse(int i, const QString &text, float most, float x, float y, float room, float scale, float deep, float show, float quick, float wait)
{
    const auto fits = [&](const QString &part, float size) { return float(wide(part, serif(size, .01f))) < room - 2; };
    float size = std::floor(most);
    while (size > most * .7f && !fits(text, size))
        --size;
    qsizetype cut = text.size();
    if (!fits(text, size))
        for (; size > most * .36f; --size)
            if (cut = broken(text, serif(size, .01f), room - 2); fits(text.mid(cut).trimmed(), size))
                break;
    const bool two = cut < text.size();
    if (const Box o = origin(); o.w > 0) // clear of whose they are
        for (int n = 0; n <= two; ++n)
            if (x + float(wide(n ? text.mid(cut).trimmed() : text.left(cut).trimmed(), serif(size, .01f))) * scale > o.x - 14 * l_.s)
                show *= 1 - ramp(o.y - 9 * l_.s, o.y - l_.s, y + ((two ? float(n) - .5f : 0) * 1.16f + .5f) * size * scale);
    for (int n = 0; n <= two; ++n) {
        Want &w = line(rows_[size_t(i)].id + (n ? Second : Name), n ? text.mid(cut).trimmed() : text.left(cut).trimmed(), serif(size, .01f), x, y + (two ? float(n) - .5f : 0) * size * 1.16f * scale, room, scale, deep, show);
        w.quick = quick;
        w.wait = wait;
        w.swell = .03f;
        if (!n)
            spot(w, Act::Row, i, text, {x - 22 * l_.s, y - most * .9f, l_.rows.w + 28 * l_.s, most * 1.8f});
    }
}

// Where it is said whose words these are: at the lower right of them. The listener's own need no word.
Box Scene::origin() const
{
    const QString &from = player_.words().from;
    if (place_ != Place::Words || rows_.empty() || from.isEmpty())
        return {0, 0, 0, 0};
    const float s = l_.s, size = (l_.narrow ? 13 : 15) * s, w = float(wide("from " + from, plain(size)));
    return {l_.rows.x + l_.rows.w - 8 * s - w, l_.h - 17 * s - size * .6f, w, size * 1.2f};
}

// The line that is sung stands clear; those sung go off with the current, those to come rise out of the deep.
void Scene::sungLine(int i)
{
    const QString text = player_.words().lines[size_t(rows_[size_t(i)].n)].text.left(400).simplified();
    const double away = i - scroll_;
    const float s = l_.s, x = l_.rows.x + 8 * s, r = std::abs(float(away)), room = l_.rows.w - 16 * s;
    if (text.isEmpty())
        return;
    const float unit = std::clamp(std::min(l_.rows.h / (987 * s), l_.rows.w / (740 * s)), .55f, 1.15f) * s;
    if (bends) {
        const float near = std::exp(-r * r * 1.6f);
        float dx = 0, dy, deep, show;
        if (away < 0) {
            dx = 150 * std::pow(r, 1.25f);
            dy = -(108 * r - 6 * (1 - std::exp(-r * 2)));
            deep = 1 - std::exp(-std::pow(r / 1.25f, 1.5f));
            show = 1 - ramp(2.2f, 3.4f, r);
        } else {
            dy = 84 * r + 34 * (1 - std::exp(-r * r));
            deep = 1 - std::exp(-std::pow(r / 2.9f, 1.35f));
            show = 1 - ramp(4.2f, 5.6f, r);
        }
        if (show <= .01f)
            return;
        const float sway = std::sin(float(std::fmod(time_, 10000)) * .5f + float(i) * 1.9f) * (1 - near) * 6 * unit;
        const bool fresh = time_ - opened_ < 1.2;
        return verse(i, text, 52 * unit, x + dx * unit, l_.h * .46f + dy * unit + sway, room, .62f + .38f * near, std::min(.95f, deep), show, fresh ? 9 : 40, fresh ? .05f * r : 0);
    }
    const float mid = l_.rows.y + l_.rows.h * .42f, way = float(away < 0 ? -1 : 1) * (r * 82 + 26 * (1 - std::exp(-r * r * .9f))) * unit;
    const Box o = origin(); // in a low window they stand a little higher, so that the next one is clear of whose they are
    const float up = o.w > 0 ? std::max(0.f, mid + 98 * unit + 27 * s - o.y) : 0, y = mid - up + way;
    const float show = std::min(ramp(l_.rows.y - 20 * s, l_.rows.y + 60 * s, away < 0 ? y + up * (1 - 2 * std::min(1.f, r)) : mid + way), sinks(mid + way));
    if (show <= 0)
        return;
    verse(i, text, 46 * unit, x, y, room, .74f + .26f * std::exp(-r * r * .9f), std::min(.95f, 1 - std::exp(-std::pow(r / 4.2f, 1.7f))), show, 24 - 13 * std::min(1.f, r / 9), 0);
}

void Scene::setting(int i)
{
    const double away = i - scroll_;
    const float s = l_.s, down = ladder_.at(away), y = dive_.focus + down, deep = .36f * ladder_.deep(down), x = l_.narrow ? l_.rows.x + 8 * s : dive_.words, right = dive_.right - 8 * s;
    const float from = l_.rows.y + (place_ != Place::Settings && !l_.folded ? 62 * s : 0); // below the heading
    const float show = std::min(ramp(from - 20 * s, from + 14 * s, y), 1 - ramp(l_.h - 60 * s, l_.h - 14 * s, y)), large = (l_.narrow ? 18 : 26) * s, size = .84f + .16f * opened(away);
    if (show <= 0)
        return;
    const bool one = place_ == Place::Sound; // of many
    const bool sheet = place_ == Place::Keys, self = place_ == Place::Self;
    const Player::Source *const origin = place_ == Place::Sources ? source(rows_[size_t(i)].key) : nullptr;
    const QString name = sheet ? QString::fromUtf8(keyLines()[size_t(i)].what) : self ? selfName(rows_[size_t(i)].n) : one ? player_.sounds().value(i) : origin ? origin->name.simplified() : table()[size_t(rows_[size_t(i)].n)].name, value = sheet ? QString::fromUtf8(keyLines()[size_t(i)].keys) : self ? selfValue(rows_[size_t(i)].n) : origin ? state(*origin) : !one ? settingValue(rows_[size_t(i)].n) : name == player_.now().sound ? "chosen" : "";
    const QStringList &asked = player_.self().also;
    const bool names = self && !asked.isEmpty() && (rows_[size_t(i)].n == Also || (rows_[size_t(i)].n == Keep && player_.self().from.isEmpty()));
    const float above = (ladder_.at(away - 1) + down) / 2, below = (ladder_.at(away + 1) + down) / 2; // halfway to its neighbours
    const Box box{l_.rows.x - 14 * s, dive_.focus + above, l_.rows.w + 28 * s, below - above};
    // What is chosen may be somebody's name: it gives way.
    Face face = serif(large * .92f, .01f);
    face.italic = !sheet;
    face.weight = 400;
    const float taken = float(wide(name, serif(large))) + 14 * s, most = sheet ? right - x - float(wide(value, face)) - 14 * s : (right - x) * .72f;
    Want &w = line(rows_[size_t(i)].id + Name, name, serif(large), x, y, std::max(right - x, taken), size * std::min(1.f, most / taken), deep, show);
    w.swell = .02f;
    spot(w, Act::Row, i, value.isEmpty() ? name : name + ", " + value, box);
    if (value.isEmpty())
        return;
    // Whom the sources ask is read below where it doesn't fit beside.
    const bool apart = names && !whole(value, face, right - x - std::min(taken, most));
    if (apart) {
        const Face small = plain((l_.narrow ? 13 : 16) * s);
        const auto fits = [&](const QString &text) { return whole(text, small, right - x); };
        QString all = joined(asked);
        for (qsizetype n = asked.size() - 1; n > 0 && !fits(all); --n)
            all = joined(asked.first(n)) + " and " + QString::number(asked.size() - n) + " more";
        for (qsizetype n = asked[0].size() - 1; n > 8 && !fits(all); --n) // its end says whose it is
            all = "…" + asked[0].right(n) + (asked.size() > 1 ? " and " + QString::number(asked.size() - 1) + " more" : "");
        Want &u = line(rows_[size_t(i)].id + Second, all, small, right, y + large * size * 1.02f, right - x, size, deep, show * .8f);
        u.x = std::round(right - u.w + 6 * size);
        u.swell = .02f;
    }
    const QString said = !apart ? value : player_.self().keeps != "on" ? "off" : asked.size() == 1 ? "asks one site" : "asks " + QString::number(asked.size()) + " sites";
    Want &v = line(rows_[size_t(i)].id + Below, said, face, right, y, std::max(90 * s, (right - x) / size - std::min(taken, most)), size, deep, show);
    v.x = std::round(right - v.w + 6 * size);
    v.swell = .02f;
    if (!sheet)
        tint(v, colour_);
}

Box Scene::caret() const { return noteTakes() ? bottle_.caret() : Box{caretX_, caretY_ - 14 * l_.s, 2, 28 * l_.s}; }

QString Scene::name() const
{
    return turn_.key.isEmpty() ? "Afloat" : "Afloat: " + named(player_.song(turn_.key));
}
