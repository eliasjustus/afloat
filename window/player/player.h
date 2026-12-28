#pragma once
#include <QElapsedTimer>
#include <QHash>
#include <QLocalSocket>
#include <QObject>
#include <QSet>
#include <QStringList>
#include <optional>
#include <vector>

class QJsonObject;

// What the window knows of the player, and how it asks for something. The player (cmd/afloat) keeps everything: this is
// the other end of its line (player/window.go), one JSON object a line. Songs go by their key.
class Player : public QObject {
    Q_OBJECT
public:
    struct Song {
        QString title, artist;
        double length = 0; // seconds, 0 when it isn't known
        bool liked = false;
        QString version; // which one it is (slowed, sped up), where the title doesn't say so, and if it is only an excerpt
        QString by;      // the list of its artist's songs; none: that can't be opened
        bool away = false; // no source that is on has it
    };
    enum Why { Chosen, Added, Passed, Similar }; // Passed: it was added, and it was its turn
    struct Entry {
        quint64 id = 0; // a song can be in the queue twice
        QString key;
        Why why = Chosen;
    };
    struct List {
        QString id, title;
        QStringList keys;
        bool kept = false; // here, and can be let go
        bool own = false;  // the listener can change it
        qint64 since = 0;  // when they did last
        QString was{};     // the ID it had before that
    };
    struct Change {     // what became of one to a list of the listener's own
        QString id;     // the list; none: nothing was changed
        QString text;   // in words
        bool undo = false;  // it can be taken back
        bool there = false; // the song is in it, and goes in once more only if that is meant
    };
    struct Set { // a list among what was found
        QString key, id, title, by;
        int count = 0; // 0: that isn't known
        bool artist = false; // everything by the one it is named after
    };
    struct Opened { // a list that isn't the listener's
        List list;
        QString note; // why there is nothing
        bool done = false;
    };
    struct Now {
        bool playing = false, waiting = false; // waiting: it wants to play and nothing is heard yet
        double length = 0;
        QString note; // why it doesn't play, in words
        int volume = 0;      // to 100, and more once that was allowed
        bool louder = false; // it was
        bool even = false, shuffle = false, autoplay = false;
        QString repeat; // off, all or one
        QString profile; // whose likes and lists are read from SoundCloud; none: nobody's
        bool titles = false; // they are shown without what isn't the song's name
        QString sound;       // one of sounds()
        QString starts;      // when one logs in: on, off, or none where it can't
        bool sung = false;   // the line that is sung is shown while a song plays
        bool background = false; // keep playing when the window closes
        bool guess = false;  // it was found by its name: it can be another song
    };
    struct Self {        // which Afloat this is
        QString version; // none: it was built from source
        QString line;    // the same, with what is known of newer ones
        QString keeps;   // itself up to date: on, off, or none where it can't
        QString from;    // whom it asks
        QString ready;   // the version that comes with the next start
        bool goes = false; // it can be taken off this computer from here
        QStringList also;  // who else is asked, for sources that were added
    };
    struct Offer { // the question whether to take in the playlists of a file; none: nothing is asked
        QString text;
        bool busy = false; // that is being done
    };
    struct Source { // where music comes from; the listener's own is the first
        QString id, name;
        bool on = false, fixed = false; // fixed: it can't be turned off
        bool asked = false;             // what is searched for goes there
        QString who;                    // whose likes and lists are read there
        QString folder;                 // of the listener's own music
        bool chosen = false;            // by them: it isn't the desktop's
        int songs = 0;                  // in it
        QString trouble;                // why it gives nothing now, in words
        struct Server {                 // the home server's connection
            QString address;            // none: none is connected
            bool trying = false;        // one is being connected
            QString note;               // why the last try was in vain
            bool plain = false;         // that was for want of encryption: it can be done all the same
        } server{};
        struct Tool { // the program it needs, if the player can keep that up to date
            QString name, version;
            bool ours = false; // its own copy runs
            bool kept = false; // it does so
        } tool{};
        bool missing = false; // it isn't added
        struct AddOn {        // of one that comes and goes
            bool can = false;     // one press adds it, also anew where it is damaged
            bool here = false;    // it was added, and can be taken off
            bool damaged = false; // its program isn't whole any more
            bool later = false;   // it is used from the player's next start on
            QString busy;         // adding or removing
            QString note;         // why the last try was in vain
            QString from;         // the site that it is fetched from
        } addOn{};
    };
    struct More {     // adding any other source
        bool can = false, busy = false;
        QString asks; // the name of somebody else's, which waits for a yes
        QString note; // why the last try was in vain
    };
    struct Reads { // how far the first reading of one's music is: at of so many, of 0 while that isn't known
        QString what; // likes, playlists or mixes; none: nothing that one waits for is read
        int at = 0, of = 0;
    };
    struct Account { // the sign-in at SoundCloud
        QString name;       // none: nobody is signed in
        bool ended = false; // SoundCloud doesn't take it any more
        QString step;       // of a try to sign in: opening, waiting, checking, or other
        QString other;      // who signed in, where they aren't the one whose music is here: goes on with signInYes
        QString note;       // what became of the last try
    };
    struct Feedback { // what the listener writes to Afloat's makers, and the bottles that carry it
        QString due;          // the bottle that is to come now: first, passing or back; none: no one
        bool clicked = false; // one was, once
        bool arrived = false; // a message has, once
        bool lies = false;    // an answer floated by unopened
        QString answers;      // what the listener had written that is answered now
        struct Try {          // the last sending since Afloat was started
            QString id, text; // no two tries have the same ID; none: there was none
            bool over = false;
            QString why;      // it wasn't sent; over without that, it has arrived
        } tried;
        struct Went { // the last that has arrived
            QString text;
            qint64 at = 0; // when, in milliseconds as clocks count
        } went;
        QString version, system; // what goes along
        int failed = 0;       // songs that couldn't be played
        QString name;         // of the last of them; none: it stays here
    };
    struct Found {
        QString text; // what was looked for
        QStringList keys;
        std::vector<Set> lists; // of those keys
        bool done = false;  // the sources have answered too
        bool whole = false; // an address or a folder: all of it, in its order
        QString note;       // what couldn't be asked
        QString profile;    // it is this person's page, whose likes and lists can be read
    };
    struct Person { // at SoundCloud; the key has a picture, like a song's
        QString key, name;
        int likes = 0, lists = 0;
    };
    struct People {
        QString text; // what was looked for
        std::vector<Person> all;
        QString note; // why nobody is there
    };
    struct Line {
        double at = -1; // seconds, -1 when it isn't known
        QString text;
    };
    struct Wave {
        QString key;
        std::vector<float> levels; // how loud it is along its way, 0 to 1; none: nobody knows
    };
    struct Words {
        QString key;
        std::vector<Line> lines;
        QString note, from; // from: nothing for the listener's own
    };

