#pragma once
#include "bottle.h"
#include "crest.h"
#include "drift.h"
#include "ear.h"
#include "glow.h"
#include "method.h"
#include "peeks.h"
#include "shared.h"
#include "strand.h"
#include "sung.h"
#include "tide.h"
#include "ties.h"
#include <algorithm>
#include <functional>

QString fitting(const QStringList &, const Face &, float room); // the first of these that has the room, or the last

// The whole player lying in the river. No panels, no boxes, no pages: things rise, sink and drift. Whoever owns a window
// gives it the hand and the keys, lets time pass and has it painted.
//
// Everything that draws or lets time pass is called with the same OpenGL ES 3 context current; so are open and close.
class Scene : public QObject, private Shared {
    Q_OBJECT
public:
    using Act = ::Act;
    using Spot = ::Spot;
    using Shared::still;
    using Afloat = Bottle::Afloat;

    explicit Scene(Player &);

    std::string open(int w, int h, const std::function<void(double)> &runs = {}); // what is wrong, or nothing; runs hears how much of its time the river's first seconds take
    void close();
    void resize(int w, int h);
    void detail(const world::World::Detail &d) { world_.detail(d); } // of the river; before open too
    void advance(double dt);
    void paint(); // into the framebuffer and viewport that are set

    // The hand, in pixels.
    void point(float x, float y);
    void leave();
    void press();
    void button(bool down); // whether it is still down, as the pointer comes or moves: nobody may have said that it was let go
    void release();
    void wheel(double notches); // more than 0: further down
    enum class Finger { Comes, Moves, Goes, Lost };
    void finger(Finger, float x, float y, double at); // on the screen, the first one of them; at: seconds
    // The keys: false when it isn't for the player. text is what a key writes.
    bool key(int qtKey, const QString &text, bool again = false); // again: it is held, and repeats itself
    // One that is held together with others (Qt::KeyboardModifiers), wherever one is.
    bool shortcut(int qtKey, int held);
    static QString withoutBrackets(QString title); // without what stands in brackets at its end: who else sings, which version
    void write(const QString &); // into the search, which it opens
    void composing(const QString &); // letters that aren't settled yet
    world::Box caret() const; // where one writes

    // Pictures a second it asks for on a screen that shows so many; none: nothing moves till something wakes it.
    double pictures(double screen) const;
    void wake() override;

    const std::vector<Spot> &spots() const { return spots_; }
    const std::map<int64_t, Thing> &things() const { return things_.all(); } // for tests
    const world::River &water() const { return world_.river(); } // for tests
    const Drift *drift() const { return drift_.opacity() > 0 ? &drift_ : nullptr; } // for tests
    const Glass::Bottle &bottle() const { return bottle_.lies(); } // for tests
    int threads() const { return ties_.count(); } // for tests
    void input(const QString &settled, const QString &composed); // from an input method
    bool cut() const { return method_.cut(); } // it is to let go of what it composes
    void letGo() { method_.letGo(time_); }     // it was told so
    int loose() const { return ties_.loose(); } // of them
    void act(const Spot &); // the queue or a list may be another one since it was drawn
    const Spot *inHand() const; // the row
    bool stirring() const { return inside_ && down_; } // for tests
    QString name() const;       // of it all
    Place place() const { return place_; }
    bool types() const { return place_ == Place::Search || (place_ == Place::Who && (names_ || pasting_)) || place_ == Place::Folder || place_ == Place::Server || place_ == Place::Another || place_ == Place::Into || changing_; } // what is written there isn't looked for anew
    bool hides() const { return pasting_ || (place_ == Place::Server && entering_ == 3); } // what is written is as good as a password

    // Still open, by taste: how lists lie, how lively the water is, how it answers the hand.
    bool bends = false;
    float calm = .5f;
    enum Hand { Wake, Light, Along } hand = Along;
    float scale = 1;    // how large the desktop wants things; for open and resize
    bool light = false; // light covers make a light river
    void remember(const QString &folder) // how loud songs were, and what is written and not sent
    {
        strand_.heard.keep((folder + "/heard").toStdString());
        bottle_.keepIn(folder + "/draft.txt");
    }

    std::function<bool(const QString &)> starter; // has the starter "restart" or "remove" Afloat; false: it can't

