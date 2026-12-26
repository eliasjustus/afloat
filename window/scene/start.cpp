// While nothing plays yet: a large line to write what one looks for, and the names of where that may come from, each a thread
// that runs into it. And whether to look where nothing is asked yet.
#include "ids.h"
#include "scene.h"
#include <algorithm>
#include <cmath>

using world::Box;

namespace {

const QString own = QStringLiteral("file"), home = QStringLiteral("server"), rest = QStringLiteral("all"), add = QStringLiteral("+");

} // namespace

// ---- where one looks ----

bool Scene::roomy() const
{
    const Layout l = layoutOf(l_.w, l_.h, true);
    return l.art.h >= 130 * l.s && (l.beside ? l.title.x - l.art.x : l.title.w) >= 230 * l.s;
}

// Those one has, by name, and a way to all that can be. Without room only that.
std::vector<Scene::Row> Scene::origins() const
{
    std::vector<Row> all;
    const auto put = [&](const QString &id) { all.push_back({rowOf(Place::Sources, id, 0), id, int(all.size())}); };
    if (player_.sources().empty())
        return all;
    if (l_.raised || roomy()) {
        const auto [from, to] = namesRoom();
        const size_t most = size_t(std::max(2.f, (to - from) / (1.9f * nameSize())));
        for (const Player::Source &o : player_.sources())
            if ((o.id != home || !spare(o)) && all.size() + 1 < most) // the others are among all of them
                put(o.id);
    }
    put(rest);
    return all;
}

float Scene::nameSize() const { return std::clamp(l_.h / 33, 17 * l_.s, 25 * l_.s); }

// From where to where they may lie.
std::pair<float, float> Scene::namesRoom() const
{
    const float top = l_.gear.y + l_.gear.h + 14 * l_.s;
    return {top, l_.raised || l_.beside ? l_.h - 20 * l_.s : l_.title.y - 10 * l_.s};
}

void Scene::openAll()
{
    rest_ = true;
    go(Place::Sources);
}

void Scene::openOrigin(const QString &id)
{
    if (id == rest)
        openAll();
    else if (id == own && (!player_.likes().isEmpty() || !player_.lists().empty()))
        go(Place::Mine);
    else
        openSource(id);
}

void Scene::arrangeStart()
{
    static const QString text = "Search for a song";
    const float s = l_.s, x = l_.title.x, room = std::min(l_.title.w, l_.w - x - 12 * s), y = middle(l_.title);
    const float size = std::min(l_.titleSize, l_.titleSize * room / float(wide(text, serif(l_.titleSize)) + 6)), under = y + .86f * size;
    Want &field = line(fieldId, text, serif(size), x, y, room + 8 * s, 1, 0, .8f);
    field.swell = .02f;
    spot(field, Act::Type, 0, text, {x - 14 * s, y - .8f * size, room + 28 * s, under - y + .8f * size + 6 * s});
    if (std::fmod(time_ - typedAt_, 1.06) < .6 || still || idle_ > 6) // it stays where nothing moves any more
        bar(fieldCaretId, x - 7 * s, y - .56f * size, std::max(1.5f, 2 * s), 1.12f * size).quick = 200;
    caretX_ = x - 7 * s;
    caretY_ = y;
    ties_.tie(field_, {x - 14 * s, under, 1, 0}, {x + room, under, -1, 0}, .8f);

    const float small = std::max(l_.artistSize, 12 * s), below = std::max(middle(l_.artist), under + 12 * s + .7f * small);
    static const QString plays = "Enter plays it.";
    line(playsId, plays, {Face::Sans, small}, x, below, room, 1, 0, quiet);
    spots_.push_back({playsId, Act::None, 0, 0, {x, below - .7f * small, room, 1.4f * small}, plays}); // for whoever hears it
    if (rows_.size() > 1) { // there is room to say all of it
        const float letters = std::clamp(l_.h / 50, 14 * s, 21 * s), across = 1.45f * letters, at = below + std::min(64 * s, .065f * l_.h);
        const QString goes = goesTo();
        const float wide_ = std::min(room, l_.w - x - 12 * s), to = broad(goes, letters, x, at, wide_, across);
        spots_.push_back({noteId, Act::None, 0, 0, {x, at - across / 2, wide_, to - at}, goes}); // for whoever hears it
    } else if (rows_.size() == 1) {
        static const QString way = "Where the music comes from";
        const float letters = std::clamp(l_.h / 26, 15 * s, 22 * s), at = std::min(below + 60 * s, middle(l_.note) - 26 * s), fits = std::min(1.f, room / float(wide(way, serif(letters)) + 4));
        Want &w = line(rows_[0].id + Name, way, serif(letters), x, at, 1000 * s, fits, 0, quiet);
        w.swell = .03f;
        if (settingInHand())
            w.r = colour_[0], w.g = colour_[1], w.b = colour_[2];
        spot(w, Act::Row, 0, way, {x - 14 * s, at - 18 * s, std::min(w.w + 28 * s, l_.w - x + 14 * s), 36 * s});
    }
}