    explicit Player(QObject *parent = nullptr);

    void open(const QString &socket);
    bool ready() const { return told_ && isOpen(); }
    bool connecting() const { return line_.state() == QLocalSocket::ConnectingState; }
    bool isOpen() const { return line_.state() == QLocalSocket::ConnectedState; }

    const Song &song(const QString &key) const;
    const std::vector<Entry> &queue() const { return queue_; }
    const QString &from() const { return from_; } // the list that the queue was filled from
    const QString &like() const { return like_; } // or the single song that was started
    bool ownFollow() const { return ownFollow_; } // what comes by itself is the listener's own files
    const std::optional<QString> &left() const { return left_; } // the list that one can go back to, by its name
    int at() const { return at_; } // the entry that plays, -1 for none
    QString playing() const { return at_ < 0 ? QString() : queue_[size_t(at_)].key; }
    const Now &now() const { return now_; }
    const Self &self() const { return self_; }
    const Account &account() const { return account_; }
    const Offer &offer() const { return offer_; }
    const Reads &reads() const { return reads_; }
    const std::vector<Source> &sources() const { return sources_; }
    const Feedback &feedback() const { return feedback_; }
    const More &others() const { return others_; }
    double position() const; // seconds, now
    struct Drop { double to = 0; float hard = 0; }; // seconds to it, less than 0 after it; how much it is one, 0: none is near
    const Drop &drop() const { return drop_; } // the nearest one, for what is heard now
    const QStringList &likes() const { return likes_; } // newest first
    const std::vector<List> &lists() const { return lists_; } // what was played first
    const List *list(const QString &id) const; // one of those, or the one opened last
    QString nowCalled(const QString &id) const; // a list goes by another ID once the listener changes what came from a file
    const Opened &openedList() const { return opened_; }
    const Set *foundList(const QString &key) const;
    const Found &found() const { return found_; }
    const People &people() const { return people_; }
    const Wave &wave() const { return wave_; }
    const Words &words() const { return words_; }
    const QStringList &sounds() const { return sounds_; } // how songs can sound
    // Where a song's picture lies, square; empty while it isn't known, then coverCame tells, or for good. Asking for what is
    // seen is enough: those asked for last come first.
    QString cover(const QString &key, bool ask = true);

