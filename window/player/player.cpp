#include "player.h"
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QTimer>
#include <algorithm>
#include <utility>

#ifdef Q_OS_WIN
#include <windows.h>
#include <aclapi.h>
#endif

namespace {

const QString version = QStringLiteral("23"); // WindowLine in player/window.go
constexpr qsizetype most = 256 << 20;        // of one line

QStringList strings(const QJsonValue &v)
{
    QStringList out;
    for (const QJsonValue &s : v.toArray())
        out << s.toString();
    return out;
}

// The variables that name the screen this window is on.
QJsonArray screen()
{
    QJsonArray all;
    for (const char *name : {"WAYLAND_DISPLAY", "DISPLAY", "XAUTHORITY", "XDG_SESSION_TYPE", "XDG_CURRENT_DESKTOP", "XDG_SESSION_DESKTOP", "DESKTOP_SESSION"})
        if (const QString v = qEnvironmentVariable(name); !v.isEmpty())
            all << name + ("=" + v);
    return all;
}

// Whether this user made the pipe: once a player has ended another one could take its name, and hear what is typed.
bool mine([[maybe_unused]] const QLocalSocket &line)
{
#ifdef Q_OS_WIN
    PSID owner = nullptr;
    PSECURITY_DESCRIPTOR all = nullptr;
    if (GetSecurityInfo(reinterpret_cast<HANDLE>(line.socketDescriptor()), SE_KERNEL_OBJECT, OWNER_SECURITY_INFORMATION, &owner, nullptr, nullptr, nullptr, &all) != ERROR_SUCCESS)
        return false;
    HANDLE token = nullptr;
    alignas(TOKEN_USER) BYTE me[sizeof(TOKEN_USER) + SECURITY_MAX_SID_SIZE];
    DWORD size = 0;
    const bool is = OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token) && GetTokenInformation(token, TokenUser, me, sizeof me, &size)
        && owner && EqualSid(owner, reinterpret_cast<TOKEN_USER *>(me)->User.Sid);
    if (token)
        CloseHandle(token);
    LocalFree(all);
    return is;
#else
    return true; // the folder it lies in is this user's
#endif
}

} // namespace

Player::Player(QObject *parent) : QObject(parent)
{
    connect(&line_, &QLocalSocket::connected, this, [this] {
        if (!mine(line_)) {
            line_.abort();
            return;
        }
        covers_.clear(); // this one may know others
        changes_ = 0;
        line_.write(QJsonDocument(QJsonObject{{"Folder", "/"}, {"Words", QJsonArray{"window", version}}}).toJson(QJsonDocument::Compact) + '\n');
        say("here", {{"screen", screen()}});
    });
    connect(&line_, &QLocalSocket::readyRead, this, &Player::read);
    connect(&line_, &QLocalSocket::disconnected, this, [this] {
        position_ = position();
        now_.playing = now_.waiting = false; // nothing is heard any more
        emit nowChanged();
        emit closed(why_);
    });
    connect(&line_, &QLocalSocket::errorOccurred, this, [this](QLocalSocket::LocalSocketError e) {
        if (e != QLocalSocket::PeerClosedError && line_.state() != QLocalSocket::ConnectedState && line_.state() != QLocalSocket::ClosingState)
            emit closed("Afloat isn't running");
    });
}

void Player::open(const QString &socket)
{
    ++turn_;
    line_.abort();
    half_.clear();
    seen_ = 0;
    told_ = false;
    why_.clear();
    wanted_.clear();
    line_.connectToServer(socket);
}

const Player::Song &Player::song(const QString &key) const
{
    static const Song none;
    const auto i = songs_.constFind(key);
    return i == songs_.constEnd() ? none : *i;
}

double Player::position() const
{
    const double p = position_ + (now_.playing && !now_.waiting && since_.isValid() ? since_.nsecsElapsed() * 1e-9 : 0);
    return now_.length > 0 ? std::min(p, now_.length) : p;
}

