// The window's end of the line, against what the player really says (testdata/told.jsonl, written by player/line_test.go)
// and what it understands (testdata/asked.jsonl, read there).
#include "player.h"
#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLocalServer>
#include <QSignalSpy>
#include <QTemporaryDir>
#include <QTest>

class PlayerTest : public QObject {
    Q_OBJECT

    QTemporaryDir dir;
    QLocalServer server;
    QLocalSocket *end = nullptr; // the player's

    static QList<QByteArray> lines(const char *name)
    {
        QFile f(QStringLiteral(TESTDATA "/") + name);
        if (!f.open(QIODevice::ReadOnly))
            return {};
        QList<QByteArray> all = f.readAll().split('\n');
        all.removeAll({});
        return all;
    }
    QByteArray line() // what the window said next
    {
        while (!end->canReadLine())
            if (!QTest::qWaitFor([&] { return end->canReadLine(); }, 2000))
                return {};
        return end->readLine().trimmed();
    }
    void open(Player &p)
    {
        p.open(server.fullServerName());
        QVERIFY(QTest::qWaitFor([&] { return server.hasPendingConnections(); }));
        end = server.nextPendingConnection();
        QCOMPARE(QJsonDocument::fromJson(line()).object(), QJsonDocument::fromJson(R"({"Folder":"/","Words":["window","23"]})").object());
        const QByteArray here = line();
        QVERIFY2(here.startsWith(R"({"do":"here","screen":[)"), here);
        QVERIFY(p.isOpen());
    }
    void tell(const QByteArray &text)
    {
        end->write(text);
        end->flush();
    }

private slots:
    void initTestCase()
    {
        QVERIFY(server.listen(dir.path() + "/socket"));
    }
    void cleanup()
    {
        delete end;
        end = nullptr;
        while (QLocalSocket *left = server.nextPendingConnection())
            delete left;
    }

