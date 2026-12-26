#pragma once
#include "folds.h"
#include <array>
#include <vector>

// What moves the water. No drawing in here. Distances are in covers, a cover being as wide as the one in the view, so
// that every view flows alike.
namespace world {

// What the river feels of the music.
struct Music {
    float beat = 0;      // 1 when it strikes, dying away
    float lively = .45f; // 0 to 1
    bool drop = false;   // the beat comes back after a quiet stretch
};

// How fast the river runs and how much comes out of the cover. Music feeds it. Without music it runs out by itself and
// only sways, a pool.
class Pace {
public:
    explicit Pace(double age = 0) : gone_(3 + age * .06), turn_(20 + age) {}
    void advance(double dt, const Music &, bool playing);
    void pour(double strength); // the cover gives off more for a moment

    double run() const; // the river's speed
    double pouring() const;
    double path() const { return gone_; }  // the way it has run
    double turn() const { return turn_; }  // how far its bends have wandered
    double beat() const { return beat_; }
    double pool() const { return pool_; }  // 1: only a pool is left
    int pours() const { return pours_; }

private:
    double gone_, speed_ = .02, turn_, beat_ = 0, since_ = 99, strength_ = 0, surge_ = 0, pool_ = 0, swayed_ = 0, lively_ = .45;
    int pours_ = 0;
};

// A wave a hand pulls through the water, piece by piece along itself. First, for each: where it stands in pixels, how strong,
// how fast in covers a second, how high. Then: how hard it breaks, how wild it is, nothing, nothing.
struct Prow {
    static constexpr int cells = 96;
    std::array<float, cells * 8> v{};
    bool lies = false; // from side to side and going up and down, not the other way round
    float at = 0;      // where it stands at the hand
    float hand = 0;    // where on it the hand is, in pixels
};

// The river: a coarse field of where the water goes, over the whole view. It follows its bed, makes eddies of its own and
// streams round and out of the cover.
class River {
public:
    explicit River(double age = 0) : time_(age) {}

    float calm = .5f; // 0 lively and curling, 1 broad and slow to turn

    int columns = 0, rows = 0;
    float cell = 16;                  // pixels to a cell
    std::vector<float> vx, vy;        // the water, in covers a second
    std::vector<float> bedX, bedY;    // where it would go by itself, at full run

    // span: how many usual windows wide the view is.
    void resize(int w, int h, float span);
    void source(Box cover);
    void bed(const Folds &);
    float cover() const { return art_.w; } // how wide it is, in pixels
    void push(float x, float y, float vx, float vy); // a hand drawn through it, in pixels and covers a second
    void sweep(const Prow *p) { prow_ = p; } // a wave takes it along; none: no more
    void advance(float dt, const Pace &);

private:
    std::vector<float> oldX_, oldY_, eddy_, lines_, swirl_, split_, press_, next_, form_;
    Box art_;
    double time_ = 0;
    float span_ = 1, height_ = 1;
    int steps_ = 0;
    struct Hand { float x = 0, y = 0, vx = 0, vy = 0, strength = 0; } hand_;
    const Prow *prow_ = nullptr;

    void bend(double turn, float pool);
    void carry(float dt, float speed);
    void stream(float speed, const Pace &);
    void drag(float dt);
    void sweep(float dt);
    void even();
};

// Where a direction from the cover's middle meets its rim: 0 to 4, clockwise from the upper right corner.
float rimPlace(float x, float y);

} // namespace world
