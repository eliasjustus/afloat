#pragma once
#include "../player/player.h"
#include "../things/things.h"
#include "../world/world.h"
#include "layout.h"
#include "signs.h"
#include <array>
#include <cmath>

enum class Act { None, Go, Up, Toggle, Back, Forth, Shuffle, Repeat, Like, Volume, Mute, Row, LikeRow, MoreRow, Out, Keep, PlayAll, ShuffleAll, Artist, Connect, Disconnect, SignIn, SignOut, Yes, CallOff, Paste, Pasted, Peek, Louder, File, Way, Return, TurnOn, TurnOff, Folder, Usual, Take, GoOn, Again, Leave, Keeps, Leaves, Lists, Wrong, Add, Unadd, Pick, ToSources, Origin, Type, Profile, AddAll, AddOne, NotNow, Ask, Bottle, Rejoin, Liked, Give, GiveAll, Change, Discard, Undo, Grip, Name, Fresh, Twice };
// What one can press, and what a screen reader says of it.
struct Spot {
    int64_t id = 0;
    Act act = Act::None;
    int n = 0; // the row as it was drawn, the place, a setting's way or what it is set on
    uint64_t entry = 0; // of the queue, whose places change
    world::Box box{};
    QString name{}; // none: the same as another one, only larger
};

// What every part of the player in the river stands on: the player, the water, where things belong, the time, the hand, and
// what is to be drawn and pressed in this picture. The scene keeps it. A part is given it, takes from it what it names, and
// knows nothing of the other parts.
class Shared {
public:
    struct Heading { QString text; world::Box box; float size = 0; qsizetype split = 0; int lines = 1; std::pair<float, float> of{}; bool home = true; };
    struct Turn { QString key; double since = 0; bool asked = false, words = false, brought = false, late = false, flown = true, turned = false; };

    explicit Shared(Player &p) : player_(p) {}
    Shared(const Shared &) = delete;

    Player &player_;
    world::World world_;
    Things things_;
    Layout l_;
    double time_ = 0;
    bool still = false; // nothing moves
    Place place_ = Place::Home;
    Turn turn_;           // the river's, to the song that plays
    int songs_ = 0;       // that played here
    Heading head_;        // the title
    world::Box source_;   // where the cover is now
    double moved_ = -99;  // when the hand last did something
    float px_ = -1, py_ = -1; // where it is, in pixels
    bool inside_ = false, down_ = false;
    int64_t over_ = 0;    // what lies there
    std::array<float, 3> colour_{.86f, .89f, .95f}; // of the song that plays
    std::array<float, 3> ink_{.95f, .955f, .965f};  // of what is written
    Wants wants_;
    std::vector<Spot> spots_;

    bool here() const { return time_ - moved_ < 3.2 || place_ != Place::Home; } // somebody is

    // Something to be drawn in this picture; what comes back can be changed until the picture is drawn.
    Want &line(int64_t id, const QString &, Face, float x, float y, float room, float scale = 1, float deep = 0, float show = 1);
    Want &byline(int64_t id, const Player::Song &, Face, float x, float y, float room, float scale = 1, float deep = 0, float show = 1);
    Want &sign(int64_t id, signs::Sign, float x, float y, float size, float show = 1);
    Want &bar(int64_t id, float x, float y, float w, float h);
    Want &cover(int64_t id, const QString &song, float x, float y, float side, float deep, float show = 1);
    void spot(const Want &, Act, int n, const QString &name, const world::Box &); // it can be pressed there

    virtual void wake() = 0;               // something has happened: it wants to be drawn
    virtual void say(const QString &) = 0; // for a moment, where there is room for it
    virtual void drop() = 0;               // what an input method still composes is let go of

protected:
    ~Shared() = default;

private:
    QHash<QString, std::pair<double, double>> stays_; // since when a cover is wanted, and when it last was
};

// How the parts write.
constexpr float quiet = .84f; // of white: what is said second
inline Face serif(float size, float spread = .015f) { return {Face::Serif, size, 500, false, spread}; }
inline Face plain(float size, int weight = 400) { return {Face::Small, size, weight}; }
inline void tint(Want &w, const std::array<float, 3> &c) { w.r = c[0], w.g = c[1], w.b = c[2]; }
inline QString num(float v) { return QString::number(std::lround(v)) + ' '; } // to tell pictures of letters apart by
QString named(const Player::Song &); // with whose it is
inline float middle(const world::Box &b) { return b.y + b.h / 2; }
inline bool holds(const world::Box &b, float x, float y) { return x > b.x && x < b.x + b.w && y > b.y && y < b.y + b.h; }