QString Player::cover(const QString &key, bool ask)
{
    const auto i = covers_.constFind(key);
    if (i != covers_.constEnd())
        return *i;
    if (key.isEmpty() || !ask || !isOpen())
        return {};
    covers_.insert(key, {});
    if (wanted_.isEmpty())
        QTimer::singleShot(0, this, [this] {
            if (!wanted_.isEmpty())
                say("cover", {{"keys", QJsonArray::fromStringList(wanted_)}});
            wanted_.clear();
        });
    wanted_ << key;
    return {};
}

// ---- what is told ----

void Player::read()
{
    const int turn = turn_;
    const QByteArray text = std::exchange(half_, {}) + line_.readAll();
    qsizetype begin = 0;
    for (qsizetype stop; (stop = text.indexOf('\n', std::max(begin, seen_))) >= 0; begin = stop + 1) {
        const bool good = take(QByteArray::fromRawData(text.constData() + begin, stop - begin));
        if (turn != turn_) // whoever heard of it has opened another line
            return;
        if (!good)
            return end("The player says what this window doesn't understand.");
    }
    half_ = text.mid(begin);
    seen_ = half_.size();
    if (seen_ > most)
        end("The player says what this window doesn't understand.");
}

void Player::end(const QString &why)
{
    ++turn_;
    why_ = why;
    half_.clear();
    seen_ = 0;
    line_.abort();
}