    void hearsAll()
    {
        Player p;
        open(p);
        QSignalSpy opened(&p, &Player::opened), read(&p, &Player::profileRead), heard(&p, &Player::heard), struck(&p, &Player::struck), covers(&p, &Player::coverCame);
        const auto told = lines("told.jsonl");
        QSignalSpy ended(&p, &Player::ended), said(&p, &Player::said);
        QStringList offers;
        connect(&p, &Player::offerChanged, &p, [&] { offers << p.offer().text + (p.offer().busy ? "…" : ""); });
        QStringList front;
        connect(&p, &Player::wantedInFront, &p, [&](const QString &token) { front << token; });
        QCOMPARE(told.size(), 23);
        QStringList changes;
        connect(&p, &Player::changed, &p, [&](const Player::Change &c) { changes << c.id + " " + c.text + (c.undo ? " undo" : "") + (c.there ? " there" : ""); });
        const QByteArray all = told.join('\n') + '\n';
        for (qsizetype i = 0; i < all.size(); i += 7) { // in pieces, also through the middle of a letter
            tell(all.mid(i, 7));
            QCoreApplication::processEvents();
        }
        QVERIFY(QTest::qWaitFor([&] { return ended.count() == 1; }));
        QCOMPARE(front, QStringList{"a token"});
        p.cameToFront();
        QCOMPARE(line(), R"({"do":"front"})"); // nobody opens another window then
        QCOMPARE(heard.count(), 2);
        QCOMPARE(opened.count(), 1);
        QCOMPARE(p.song("soundcloud:1").title, QStringLiteral("Größe / 大きさ \"x\""));
        QCOMPARE(p.song("soundcloud:1").artist, "Someone");
        QCOMPARE(p.song("soundcloud:1").by, "soundcloud:@someone");
        QCOMPARE(p.song("soundcloud:1").length, 200.);
        QVERIFY(p.song("soundcloud:1").liked && !p.song("file:///a%20b.mp3").liked);
        QCOMPARE(p.song("unknown").title, "");
        QCOMPARE(changes, QStringList{"l1 In “Evening” now undo there"});
        QCOMPARE(p.queue().size(), 3);
        QCOMPARE(p.queue()[2].id, 18446744073709551ULL);
        QCOMPARE(p.at(), 1);
        QVERIFY(p.queue()[0].why == Player::Chosen && p.queue()[1].why == Player::Added && p.queue()[2].why == Player::Similar);
        QCOMPARE(p.from(), "Evening");
        QCOMPARE(p.like(), "soundcloud:1");
        QVERIFY(p.ownFollow() && p.left() == QString("Mornings"));
        QCOMPARE(p.playing(), "file:///a%20b.mp3");
        QCOMPARE(p.likes(), QStringList{"soundcloud:1"});
        QCOMPARE(p.lists()[1].id, "l1");
        QCOMPARE(p.lists()[1].title, "Evening");
        QCOMPARE(p.lists()[1].keys.size(), 2);
        QVERIFY(p.lists()[1].own && p.lists()[1].since == 1798160400 && p.nowCalled("l0") == "l1" && p.nowCalled("l1") == "l1");
        const auto &n = p.now();
        QVERIFY(n.playing && !n.waiting && n.even && n.shuffle && n.autoplay);
        QCOMPARE(n.length, 200.);
        QCOMPARE(n.note, "a note");
        QCOMPARE(n.volume, 110);
        QVERIFY(n.louder && n.guess);
        QCOMPARE(offers, (QStringList{"2 playlists, 30 songs.…", ""}));
        QCOMPARE(said.count(), 1);
        QCOMPARE(said[0][0].toString(), "a word");
        QCOMPARE(n.repeat, "all");
        const auto &self = p.self();
        QCOMPARE(self.version, "1.0");
        QCOMPARE(self.line, "1.0, the newest on 24 Dec 2026");
        QCOMPARE(self.keeps, "on");
        QCOMPARE(self.from, "example.org");
        QCOMPARE(self.ready, "1.1");
        QCOMPARE(self.also, (QStringList{"a.example", "b.example"}));
        QVERIFY(self.goes);
        QCOMPARE(p.found().text, "one");
        QCOMPARE(p.found().keys, (QStringList{"list:l2", "soundcloud:1"}));
        QCOMPARE(p.foundList("list:l2")->title, "Night");
        QCOMPARE(p.foundList("list:l2")->by, "Ana");
        QCOMPARE(p.foundList("list:l2")->count, 7);
        QVERIFY(!p.foundList("soundcloud:1"));
        QCOMPARE(p.lists().size(), 2);
        QCOMPARE(p.lists()[0].title, "Played");
        QCOMPARE(p.lists()[0].keys.size(), 2);
        QVERIFY(p.lists()[1].kept && !p.lists()[0].kept);
        QVERIFY(p.list("l1") == &p.lists()[1] && !p.list("l3") && !p.list({}));
        QCOMPARE(p.list("l2")->keys, QStringList{"soundcloud:1"});
        QVERIFY(p.openedList().done);
        QCOMPARE(p.openedList().note, "a note");
        QCOMPARE(p.song(p.lists()[0].keys[0]).version, "excerpt of 30 seconds");
        QVERIFY(p.found().done && p.found().whole);
        QCOMPARE(p.found().note, "a note");
        QCOMPARE(p.found().profile, "someone");
        QCOMPARE(n.profile, "ana");
        QCOMPARE(n.starts, "on");
        QCOMPARE(p.people().text, "ana");
        QCOMPARE(p.people().all.size(), 1);
        QCOMPARE(p.people().all[0].key, "person:7");
        QCOMPARE(p.people().all[0].name, "Ana");
        QCOMPARE(p.people().all[0].likes, 12);
        QCOMPARE(p.people().all[0].lists, 3);
        QCOMPARE(p.people().note, "a note");
        QCOMPARE(p.account().name, "Ana");
        QVERIFY(p.account().ended);
        QCOMPARE(p.account().step, "other");
        QCOMPARE(p.account().other, "Ben");
        QCOMPARE(p.account().note, "a note");
        QCOMPARE(p.reads().what, "playlists");
        QCOMPARE(p.reads().at, 3);
        QCOMPARE(p.reads().of, 12);
        const Player::Feedback &f = p.feedback();
        QCOMPARE(f.due, "back");
        QVERIFY(f.clicked && f.lies);
        QVERIFY(f.arrived && f.tried.over);
        QCOMPARE(f.tried.id, "0123abcd");
        QCOMPARE(f.tried.text, "a \"text\"\n");
        QCOMPARE(f.tried.why, "a note");
        QCOMPARE(f.answers, "a \"wish\"\n夜");
        QCOMPARE(f.went.text, "a \"text\"\n");
        QCOMPARE(f.went.at, 1798160400123);
        QCOMPARE(f.version, "dcb65225");
        QCOMPARE(f.system, "Linux");
        QCOMPARE(f.failed, 3);
        QCOMPARE(f.name, "“A” by B");
        QVERIFY(n.titles);
        QCOMPARE(n.sound, "Rock");
        QVERIFY(n.sung);
        QCOMPARE(p.sounds(), (QStringList{"Flat", "Rock"}));
        QCOMPARE(p.song("soundcloud:1").version, "slowed · not available now · not found");
        QVERIFY(p.song("soundcloud:1").away && !p.song("file:///a%20b.mp3").away);
        QCOMPARE(p.sources().size(), 4);
        const auto &own = p.sources()[0], &cloud = p.sources()[1], &tube = p.sources()[2];
        QVERIFY(own.id == "file" && own.on && own.fixed && !own.asked && own.chosen);
        QCOMPARE(own.name, "Your music");
        QCOMPARE(own.folder, "/a b");
        QCOMPARE(own.songs, 1204);
        QVERIFY(cloud.id == "soundcloud" && cloud.on && !cloud.fixed && cloud.asked && !cloud.chosen);
        QCOMPARE(cloud.who, "ana");
        QCOMPARE(cloud.trouble, "a note");
        QVERIFY(tube.id == "youtube" && !tube.on && !tube.asked);
        QVERIFY(tube.tool.name == "yt-dlp" && tube.tool.version == "2027.01.05" && tube.tool.ours && tube.tool.kept && cloud.tool.name.isEmpty());
        QVERIFY(tube.server.address.isEmpty() && !tube.server.trying && !tube.server.plain && tube.server.note.isEmpty());
        QVERIFY(tube.addOn.can && tube.addOn.here && tube.addOn.damaged && tube.addOn.later && !tube.missing && !cloud.addOn.can);
        QVERIFY(tube.addOn.busy == "adding" && tube.addOn.note == "a note" && tube.addOn.from == "example.org");
        QVERIFY(p.others().can && p.others().busy && p.others().asks == "Another" && p.others().note == "a note");
        const auto &server = p.sources()[3];
        QVERIFY(server.id == "server" && server.server.trying && server.server.plain);
        QCOMPARE(server.server.address, "https://music.example");
        QCOMPARE(server.server.note, "a note");
        QCOMPARE(p.wave().key, "soundcloud:1");
        QCOMPARE(p.wave().levels, (std::vector<float>{0, .25f, 1}));
        QCOMPARE(p.words().key, "soundcloud:1");
        QCOMPARE(p.words().lines.size(), 2);
        QCOMPARE(p.words().lines[0].at, 1.5);
        QCOMPARE(p.words().lines[1].at, -1.);
        QCOMPARE(p.words().lines[1].text, "second");
        QCOMPARE(p.words().note, "a note");
        QCOMPARE(p.words().from, "lrclib.net");
        QCOMPARE(covers.at(0).at(1).toString(), "/covers/1.jpg");
        QCOMPARE(p.cover("soundcloud:1"), "/covers/1.jpg");
        QCOMPARE(read.at(0).at(0).toString(), "somebody: 2 likes");
        QVERIFY(read.at(0).at(1).toBool());
        QCOMPARE(heard.at(1).at(2).toFloat(), .75f);
        QCOMPARE(struck.count(), 2);
        QCOMPARE(struck.at(0).at(0).toDouble(), .085);
        QCOMPARE(struck.at(1).at(1).toFloat(), -.5f);
        QCOMPARE(p.drop().to, -1.25);
        QCOMPARE(p.drop().hard, .8f);
        tell("{\"levels\":[[1,1,1]]}\n");
        QTRY_COMPARE(heard.count(), 3);
        QCOMPARE(p.drop().hard, 0.f);
    }