    void ends() { bottle_.ends(); } // the window goes
    bool noteTakes() const { return bottle_.takes(); } // the keys
    const Afloat &afloat() const { return bottle_.afloat(); } // for tests
    void written() { bottle_.written(); } // for tests: once what is typed is saved
    const QString &typed() const { return typed_; }          // what is being written
    const QString &said() const { return said_; }             // likewise
    bool changing() const { return changing_; }               // likewise
    bool carrying() const { return carry_.on; }               // likewise

signals:
    void chosen(); // one of these is another now
    void woke(); // something has happened: it wants to be drawn
    void spoken(const QString &); // for whoever hears the player and doesn't see it

private:
    int64_t way_ = 0; // keyboard focus beside the search
    static constexpr int signsIn = -2, makes = -3;
    struct Row { int64_t id = 0; QString key; int n = 0; QString list{}; }; // a song or a list (-1: the likes, signsIn: the way there; list: one that was found); of what is in the queue or the words its place there

    struct Current {
        int64_t id;
        float y, phase, seen, open, first, side;
        std::array<QString, 7> paths{};
        float centre(float x, float width, float time) const;
        world::Box picture(int k, float left, float width, float time) const;
    };
    std::vector<Current> currents_; // only those still in sight
    world::Program silk_;
    GLuint grain_ = 0;
    double flowed_ = 0;
    float currentTime_ = 0;
    std::string openCurrents();
    void arrangeCurrents();
    void paintCurrents();
    int64_t currentAtHand() const;
    Drift drift_{*this};
    bool drifting_ = false;
    Crest crest_;
    Strand strand_;
    Tide tide_;
    float loudness_ = 0; // when the volume was last pulled, 0 to 1
    bool pullsTime_ = false;
    Ear ear_;
    Dive dive_;
    Ladder ladder_;

    Place before_ = Place::Home;
    QString list_, typed_, composing_;
    QString looked_; // what was looked for when this list was opened from there
    Place first_ = Place::Home; // and where one was before that
    // The way back out of a list. A step: from where an artist was opened, unless from what was found.
    struct Step { Place place; QString list, title, looked; Place first, from; int64_t way; };
    std::vector<Step> came_;
    struct Aside { Step list; std::vector<Step> came; };
    std::vector<Aside> aside_; // the lists one looked for something from, or for a key: one returns to them
    bool returns_ = false;     // it is on the way back
    double due_ = -1;          // the row to be at once a list's songs are there
    std::vector<Row> rows_;
    std::vector<QString> likedAt_; // the sources of the likes, the one with the most first
    struct Head { int before, kind, nth; }; // a row, and why it and those after it are in the queue (-1: it plays)
    std::vector<Head> heads_;
    bool rejoins_ = false; // it goes back to the list that was left: there the song that plays is in hand
    double scroll_ = 0, aim_ = 0; // the row in hand, and where it goes
    double further_ = 0, eased_ = 0, easedAt_ = 0; // how many lines it stands below the top, up to four; what of that is only held, and since which row
    QHash<QString, double> kept_; // where one was in the others
    double opened_ = -9;          // when this place was
    double pressed_ = -9;         // when the hand last did, and where
    float hx_ = 0, hy_ = 0;
    bool hitCurrent_ = false;
    int64_t hit_ = 0; // what lay there
    Method method_;

    float lx_ = -1, ly_ = -1; // where the hand was
    Act held_ = Act::None;
    bool onLine_ = false, seeking_ = false;
    double wheeled_ = -99, spun_ = -9, spin_ = 0, idle_ = 0;
    struct Touch {
        bool there = false;
        bool pulls = false;  // the song's line, the volume or the water
        bool far = false;    // it has moved: it doesn't press
        bool slides = false; // the rows
        bool stops = false;  // it came to hold them
        Spot on{};           // what lay there when it came
        float x = 0, y = 0, last = 0; // where it came, and how high it was last
        double at = 0, speed = 0;     // when that was, and rows a second
        double since = 0;             // when it came
    } finger_;
    bool byRows(float x, float y) const;
    bool alongRows(float x, float y) const;
    float apart() const;
    void slide(double rows);
    double short_ = 0; // what the wheel has turned and was too little: it counts with the next step
    float lamp_ = 0, lineDeep_ = 0, caretX_ = 0, caretY_ = 0;