bool Player::take(const QByteArray &text)
{
    const QJsonDocument all = QJsonDocument::fromJson(text);
    if (!all.isObject())
        return false;
    const QJsonObject m = all.object();
    if (const QString error = m["error"].toString(); !error.isEmpty()) {
        why_ = error; // and it closes the line
        return true;
    }
    if (const QJsonArray songs = m["songs"].toArray(); !songs.isEmpty()) {
        for (const QJsonValue &v : songs) {
            const QString key = v["key"].toString();
            songs_[key] = {v["title"].toString(), v["artist"].toString(), v["length"].toDouble(), v["liked"].toBool(), v["version"].toString(), v["by"].toString(), v["away"].toBool()};
            for (const auto &[is, what] : {std::pair{"preview", "excerpt of 30 seconds"}, {"away", "not available now"}})
                if (v[is].toBool())
                    songs_[key].version += (songs_[key].version.isEmpty() ? "" : " · ") + QString(what);
            if (const QString lost = v["lost"].toString(); !lost.isEmpty())
                songs_[key].version += (songs_[key].version.isEmpty() ? "" : " · ") + lost;
            if (const auto c = covers_.constFind(key); c != covers_.constEnd() && c->isEmpty() && !wanted_.contains(key))
                covers_.erase(c); // more is known of it: there may be a picture by now
        }
        emit songsChanged();
    }
    if (const QJsonValue v = m["queue"]; v.isObject()) {
        const QJsonArray ids = v["ids"].toArray();
        const QStringList keys = strings(v["keys"]);
        const QJsonArray why = v["why"].toArray();
        if (ids.size() != keys.size())
            return false;
        queue_.resize(size_t(keys.size()));
        for (qsizetype i = 0; i < keys.size(); ++i)
            queue_[size_t(i)] = {quint64(ids[i].toInteger()), keys[i], Why(std::clamp(why[i].toInt(), 0, int(Similar)))};
        from_ = v["from"].toString();
        like_ = v["like"].toString();
        ownFollow_ = v["here"].toBool();
        left_ = v["back"].isString() ? std::optional(v["back"].toString()) : std::nullopt;
        at_ = std::clamp(v["at"].toInt(-1), -1, int(queue_.size()) - 1);
        emit queueChanged();
    }
    if (const QJsonValue v = m["likes"]; v.isArray()) {
        likes_ = strings(v);
        emit likesChanged();
    }
    if (const QJsonValue v = m["lists"]; v.isArray()) {
        told_lists_.clear();
        for (const QJsonValue &l : v.toArray())
            told_lists_.push_back({l["id"].toString(), l["title"].toString(), strings(l["keys"]), l["kept"].toBool(), l["own"].toBool(), l["since"].toInteger(), l["was"].toString()});
    }
    if (m["played"].isArray())
        played_ = strings(m["played"]);
    if (m["played"].isArray() || m["lists"].isArray())
        layLists();
    if (const QJsonValue v = m["opened"]; v.isObject()) {
        if (opened_.list.id != v["id"].toString())
            opened_ = {{v["id"].toString(), {}, {}, false}, {}, false};
        if (const QString title = v["title"].toString(); !title.isEmpty())
            opened_.list.title = title;
        opened_.list.keys = strings(v["keys"]);
        opened_.note = v["note"].toString();
        opened_.done = v["done"].toBool();
        emit listOpened();
    }
    if (const QJsonValue v = m["account"]; v.isObject()) {
        account_ = {v["name"].toString(), v["ended"].toBool(), v["step"].toString(), v["other"].toString(), v["note"].toString()};
        emit accountChanged();
    }
    if (const QJsonValue v = m["offer"]; v.isObject()) {
        offer_ = {v["text"].toString(), v["busy"].toBool()};
        emit offerChanged();
    }
    if (const QJsonValue v = m["reading"]; v.isObject()) {
        reads_ = {v["what"].toString(), v["at"].toInt(), v["of"].toInt()};
        emit readsChanged();
    }
    if (const QJsonValue v = m["sources"]; v.isArray()) {
        const auto was = std::exchange(sources_, {});
        for (const QJsonValue &o : v.toArray()) {
            const QJsonValue a = o["addon"];
            sources_.push_back({o["id"].toString(), o["name"].toString(), o["on"].toBool() && !o["missing"].toBool(), o["fixed"].toBool(), o["asked"].toBool(), o["who"].toString(), o["folder"].toString(), o["chosen"].toBool(), o["songs"].toInt(), o["trouble"].toString(), {o["server"]["address"].toString(), o["server"]["trying"].toBool(), o["server"]["note"].toString(), o["server"]["plain"].toBool()}, {o["tool"]["name"].toString(), o["tool"]["version"].toString(), o["tool"]["ours"].toBool(), o["tool"]["kept"].toBool()},
                                o["missing"].toBool(), {a["can"].toBool(), a["here"].toBool(), a["damaged"].toBool(), a["later"].toBool(), a["busy"].toString(), a["note"].toString(), a["from"].toString()}});
            if (std::any_of(was.begin(), was.end(), [&](const Source &w) { return w.id == sources_.back().id && !w.on && sources_.back().on; }))
                covers_.removeIf([&](const auto &c) { return c->isEmpty() && !wanted_.contains(c.key()); }); // it may have them
        }
        emit sourcesChanged();
    }
    if (const QJsonValue v = m["feedback"]; v.isObject()) {
        const QJsonValue t = v["try"];
        feedback_ = {v["due"].toString(), v["clicked"].toBool(), v["arrived"].toBool(), v["lies"].toBool(), v["answers"].toString(),
                     {t["id"].toString(), t["text"].toString(), t["over"].toBool(), t["why"].toString()}, {v["went"]["text"].toString(), v["went"]["at"].toInteger()}, v["version"].toString(), v["system"].toString(), v["failed"].toInt(), v["name"].toString()};
        emit feedbackChanged();
    }
    if (const QJsonValue v = m["more"]; v.isObject()) {
        others_ = {v["can"].toBool(), v["busy"].toBool(), v["asks"].toString(), v["note"].toString()};
        emit othersChanged();
    }
    if (const QJsonValue v = m["sounds"]; v.isArray())
        sounds_ = strings(v);
    if (const QJsonValue v = m["self"]; v.isObject()) {
        self_ = {v["version"].toString(), v["line"].toString(), v["keeps"].toString(), v["from"].toString(), v["ready"].toString(), v["goes"].toBool(), v["also"].toString().split(' ', Qt::SkipEmptyParts)};
        emit selfChanged();
    }
    if (const QJsonValue v = m["now"]; v.isObject()) {
        now_ = {v["playing"].toBool(), v["waiting"].toBool(), v["length"].toDouble(), v["note"].toString(), v["volume"].toInt(), v["louder"].toBool(),
                v["even"].toBool(), v["shuffle"].toBool(), v["autoplay"].toBool(), v["repeat"].toString(), v["profile"].toString(), v["titles"].toBool(), v["sound"].toString(), v["starts"].toString(), v["sung"].toBool(), v["background"].toBool(), v["guess"].toBool()};
        position_ = v["position"].toDouble();
        since_.start();
        if (!told_) { // this comes last
            told_ = true;
            emit opened();
        }
        emit nowChanged();
    }
    if (const QJsonValue v = m["found"]; v.isObject()) {
        std::vector<Set> lists;
        for (const QJsonValue &l : v["lists"].toArray())
            lists.push_back({l["key"].toString(), l["id"].toString(), l["title"].toString(), l["by"].toString(), l["count"].toInt(), l["artist"].toBool()});
        found_ = {v["for"].toString(), strings(v["keys"]), std::move(lists), v["done"].toBool(), v["whole"].toBool(), v["note"].toString(), v["profile"].toString()};
        emit foundChanged();
    }
    if (const QJsonValue v = m["people"]; v.isObject()) {
        people_ = {v["for"].toString(), {}, v["note"].toString()};
        for (const QJsonValue &p : v["people"].toArray())
            people_.all.push_back({p["key"].toString(), p["name"].toString(), p["likes"].toInt(), p["lists"].toInt()});
        emit peopleChanged();
    }
    if (const QJsonValue v = m["words"]; v.isObject()) {
        words_ = {v["key"].toString(), {}, v["note"].toString(), v["from"].toString()};
        for (const QJsonValue &l : v["lines"].toArray()) {
            QString lyric = l["text"].toString();
            // Keep space between words, and leave joining and direction marks
            // intact. Other control characters have no printed form.
            lyric.removeIf([](QChar c) { return c.category() == QChar::Other_Control && !c.isSpace(); });
            words_.lines.push_back({l["at"].toDouble(-1), lyric});
        }
        emit wordsChanged();
    }
    if (const QJsonValue v = m["wave"]; v.isObject()) {
        wave_ = {v["key"].toString(), {}};
        for (const QJsonValue &l : v["levels"].toArray())
            wave_.levels.push_back(float(std::clamp(l.toDouble(), 0., 1.)));
    }
    if (const QJsonValue v = m["cover"]; v.isObject()) {
        covers_[v["key"].toString()] = v["path"].toString();
        emit coverCame(v["key"].toString(), v["path"].toString());
    }
    if (const QJsonValue v = m["read"]; v.isObject())
        emit profileRead(v["text"].toString(), v["ok"].toBool());
    if (const QJsonValue v = m["changed"]; v.isObject()) {
        changes_ = std::max(0, changes_ - 1);
        emit changed({v["id"].toString(), v["text"].toString(), v["undo"].toBool(), v["there"].toBool()});
    }
    if (const QString s = m["said"].toString(); !s.isEmpty())
        emit said(s);
    if (const QJsonValue v = m["front"]; v.isObject())
        emit wantedInFront(v["token"].toString());
    if (m["hide"].toBool())
        emit putAway();
    if (m["stays"].toBool())
        emit stays();
    if (m["ended"].toBool())
        emit ended();
    if (const QJsonValue nearest = m["drop"]; m.contains("levels"))
        drop_ = nearest.isArray() ? Drop{nearest[0].toDouble(), float(std::clamp(nearest[1].toDouble(), 0., 1.))} : Drop{};
    for (const QJsonValue &l : m["levels"].toArray())
        emit heard(float(l[0].toDouble()), float(l[1].toDouble()), float(l[2].toDouble()));
    for (const QJsonValue &s : m["strokes"].toArray())
        emit struck(std::clamp(s[0].toDouble(), -.1, .3), float(std::clamp(s[1].toDouble(), -1., 1.)));
    return true;
}