    void asksAll()
    {
        Player p;
        open(p);
        p.back();
        p.play({"soundcloud:1", "soundcloud:2", "soundcloud:3"}, 1, "Evening", "l1");
        p.setVolume(40);
        p.setEven(true);
        p.setShuffle(true);
        p.setShuffle(false);
        p.setAutoplay(true);
        p.setRepeat("all");
        p.add({"soundcloud:4"});
        p.point({"soundcloud:5", "soundcloud:4"});
        p.playNow("soundcloud:5");
        p.next();
        p.previous();
        p.jump(1);
        p.remove(3);
        p.seek(12.5);
        p.toggle();
        p.like({"soundcloud:2", "soundcloud:3"}, true);
        p.like({"soundcloud:3"}, false);
        p.find("song");
        p.hear(true);
        p.askForWords();
        p.search("a \"song\"\n");
        p.setTitles(false);
        p.askForWave("soundcloud:1");
        p.searchPeople("ana");
        p.readProfileOf("person:7");
        p.leaveProfile();
        p.readProfile("https://soundcloud.com/someone");
        p.setSound("Rock");
        p.setSung(false);
        p.takeWords("/nothing.lrc");
        p.takeWords();
        p.allowLouder();
        p.openList("l2");
        p.keepList("l2", true);
        p.keepList("l2", false);
        p.makeList("a \"list\"", {"soundcloud:1", "soundcloud:2"});
        p.putIn("own:1", {"soundcloud:3"});
        p.putIn("own:1", {"soundcloud:3"}, true);
        p.renameList("own:1", "夜");
        p.takeOut("own:1", 2, "soundcloud:3");
        p.shift("own:1", 2, "soundcloud:3", 0);
        p.discard("own:1");
        p.undo();
        for (const char *name : {"WAYLAND_DISPLAY", "XAUTHORITY", "XDG_SESSION_TYPE", "XDG_CURRENT_DESKTOP", "XDG_SESSION_DESKTOP", "DESKTOP_SESSION"})
            qunsetenv(name);
        qputenv("DISPLAY", ":7");
        p.signIn();
        p.signInWith("one", "two");
        p.signInYes();
        p.signInStop();
        p.signOut();
        p.setStarts(true);
        p.setKeeps(false);
        p.turn("youtube", false);
        p.turn("youtube", true);
        p.keepTool(true);
        p.setFolder("/nothing");
        p.setFolder();
        p.usualFolder();
        p.connectServer("music.example", "ana", " a \"b\" ", false);
        p.connectServer("nas.local", "ana", "b", true);
        p.stopServer();
        p.leaveServer();
        p.openLists({"/a b/x.csv"});
        p.takeLists(true);
        p.notThisSong();
        p.addSource("youtube");
        p.removeSource("youtube");
        p.addOther();
        p.addOther("https://example.org/a.afloat");
        p.addOtherYes(true);
        p.sendNote("a \"wish\"\n夜");
        p.bottleFloated("first");
        p.bottleClicked("back");
        QCOMPARE(p.cover("soundcloud:1"), "");
        QCOMPARE(p.cover("soundcloud:2"), "");
        QCOMPARE(p.cover("soundcloud:1"), "");
        const auto asked = lines("asked.jsonl");
        QCOMPARE(asked.size(), 74);
        for (const QByteArray &want : asked)
            QCOMPARE(line(), want);
    }

