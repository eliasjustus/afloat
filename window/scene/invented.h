#pragma once
#include <QDateTime>
#include <QDir>
#include <QElapsedTimer>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLocalServer>
#include <QLocalSocket>
#include <QPointer>
#include <QTemporaryDir>
#include <QTimer>
#include <cmath>
#include <functional>
#include <tuple>

// For tests and for looking: says it is the player and has an invented library. Nothing is heard and nothing is kept.
class Invented : public QObject {
public:
    struct Song { QString title, artist; double length; bool liked; };
    struct List { QString title; QList<int> songs; bool kept = false; bool own = false; QString id{}, was{}; double since = 0; };

    QList<Song> songs;
    QList<List> lists;
    QList<List> others; // lists of others, found by their names
    QList<int> played;
    QString from; // the queue
    int like = -1;              // or the song it began with
    QString left; bool leaves = false; // the list that was left
    QList<int> whys;            // of the queue, 0 where it says nothing
    double slow = 0; // seconds till a list of others is there
    double late = 0; // and till a song's words are
    bool deaf = false; // it hears, and answers nothing
    QList<int> queue;
    QList<quint64> ids;
    int at = 0;
    bool playing = true, shuffle = false, even = true, autoplay = true, titles = true, sung = true;
    bool only = false; // somebody looks at it, and is told what doesn't happen
    QString sound = "Flat", starts; // at login
    QString repeat = "off";
    int volume = 70;
    bool louder = false;
    double position = 47;
    QList<QJsonObject> asked; // all that was
    bool reads = true;        // a profile is read at once
    bool well = true;         // and it can be
    QString profile;          // whose likes and lists are read
    QJsonObject account;      // the sign-in, as it is told
    QJsonArray values;        // that were pasted
    QList<QJsonObject> from_; // where music comes from
    QJsonObject self{{"version", "1.0"}, {"line", "1.0, the newest on 24 Dec 2026"}, {"keeps", "on"}, {"from", "example.org"}}; // which Afloat it is
    void tellSelf() { say({{"self", self}}); }
    void tellSources(const QString &id = {}, const QJsonObject &with = {}) // one of them may be another now
    {
        QJsonArray all;
        for (QJsonObject &o : from_) {
            for (auto i = with.begin(); i != with.end() && o["id"] == id; ++i)
                o[i.key()] = i.value();
            if (o["id"] == "soundcloud")
                o["who"] = profile;
            if (o["id"] != "file")
                o["asked"] = o.value("on").toBool() && !o["missing"].toBool() && (o["id"] != "server" || !o["server"].toObject()["address"].toString().isEmpty());
            all << o;
        }
        say({{"sources", all}});
    }
    // What is written to Afloat's makers goes nowhere: it is kept in sent.
    QJsonObject feedback{{"version", "dcb65225"}, {"system", "Linux"}};
    QStringList sent, bottles; // bottles: what came by or was clicked
    double answers = .3;      // seconds the inbox takes, less than none: for ever
    QString unsent;           // why it doesn't take one
    void tellFeedback(const QJsonObject &more = {})
    {
        for (auto i = more.begin(); i != more.end(); ++i)
            feedback[i.key()] = i.value();
        say({{"feedback", feedback}});
    }
    QJsonObject goes(const QString &text) { return {{"id", "try " + QString::number(++tries)}, {"text", text}}; } // a sending
    int tries = 0;
    void arrives(const QString &text)
    {
        QJsonObject t = feedback["try"].toObject();
        t["over"] = true, t["why"] = unsent;
        if (!unsent.isEmpty())
            return tellFeedback({{"try", t}});
        sent << text;
        tellFeedback({{"try", t}, {"arrived", true}, {"went", QJsonObject{{"text", text}, {"at", QDateTime::currentMSecsSinceEpoch()}}}});
    }
    void tellAddOn(const QString &id, const QJsonObject &with) // one that comes and goes, or what is done with it
    {
        for (const QJsonObject &o : from_)
            if (o["id"] == id) {
                QJsonObject now = o["addon"].toObject();
                for (auto i = with.begin(); i != with.end(); ++i)
                    now[i.key()] = i.value();
                return tellSources(id, {{"addon", now}});
            }
    }
    // As in an Afloat that doesn't bring them along: neither is added yet.
    void bare()
    {
        for (QJsonObject &o : from_)
            if (o["id"] == "soundcloud" || o["id"] == "youtube")
                o["missing"] = true, o["addon"] = QJsonObject{{"can", true}, {"from", "example.org"}}, o["on"] = false, o["tool"] = {};
        more_ = true;
    }
    bool more_ = false;     // others can be added
    double adding = 1.4;    // seconds that takes
    QString refuses;        // why one isn't added
    void tellMore(QJsonObject now = {})
    {
        now["can"] = more_;
        say({{"more", now}});
    }
    void came(const QString &id)
    {
        tellSources(id, {{"missing", !refuses.isEmpty()}, {"on", refuses.isEmpty()}});
        tellAddOn(id, {{"busy", ""}, {"note", refuses}, {"here", refuses.isEmpty()}, {"damaged", false}});
    }
    void tellServer(const QJsonObject &with)
    {
        for (const QJsonObject &o : from_)
            if (o["id"] == "server") {
                QJsonObject now = o["server"].toObject();
                for (auto i = with.begin(); i != with.end(); ++i)
                    now[i.key()] = i.value();
                return tellSources("server", {{"server", now}});
            }
    }
    // Playlists of one's own, as player/made.go has them.
    QList<QList<List>> before;
    double changes = 1000; // when the last one was
    QString idOf(int i) const { return !lists[i].id.isEmpty() ? lists[i].id : lists[i].kept ? "other:" + lists[i].title : QString::number(i); }
    int own(const QString &title, const QList<int> &songs)
    {
        lists.prepend({title, songs, false, true, "own:" + QString::number(++made_), {}, ++changes});
        return 0;
    }
    void changesOwn(const QString &what, const QJsonObject &o)
    {
        const auto tells = [&](const QString &text, const QString &id, bool undo, bool there = false) {
            tellLists();
            say({{"changed", QJsonObject{{"id", id}, {"text", text}, {"undo", undo}, {"there", there}}}});
        };
        const auto called = [&](const QString &t) { return "“" + t + "”"; };
        if (what == "undo") {
            if (before.isEmpty())
                return tells("There is nothing to take back.", {}, false);
            const bool back = before.last().size() > lists.size();
            lists = before.takeLast();
            return tells(back ? "It is back" : "Taken back", lists.isEmpty() ? QString() : idOf(0), false);
        }
        const QList<List> was = lists;
        QList<int> songs;
        for (const auto &k : o["keys"].toArray())
            songs << number(k);
        if (what == "make") {
            const QString name = o["text"].toString().simplified();
            own(name.isEmpty() ? "New playlist" : name, songs);
            before << was;
            return tells(songs.isEmpty() ? QString() : "In " + called(lists[0].title) + " now", lists[0].id, true);
        }
        int i = 0;
        while (i < lists.size() && idOf(i) != o["list"].toString())
            ++i;
        if (i == lists.size() || !lists[i].own)
            return tells("That list isn't there any more.", {}, false);
        List &l = lists[i];
        const int n = o["n"].toInt();
        QString text;
        if (what == "putin") {
            int went = 0;
            for (const int s : songs)
                if (o["on"].toBool() || !l.songs.contains(s))
                    l.songs << s, ++went;
            if (!went)
                return tells("Already in " + called(l.title), {}, false, true);
            text = went == 1 ? "In " + called(l.title) + " now" : QString::number(went) + " songs are in " + called(l.title) + " now";
        } else if (what == "rename") {
            l.title = o["text"].toString().simplified();
            text = "Called " + called(l.title) + " now";
        } else if (what == "takeout" && n < l.songs.size() && l.songs[n] == songs.value(0)) {
            l.songs.remove(n);
            text = "Taken out of " + called(l.title);
        } else if (what == "shift" && n < l.songs.size() && l.songs[n] == songs.value(0)) {
            l.songs.move(n, std::clamp(int(o["to"].toInt()), 0, int(l.songs.size()) - 1));
            text = "Moved";
        } else if (what == "discard") {
            text = "Deleted " + called(l.title);
            const QString id = idOf(i);
            lists.remove(i);
            before << was;
            return tells(text, id, true);
        } else
            return tells("That list isn't there any more.", {}, false);
        before << was;
        l.since = ++changes;
        if (l.id.startsWith("from-file:")) { // it is the listener's now
            l.was = l.id;
            l.id = "own:" + QString::number(++made_);
        }
        tells(text, l.id, true);
    }
    void rename(int song, const QString &title)
    {
        songs[song].title = title;
        tellSongs({song});
    }
    void tellAccount(const QJsonObject &now) { say({{"account", account = now}}); }
    void signedIn(const QString &name)
    {
        profile = name;
        tellAccount({{"name", name}});
        tellNow();
    }
    QStringList covers;       // files; a song without one: every ninth
    std::function<QJsonArray(int)> wave; // how loud a song is along its way
    std::function<QStringList(int)> verse; // the words of a song
    QString wordsFrom = "lrclib.net";
    QString offers = "“From a file”, 3 songs. To play a song from it, its title and artist go to YouTube and SoundCloud, and to lrclib.net for its words."; // what is in a file with playlists
    bool guess = false; // the song was found by its name

