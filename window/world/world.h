#pragma once
#include "card.h"
#include "current.h"
#include "folds.h"
#include "paper.h"
#include <algorithm>
#include <array>
#include <cstdint>
#include <future>
#include <memory>
#include <string>
#include <vector>

namespace world {

// The world the player lies in: a river that flows around the cover in the colours of the song. Whoever owns a window (or a
// desktop) gives it the cover's place, the music and what a hand does, lets time pass and has it painted. Whatever lies in
// the river is drawn by its owner, in the same light (see fragment and share).
//
// Everything here is called with the same OpenGL ES 3 context current. advance and resize draw into pictures of their own:
// the framebuffer and the viewport are the caller's to set again before paint.
class World {
public:
    // age: as if it had run for so many seconds, to see that it is the same river after weeks.
    explicit World(double age = 0) : river_(age), time_(age), stirred_(age) {}
    ~World() = default; // close comes first, the card can't be reached here

    // Says what is wrong, or nothing.
    std::string open(int w, int h, Box cover);
    void close();
    void resize(int w, int h);          // the water is stretched with the view
    void resize(int w, int h, Box old); // the old view lies here in the new one, and the water stays where it is

    // How finely it is drawn, where a computer can't keep up with all of it. Whatever else is painted stays as sharp as it is.
    struct Detail {
        float sheets = 1, paint = 1; // of the usual width: the pictures the river is kept in, and what is painted
        double each = 1 / 20.;       // seconds from one stirring to the next
        bool operator==(const Detail &) const = default;
    };
    void detail(const Detail &); // before open too

    // The obstacle in window coordinates, every time before advance.
    void place(Box cover);
    void hide(bool);

    // The next song's cover is worked out beside the drawing (about a tenth of a second) and the river turns to it once
    // that is wanted and done.
    void bring(std::shared_ptr<const Cover>);
    void turn();
    void finish(); // waits for it

    void hear(const Music &);
    void strike(double in, float hard); // in so many seconds something is struck: more than 0 the bass, less than 0 what lies above it, up to 1
    void pour(); // the current surges for a moment

    // A hand on the water, in pixels.
    void stroke(float x0, float y0, float x1, float y1, float press); // waves where it went
    void drip(float x, float y, float press);
    void push(float x, float y, float vx, float vy); // takes the water along, pixels a second
    void tide(const Prow *); // the wave of a bar that is pulled, every time before advance; it stays the caller's
    void lamp(float x, float y, float lit);
    void calm(float c) { river_.calm = c; } // 0 lively and curling, 1 broad and slow to turn
    void answers(float waves, float light); // how much of these is seen
    // What a hand is on gives off its colours: a picture (a layer of small ones), or one colour.
    void leak(Box, float much, GLuint pictures, int layer, const Colour &);

    // Light covers make a light river, in their own colours. day says what that comes to in this moment, for whatever is
    // written on it.
    void lights(bool on) { lights_ = on; }
    struct Day { float much = 0, dark = 0; Colour stock{}, second{}, ink{}, accent{}; }; // how light it is, how dark its words
    const Day &day() const { return day_; }

    // Where words stand the light is calmer: a map of the view, 0 to 255, quietColumns wide and quietRows high.
    static constexpr int quietRows = 36;
    int quietColumns() const { return int(64 * span_); }
    void quiet(const std::vector<uint8_t> &);

    void advance(double dt, bool playing);
    void stand(double dt); // in place of it: nothing moves, and where the cover or the view is another one the river has run on already
    void paint();

    void carry(bool words) { pace_.carry(words); } // it runs more slowly then
    const Pace &pace() const { return pace_; }
    const River &river() const { return river_; }