    void timeGoesOn()
    {
        Player p;
        open(p);
        tell("{\"now\":{\"playing\":true,\"position\":10,\"length\":10.2}}\n");
        QVERIFY(QTest::qWaitFor([&] { return p.position() > 10; }));
        QTest::qWait(60);
        QVERIFY(p.position() > 10.05 && p.position() <= 10.2);
        QTest::qWait(200);
        QCOMPARE(p.position(), 10.2); // not beyond its end
        tell("{\"now\":{\"playing\":true,\"waiting\":true,\"position\":0,\"length\":100}}\n");
        QVERIFY(QTest::qWaitFor([&] { return p.now().waiting; }));
        QTest::qWait(30);
        QCOMPARE(p.position(), 0.);
    }

    void coversAreAskedForOnce()
    {
        Player p;
        open(p);
        p.cover("a");
        p.cover("b");
        QCOMPARE(line(), R"({"do":"cover","keys":["a","b"]})");
        tell("{\"cover\":{\"key\":\"a\",\"path\":\"\"}}\n{\"cover\":{\"key\":\"b\",\"path\":\"/b.jpg\"}}\n");
        QVERIFY(QTest::qWaitFor([&] { return p.cover("b") == "/b.jpg"; }));
        p.cover("a"); // there is none
        p.toggle();
        QCOMPARE(line(), R"({"do":"toggle"})");
        tell("{\"songs\":[{\"key\":\"a\",\"title\":\"A\"},{\"key\":\"b\",\"title\":\"B\"}]}\n"); // it was read meanwhile
        QVERIFY(QTest::qWaitFor([&] { return p.song("b").title == "B"; }));
        QCOMPARE(p.cover("b"), "/b.jpg");
        p.cover("a");
        QCOMPARE(line(), R"({"do":"cover","keys":["a"]})");
    }