    void setBackground(bool);
    void leave(bool quit);
    void shown();
    void cameToFront();
    void toggle();
    void next();
    void previous();
    void seek(double seconds);
    void setVolume(int percent);
    void allowLouder(); // than what is safe for ears, till it is turned down again
    void setEven(bool);
    void setShuffle(bool);
    void setAutoplay(bool);
    void setRepeat(const QString &);
    void play(const QStringList &keys, int first, const QString &from = {}, const QString &list = {}); // these, from the one there; from: what they are from, list: its ID
    void point(const QStringList &keys);          // the hand rests on the first, which may be played next; the others are near it
    void playNow(const QString &key);             // this one, and then what was added and songs like it
    void back();                                  // to the list that was left
    void add(const QStringList &keys);            // before all others, behind those added already
    void jump(quint64 entry);
    void remove(quint64 entry);
    void like(const QStringList &keys, bool);
    // One that was found, one of the listener's that may be another by now, or an artist's. title: what it is called till that is told.
    void openList(const QString &id, const QString &title = {});
    void keepList(const QString &id, bool);
    // Lists of the listener's own; changed tells what became of it.
    void makeList(const QString &title, const QStringList &keys = {}); // without a title it gets one
    void putIn(const QString &id, const QStringList &keys, bool again = false); // behind the others; again: also what is there
    void renameList(const QString &id, const QString &title);
    void takeOut(const QString &id, int at, const QString &key);
    void shift(const QString &id, int from, const QString &key, int to);
    void discard(const QString &id);
    void undo(); // the last of these
    bool changing() const { return changes_; } // one of these isn't answered yet: the lists are as they were before
    void find(const QString &text);   // here only: nothing leaves the computer
    void search(const QString &text); // the sources too, or what an address or a path leads to
    void setTitles(bool clean);
    void setSound(const QString &);
    void setSung(bool);
    void setStarts(bool); // at login
    void setKeeps(bool);  // itself up to date
    void askForWave(const QString &song);
    void askForWords();               // of the song that plays
    void takeWords(const QString &file = {}); // for that song; none: the listener chooses one
    void openLists(const QStringList &files = {}); // with playlists; none: the listener chooses one
    void takeLists(bool yes); // what was offered
    void notThisSong(); // plays: what was found for its name is another
    void searchPeople(const QString &text); // by a name, or the address of somebody's page
    void readProfile(const QString &address);
    void readProfileOf(const QString &person); // one of the people
    void leaveProfile();
    void signIn(); // in a browser that opens
    void signInWith(const QString &access, const QString &refresh); // two values out of one
    void signInYes();
    void signInStop();
    void signOut();
    void turn(const QString &source, bool on);
    void keepTool(bool on);
    void addSource(const QString &source);    // one that the player knows by name
    void removeSource(const QString &source);
    void addOther(const QString &from = {});  // any other one, from an address or a file; none: the listener chooses a file
    void addOtherYes(bool yes);               // once it is said whose it is
    void connectServer(const QString &address, const QString &name, const QString &password, bool plain); // plain: also without encryption
    void stopServer();  // the try, and what became of it
    void leaveServer();
    void setFolder(const QString &path = {}); // of the listener's music; none: they choose one
    void usualFolder();
    void sendNote(const QString &);  // feedback tells how it went
    void bottleFloated(const QString &kind); // it came by, to the end
    void bottleClicked(const QString &kind);
    void hear(bool); // the sound's levels, while something moves with them

signals:
    void opened(); // and all is told
    void closed(const QString &why); // none: it went without a word
    void wantedInFront(const QString &token); // Afloat was opened once more; cameToFront keeps another window from opening
    void putAway(); // close to tray
    void stays(); // it was closed, but something would be lost: that is said
    void ended(); // Afloat was ended, on purpose; closed comes too
    void songsChanged();
    void queueChanged();
    void nowChanged();
    void selfChanged();
    void likesChanged();
    void listsChanged();
    void listOpened();
    void changed(const Player::Change &);
    void foundChanged();
    void peopleChanged();
    void accountChanged();
    void offerChanged();
    void readsChanged();
    void sourcesChanged();
    void feedbackChanged();
    void othersChanged();
    void wordsChanged();
    void coverCame(const QString &key, const QString &path);
    void profileRead(const QString &text, bool well);
    void said(const QString &); // what became of a file of words
    void heard(float low, float middle, float high); // 0 to 1, thirty times a second
    void struck(double in, float hard); // in how many seconds it is heard; more than 0 the bass, less than 0 what lies above it, up to 1

private:
    QLocalSocket line_;
    QByteArray half_;  // of a line
    qsizetype seen_ = 0; // of it, without an end
    bool told_ = false; // all of it, once
    Drop drop_;
    QString why_;
    int turn_ = 0; // changes with every line

    QHash<QString, Song> songs_;
    std::vector<Entry> queue_;
    int at_ = -1;
    Now now_;
    Self self_;
    Account account_;
    Offer offer_;
    Reads reads_;
    std::vector<Source> sources_;
    Feedback feedback_;
    More others_;
    double position_ = 0;
    QElapsedTimer since_;
    QStringList likes_;
    std::vector<List> lists_, told_lists_;
    QStringList played_;
    Opened opened_;
    QString from_, like_;
    std::optional<QString> left_;
    bool ownFollow_ = false;
    Found found_;
    People people_;
    Wave wave_;
    Words words_;
    QStringList sounds_;
    QHash<QString, QString> covers_; // empty: asked for, or there is none
    QStringList wanted_;             // to be asked for at the end of this turn

    void read();
    void layLists();
    bool take(const QByteArray &);
    void say(const QString &what, QJsonObject with);
    void say(const QString &what);
    void change(const QString &what, const QJsonObject &with);
    int changes_ = 0;
    void end(const QString &why);
};