    Invented(int count, const QString &coversIn = {}, bool longNames = false)
    {
        static const char *first[] = {"Midnight", "Slow", "Paper", "Winter", "Lantern", "Second", "Hollow", "Silver", "Late", "Open", "Broken", "Little", "Northern", "Quiet", "Glass", "Seven", "Falling", "Copper", "Distant", "Velvet"};
        static const char *second[] = {"Drive", "River", "Moon", "Sun", "Light", "Hand", "Coast", "Room", "Letter", "Water", "Engine", "Garden", "Signal", "Summer", "Mirror", "Harbour", "Static", "Morning", "Avenue"};
        static const char *who[] = {"Check Artist", "Halden Park", "Nine Lamps", "Marlow & Finch", "The Quiet Mile", "Oda Vester", "North Pier", "Ilse Brandt", "Low Tide Club", "Tenfold", "Arden Ray", "Station Eleven Choir", "Mira Solano"};
        static const char *tail[] = {"", "", "", "", "", " (Extended Mix)", "", "", " II", "", "", " – Live at the Old Mill"};
        static const char *edits[] = {" (Slowed + Reverb)", " – Nightcore Edit [Free Download]", " ft. Somebody Else (Uptempo Remix)", " 夜に駆ける", ""};
        static const char *names[] = {"Driving home", "Rain on the window", "Sundays", "Loud", "Songs for Mira", "Before sleep", "Found in 2026", "Slow water", "Kitchen", "Long way north", "Only drums", "Unsorted"};
        for (int i = 0; i < count; ++i)
            songs.push_back({QString::fromUtf8(first[(i * 7 + i / 19) % 20]) + " " + second[(i * 5 + i / 20) % 19] + QString::fromUtf8(longNames ? edits[i * 3 % 5] : tail[i * 5 % 12]), who[(i * 3 + i / 13) % 13], 140. + i * 37 % 190, i % 13 != 5});
        for (int l = 0; l < 12 && count; ++l) {
            List s{names[l], {}};
            for (int i = 0, n = 9 + l * 17 % 40; i < n; ++i)
                s.songs.push_back((l * 31 + i * (3 + l % 4)) % count);
            lists.push_back(s);
        }
        from_ = {{{"id", "file"}, {"name", "Your music"}, {"on", true}, {"fixed", true}, {"folder", QDir::homePath() + "/Music"}, {"songs", count}}, {{"id", "soundcloud"}, {"name", "SoundCloud"}, {"on", true}}, {{"id", "youtube"}, {"name", "YouTube"}, {"on", true}, {"tool", QJsonObject{{"name", "yt-dlp"}, {"version", "2027.01.05"}, {"ours", true}, {"kept", true}}}}, {{"id", "server"}, {"name", "Home server"}, {"on", true}}};
        for (int i = 2; i < std::min(count, 40); i += 3)
            played << i;
        if (count)
            others = {{"Midnight trains", {3, 5, 8, 1}}, {"Slow light, and everything else that is good to hear after midnight in the kitchen", {2, 4, 6}}, {"Nothing at midnight", {}}};
        for (int i = 0; i < std::min(count, 26); ++i)
            put(queue.size(), i);
        if (!coversIn.isEmpty())
            for (const QFileInfo &f : QDir(coversIn).entryInfoList({"*.jpg", "*.png"}, QDir::Files, QDir::Name))
                covers << f.absoluteFilePath();
        wave = [](int i) { // every fourth one nobody has drawn
            QJsonArray l;
            for (int n = 0; n < 400 && i % 4 != 3; ++n) {
                const double u = n / 400., part = std::floor(u * (7 + i % 4)), full = .35 + .6 * std::fabs(std::sin(part * 2.4 + i));
                l << std::clamp(full * (.55 + .45 * std::fabs(std::sin(n * 12.9898 + std::sin(n * 78.233) * 43.7))) * (n < 24 ? .3 : 1), 0., 1.);
            }
            return l;
        };
        verse = [](int) {
            return QStringList{"Lanterns over water", "nobody is counting time", "Every light a letter", "folded once and let to run", "", "Morning on the ridge", "and the river has your name", "Carry it down slowly", "past the houses, past the mill", "Homeward again", "with the colours running through my hands", "Nothing here is broken", "it is only on its way", "Leave the window open", "let the river in"};
        };
        server_.listen(dir_.path() + "/socket");
        connect(&server_, &QLocalServer::newConnection, this, [this] {
            end_ = server_.nextPendingConnection();
            connect(end_, &QLocalSocket::readyRead, this, [this] {
                while (end_ && end_->canReadLine())
                    take(QJsonDocument::fromJson(end_->readLine()).object());
            });
        });
        since_.start();
        connect(&beat_, &QTimer::timeout, this, [this] {
            if (!playing)
                return;
            const double t = position + since_.elapsed() / 1000., b = std::fmod(t, 60 / 124.), quiet = std::fmod(t, 30) > 26.8 ? .15 : 1;
            say({{"levels", QJsonArray{QJsonArray{(.25 + .6 * std::exp(-b * 9)) * quiet, .3 + .15 * std::sin(t * .7), .2 + .1 * std::sin(t * 1.3)}}}});
            for (const double half : {0., 30 / 124.}) // told a tenth of a second ahead
                if (const double in = std::fmod(half - b + 60 / 124., 60 / 124.); in > .1 - 1 / 30. && in <= .1)
                    say({{"strokes", QJsonArray{QJsonArray{in, half ? -.5 * quiet : .8 * quiet}}}});
        });
    }
    QString socket() const { return server_.fullServerName(); }
    QSet<int> apart; // songs whose artist has no page
    QString why;     // an artist's page can't be read
    static QString pageOf(const QString &artist) { return "soundcloud:@" + artist.toLower().replace(' ', '-').remove('&'); }
    static QString key(int i) { return "invented:" + QString::number(i); }