    void coversOfASourceTurnedOn()
    {
        Player p;
        open(p);
        p.cover("a");
        p.cover("b");
        line();
        tell("{\"sources\":[{\"id\":\"youtube\",\"on\":true}]}\n{\"cover\":{\"key\":\"a\",\"path\":\"\"}}\n{\"cover\":{\"key\":\"b\",\"path\":\"/b.jpg\"}}\n{\"sources\":[{\"id\":\"youtube\"}]}\n");
        QVERIFY(QTest::qWaitFor([&] { return p.cover("b", false) == "/b.jpg" && p.sources().size() == 1 && !p.sources()[0].on; }));
        p.cover("a");
        p.toggle();
        QCOMPARE(line(), R"({"do":"toggle"})"); // nobody has it
        tell("{\"sources\":[{\"id\":\"youtube\",\"on\":true}]}\n");
        QVERIFY(QTest::qWaitFor([&] { return p.sources()[0].on; }));
        QCOMPARE(p.cover("b"), "/b.jpg");
        p.cover("a");
        QCOMPARE(line(), R"({"do":"cover","keys":["a"]})");
    }

    void ends()
    {
        Player p;
        QSignalSpy closed(&p, &Player::closed);
        p.open(dir.path() + "/nobody");
        QVERIFY(QTest::qWaitFor([&] { return closed.count() == 1; }));
        QVERIFY(!closed.takeFirst().at(0).toString().isEmpty());

        open(p); // of another version
        tell("{\"text\":\"\",\"error\":\"The window and the player are of different versions.\"}\n");
        end->disconnectFromServer();
        QVERIFY(QTest::qWaitFor([&] { return closed.count() == 1; }));
        QCOMPARE(closed.takeFirst().at(0).toString(), "The window and the player are of different versions.");
        cleanup();

        open(p); // the player ends
        tell("{\"songs\":[{\"key\":\"a\",\"title\":\"A\"}]}\n{\"now\":{\"playing\":true}}\n{\"cover\":{\"key\":\"a\",\"path\":\"/a.jpg\"}}\n");
        QVERIFY(QTest::qWaitFor([&] { return !p.cover("a").isEmpty(); }));
        QVERIFY(QTest::qWaitFor([&] { return p.now().playing; }));
        end->disconnectFromServer();
        QVERIFY(QTest::qWaitFor([&] { return closed.count() == 1; }));
        QCOMPARE(closed.takeFirst().at(0).toString(), "");
        QVERIFY(!p.now().playing);
        p.open(dir.path() + "/nobody"); // it is looked for again
        QVERIFY(QTest::qWaitFor([&] { return closed.count() == 1; }));
        closed.clear();
        QCOMPARE(p.cover("a"), "/a.jpg");
        QCOMPARE(p.song("a").title, "A"); // what was there is still shown
        p.toggle();                       // and nothing breaks
        cleanup();

        for (const char *odd : {"nonsense\n", "[1]\n", "{\"queue\":{\"at\":0,\"ids\":[1,2],\"keys\":[\"a\"]}}\n"}) {
            open(p);
            tell(odd);
            QVERIFY2(QTest::qWaitFor([&] { return closed.count() == 1; }), odd);
            QVERIFY(!closed.takeFirst().at(0).toString().isEmpty());
            cleanup();
        }

        open(p); // nonsense where it can be passed over
        tell("{\"queue\":{\"at\":7,\"ids\":[1],\"keys\":[\"a\"]},\"now\":5,\"likes\":{},\"levels\":[[1],2],\"new\":{}}\n");
        QVERIFY(QTest::qWaitFor([&] { return p.queue().size() == 1; }));
        QCOMPARE(p.at(), 0);
        QVERIFY(p.isOpen());

        // Whoever hears of something opens the line anew.
        connect(&p, &Player::queueChanged, &p, [&] { p.open(server.fullServerName()); }, Qt::SingleShotConnection);
        tell("{\"queue\":{\"at\":-1,\"ids\":[],\"keys\":[]}}\n{\"songs\":[{\"key\":\"late\",\"title\":\"late\"}]}\n");
        QVERIFY(QTest::qWaitFor([&] { return server.hasPendingConnections(); }));
        QCOMPARE(p.song("late").title, "");
    }