    world::Box line_;                     // where it is now
    float vx_ = 0, vy_ = 0, vs_ = 0;      // the cover's way
    int64_t fromRow_ = 0;                 // where the next song comes from: a row, or a side
    int fromSide_ = 1;
    double fromAt_ = -99, landing_ = -99;
    struct Flying { int64_t id; QString key; float x, y, side; double at; bool sinks = false; }; // sinks: into a playlist
    std::vector<Flying> flying_;
    int flown_ = 0;
    QString said_, gone_; // gone_: why the player isn't there
    double saidAt_ = -99;
    int sayings_ = 0;
    enum { Unknown, Hushed, BySound } shaped_ = Unknown; // the song's line
    int loud_ = 80; // before it was muted
    int most_ = 100;       // where the volume ends: further once that was allowed
    double warned_ = -99;  // when louder was asked for than what is safe
    Place from_ = Place::Home; // where one was before the keys were shown
    Peeks peeks_{*this};
    Glow glow_{*this};
    double typedAt_ = 0;
    QStringList pointed_, ready_; // where the hand rests, and what the player was told of that last
    double pointedAt_ = 0;
    bool byKeys_ = true; // the row in hand counts, not the one under the pointer
    int offered_ = -1; // of what is offered where one connects: the keys are there
    int pasting_ = 0;  // a sign-in is pasted: its first value, then its second
    QString pasted_;   // the first
    int entering_ = 0; // of a home server: its address (1), one's name there (2), the password (3); none of them yet
    struct { QString address, name, password; } entered_;
    double turned_ = -9; // when what a page offers became something else by itself
    Player::Account was_; // the sign-in, as it was told last
    bool toldAccount_ = false;
    QString searched_, reading_, readingFor_; // whose likes and lists are read, and what was typed then
    Sung sung_{*this};

    Bottle bottle_{*this};

    // Playlists of the listener's own; see own.cpp.
    struct Given { // to a playlist
        QStringList songs;
        QString name; // what a new one is called if nothing is written
        Step from;    // where one was, and what one had come through
        std::vector<Step> came;
        std::vector<Aside> aside;
        Place before = Place::Home;
        QString typed;
        double aim = 0;
        bool opens = false; // it is only made, and opened then
    } given_{};
    std::pair<QString, QStringList> lastInto_; // what went where last
    bool opensNext_ = false;
    Act offers_ = Act::None; // beside what is said
    bool changing_ = false;  // the list that is open: its name, too
    QString called_;         // what it was called when that began
    double goneAt_ = -9;     // when it was deleted while its name was written
    struct Carry {
        enum By { Hand, Keys, Press };
        bool on = false;
        By by = Keys;
        int from = 0, at = 0; // where it lay, and where it lies now
        QStringList keys;     // of the list then
        float y0 = 0, y = 0;  // the hand
        double last = 0;      // the last key
        double moved = -9;
        bool pulled = false;
    } carry_{};
    const Player::List *ownList() const; // the one that is open, if it is one
    const Row *songInHand() const;
    void give(const QStringList &songs, const QString &name = {}); // none: a new list is made
    void giveThis();
    void giveAll();
    void layInto();
    void putInto(const Row &);
    void leaveInto();
    void changed(const Player::Change &);
    void change();
    void done(bool keeps);
    void ownChanged();
    bool unheardOf() const;
    void discard();
    void elsewhere(); // it isn't the listener's: how they get one of their own
    void takeOut(int at);
    void pickUp(int at, Carry::By);
    void carryTo(int to);
    void carryOn(double dt);
    void letCarried();
    void layDown();
    void putBack();
    void arrangeOwn(float x, float y, float step, float half, const QString &name);

    void songChanged();
    void openRows();
    QString memory() const;
    void go(Place, bool keep = true, const QString &list = {});
    Step stands() const; // where one is
    void out(); // of an open list
    void artist(); // of the song that plays
    struct Filled { QString name, list; };
    Filled filled() const; // what a queue is from that is filled here
    void rejoin();
    void by(int rows);
    QStringList pointed() const; // the song that a press, or Enter, would play, and then those near it
    void back();
    void volume(int to);
    bool warns() const { return time_ - warned_ < 7 && player_.now().volume == 100 && !player_.now().louder; }
    void seekBy(double seconds);
    void stand();
    bool sheet() const { return place_ == Place::Settings || place_ == Place::Sound || place_ == Place::Keys || place_ == Place::Sources || place_ == Place::Self; } // what is told and what it is
    void step(int);
    void say(const QString &) override;
    void look();
    double lineNow() const;
    bool lively() const;