void Scene::arrangeNames()
{
    const std::vector<Row> all = origins();
    const int n = int(all.size());
    if (n < 2)
        return;
    const bool start = starting();
    const float s = l_.s;
    const auto [top, end] = namesRoom();
    const Layout alone = start ? l_ : layoutOf(l_.w, l_.h, true); // they stay where they were
    const float x = start && !l_.beside ? l_.title.x : l_.art.x, room = start ? (l_.beside ? l_.title.x - x : l_.title.w) * .52f : l_.title.w * .62f;
    const float mid = alone.beside ? middle(alone.title) + .5f * alone.titleSize : (top + end) / 2;
    const float size = nameSize(), pitch = std::clamp((end - top) / float(n), 1.9f * size, 2.25f * size);
    const float high = pitch * float(n), first = pitch / 2 + std::clamp(mid - high / 2, top, std::max(top, end - high));
    Want &name = line(brandId, "Afloat", serif(22 * s), x, middle(l_.gear), 300 * s, 1, 0, .9f);
    name.swell = .03f;
    if (!start)
        spot(name, Act::Up, 0, "Back to the start", {x - 10 * s, middle(l_.gear) - 18 * s, name.w + 20 * s, 36 * s});

    const auto &sources = player_.sources();
    for (int i = 0; i < n; ++i) {
        const Row &r = all[size_t(i)];
        const Player::Source *o = source(r.key);
        const float y = first + float(i) * pitch;
        const QString text = o ? o->name.simplified() : "More", ill = o && faulty(*o, player_.account()) ? state(*o) : QString();
        const bool lit = r.id / 8 == settingInHand(), loose = o && !gives(*o) && !o->missing;
        const float long_ = float(wide(text, serif(size))) + 2, scale = std::clamp(room / long_, .8f, 1.f), far = std::min(room, long_ * scale), up = ill.isEmpty() ? y : y - .38f * size;
        Want &w = line(r.id + Name, text, serif(size), x, up, long_ * scale > room ? room / scale : 1000 * s, scale, 0, (o ? 1 : quiet) * (loose ? .72f : 1));
        w.swell = .03f;
        w.wait = start && !still ? std::max(0.f, .25f - float(time_ - opened_)) : 0;
        if (lit)
            w.r = colour_[0], w.g = colour_[1], w.b = colour_[2];
        spot(w, start ? Act::Row : Act::Origin, i, o ? ill.isEmpty() ? text : text + ", " + ill : "More, all sources", {x - 14 * s, y - pitch / 2, far + 28 * s, pitch});
        if (!ill.isEmpty()) {
            Want &under = line(r.id + Below, ill, plain(std::max(.6f * size, 12 * s)), x, y + .56f * size, room);
            under.r = colour_[0], under.g = colour_[1], under.b = colour_[2];
        }
        if (!o)
            continue;
        const int key = streams_ + int(o - sources.data());
        const float k = float(i) - float(n - 2) / 2, out = up + .1f * size;
        Ties::Hold from{x + far + 14 * s, out, 1, 0}, to;
        if (loose) { // it lies in the water
            const float t = still ? 0 : float(std::fmod(time_, 10000));
            to = {from.x + 74 * s + 6 * s * std::sin(t * .6f + float(i)), from.y + 20 * s + 5 * s * std::sin(t * .8f + float(i) * 2), -.5f, -.5f};
        } else if (!start) {
            const float y_ = middle(l_.search) + .92f * 30 * s;
            to = {l_.search.x - 12 * s, y_ + k * 1.6f * s, -1, 0};
        } else {
            const float size_ = std::min(l_.titleSize, l_.titleSize * std::min(l_.title.w, l_.w - l_.title.x - 12 * s) / float(wide("Search for a song", serif(l_.titleSize)) + 6)), y_ = middle(l_.title) + .86f * size_;
            if (l_.beside)
                to = {l_.title.x - 14 * s, y_ + k * 1.6f * s, -1, 0};
            else { // round what lies below them, and into the line from its other side
                to = {l_.title.x + std::min(l_.title.w, l_.w - l_.title.x - 12 * s), y_ - k * 1.6f * s, 1, 0, 50 * s};
                from.far = std::max(40 * s, l_.title.x + l_.title.w - from.x) * (1.2f - .4f * float(i) / float(std::max(1, n - 1)));
            }
        }
        // As those in the page of all sources: it is held in the search and hangs from there.
        loose ? ties_.tie(key, to, from, lit ? 1 : .3f, true) : ties_.tie(key, to, from, lit ? 1 : o->missing ? .12f : .34f, false, o->missing ? .5f : 1);
    }
}

// ---- whether to look where nothing is asked yet ----

std::vector<QString> Scene::addable() const
{
    std::vector<QString> all;
    for (const Player::Source &o : player_.sources())
        if (o.missing && o.addOn.can && o.addOn.busy.isEmpty() && !o.addOn.from.isEmpty())
            all.push_back(o.id);
    return all;
}