void Player::layLists()
{
    lists_.clear();
    if (!played_.isEmpty())
        lists_.push_back({"played", "Played", played_, false});
    lists_.insert(lists_.end(), told_lists_.begin(), told_lists_.end());
    emit listsChanged();
}

const Player::List *Player::list(const QString &id) const
{
    const auto l = std::find_if(lists_.begin(), lists_.end(), [&](const List &o) { return o.id == id; });
    return l != lists_.end() ? &*l : !id.isEmpty() && opened_.list.id == id ? &opened_.list : nullptr;
}

QString Player::nowCalled(const QString &id) const
{
    const auto l = std::find_if(told_lists_.begin(), told_lists_.end(), [&](const List &o) { return !id.isEmpty() && o.was == id; });
    return l == told_lists_.end() ? id : l->id;
}

const Player::Set *Player::foundList(const QString &key) const
{
    const auto l = std::find_if(found_.lists.begin(), found_.lists.end(), [&](const Set &o) { return o.key == key; });
    return l == found_.lists.end() ? nullptr : &*l;
}

// ---- what is asked ----

void Player::say(const QString &what, QJsonObject with)
{
    if (!isOpen())
        return;
    with["do"] = what;
    line_.write(QJsonDocument(with).toJson(QJsonDocument::Compact) + '\n');
}