    void manySongs()
    {
        Player p;
        open(p);
        QByteArray all;
        QByteArrayList ids, keys;
        for (int i = 0; i < 50000; ++i) {
            const QByteArray k = "soundcloud:" + QByteArray::number(i);
            if (i % 200 == 0)
                all += (i ? "]}\n" : "") + QByteArray("{\"songs\":[");
            else
                all += ',';
            all += "{\"key\":\"" + k + "\",\"title\":\"Song " + QByteArray::number(i) + "\",\"artist\":\"Someone\",\"length\":200}";
            ids << QByteArray::number(i);
            keys << '"' + k + '"';
        }
        all += "]}\n{\"queue\":{\"at\":3,\"ids\":[" + ids.join(',') + "],\"keys\":[" + keys.join(',') + "]}}\n";
        QElapsedTimer t;
        t.start();
        tell(all);
        QSignalSpy closed(&p, &Player::closed);
        const bool there = QTest::qWaitFor([&] { return p.queue().size() == 50000; }, 5000);
        QVERIFY2(there, qPrintable(QString("%1 songs, closed %2, left to write %3").arg(p.song("soundcloud:49999").title).arg(closed.count()).arg(end->bytesToWrite())));
        QVERIFY2(t.elapsed() < 3000, qPrintable(QString::number(t.elapsed())));
        QCOMPARE(p.song(p.playing()).title, "Song 3");
    }
};

QTEST_GUILESS_MAIN(PlayerTest)
#include "player_test.moc"