QString Scene::namesOf(const std::vector<QString> &ids, const char *and_) const
{
    QStringList all;
    for (const QString &id : ids)
        if (const Player::Source *o = source(id))
            all << called(o->name);
    if (all.size() < 2)
        return all.value(0);
    const QString last = all.takeLast();
    return all.join(", ") + and_ + last;
}

// A list's ID begins with its source; see library.List.
QString Scene::originOf(const QString &list, bool brief) const
{
    const auto one = [&](const QString &id) -> QString {
        if (id == "file" || id == "downloads")
            return "this computer";
        const Player::Source *o = source(id);
        return o ? called(o->name) : QString();
    };
    if (list.startsWith("from-file:"))
        return "from a file";
    if (!list.isEmpty())
        return one(list.section(':', 0, 0));
    QStringList all;
    for (const QString &id : likedAt_)
        if (const QString name = one(id); !name.isEmpty())
            all << name;
    if (all.size() < 2)
        return all.value(0);
    if (brief)
        return all[0] + " and " + QString::number(all.size() - 1) + " more";
    const QString last = all.takeLast();
    return all.join(", ") + " and " + last;
}

// Something was looked for that isn't here, or it was asked for more.
bool Scene::asksMore() const
{
    if (place_ != Place::Search || typed_.trimmed().isEmpty() || !lacks() || waits() || !player_.isOpen())
        return false;
    if (asking_)
        return true;
    const Player::Found &f = player_.found();
    const auto &all = player_.sources();
    const bool any = std::any_of(all.begin(), all.end(), [](const Player::Source &o) { return o.asked; });
    return f.text == typed_ && f.done && searched_ == typed_ && rows_.empty() && f.profile.isEmpty() && (!any || f.note.isEmpty()); // else that is said
}

// What a yes does is said before it.
QString Scene::aboutMore() const
{
    std::vector<QString> comes, left;
    QStringList failed, from;
    for (const Player::Source &o : player_.sources())
        if (o.missing && o.addOn.can) {
            if (o.addOn.busy == "adding")
                comes.push_back(o.id);
            else
                left.push_back(o.id);
            if (o.addOn.busy.isEmpty() && !o.addOn.note.isEmpty())
                failed << o.addOn.note.simplified();
            if (o.addOn.busy.isEmpty() && !o.addOn.from.isEmpty() && !from.contains(called(o.addOn.from)))
                from << called(o.addOn.from);
        }
    if (!comes.empty())
        return "Adding " + namesOf(comes) + "…";
    if (!failed.isEmpty() && !hushed_)
        return failed.join(' ');
    const std::vector<QString> all = addable();
    const QString none = player_.found().keys.isEmpty() ? "Nothing by that name was found here. " : "";
    if (later_ || all.empty())
        return none + namesOf(left) + (left.size() > 1 ? " aren't searched: they aren't added." : " isn't searched: it isn't added.");
    return "Look for “" + called(typed_) + "” on " + namesOf(all) + "? " + none + "Afloat fetches a small program for " + (all.size() > 1 ? "each" : "that") + " from " + from.join(" and ") + ". What you search for then goes to " + namesOf(all) + ".";
}

std::vector<Scene::Offer> Scene::moreOffers() const
{
    if (!asksMore())
        return {};
    const auto &sources = player_.sources();
    if (std::any_of(sources.begin(), sources.end(), [](const Player::Source &o) { return o.missing && o.addOn.busy == "adding"; }))
        return {};
    const std::vector<QString> all = addable();
    if (all.empty())
        return {{Act::ToSources, "Where the music comes from"}};
    const bool failed = std::any_of(all.begin(), all.end(), [&](const QString &id) { return !source(id)->addOn.note.isEmpty(); });
    if (failed && !hushed_)
        return {{Act::AddAll, "Try again"}, {Act::NotNow, "Not now"}};
    if (later_)
        return {{Act::Ask, "Look there, too"}};
    std::vector<Offer> v{{Act::AddAll, all.size() == 1 ? "Yes" : all.size() == 2 ? "Yes, both" : "Yes, all"}};
    if (all.size() > 1 && all.size() < 5 && l_.rows.h >= 225 * l_.s) // else there is no room for all of it; each has its own page, too
        for (const QString &id : all)
            v.push_back({Act::AddOne, "Only " + called(source(id)->name)});
    v.push_back({Act::NotNow, "Not now"});
    return v;
}

void Scene::searchable(const std::vector<Player::Source> &was)
{
    bool more = false, changed = false;
    QString note;
    for (const Player::Source &o : player_.sources())
        for (const Player::Source &w : was)
            if (w.id == o.id) {
                more = more || (o.asked && !w.asked && w.missing);
                changed = changed || (o.missing && o.addOn.note != w.addOn.note);
            }
    for (const Player::Source &o : player_.sources())
        if (o.missing && !o.addOn.note.isEmpty())
            note = o.addOn.note;
    if (more) { // the same words are looked for there, too
        asking_ = false;
        searched_.clear();
    }
    openRows();
    if ((more || changed) && !note.isEmpty() && !asksMore()) // else it stands there
        say(note);
}