    void say(const QJsonObject &o)
    {
        if (end_ && end_->isOpen()) {
            end_->write(QJsonDocument(o).toJson(QJsonDocument::Compact) + '\n');
            end_->flush();
        }
    }
    void leave() { if (end_) end_->abort(); }
    void tellQueue()
    {
        QJsonArray k, n, w;
        for (int i = 0; i < queue.size(); ++i) {
            k << key(queue[i]);
            n << qint64(ids[i]);
            w << whys.value(i);
        }
        QJsonObject q{{"at", queue.isEmpty() ? -1 : at}, {"ids", n}, {"keys", k}, {"why", w}, {"from", from}, {"here", false}};
        if (like >= 0)
            q["like"] = key(like);
        if (leaves)
            q["back"] = left;
        say({{"queue", q}});
    }
    void tellLists()
    {
        QJsonArray l;
        for (int i = 0; i < lists.size(); ++i)
            l << QJsonObject{{"id", idOf(i)}, {"title", lists[i].title}, {"keys", keysOf(lists[i].songs)}, {"kept", lists[i].kept}, {"own", lists[i].own}, {"since", lists[i].since}, {"was", lists[i].was}};
        say({{"lists", l}});
    }
    void tellNow(const QString &note = {})
    {
        since_.restart();
        tellSources();
        tellMore();
        tellSelf();
        say({{"now", QJsonObject{{"playing", playing}, {"waiting", false}, {"position", position}, {"length", queue.isEmpty() ? 0 : songs[queue[at]].length}, {"note", note}, {"volume", volume}, {"louder", louder}, {"even", even}, {"shuffle", shuffle}, {"repeat", repeat}, {"autoplay", autoplay}, {"profile", profile}, {"titles", titles}, {"sound", sound}, {"starts", starts}, {"sung", sung}, {"guess", guess}}}});
    }
    void to(int n)
    {
        if (queue.isEmpty())
            return;
        at = (n % int(queue.size()) + int(queue.size())) % int(queue.size());
        if (why_(); whys[at] == 1)
            whys[at] = 2;
        position = 0;
        playing = true;
        tellQueue();
        tellNow();
    }

