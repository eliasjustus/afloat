#include "strain.h"
#include <cstdio>

namespace {

int wrong = 0;
void check(bool ok, const char *what)
{
    if (!ok)
        wrong = 1, std::printf("FAIL %s\n", what);
}

// A computer that needs so long for the water of a second at its finest, and for one whole picture.
struct Computer { double water, paint, screen = 60; };

// The level after so many seconds; changes counts how often it was another one.
int run(Strain &s, const Computer &c, double &now, double seconds, int *changes = nullptr)
{
    for (const double end = now + seconds; now < end;) {
        const Strain::Level &l = s.level();
        const double water = c.water * l.sheets * l.sheets * (.05 / l.each), paint = c.paint * l.paint * l.paint;
        // It waits for the next picture's time, or comes late. Never more than a tenth of a second of water comes at once.
        const double least = 1 / std::min(c.screen, l.most), late = water < 1 ? paint / (1 - water) : 1, passed = std::max(least, late < .1 ? late : paint + water * .1);
        now += passed;
        if (s.looks(now, std::min(c.screen, l.most)) && s.took(now, water * std::min(passed, .1), paint, passed) && changes)
            ++*changes;
    }
    return int(&s.level() - Strain::levels);
}

} // namespace

int main()
{
    double now = 0;
    int changes = 0;
    Strain fast;
    check(run(fast, {.014, .0003, 144}, now, 600, &changes) == 0 && !changes, "a fast card is given less to draw");

    Strain many;
    now = 0;
    check(run(many, {.1, .006, 144}, now, 60) == 1, "more pictures than sixty go before the river's fineness does");

    Strain slow;
    now = changes = 0;
    const int at = run(slow, {.5, .012}, now, 30);
    check(at == 2, "a slow card isn't helped");
    check(run(slow, {.5, .012}, now, 3600, &changes) == at && !changes, "a slow card goes up and down");

    Strain slower;
    now = 0;
    check(run(slower, {2.2, .076}, now, 15) == Strain::last, "a very slow one isn't helped soon");

    // Something else needed the card for a while.
    Strain busy;
    now = 0;
    check(run(busy, {.8, .02, 144}, now, 60) >= 2, "a busy card isn't helped");
    check(run(busy, {.014, .0003, 144}, now, 300) == 0, "it isn't drawn finely again once there is room");

    // Room that is only there while less is drawn: it tries again less and less often.
    Strain between;
    now = changes = 0;
    for (int i = 0; i < 60; ++i) {
        run(between, {.014, .0003, 144}, now, 40, &changes);
        run(between, {.8, .02, 144}, now, 20, &changes);
    }
    check(changes < 40, "it changes all the time");

    // The river runs in before the first picture.
    Strain ready;
    check(!ready.begins(.05) && &ready.level() == &Strain::levels[0], "a fast card begins with less");
    check(ready.begins(.9) && &ready.level() == &Strain::levels[2] && ready.begins(.9) && &ready.level() == &Strain::levels[3], "a slow card begins with the whole river");
    Strain slowest;
    check(slowest.begins(3) && &slowest.level() == &Strain::levels[Strain::last] && !slowest.begins(3), "a very slow one begins with too much");

    // It was only busy while it began: also from the last level the way leads back.
    now = 0;
    check(run(slowest, {.014, .0003, 144}, now, 200) == 0, "what began coarsely stays so on a fast card");
    check(!fast.looks(1e6, 15) && fast.looks(1e6, 30), "a river that hardly moves is timed");

    Strain none;
    none.drawnBy("llvmpipe (LLVM 21.1, 256 bits)");
    now = 0;
    check(&none.level() == &Strain::levels[Strain::last] && !none.looks(100, 60) && !none.begins(3), "without a graphics card the whole river is drawn");
    Strain card;
    card.drawnBy("NVIDIA GeForce RTX 4070/PCIe/SSE2");
    check(&card.level() == &Strain::levels[0], "a graphics card is taken for none");
    std::puts(wrong ? "failed" : "passed");
    return wrong;
}