    enum class Look { Usual, First, Second, Link }; // the one button that is filled, one that is only drawn round, words
    struct Offer { Act act; QString text; int n = 0; Look look = Look::Usual; QString before = {}; }; // before: what stands above it
    double dry_ = 0; // for how long nothing comes out of the first cover yet: until the river has turned to it
    bool waits() const;
    // Nothing plays yet: one looks for something, and where it may come from runs into that; see start.cpp.
    static constexpr int field_ = 90;  // the thread under what one writes
    bool raised_ = false;              // this place was opened while nothing played, and keeps the search large until it is left
    bool chosen_ = false;              // the keys were moved along the names: before that Enter opens none
    bool names_ = false;               // of SoundCloud's page: one's name there is written
    bool rest_ = false;                // the sources were opened from the start, and there one returns
    bool starting() const { return place_ == Place::Home && turn_.key.isEmpty(); }
    bool roomy(float w, float h) const;                // for the names beside the search
    std::vector<Row> origins() const;  // the names: a source, or all of them
    void openOrigin(const QString &id);
    void openAll();
    float nameSize() const;
    std::pair<float, float> namesRoom() const;
    static bool faulty(const Player::Source &, const Player::Account &); // something is to be mended there
    void arrangeStart();
    void arrangeNames();
    // Whether to look where nothing is asked yet. That fetches a program, so it is asked before.
    bool asking_ = false, later_ = false, hushed_ = false, asked_ = false; // it was asked for; not now; not even why it failed; the question stood there
    double enteredAt_ = -9;            // when Enter was pressed last: a key that is held is no yes
    std::vector<QString> addable() const;
    bool asksMore() const;
    QString namesOf(const std::vector<QString> &ids) const;
    QString aboutMore() const;
    std::vector<Offer> moreOffers() const;
    bool canConnect() const;
    void choose(int person);
    std::vector<Offer> offers() const; // where one connects, and of a source
    static QString called(const QString &who);
    QString aboutAccount() const;
    QString whatFor() const;
    bool listensFirst() const;
    QString largeAccount() const; // what matters most there
    QString had() const;          // and how many
    QString mine() const;         // whose likes are here
    QString readSoFar() const;
    void accountChanged();
    bool asks() const { return place_ == Place::Folder && !player_.offer().text.isEmpty(); } // whether to take in the playlists of a file
    void offerChanged();
    bool dropped_ = false; // it came from elsewhere, and there one returns
    bool adds_ = false;    // they are being taken in
    void pastes(int which);
    bool looks() const { return !pasting_ && (place_ == Place::Search || place_ == Place::Who); } // what is written is looked for
    const Player::Source::Server *server() const;
    static bool spare(const Player::Source &);
    void serverChanged(bool tried);
    bool connecting() const { return server() && server()->trying; }
    void enters(int which); // of a server
    void goOn();
    QString aboutServer() const;
    std::vector<Offer> serverOffers() const;
    void drop() override;
    float springX() const;
    void turnRiver();
    void arrange();
    void arrangeSong();
    float beside() const;
    void shapeLine();
    void printLine(const world::Cover &);
    void arrangeTop();
    void arrangeHeading();
    void arrangeNotes();
    void arrangeRows();
    bool onBend() const { return bends && l_.bends && !sheet(); } // the settings keep their place while one tries it
    float legible() const;
    void rowOnBend(int i);
    bool rowInColumn(int i);
    double lineOf(double row) const;
    void headRows();
    QString why(int kind) const;
    void hold();
    float fades(float y) const;
    float sinks(float y) const;
    void playAll(bool shuffled);
    QStringList keys() const;
    void reach(); // finds what lies under the hand in the picture that is seen
    void tells(int64_t id, const QString &, const world::Box &); // it stands there to be read: for whoever hears it
    double pulled(); // the line, by the hand: where in the song
    void sungLine(int i);
    world::Box origin() const;
    void verse(int i, const QString &text, float most, float x, float y, float room, float scale, float deep, float show, float quick, float wait);
    void setting(int i);
    void keyLine(int i);
    std::pair<float, float> keysFor_{}; // the size and the room for which
    float keysFit_ = 1;                 // the keys' lines are so much smaller
    // What can be set, and the threads it hangs on; see settings.cpp.
    enum class On { Search, Title, Cover, Volume, Line, Sign, Nothing };
    Ties ties_{*this};
    bool away_ = false; // water was pressed: let go there, the settings close
    float ax_ = 0, ay_ = 0;
    bool inSong() const; // the settings are open in the song's own view
    bool atHome() const { return place_ == Place::Home || inSong() || starts(l_.w, l_.h); }
    Layout lays(float w, float h) const;
    enum { Sources, Lies, Clean, SungLine, Runs, Answers, Lit, Equaliser, Even, Autoplay, Login, Keys, Self, Settings_ }; // each is kept by its number
    static constexpr int ways_ = 20; // more than any setting has
    // Either it is one way or another, or it opens a page.
    struct Setting {
        using Tells = QString (*)(const Scene &);
        On at; // what it hangs on
        QString name;
        int (*is)(const Scene &) = nullptr;
        void (*to)(Scene &, int) = nullptr;
        QStringList ways{}; // none: off and on
        Place opens = Place::Home;
        Tells value = nullptr; // none: the way it is
        Tells here = nullptr;  // what it says where it hangs; none: its name
    };
    static const std::array<Setting, Settings_> &table();
    std::vector<int> settings() const;
    void openSettings();
    void set(int setting, int way);
    void change(int setting);
    int64_t settingInHand() const;
    Ties::Hold holdOf(On, int nth) const;
    void arrangeSettings();
    // Where the music comes from; see sources.cpp.
    static constexpr int streams_ = 100; // the first one's thread; those of the settings go by their own numbers
    QString which_;                      // the source that is open
    Place via_ = Place::Home;            // where its page or SoundCloud's was opened
    bool starts(float w, float h) const; // nothing plays, and there is room for the sources to flow into the name
    bool streams() const;                // they are shown so, there or into the cover
    const Player::Source *source(const QString &id) const;
    static bool gives(const Player::Source &);
    Player::Source another_;             // stands for any other one, where that can be added
    bool leaves_ = false;                // it was asked to remove the one whose page this is, and asks back
    bool lacks() const;                  // one that is there by name isn't added
    QString toAdd() const;               // what that means, or why it was in vain
    QString aboutOthers() const;
    void othersChanged(const Player::More &was);
    bool asksOther() const { return place_ == Place::Another && (player_.others().busy || !player_.others().asks.isEmpty()); } // nothing is to be written there
    QString state(const Player::Source &) const;
    bool wants(const Player::Source &) const; // something from the listener
    void openSource(const QString &id);
    QString ofPage() const; // the source whose page this is
    QString aboutSource() const;
    QString goesTo() const; // what one searches for
    QString looksIn() const;
    void sourcesChanged(const std::vector<Player::Source> &was);
    void arrangeSources();
    void searchable(const std::vector<Player::Source> &was); // more of them are asked now, or it was in vain
    float arrangeWays(int i, float x, float y, float size, float room, float high, const Ties::Hold &from);
    QString originOf(const QString &list, bool brief = false) const; // where a list, or the likes, came from; none where that says nothing
    struct Told { QString title, below; bool plays = false; QStringList briefer{}; }; // briefer: below, in ever fewer words
    Told told(int i) const;
    Told toldInto(const Row &) const;
    void handles(int i, float x, float y, float dx, float dy, float show);
    Heading heading(const QString &title) const;
    float offers(const QString &large, const QString &about, const std::vector<Offer> &, bool tight, bool draws); // where they end
    float broad(const QString &, float size, float x, float y, float room, float pitch, int most = 6, int64_t id = 0); // on so many lines; says where they end
    float quietly(const QString &); // says where it ends
    void offer(Act, const QString &, float x, float y, float size = 32);
    static bool leads(Act); // it is what one came to a source's page for
    void press(int n, const Offer &, float x, float y, bool tight); // the n-th of such a page: that is a button, all else a link
    void leak(float dt);
    void pull(float dt);
    // The likes come to the page one signed in on: a wave brings them, and their covers stay afloat there.
    void leaveNames();
    void brings();
    void swim(float from); // below what there is to read
    enum class Swell { None, Ebb, Brings } swell_ = Swell::None; // the water draws back while one is in the browser
    double swelled_ = 0;                                         // since when
    float front_ = 1e9f;                                         // how far it has come
    struct KeyLine { const char *keys, *what; };
    static const std::vector<KeyLine> &keyLines(); // every key there is
    enum Of { Version, Keep, Renew, Licence, Remove, Also, Background }; // Afloat itself
    double removes_ = -99; // it was asked to remove it, and asks back
    bool removing() const { return removes_ > opened_ && time_ - removes_ < 8; }
    std::vector<int> selfLines() const;
    QString selfName(int) const;
    QString selfValue(int) const;
    static QString joined(const QStringList &);
    void selfPressed(int);
    QString settingValue(int) const;
};