    void why_() { whys.resize(queue.size()); }
    void tellLikes()
    {
        QList<int> v;
        for (int i = 0; i < songs.size(); ++i)
            if (songs[i].liked)
                v << i;
        say({{"likes", keysOf(v)}});
    }

private:
    QTemporaryDir dir_;
    QLocalServer server_;
    QPointer<QLocalSocket> end_;
    QTimer beat_;
    QElapsedTimer since_;
    quint64 nextId_ = 1;
    int made_ = 0;

    struct Left { QList<int> queue, whys; QList<quint64> ids; int at = 0; QString from; double position = 0; } was_;

    void put(qsizetype where, int song, int because = 0)
    {
        why_();
        whys.insert(where, because);
        queue.insert(where, song);
        ids.insert(where, nextId_++);
    }
    static int number(const QJsonValue &k) { return k.toString().section(':', 1).toInt(); }
    // Everybody whose name has these letters.
    void tellPeople(const QString &text)
    {
        static const std::tuple<const char *, int, int> all[] = {{"Ana Fairwater", 214, 3}, {"anabel", 0, 0}, {"Ana", 1, 12}, {"DJ Anatole", 5120, 41}, {"Nana & the Late Trains", 33, 1}, {"Mira Solano", 80, 0}};
        QJsonArray a;
        for (int i = 0; i < 6; ++i)
            if (const auto &[name, likes, lists] = all[i]; QString(name).contains(text.trimmed(), Qt::CaseInsensitive))
                a << QJsonObject{{"key", "person:" + QString::number(i)}, {"name", name}, {"likes", likes}, {"lists", lists}};
        say({{"people", QJsonObject{{"for", text}, {"people", a}}}});
    }
    QJsonArray keysOf(const QList<int> &v) const
    {
        QJsonArray a;
        for (int i : v)
            a << key(i);
        return a;
    }
    void tellSongs(const QList<int> &which)
    {
        for (qsizetype from = 0; from < which.size(); from += 200) {
            QJsonArray a;
            for (int i : which.mid(from, 200))
                a << QJsonObject{{"key", key(i)}, {"title", songs[i].title}, {"artist", songs[i].artist}, {"length", songs[i].length}, {"liked", songs[i].liked}, {"version", i % 6 == 4 ? "slowed · reverb" : ""}, {"preview", i % 11 == 7}, {"away", false}, {"by", apart.contains(i) ? QString() : pageOf(songs[i].artist)}};
            say({{"songs", a}});
        }
    }
    void tellFound(const QString &text, bool done)
    {
        QList<int> v;
        if (!text.trimmed().isEmpty())
            for (int i = 0; i < songs.size() && v.size() < 60; ++i)
                if ((songs[i].title + " " + songs[i].artist).contains(text.trimmed(), Qt::CaseInsensitive))
                    v << i;
        const bool person = text.startsWith("soundcloud.com/");
        QJsonArray k = keysOf(v), sets;
        for (int i : v)
            if (done && songs[i].artist.compare(text.trimmed(), Qt::CaseInsensitive) == 0) {
                const QString id = pageOf(songs[i].artist);
                sets << QJsonObject{{"key", "list:" + id}, {"id", id}, {"title", songs[i].artist}, {"artist", true}};
                k.insert(std::min(3, int(k.size())), "list:" + id);
                break;
            }
        for (int i = 0, at = 3; i < others.size(); ++i)
            if (done && others[i].title.contains(text.trimmed(), Qt::CaseInsensitive)) {
                sets << QJsonObject{{"key", "list:other:" + others[i].title}, {"id", "other:" + others[i].title}, {"title", others[i].title}, {"by", "Oda Vester"}, {"count", others[i].songs.size()}};
                k.insert(std::min(at++, int(k.size())), "list:other:" + others[i].title);
            }
        say({{"found", QJsonObject{{"for", text}, {"keys", k}, {"lists", sets}, {"done", done}, {"whole", false}, {"note", ""}, {"profile", person && done ? text.section('/', 1) : QString()}}}});
    }
    void take(const QJsonObject &o)
    {
        asked << o;
        if (deaf && !o.contains("Words"))
            return;
        const QString what = o["do"].toString();
        const auto keys = o["keys"].toArray();
        if (o.contains("Words")) {
            QList<int> all;
            for (int i = 0; i < songs.size(); ++i)
                all << i;
            tellSongs(all);
            tellQueue();
            tellLikes();
            tellLists();
            say({{"played", keysOf(played)}});
            say({{"sounds", QJsonArray{"Flat", "Rock", "Pop", "Jazz", "Classical", "Bass Boost", "Treble Boost", "Vocal", "Electronic", "Acoustic", "Late Night"}}});
            tellFeedback();
            tellNow();
        } else if (what == "send") {
            tellFeedback({{"try", goes(o["text"].toString())}});
            if (answers >= 0)
                QTimer::singleShot(int(answers * 1000), this, [this, text = o["text"].toString()] { arrives(text); });
        } else if (what == "floated" || what == "clicked") {
            const QString kind = o["text"].toString();
            bottles << what + " " + kind;
            QJsonObject now{{"due", ""}, {"clicked", feedback["clicked"].toBool() || what == "clicked"}};
            if (kind == "back")
                now["lies"] = what == "floated", now["answers"] = what == "floated" ? feedback["answers"].toString() : QString();
            tellFeedback(now);
        } else if (what == "toggle") {
            position += playing ? since_.elapsed() / 1000. : 0;
            playing = !playing;
            tellNow();
        } else if (what == "next" || what == "previous")
            to(at + (what == "next" ? 1 : -1));
        else if (what == "seek") {
            position = o["n"].toDouble();
            tellNow();
        } else if (what == "volume" || what == "even" || what == "shuffle" || what == "autoplay" || what == "titles" || what == "repeat" || what == "sound" || what == "sung") {
            position += playing ? since_.elapsed() / 1000. : 0;
            if (what == "volume") {
                volume = std::min(o["n"].toInt(), louder ? 127 : 100);
                louder = louder && volume >= 100;
            }
            else if (what == "repeat")
                repeat = o["text"].toString();
            else if (what == "sound")
                sound = o["text"].toString();
            else
                (what == "even" ? even : what == "shuffle" ? shuffle : what == "titles" ? titles : what == "sung" ? sung : autoplay) = o["on"].toBool();
            tellNow();
        } else if (what == "updates") {
            self["keeps"] = o["on"].toBool() ? "on" : "off";
            tellSelf();
        } else if (what == "louder") {
            louder = volume == 100;
            position += playing ? since_.elapsed() / 1000. : 0;
            tellNow();
        } else if (what == "play") {
            queue.clear();
            ids.clear();
            whys.clear();
            like = -1;
            leaves = false;
            for (const auto &k : keys)
                put(queue.size(), number(k));
            from = o["text"].toString();
            to(o["n"].toInt());
        } else if (what == "open" && o["text"].toString().startsWith("soundcloud:@")) {
            QTimer::singleShot(int(slow * 1000), this, [this, id = o["text"].toString()] {
                QList<int> v;
                QString name;
                for (int i = 0; i < songs.size() && why.isEmpty(); ++i)
                    if (pageOf(songs[i].artist) == id) {
                        v << i;
                        name = songs[i].artist;
                    }
                say({{"opened", QJsonObject{{"id", id}, {"title", name}, {"keys", keysOf(v)}, {"done", true}, {"note", why}}}});
            });
        } else if (what == "open") {
            for (const List &l : others)
                if ("other:" + l.title == o["text"].toString())
                    QTimer::singleShot(int(slow * 1000), this, [this, l] { say({{"opened", QJsonObject{{"id", "other:" + l.title}, {"keys", keysOf(l.songs)}, {"done", true}, {"note", ""}}}}); });
        } else if (what == "make" || what == "putin" || what == "rename" || what == "takeout" || what == "shift" || what == "discard" || what == "undo") {
            changesOwn(what, o);
        } else if (what == "keep") {
            const auto same = [&](const List &l) { return "other:" + l.title == o["text"].toString(); };
            lists.removeIf(same);
            if (const auto l = std::find_if(others.begin(), others.end(), same); l != others.end() && o["on"].toBool())
                lists.prepend({l->title, l->songs, true});
            tellLists();
        } else if (what == "playnow" || what == "add") {
            const bool now = what == "playnow";
            qsizetype where = queue.isEmpty() ? 0 : at + 1;
            if (now && like < 0 && !queue.isEmpty()) { // it leaves the list
                why_();
                was_ = {queue, whys, ids, at, from, position + (playing ? since_.elapsed() / 1000. : 0)};
                left = from;
                leaves = true;
                from.clear();
            }
            why_();
            if (now) // of what waited only what was added stays
                for (qsizetype i = queue.size() - 1; i >= where; --i)
                    if (whys[i] != 1)
                        queue.remove(i), ids.remove(i), whys.remove(i);
            while (!now && where < whys.size() && whys[where] == 1)
                ++where;
            for (const auto &k : keys)
                put(where++, number(k), !now);
            if (now)
                like = number(keys[0]);
            now ? to(queue.size() == 1 ? 0 : at + 1) : tellQueue();
        } else if (what == "back") {
            if (!leaves)
                return;
            queue = was_.queue, whys = was_.whys, ids = was_.ids, from = was_.from, like = -1, leaves = false;
            to(was_.at);
            position = was_.position;
            tellNow();
        } else if (what == "jump")
            to(int(ids.indexOf(quint64(o["id"].toInteger()))));
        else if (what == "remove") {
            if (const auto i = ids.indexOf(quint64(o["id"].toInteger())); i >= 0) {
                ids.remove(i);
                queue.remove(i);
                if (i < whys.size())
                    whys.remove(i);
                at -= i < at;
                tellQueue();
            }
        } else if (what == "like") {
            QList<int> v;
            for (const auto &k : keys) {
                songs[number(k)].liked = o["on"].toBool();
                v << number(k);
            }
            tellSongs(v);
            tellLikes();
        } else if (what == "find")
            tellFound(o["text"].toString(), false);
        else if (what == "search")
            QTimer::singleShot(300, this, [this, text = o["text"].toString()] { tellFound(text, true); });
        else if (what == "people")
            QTimer::singleShot(100, this, [this, text = o["text"].toString()] { tellPeople(text); });
        else if (what == "profile") {
            const bool off = o["text"].toString() == "off";
            if (off || well) {
                profile = off ? "" : keys.isEmpty() ? "someone" : "Ana Fairwater";
                tellNow();
            }
            if (reads)
                say({{"read", QJsonObject{{"text", off ? "Gone from here" : well ? "Read 2 likes and 1 list" : "SoundCloud can't be reached."}, {"ok", off || well}}}});
        }
        else if (what == "starts") {
            starts = o["on"].toBool() ? "on" : "off";
            tellNow();
        } else if (what == "signin") {
            values = o["values"].toArray();
            if (only)
                return tellAccount({{"note", "This window only shows how Afloat looks. The real one opens your browser here."}});
            tellAccount({{"step", values.isEmpty() ? "opening" : "checking"}});
        } else if (what == "signinyes") {
            profile = account["other"].toString();
            tellAccount({{"name", profile}});
            tellNow();
        } else if (what == "source") {
            tellSources(o["text"].toString(), {{"on", o["on"]}});
            tellNow();
        } else if (what == "addsource") {
            tellAddOn(o["text"].toString(), {{"busy", "adding"}, {"note", ""}});
            QTimer::singleShot(int(adding * 1000), this, [this, id = o["text"].toString()] { came(id); });
        } else if (what == "removesource") {
            tellAddOn(o["text"].toString(), {{"busy", "removing"}});
            QTimer::singleShot(int(adding * 1000), this, [this, id = o["text"].toString()] {
                tellAddOn(id, {{"busy", ""}, {"note", refuses}, {"here", !refuses.isEmpty()}});
                if (refuses.isEmpty()) {
                    tellSources(id, {{"missing", true}, {"on", false}});
                    say({{"said", "It is gone from here. Its songs stay in your lists"}});
                }
            });
        } else if (what == "another" || what == "anotheryes") {
            const bool sure = what == "anotheryes";
            if (sure && !o["on"].toBool())
                return tellMore();
            tellMore({{"busy", true}});
            QTimer::singleShot(int(adding * 1000), this, [this, sure] {
                if (!refuses.isEmpty())
                    return tellMore({{"note", refuses}});
                if (!sure)
                    return tellMore({{"asks", "Ana's radio"}});
                from_ << QJsonObject{{"id", "radio"}, {"name", "Ana's radio"}, {"addon", QJsonObject{{"here", true}, {"later", true}}}};
                tellSources();
                tellMore();
                say({{"said", "Ana's radio is used once Afloat is started again"}});
            });
        } else if (what == "tool") {
            QJsonObject tool{{"name", "yt-dlp"}, {"version", "2027.01.05"}, {"kept", o["on"]}};
            tellSources("youtube", {{"tool", tool}});
        } else if (what == "lists") // what is in them the test says
            say({{"offer", QJsonObject{{"text", offers}}}});
        else if (what == "take") {
            say({{"offer", QJsonObject{{"busy", o["on"]}}}});
            if (o["on"].toBool()) {
                QTimer::singleShot(int(slow * 1000), this, [this] {
                    lists.prepend({"From a file", {1, 2, 3}, true});
                    tellLists();
                    say({{"offer", QJsonObject{}}, {"said", "Added: From a file, 3 songs"}});
                });
            }
        } else if (what == "wrong") {
            guess = false;
            tellNow();
        } else if (what == "server") // what becomes of it the test says
            tellServer({{"trying", true}});
        else if (what == "serverstop")
            tellServer({{"trying", false}, {"note", ""}, {"plain", false}});
        else if (what == "serveroff")
            tellServer({{"address", ""}});
        else if (what == "folder" || what == "usualfolder") {
            const QString path = what == "folder" ? o["text"].toString("/chosen/by hand") : QDir::homePath() + "/Music";
            if (path != "/nothing")
                tellSources("file", {{"folder", path}, {"chosen", what == "folder"}});
            say({{"said", path == "/nothing" ? "There is no folder /nothing." : "Your music is now what is in " + path + "."}});
        } else if (what == "signinstop")
            tellAccount({});
        else if (what == "signout") {
            profile.clear();
            tellAccount({});
            tellNow();
        }
        else if (what == "levels")
            o["on"].toBool() ? beat_.start(33) : beat_.stop();
        else if (what == "wave")
            say({{"wave", QJsonObject{{"key", keys.at(0)}, {"levels", wave(number(keys.at(0)))}}}});
        else if (what == "words" && !queue.isEmpty()) {
            QJsonArray l;
            for (int round = 0; round < 4; ++round)
                for (const QString &s : verse(queue[at]))
                    l << QJsonObject{{"at", double(l.size()) * 3.4}, {"text", s}};
            const QJsonObject all{{"words", QJsonObject{{"key", key(queue[at])}, {"lines", l}, {"note", l.isEmpty() ? "No words for this song" : ""}, {"from", l.isEmpty() ? QString() : wordsFrom}}}};
            if (late > 0)
                QTimer::singleShot(int(late * 1000), this, [this, all] { say(all); });
            else
                say(all);
        } else if (what == "cover")
            for (const auto &k : keys) {
                const int i = number(k);
                say({{"cover", QJsonObject{{"key", k}, {"path", covers.isEmpty() || i % 9 == 8 ? QString() : covers[i % covers.size()]}}}});
            }
    }
};