void Player::say(const QString &what) { say(what, {}); }

void Player::change(const QString &what, const QJsonObject &with)
{
    if (!isOpen())
        return;
    ++changes_;
    say(what, with);
}

void Player::setBackground(bool on) { say("background", {{"on", on}}); }
void Player::leave(bool quit) { say(quit ? "quit" : "close"); }
void Player::shown() { say("shown"); hear(true); }
void Player::cameToFront() { say("front"); }
void Player::toggle() { say("toggle"); }
void Player::next() { say("next"); }
void Player::previous() { say("previous"); }
void Player::seek(double seconds) { say("seek", {{"n", seconds}}); }
void Player::setVolume(int percent) { say("volume", {{"n", percent}}); }
void Player::allowLouder() { say("louder"); }
void Player::setEven(bool on) { say("even", {{"on", on}}); }
void Player::setShuffle(bool on) { say("shuffle", {{"on", on}}); }
void Player::setAutoplay(bool on) { say("autoplay", {{"on", on}}); }
void Player::setRepeat(const QString &how) { say("repeat", {{"text", how}}); }
void Player::play(const QStringList &keys, int first, const QString &from, const QString &list) { say("play", {{"keys", QJsonArray::fromStringList(keys)}, {"n", first}, {"text", from}, {"list", list}}); }
void Player::back() { say("back"); }
void Player::openList(const QString &id, const QString &title)
{
    if (opened_.list.id != id && !title.isEmpty()) // its name is there before its songs
        opened_ = {{id, title, {}, false}, {}, false};
    if (opened_.list.id != id)
        for (const Set &s : found_.lists)
            if (s.id == id)
                opened_ = {{id, s.title, {}, false}, {}, false};
    say("open", {{"text", id}});
}
void Player::keepList(const QString &id, bool on)
{
    if (const List *l = list(id); l && l != &opened_.list && !on)
        opened_ = {{l->id, l->title, l->keys, false}, {}, true}; // it goes on being shown
    say("keep", {{"text", id}, {"on", on}});
}
void Player::makeList(const QString &title, const QStringList &keys) { change("make", {{"text", title}, {"keys", QJsonArray::fromStringList(keys)}}); }
void Player::putIn(const QString &id, const QStringList &keys, bool again)
{
    QJsonObject with{{"list", id}, {"keys", QJsonArray::fromStringList(keys)}};
    if (again)
        with["on"] = true;
    change("putin", with);
}
void Player::renameList(const QString &id, const QString &title) { change("rename", {{"list", id}, {"text", title}}); }
void Player::takeOut(const QString &id, int at, const QString &key) { change("takeout", {{"list", id}, {"n", at}, {"keys", QJsonArray{key}}}); }
void Player::shift(const QString &id, int from, const QString &key, int to) { change("shift", {{"list", id}, {"n", from}, {"keys", QJsonArray{key}}, {"to", to}}); }
void Player::discard(const QString &id) { change("discard", {{"list", id}}); }
void Player::undo() { change("undo", {}); }
void Player::point(const QStringList &keys) { say("point", {{"keys", QJsonArray::fromStringList(keys)}}); }
void Player::playNow(const QString &key) { say("playnow", {{"keys", QJsonArray{key}}}); }
void Player::add(const QStringList &keys) { say("add", {{"keys", QJsonArray::fromStringList(keys)}}); }
void Player::jump(quint64 entry) { say("jump", {{"id", qint64(entry)}}); }
void Player::remove(quint64 entry) { say("remove", {{"id", qint64(entry)}}); }
void Player::like(const QStringList &keys, bool on) { say("like", {{"keys", QJsonArray::fromStringList(keys)}, {"on", on}}); }
void Player::find(const QString &text) { say("find", {{"text", text}}); }
void Player::search(const QString &text) { say("search", {{"text", text}}); }
void Player::setTitles(bool clean) { say("titles", {{"on", clean}}); }
void Player::setSound(const QString &name) { say("sound", {{"text", name}}); }
void Player::setSung(bool on) { say("sung", {{"on", on}}); }
void Player::askForWave(const QString &song) { say("wave", {{"keys", QJsonArray{song}}}); }
void Player::askForWords() { say("words"); }
void Player::takeWords(const QString &file) { file.isEmpty() ? say("file") : say("file", {{"text", file}}); }
void Player::openLists(const QStringList &files) { files.isEmpty() ? say("lists") : say("lists", {{"values", QJsonArray::fromStringList(files)}}); }
void Player::takeLists(bool yes) { say("take", {{"on", yes}}); }
void Player::notThisSong() { say("wrong"); }
void Player::searchPeople(const QString &text) { say("people", {{"text", text}}); }
void Player::readProfile(const QString &address) { say("profile", {{"text", address}}); }
void Player::readProfileOf(const QString &person) { say("profile", {{"keys", QJsonArray{person}}}); }
void Player::setKeeps(bool on) { say("updates", {{"on", on}}); }
void Player::setStarts(bool on) { say("starts", {{"on", on}}); }
void Player::signIn()
{
    say("signin", {{"screen", screen()}}); // the browser opens where this window is
}
void Player::signInWith(const QString &access, const QString &refresh) { say("signin", {{"values", QJsonArray{access, refresh}}}); }
void Player::signInYes() { say("signinyes"); }
void Player::signInStop() { say("signinstop"); }
void Player::signOut() { say("signout"); }
void Player::sendNote(const QString &text) { say("send", {{"text", text}}); }
void Player::bottleFloated(const QString &kind) { say("floated", {{"text", kind}}); }
void Player::bottleClicked(const QString &kind) { say("clicked", {{"text", kind}}); }
void Player::leaveProfile() { say("profile", {{"text", "off"}}); }
void Player::keepTool(bool on) { say("tool", {{"on", on}}); }
void Player::addSource(const QString &source) { say("addsource", {{"text", source}}); }
void Player::removeSource(const QString &source) { say("removesource", {{"text", source}}); }
void Player::addOther(const QString &from) { from.isEmpty() ? say("another") : say("another", {{"text", from}}); }
void Player::addOtherYes(bool yes) { say("anotheryes", {{"on", yes}}); }
void Player::turn(const QString &source, bool on) { say("source", {{"text", source}, {"on", on}}); }
void Player::setFolder(const QString &path) { path.isEmpty() ? say("folder") : say("folder", {{"text", path}}); }
void Player::connectServer(const QString &address, const QString &name, const QString &password, bool plain) { say("server", {{"values", QJsonArray{address, name, password}}, {"on", plain}}); }
void Player::stopServer() { say("serverstop"); }
void Player::leaveServer() { say("serveroff"); }
void Player::usualFolder() { say("usualfolder"); }
void Player::hear(bool on) { say("levels", {{"on", on}}); }