    // For what lies in the river: a text with main(), after which look, metal, waked and the like are known, and what these
    // read. Texture units up to 7 are taken.
    static std::string fragment(const std::string &text, bool told = false);
    static const char *const vertex; // a whole view, uv from its upper left corner
    void share(Program &);
    // Coarse water tells what it is like at each place when it is painted. Whatever lies in it then needn't work that out
    // for each of its own pixels: its text is made with told, uses lookHere and the like, and is given this. Not under the
    // wave of a bar that is pulled: that bends the water by itself.
    bool tells() const { return told_[0] && roam_ <= 0; }
    void shareTold(Program &);

private:
    struct Source { // material sampled from the artwork
        GLuint folds = 0, tone = 0, rim = 0;
        float vivid = 0;
        Paper paper;
    };
    struct Made { Folds folds; Rim rim; Paper paper; };

    int w_ = 0, h_ = 0;
    Detail detail_;
    float span_ = 1;
    Box art_;
    bool hidden_ = false;
    Pace pace_;
    River river_;
    Box inRiver(Box a) const { return {a.x + w_ * .5f, a.y + h_ * .5f, a.w, a.h}; } // whose middle the window shows
    Music music_;
    double time_;

    Program folds_, colour_, waves_, water_, tells_, slopes_, smooth_, apart_;
    Sheet bath_[2], colours_[2], wakes_[2], leaning_, smoothed_, coarse_, past_, gap_;
    int bath = 0, colour = 0, wake = 0; // which of two holds the last
    GLuint told_[3] = {0, 0, 0}; // beside coarse_: its look, its ink, its waves
    GLuint pastInk_ = 0, gapInk_ = 0; // beside past_ and gap_: the picture before a stirring, and what that changed
    bool gaps_ = false; // there is one
    GLuint flow_ = 0, quiet_ = 0, prow_ = 0, points_ = 0;

    Source is_, was_;
    std::future<Made> coming_;
    std::shared_ptr<const Cover> next_; // brought while that was worked out
    bool wanted_ = false;
    double turned_ = 99, inlet_ = 1; // since it turned; how much of the new colours

    int part_ = 0, parts_ = 1; // of one stirring
    double due_ = 0, stirred_;
    float moved_ = 0, moving_ = 0;
    bool fresh_ = true, begun_ = false, seen_ = false; // seen_: the cover is let be seen through, as in a pause
    int stains_ = 0;
    bool stands_ = true; // nothing has changed since it stood still
    double rested_ = 0;

    double alive_ = 0, wavesDue_ = 0;
    struct { float ax = 0, ay = 0, bx = 0, by = 0, press = 0; } hand_;
    struct { float x = 0, y = 0, press = 0; } drop_;
    struct { float x = 0, y = 0, lit = 0; } lamp_;
    float answerWaves_ = 1, answerLight_ = 0;
    struct { bool on = false, lies = false; float at = 0, hand = 0, wide = 1; } pulled_;
    // A stroke of the music plucks a strand of the river like a string: it lights up and trembles, and that runs along it.
    struct Pluck { float strand = 0, x = 0, since = 99, hard = 0; bool fine = false; }; // x: in covers from the river's left end
    std::array<Pluck, 8> plucks_;
    int plucked_ = 0;
    std::array<int, 2> struck_{}; // the bass, and the others
    void strum(); // several, one after another
    float roam_ = 0; // how much further waves run and how much more is seen of them: while a bar is pulled, and for a while after
    struct { Box box; float much = 0; GLuint pictures = 0; int layer = -1; Colour colour{}; } leak_;
    bool lights_ = false;
    float lit_ = 0; // how much of that has come
    Day day_;

    void fit(int w, int h, const Sheet::Place &old);
    void lay(const Sheet::Place &old);
    int across(int usual) const { return std::max(8, int(int(usual * span_) * detail_.sheets)); }
    void take();
    void begin(std::shared_ptr<const Cover>);
    void step(int part = 0, int of = 1);
    void stir(double dt);
    void stain(double dt);
    void swell(int k, int n);
    void lean();
    void seen(bool after);
    void upload();
    void dawn(double dt);
    void use(Program &);
    void draw();
    static void drop(Source &);
};

} // namespace world
