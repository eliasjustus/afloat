#pragma once
#include "draft.h"
#include "glass.h"
#include "shared.h"
#include <vector>

// A message in a bottle: how a listener says something to whoever makes Afloat. It floats by or waits in its sign, comes to
// the hand, opens, is written on and leaves. It lies on the song's own page and nowhere else.
class Bottle {
public:
    struct Afloat {
        enum Phase { Away, Floats, Comes, Opens, Writes, Rolls, Leaves } phase = Away;
        enum Kind { First, Own, Passing, Back, Wrong } kind = First;
        float t = 0, u = 0; // in this phase; how far it is opened, in seconds
        float x = 0, y = 0, turn = 0, along = 100, vx = 0, vy = 0, va = 0, vl = 0, seen = 0, lit = 0, water = 1, glows = 0;
        // As a body in the water: where its water stands, how high it is over that and how fast it rises, the wave under it.
        float line = 0, vline = 0, high = 1, rises = 0, swell = 0, slope = 0, stirs = 0, pushed = 0, handX = 0, air = 0;
        double arrived = -99, dripped = -99, since = 0, failedAt = -99;
        double rests = 0;    // till then none comes
        qint64 typed = 0; // when what is written was written, here or in another window, as clocks count
        bool named = false, waited = false, met = false;
        QString text, composing, trouble;
        QString going;          // the text that is on its way, from here or another window
        QString its, told;      // the try that carries it, if that is known; the last one whose end is known here
        QString filled, before; // what the paper began with by itself, and what was there without it
        QString after;          // said once the bottle is back
        QString answers;        // the listener's words that came back
        int caret = 0, failed = 0; // so many songs couldn't be played
        world::Box at{};
        bool open() const;
        bool writable() const; // also while it is still being unrolled
        bool covers() const; // the song's names have gone down for it
        bool untouched() const { return !filled.isEmpty() && text == filled; } // what the paper began with
        const QString &own() const { return untouched() ? before : text; }     // what the listener has written
    };

    explicit Bottle(Shared &);
    std::string open() { return glass_.open(); } // what is wrong, or nothing
    void close() { glass_.close(); }

    void told();          // the player has said how things are
    void lost(bool gone); // the line to it is gone, or another one is there and has told all
    void keepIn(const QString &file) { draft_.keepIn(file); } // what is written
    void written() { draft_.written(); } // for tests
    void advance(double dt);
    void arrange(); // after everything else: what its paper would cover goes
    void paint();   // under everything that lies in the river
    void paintPaper();

    void act(int what); // of what can be pressed: its number
    void stow();        // the paper goes back into it, and it to its sign
    void ends();        // the window goes
    void send();

    bool takes() const { return is_.open() && is_.phase != Afloat::Rolls && place_ == Place::Home; } // the keys, till it is closed
    bool write(const QString &);
    bool key(int k, const QString &);
    bool composing(const QString &); // letters that aren't settled yet
    const world::Box &caret() const { return is_.at; }

    const Afloat &afloat() const { return is_; }
    const Glass::Bottle &lies() const { return bottle_; }
    bool offered() const { return time_ - is_.failedAt < 20 && !is_.open() && place_ == Place::Home; } // after a song that couldn't be played
    world::Box signAt() const;
    bool roomBeside() const; // for it, between the cover and its paper

private:
    Shared &on_;
    Player &player_;
    world::World &world_;
    // Only read.
    const Layout &l_;
    const double &time_;
    const bool &still, &inside_, &down_;
    const float &px_, &py_;
    const int64_t &over_;
    const Place &place_;
    const world::Box &source_;

    Afloat is_;
    Draft draft_;
    double looked_ = -99; // for what another window has written
    Glass glass_;
    Glass::Bottle bottle_;
    Glass::Paper sheet_;

    void look();
    void replace(const QString &);
    void fill(const QString &before);
    void arrived();
    void noteOver(const QString &went, const QString &why); // none: it has arrived
    world::Box page() const;
    struct Stands { float x = 0, line = 0, along = 0; };
    Stands stands(const world::Box &page) const;
    float course(float x) const;
    void swims(float dt, float pull, float calm);
    void floatBy(Afloat::Kind);
    void take(Afloat::Kind);
    void settleComposed();
    void add(const QString &);
    void edited();
    void drift(double dt);
    void pose();
    static std::vector<std::pair<qsizetype, qsizetype>> written(const QString &text, float size, float room);
    void arrangePage(const world::Box &);
};
