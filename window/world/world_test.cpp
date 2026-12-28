// The river on a graphics card without a window: is it whole, does it stay where it belongs, is it the same after weeks?
#include "testing.h"
#include <filesystem>
#include <fstream>
#include <random>
#include <string>

using namespace world;

namespace {

Box middle(int w, int h, float side) { return {(w - side) / 2, (h - side) / 2, side, side}; }

// A song of 120 beats a minute, a beat coming back at 5 s.
double run(World &w, double from, double seconds, bool playing = true)
{
    const int n = int(std::lround(seconds * 30));
    for (int k = 0; k < n; ++k) {
        const double t = from + k / 30., beat = std::fmod(t, .5);
        if (beat < 1 / 30. - 1e-6)
            w.strike(0, .8f);
        w.hear({.6f, std::abs(t - 5) < 1 / 60.});
        w.advance(1 / 30., playing);
    }
    return from + n / 30.;
}

bool ready(World &w, int wide, int high, Box at, std::shared_ptr<Cover> c)
{
    const std::string wrong = w.open(wide, high, at);
    check(wrong.empty(), wrong);
    w.bring(c);
    w.finish();
    return wrong.empty();
}

void sizes()
{
    for (const auto [w, h] : {std::pair{1280, 760}, {6048, 1080}, {300, 1400}, {8, 8}, {1, 1}, {3840, 200}}) {
        World r;
        if (!ready(r, w, h, middle(w, h, std::min(w, h) * .4f + 1), sunset()))
            return;
        run(r, 0, 1);
        const Picture p = picture(r, w, h);
        check(p.light() > 1 || w < 9, "nothing to see at " + std::to_string(w) + " x " + std::to_string(h));
        r.resize(h, w);
        run(r, 1, .5);
        r.close();
    }
}

void covers()
{
    const auto plain = [](float r, float g, float b) { return [=](float, float) { return std::array{r, g, b}; }; };
    for (const auto &[name, c] : {std::pair{"black", cover(256, plain(0, 0, 0))}, {"white", cover(256, plain(1, 1, 1))}, {"red", cover(64, plain(1, 0, 0))},
                                  {"half", cover(700, [](float x, float) { return std::array{x < .5f ? 0.f : 1.f, x < .5f ? 0.f : 1.f, 0.f}; })}}) {
        World r;
        if (!ready(r, 640, 400, middle(640, 400, 160), c))
            return;
        run(r, 0, 8); // with a burst of it in between
        const Picture p = picture(r, 640, 400);
        check(p.edges() > .1, std::string("a cover all ") + name + " gives no folds");
        check(p.light() < 150, std::string("a cover all ") + name + " blinds");
        r.close();
    }
}

// A light river is as light as its cover, and what is written on it can be read.
void lights()
{
    const auto plain = [](float r, float g, float b) { return [=](float x, float y) { const float n = .92f + .08f * noise(x * 6, y * 6); return std::array{r * n, g * n, b * n}; }; };
    const struct { const char *name; std::shared_ptr<Cover> c; bool on, dark; } all[] = {
        {"white", cover(256, plain(1, 1, 1)), true, true}, {"pale blue", cover(256, plain(.62f, .76f, .86f)), true, true}, {"yellow", cover(256, plain(.95f, .85f, .2f)), true, true},
        {"strong pink", cover(256, plain(.85f, .15f, .45f)), true, false}, {"black", cover(256, plain(.04f, .04f, .05f)), false, false}};
    for (const auto &a : all) {
        const Paper p = paperOf(*a.c);
        check(p.on == a.on && p.darkInk == a.dark, std::string(a.name) + " is taken for another kind of cover");
        if (p.on && p.darkInk)
            check(contrast(p.ink, p.stock) > 7 && contrast(p.accent, p.stock) > 4.5f, std::string("words can't be read on ") + a.name);
        double light[2];
        for (const bool on : {false, true}) {
            World r;
            r.lights(on);
            if (!ready(r, 960, 600, middle(960, 600, 240), a.c))
                return;
            run(r, 0, 6);
            const Picture q = picture(r, 960, 600);
            light[on] = q.light();
            check(on || r.day().much == 0, "it is light without being asked to");
            if (on && p.on) {
                check(r.day().much == 1 && r.day().dark == float(a.dark), std::string("the river of ") + a.name + " isn't light");
                check(q.edges() > .15, std::string("no folds in the river of ") + a.name);
                const Colour words = a.dark ? p.ink : Colour{.95f, .955f, .965f};
                double least = 99;
                for (int y = 5; y < 600; y += 9)
                    for (int x = 5; x < 960; x += 9)
                        least = std::min(least, double(contrast(words, {q.at(x, y, 0) / 255.f, q.at(x, y, 1) / 255.f, q.at(x, y, 2) / 255.f})));
                check(least > 3, std::string("words would be lost on the river of ") + a.name + ": " + std::to_string(least));
            }
            r.close();
        }
        check(a.on ? light[1] > light[0] + 15 : std::abs(light[1] - light[0]) < 1, std::string(a.name) + ": " + std::to_string(light[0]) + ", light " + std::to_string(light[1]));
    }
}

// What a hand is on gives off its colour there, and only as long as it is there.
void leaks()
{
    double much[3] = {}, far = 0;
    for (int k = 0; k < 3; ++k) {
        World r;
        if (!ready(r, 960, 600, middle(960, 600, 200), cover(256, [](float x, float y) { const float n = .3f + .5f * noise(x * 6, y * 6); return std::array{n, n, n}; })))
            return;
        const auto green = [](const Picture &p, int x0, int x1) {
            double s = 0;
            for (int y = 60; y < 200; ++y)
                for (int x = x0; x < x1; ++x)
                    s += p.at(x, y, 1) - .5 * (p.at(x, y, 0) + p.at(x, y, 2));
            return s / (140 * (x1 - x0));
        };
        for (int i = 0; i < 90; ++i) {
            r.leak({680, 90, 70, 70}, k ? .9f : 0, 0, -1, {.1f, .9f, .2f});
            run(r, i / 30., 1 / 30.);
        }
        if (k == 2) {
            r.leak({}, 0, 0, -1, {});
            run(r, 3, 40);
        }
        const Picture p = picture(r, 960, 600);
        much[k] = green(p, 640, 800);
        if (k == 1)
            far = green(p, 0, 160);
        r.close();
    }
    check(much[1] > much[0] + 6 && far < much[0] + 2, "nothing leaks out, or everywhere: " + std::to_string(much[0]) + " " + std::to_string(much[1]) + " " + std::to_string(far));
    check(much[2] < much[0] + (much[1] - much[0]) * .3, "it stays: " + std::to_string(much[2]));
}

// The colours come from the cover's rim. Where that has none they come from further in, and where there is none, from nowhere.
void rims()
{
    const auto framed = [](std::array<float, 3> frame, std::array<float, 3> in) {
        return *cover(256, [=](float x, float y) { return std::hypot(x - .5f, y - .5f) < .22f ? in : frame; });
    };
    const auto red = [](const Rim &r) { // of all 256, how many are clearly red
        return std::count_if(std::begin(r.ink), std::end(r.ink), [](const float *k) { return k[0] > 2 * k[1] && k[0] > 2 * k[2]; });
    };
    for (const float grey : {0.f, .5f, 1.f}) {
        const Rim r = rimOf(framed({grey, grey, grey}, {.8f, .1f, .1f}));
        check(red(r) > 200 && r.vivid > .5f, "a red picture in a frame without colour gives no red");
        check(rimOf(framed({grey, grey, grey}, {.4f, .4f, .4f})).vivid == 0, "a grey cover gives colour");
    }
    check(red(rimOf(framed({.1f, .2f, .8f}, {.8f, .1f, .1f}))) == 0, "a blue rim gives the red from inside");
}

// The view grows, a second screen beside and below the first for instance: the water that is there stays there.
void grows()
{
    World r;
    const Box at = middle(960, 600, 240);
    if (!ready(r, 960, 600, at, sunset()))
        return;
    run(r, 0, 8);
    const Picture was = picture(r, 960, 600);
    r.place({at.x + 960, at.y + 240, at.w, at.h});
    r.resize(1920, 840, Box{960, 240, 960, 600});
    const Picture is = picture(r, 1920, 840);
    double same = 0, other = 0;
    for (int y = 60; y < 540; ++y)
        for (int x = 60; x < 900; ++x) {
            same += std::abs(was.at(x, y, 1) - is.at(x + 960, y + 240, 1));
            other += std::abs(was.at(x, y, 1) - is.at(x + 960, y + 200, 1));
        }
    check(same < other * .45, "the water moved with the view: " + std::to_string(same / (480 * 840)) + " apart, " + std::to_string(other / (480 * 840)) + " when 40 pixels off");
    r.close();
}

void turns()
{
    World r;
    if (!ready(r, 640, 400, middle(640, 400, 160), cover(256, [](float x, float y) { return std::array{.9f * noise(x * 6, y * 6), .1f, .1f}; })))
        return;
    const auto blue = [&] {
        const Picture p = picture(r, 640, 400);
        double red = 1, blue = 1;
        for (int y = 0; y < 400; ++y)
            for (int x = 0; x < 640; ++x) {
                red += p.at(x, y, 0);
                blue += p.at(x, y, 2);
            }
        return blue / red;
    };
    double t = run(r, 0, 6);
    r.bring(cover(256, [](float x, float y) { return std::array{.1f, .1f, .9f * noise(x * 6, y * 6)}; }));
    t = run(r, t, 3);
    check(blue() < 1, "it turned to the next cover unasked");
    r.finish();
    t = run(r, t, 12);
    check(blue() > 1.2, "the next cover's colours don't come: " + std::to_string(blue()));
    r.close();
}

// Paused it runs out into a pool that hardly moves, and nothing comes out where there is no cover.
void rests()
{
    World r;
    if (!ready(r, 640, 400, middle(640, 400, 160), sunset()))
        return;
    const auto moves = [&](double t, bool playing) {
        const Picture a = picture(r, 640, 400);
        run(r, t, 1, playing);
        return apart(a, picture(r, 640, 400));
    };
    double t = run(r, 0, 8);
    const double flowing = moves(t, true);
    t = run(r, t, 25, false);
    const double pool = moves(t, false);
    check(r.pace().pool() > .9 && pool < flowing * .4, "a pause doesn't calm it: " + std::to_string(pool) + " after " + std::to_string(flowing));
    { // a paused cover can be seen through: what lies under it is smooth
        const Picture p = picture(r, 640, 400);
        double under = 0;
        for (int y = 144; y < 256; ++y)
            for (int x = 264; x < 376; ++x)
                under += std::abs(p.at(x, y, 1) - p.at(x, y - 1, 1)) + std::abs(p.at(x, y, 1) - p.at(x - 1, y, 1));
        under /= 112 * 112;
        std::printf("  folds under a paused cover %.2f\n", under);
        check(under < .9, "stripes show through a paused cover");
    }
    r.hide(true);
    t = run(r, t, 10);
    check(picture(r, 640, 400).edges() > .1, "without a cover there is no river");
    r.close();
}

// After weeks numbers that only grow are too coarse to go on in small steps: what comes out of the cover would stand still.
void weeks()
{
    double wanders[2];
    for (int i : {0, 1}) {
        const double age = i * 60. * 86400;
        Pace pace;
        River r(age);
        r.resize(960, 600);
        r.source(middle(960, 600, 240));
        const auto go = [&](double seconds) {
            for (int k = 0; k < seconds * 20; ++k) {
                pace.advance(.05, {}, true);
                r.advance(.05f, pace);
            }
        };
        go(20);
        wanders[i] = 0;
        for (int k = 0; k < 20; ++k) {
            const std::vector<float> was = r.vx;
            go(1);
            for (size_t j = 0; j < was.size(); ++j)
                wanders[i] += std::abs(r.vx[j] - was[j]) / was.size();
        }
    }
    std::printf("  how the current changes, now and after 60 days: %.4f %.4f\n", wanders[0], wanders[1]);
    check(std::abs(wanders[1] / wanders[0] - 1) < .3, "the current isn't as alive after 60 days");

    double light[2], edges[2], motion[2];
    for (int i : {0, 1}) {
        World r(i * 60. * 86400);
        if (!ready(r, 960, 600, middle(960, 600, 240), sunset()))
            return;
        light[i] = edges[i] = motion[i] = 0;
        double t = run(r, 0, 6);
        for (int k = 0; k < 6; ++k) {
            const Picture a = picture(r, 960, 600);
            t = run(r, t, .1);
            const Picture b = picture(r, 960, 600);
            light[i] += a.light() / 6;
            edges[i] += a.edges() / 6;
            motion[i] += apart(a, b) / 6;
            t = run(r, t, 2);
        }
        r.close();
    }
    std::printf("  now and after 60 days: light %.1f %.1f, folds %.2f %.2f, movement %.2f %.2f\n", light[0], light[1], edges[0], edges[1], motion[0], motion[1]);
    for (const double *v : {light, edges, motion})
        check(v[1] < v[0] * 1.6 && v[0] < v[1] * 1.6, "it isn't the same river after 60 days");
}

// Where a computer can't keep up the river is drawn more coarsely, and it is the same river; drawn finely again nothing is
// left of that.
void coarse()
{
    const auto one = [](const World::Detail &d, bool later, double &light, double &edges, double &wave) {
        World r;
        if (!later)
            r.detail(d);
        if (!ready(r, 960, 600, middle(960, 600, 240), sunset()))
            return Picture{};
        double t = run(r, 0, 4);
        if (later)
            r.detail(d);
        t = run(r, t, 2);
        const Picture p = picture(r, 960, 600);
        light = p.light();
        edges = p.edges() / 4;
        for (int k = 0; k < 3; ++k) { // one moment has more folds than another
            t = run(r, t, 2);
            edges += picture(r, 960, 600).edges() / 4;
        }
        // A wave of a hand goes as far, and is seen as well.
        r.answers(1, 0);
        const auto still = [&](float press) {
            r.stroke(700, 300, 720, 300, press);
            for (int i = 0; i < 12; ++i)
                r.advance(1 / 60., false);
            return picture(r, 960, 600);
        };
        const int before = things();
        const Picture q = still(1.2f);
        double sum = 0, far = 0;
        r.answers(0, 0);
        const Picture none = picture(r, 960, 600);
        for (int y = 100; y < 500; ++y)
            for (int x = 500; x < 940; ++x) {
                const double a = std::abs(q.at(x, y, 1) - none.at(x, y, 1));
                sum += a;
                far += a * std::hypot(x - 710., y - 300.);
            }
        wave = sum > 0 ? far / sum : 0;
        check(things() == before, "a picture leaves things on the card");
        r.close();
        return p;
    };
    double light[4], edges[4], wave[4];
    const World::Detail half{.5f, .5f, 1 / 20.}, third{.34f, .34f, 1 / 10.};
    const Picture fine = one({}, false, light[0], edges[0], wave[0]);
    const Picture coarser[] = {one(half, false, light[1], edges[1], wave[1]), one(third, false, light[2], edges[2], wave[2]), one(third, true, light[3], edges[3], wave[3])};
    // Every dot is one of fewer: the ones beside each other differ less.
    for (const Picture &p : coarser)
        check(apart(p, fine) > .5, "it isn't drawn more coarsely");
    check(edges[1] < edges[0] * .95 && edges[2] < edges[1] * .98, "drawn with less it shows as much");
    for (int i = 0; i < 4; ++i) {
        std::printf("  light %.1f, folds %.2f, a wave's way %.0f\n", light[i], edges[i], wave[i]);
        check(std::abs(light[i] / light[0] - 1) < .2 && edges[i] > edges[0] * .4 && edges[i] < edges[0] * 1.4, "drawn coarsely it is another river");
        check(std::abs(wave[i] / wave[0] - 1) < .35, "a wave goes at another speed where the river is coarse");
    }

    // There and back, with nothing in between: hardly anything of it is lost.
    World r;
    if (!ready(r, 960, 600, middle(960, 600, 240), sunset()))
        return;
    run(r, 0, 6 + 1 / 30.); // just before a stirring, whose own change is seen by then
    const Picture before = picture(r, 960, 600);
    r.detail(half);
    r.detail({});
    const double off = apart(picture(r, 960, 600), before);
    run(r, 6, .2);
    const double goes = apart(picture(r, 960, 600), before); // what a fifth of a second changes
    check(off < .5 * goes, "a while of being drawn coarsely changes the river by " + std::to_string(off) + ", its way by " + std::to_string(goes));
    // A view that isn't the whole picture, and the framebuffer it was given.
    r.detail(half);
    const Picture p = picture(960, 600, [&] {
        glClearColor(1, 0, 0, 1);
        glClear(GL_COLOR_BUFFER_BIT);
        glViewport(0, 0, 480, 600);
        r.paint();
        GLint v[4];
        glGetIntegerv(GL_VIEWPORT, v);
        check(v[2] == 480 && v[3] == 600, "the view is another one after painting");
    });
    check(p.at(700, 300, 0) == 255 && p.at(700, 300, 1) == 0 && p.at(200, 300, 1) > 0, "it is painted outside of its view");
    r.resize(500, 400);
    check(picture(r, 500, 400).edges() > .1, "another size leaves nothing of a coarse river");
    r.close();
}

// The cover stands in the river: the water parts before it, runs faster past it, and is slack behind it. It goes its way:
// it doesn't roll up beside the cover, and hardly behind it.
void stands()
{
    const Box at{90, 120, 520, 520};
    const auto go = [](River &r, Pace &p, double seconds) {
        for (int k = 0; k < seconds * 20; ++k) {
            p.advance(.05, {}, true);
            r.advance(.05f, p);
        }
    };
    const auto mean = [](const River &r, const std::vector<float> &v, Box b) {
        double s = 0;
        int n = 0;
        for (int j = int(b.y / r.cell) + 1; j * r.cell < b.y + b.h; ++j)
            for (int i = int(b.x / r.cell) + 1; i * r.cell < b.x + b.w; ++i, ++n)
                s += v[size_t(j * r.columns + i)];
        return s / std::max(1, n);
    };
    Pace pace;
    River r;
    r.source(at);
    r.resize(1280, 760);
    double before = 0, up = 0, down = 0, past = 0, behind = 0, comes = 0;
    double back[3] = {}, all[3] = {}; // above it, below it, behind it: how much water runs back
    go(r, pace, 5);
    for (int k = 0; k < 60; ++k) {
        go(r, pace, 1);
        comes += r.comes() / 60;
        before += mean(r, r.vx, {at.x - 50, at.y + 100, 50, 320}) / 60;
        up += mean(r, r.vy, {at.x - 60, at.y, 60, 200}) / 60;
        down += mean(r, r.vy, {at.x - 60, at.y + 320, 60, 200}) / 60;
        double most = 0; // across all of the river, beside the cover's middle
        for (int j = 0; j < r.allRows; ++j)
            most = std::max(most, double(r.all[(size_t(j) * r.allColumns + size_t((at.x + 260 + 640) / r.cell)) * 4 + 2]));
        past += most / 60;
        behind += mean(r, r.vx, {at.x + 540, at.y + 60, 300, 400}) / 60;
        for (int j = 0; j < r.rows; ++j)
            for (int i = 0; i < r.columns; ++i) {
                const float x = float(i) * r.cell, y = float(j) * r.cell;
                const int where = x > at.x && x < at.x + at.w + 70 ? y < at.y ? 0 : y > at.y + at.h ? 1 : 3 : x > at.x + at.w ? 2 : 3;
                if (where < 3) {
                    ++all[where];
                    back[where] += r.vx[size_t(j * r.columns + i)] < 0;
                }
            }
    }
    std::printf("  the river comes at %.2f: before the cover %.2f, up %.2f and down %.2f, past it %.2f, behind it %.2f; back run %.1f %% above, %.1f %% below, %.1f %% behind\n", comes, before, -up, down, past, behind, 100 * back[0] / all[0], 100 * back[1] / all[1], 100 * back[2] / all[2]);
    check(before < .4 * comes, "it runs into the cover");
    check(-up > .1 * comes && down > .1 * comes, "it doesn't part before the cover");
    check(past > 1.4 * comes, "it isn't pressed past the cover");
    check(behind < .5 * comes, "behind the cover it isn't slack");
    check(behind > .05 * comes, "behind the cover it stands still, and what is there would stay");
    check(back[0] < .02 * all[0] && back[1] < .02 * all[1], "it rolls up beside the cover");
    check(back[2] < .15 * all[2], "it rolls up behind the cover");
    // It goes round all of the cover, its corners too: what crosses the drawn edges, by the speed of the river over one of them.
    double corners = 0, between = 0;
    for (int k = 0; k < 10; ++k) {
        go(r, pace, 1);
        const auto through = [&](const std::vector<float> &v, float x, float y) { return std::abs(v[size_t(std::lround(y / r.cell)) * size_t(r.columns) + size_t(std::lround(x / r.cell))]) / r.comes() / 1000; };
        for (int i = 0; i < 100; ++i) {
            const float a = (float(i) + .5f) / 100 * at.w;
            (i < 20 || i >= 80 ? corners : between) += through(r.vy, at.x + a, at.y) + through(r.vy, at.x + a, at.y + at.h) + through(r.vx, at.x, at.y + a) + through(r.vx, at.x + at.w, at.y + a);
        }
    }
    std::printf("  through the cover's edges goes %.2f at the corners, %.2f between\n", corners, between);
    check(corners < .4 && between < .15, "it runs through the cover");

    // Another song: it comes quicker for a moment, and then quietly. What slows there must not roll up behind the cover.
    const auto rolls = [&](float lively) {
        double most = 0;
        for (int k = 0; k < 160; ++k) {
            pace.advance(.05, {lively}, true);
            r.advance(.05f, pace);
            int turns = 0, places = 0;
            for (int y = 1; y < r.rows - 1; ++y)
                for (int x = int((at.x + at.w) / r.cell) + 2; x < r.columns - 1; ++x, ++places)
                    turns += r.vx[size_t(y * r.columns + x)] < -.01f;
            most = std::max(most, 100. * turns / places);
        }
        return most;
    };
    pace.pour();
    const double most = rolls(.05f);
    std::printf("  after another song has come up to %.1f %% of the water beside the cover runs back\n", most);
    check(most < 1, "the river rolls up behind the cover when a song has changed");
    r.source(at, false); // the first cover, or one that was hidden, comes up in a river without one
    go(r, pace, 10);
    r.source(at);
    const double comes_up = rolls(.45f);
    std::printf("  after a cover has come up, up to %.1f %%\n", comes_up);
    check(comes_up < .5, "the river rolls up behind a cover that comes up");

    go(r, pace, 20);
    // A small cover beside a list stands in the same river.
    const float speed = r.comes(), wide = r.cover();
    r.source({40, 670, 60, 60});
    go(r, pace, 25);
    check(r.cover() == wide && std::abs(r.comes() - speed) < .3 * speed, "a small cover makes another river");
    check(mean(r, r.vx, {700, 200, 400, 400}) > .6 * r.comes(), "the slack water stays where no cover is");
    double winds = 0;
    for (int k = 0; k < 20; ++k) {
        go(r, pace, 1);
        for (float v : r.vy)
            winds += std::abs(v) / r.comes() / double(r.vy.size()) / 20;
    }
    std::printf("  beside a list it winds by %.2f\n", winds);
    check(winds > .05, "where no big cover stirs the river it runs as if combed");
}

// Where title and buttons stand the water is calmer than around, and it stays so.
void shelters()
{
    World r;
    if (!ready(r, 1280, 760, {90, 120, 520, 520}, sunset()))
        return;
    const auto folds = [](const Picture &p, int x0, int y0, int x1, int y1) {
        double s = 0;
        for (int y = y0; y < y1; ++y)
            for (int x = x0; x < x1; ++x)
                s += std::abs(p.at(x, y, 1) - p.at(x - 1, y, 1)) + std::abs(p.at(x, y, 1) - p.at(x, y - 1, 1));
        return s / ((x1 - x0) * (y1 - y0));
    };
    double t = run(r, 0, 10), title[3] = {}, around[3] = {}, light[3] = {}, strip = 0;
    for (int part : {0, 1, 2}) {
        for (int k = 0; k < 8; ++k) {
            t = run(r, t, 2.3);
            const Picture p = picture(r, 1280, 760);
            title[part] += folds(p, 690, 200, 1080, 520) / 8;
            around[part] += (folds(p, 100, 5, 1275, 110) + folds(p, 100, 650, 1275, 755)) / 16;
            light[part] += p.light() / 8;
            strip += folds(p, 632, 140, 690, 620) / 8;
        }
        if (part < 2)
            t = run(r, t, 60);
    }
    std::printf("  folds at the title %.2f %.2f %.2f, around %.2f %.2f %.2f, light %.1f %.1f %.1f, right behind the cover %.2f\n", title[0], title[1], title[2], around[0], around[1], around[2], light[0], light[1], light[2], strip / 3);
    check(title[0] + title[1] + title[2] < .8 * (around[0] + around[1] + around[2]), "the water at the title is as restless as around it");
    check(strip < .7 * (around[0] + around[1] + around[2]), "right behind the cover it lies in ribs");
    check(light[2] > .75 * light[0] && light[2] < 1.33 * light[0], "it runs dry, or full");
    r.close();
}

// A stroke of the music plucks a strand of the river: that is seen at once, and after a while nothing is left of it. The
// river itself runs on as if nothing had been.
void plucks()
{
    World a, b;
    for (World *r : {&a, &b}) {
        if (!ready(*r, 1280, 760, {90, 120, 520, 520}, sunset()))
            return;
        run(*r, 0, 6);
    }
    const auto differs = [&] { return apart(picture(a, 1280, 760), picture(b, 1280, 760)); };
    check(differs() == 0, "the same river twice is another one");
    double seen[3] = {};
    for (int k = 0; k < 3; ++k) { // the bass, what lies above it, and a beat that comes back
        Music m;
        if (k < 2)
            a.strike(0, k ? -.8f : .8f);
        m.drop = k == 2;
        a.hear(m);
        b.hear({});
        for (int i = 0; i < 60 * 5; ++i) {
            a.advance(1 / 60., true);
            b.advance(1 / 60., true);
            if (i == 5)
                seen[k] = differs();
        }
        check(differs() == 0, "something of a stroke stays");
    }
    std::printf("  a tenth of a second after a stroke of the bass the picture is another by %.3f, a fine one %.3f, several %.3f\n", seen[0], seen[1], seen[2]);
    check(seen[0] > .05 && seen[1] > .01 && seen[2] > seen[1], "nothing is seen of a stroke");
    check(a.river().vx == b.river().vx && a.river().vy == b.river().vy, "a stroke pushes the river");

    // It is told ahead, shows when it is heard and not before, and is brightest at once: a stroke, not a swelling.
    a.strike(.1, 1);
    double lit[40] = {};
    for (double &l : lit) {
        for (World *r : {&a, &b})
            r->advance(1 / 60., true);
        l = differs();
    }
    const auto most = std::max_element(std::begin(lit), std::end(lit));
    std::printf("  told .1 s ahead it is brightest at %.0f ms, %.0f %% of that a quarter of a second later\n", 1000 * double(most - lit + 1) / 60, 100 * most[15] / *most);
    check(lit[5] == 0 && most - lit >= 6 && most - lit <= 8 && most[15] < .65 * *most, "a string doesn't sound with its stroke");
    a.close();
    b.close();

    // Where the folds run across a string it doesn't lie over them as a stroke of its own: they catch its light. And each
    // kind of stroke goes now above the cover, now below it, also where they take turns.
    const int w = 1902, h = 500;
    for (World *r : {&a, &b}) {
        if (!ready(*r, w, h, {320, 78, 345, 345}, sunset()))
            return;
        run(*r, 0, 25);
        r->hear({.45f});
    }
    double on[2] = {}, sides[2][2] = {}; // on the darker and the lighter half of the water; of each kind above and below
    for (int k = 0; k < 8; ++k) {
        a.strike(0, k & 1 ? -1 : 1);
        for (int i = 0; i < 60 * 4; ++i) {
            for (World *r : {&a, &b})
                r->advance(1 / 60., true);
            if (i != 6)
                continue;
            const Picture lit = picture(a, w, h), dark = picture(b, w, h);
            const auto light = [&](const Picture &p, int x, int y) { return p.at(x, y, 0) + p.at(x, y, 1) + p.at(x, y, 2); };
            std::vector<int> all;
            for (int y = 0; y < h; y += 3)
                for (int x = 0; x < 300; x += 3)
                    all.push_back(light(dark, x, y));
            std::nth_element(all.begin(), all.begin() + long(all.size() / 2), all.end());
            const int middle = all[all.size() / 2];
            for (int y = 0; y < h; ++y)
                for (int x = 0; x < w; ++x) {
                    const double more = std::max(0, light(lit, x, y) - light(dark, x, y));
                    if (x < 300)
                        on[light(dark, x, y) > middle] += more;
                    sides[k & 1][y > h / 2] += more;
                }
        }
    }
    std::printf("  a string's light on the folds is %.1f times that between them; the bass above and below %.0f to %.0f, the others %.0f to %.0f\n", on[1] / on[0], sides[0][0] / 1e4, sides[0][1] / 1e4, sides[1][0] / 1e4, sides[1][1] / 1e4);
    check(on[1] > 1.6 * on[0], "a string lies over the folds");
    for (const auto &s : sides)
        check(std::min(s[0], s[1]) > .3 * std::max(s[0], s[1]), "one kind of stroke stays on one side of the cover");

    // On a quick screen it glides along with the folds and doesn't move once a stirring.
    std::vector<double> steps;
    for (int k = 0; k < 4; ++k) {
        a.strike(0, k & 1 ? -1 : 1);
        Picture was;
        for (int i = 0; i < 144 * 3; ++i) {
            for (World *r : {&a, &b})
                r->advance(1 / 144., true);
            if (i < 20 || i > 50)
                continue;
            const Picture is = picture(a, w, h), dark = picture(b, w, h);
            double sum = 0, places = 0;
            for (int y = 0; i > 20 && y < h; ++y)
                for (int x = 0; x < w; ++x)
                    if (is.at(x, y, 1) - dark.at(x, y, 1) > 20) {
                        sum += std::abs(is.at(x, y, 1) - was.at(x, y, 1));
                        ++places;
                    }
            if (i > 20)
                steps.push_back(sum / std::max(places, 1.));
            was = is;
        }
    }
    std::sort(steps.begin(), steps.end());
    const double usual = steps[steps.size() / 2], quick = steps[steps.size() * 19 / 20];
    std::printf("  where a string shines a picture changes by %.1f, by %.1f with a stirring\n", usual, quick);
    check(quick < 1.9 * usual, "a string jumps at every stirring");
    a.close();
    b.close();
}

// On a quick screen there are several pictures to a stirring. They follow each other evenly.
void glides()
{
    for (const float sheets : {1.f, .5f}) {
        World r;
        World::Detail d;
        d.sheets = sheets;
        r.detail(d);
        if (!ready(r, 1280, 760, {90, 120, 520, 520}, sunset()))
            return;
        r.hear({.8f});
        for (int k = 0; k < 240; ++k)
            r.advance(1 / 30., true);
        double most = 0, sum = 0;
        Picture was = picture(r, 1280, 760);
        for (int k = 0; k < 36; ++k) {
            r.advance(1 / 120., true);
            const Picture is = picture(r, 1280, 760);
            const double a = apart(was, is);
            most = std::max(most, a);
            sum += a / 36;
            was = is;
        }
        std::printf("  from picture to picture %.2f, at most %.2f\n", sum, most);
        check(most < 1.35 * sum, "it jumps at every stirring");
        r.close();
    }
}

// A cover that swims away takes the water along, and its side doesn't stay behind as an upright line.
void leaves()
{
    const Box from{90, 152, 456, 456}, to{30, 660, 70, 70};
    double lines = 0, taken = 0, back = 0;
    for (const double age : {0., 40., 95.}) {
        World r(age);
        if (!ready(r, 1280, 760, from, sunset()))
            return;
        r.hear({.6f}); // nothing strikes: a string is a line, too
        const auto down = [&] { // how fast the water goes down where the cover's lower part was
            const River &w = r.river();
            return double(w.vy[size_t(int(560 / w.cell) * w.columns + int(260 / w.cell))]);
        };
        for (int k = 0; k < 360; ++k)
            r.advance(1 / 30., true);
        const double before = down();
        for (int k = 1; k <= 144 * 6; ++k) {
            const float f = ramp(0, 72, float(k));
            r.place({std::lerp(from.x, to.x, f), std::lerp(from.y, to.y, f), std::lerp(from.w, to.w, f), std::lerp(from.h, to.h, f)});
            r.advance(1 / 144., true);
            if (k == 60)
                taken += (down() - before) / 3;
        }
        const River &w = r.river(); // what it stirred doesn't go on turning
        for (const float a : w.vx)
            back += (a < 0 ? 1. : 0.) / 3 / double(w.vx.size());
        // How much lighter or darker it gets within four pixels, over all of the height the cover had.
        const Picture p = picture(r, 1280, 760);
        double most = 0;
        for (int x = 340; x < 900; ++x) {
            double step = 0;
            for (int y = int(from.y); y < from.y + from.h; ++y)
                step += p.at(x + 2, y, 1) - p.at(x - 2, y, 1);
            most = std::max(most, std::abs(step) / from.h);
        }
        lines += most / 3;
        r.close();
    }
    std::printf("  an upright line of %.1f, the water goes along at %.2f, %.0f %% of it runs back after\n", lines, taken, back * 100);
    check(lines < 4.6, "the side of a cover that left stays as a line");
    check(back < .02, "a cover that left leaves the river turning");
    check(taken > .08, "a cover that leaves doesn't take the water along");
}

// Before a drop that is known of the river is held back, with it a wave comes, and then it runs as ever.
void holds()
{
    // The same song each time, 20 seconds of it, with its drop at 10. where: what the listener does with it.
    struct Seen { double held = 0, back = 0, first = 99, last = 0, surge = 0, fast = 0, usual = 0, jump = 0, late = 0; };
    const auto hears = [](auto &&where, double each = 1 / 60.) {
        Pace p;
        Seen s;
        double was = 0, told = -1, to = 0;
        float hard = 0;
        for (double t = 0; t < 20; t += each) {
            const auto [at, playing] = where(t);
            if (playing && at >= 0 && t - told > 1 / 30.) { // thirty times a second, and never quite evenly
                told = t;
                to = 10 - at + .02 * std::sin(t * 77);
                hard = to < 8 && to > -4 ? .9f : 0;
                p.nears(hard > 0 ? to : 0, hard);
            }
            p.advance(each, {.6f}, playing);
            p.hold(each, playing);
            s.jump = std::max(s.jump, double(p.held()) - was);
            was = p.held();
            s.held = std::max<double>(s.held, p.held());
            s.back = std::max<double>(s.back, p.back());
            s.surge = std::max<double>(s.surge, p.surge());
            s.fast = std::max(s.fast, p.run());
            if (p.waves()) {
                s.first = std::min(s.first, t);
                s.last = t;
            }
            if (t < 2)
                s.usual = std::max(s.usual, p.run());
            if (t > 19)
                s.late = std::max<double>(s.late, p.held());
        }
        return s;
    };
    struct Heard { double at; bool playing; }; // at less than 0: nothing is heard
    for (const double each : {1 / 20., 1 / 60., 1 / 144.}) {
        const Seen s = hears([](double t) { return Heard{t, true}; }, each);
        check(s.held > .85 && s.held <= .901 && s.back > .85, "it is held back by " + std::to_string(s.held));
        check(s.first > 9 && s.first < 9.5 && s.last > 11.9 && s.last < 12.2, "the wave comes from " + std::to_string(s.first) + " to " + std::to_string(s.last));
        check(s.surge > .8 && s.fast > 3 * s.usual, "the river doesn't surge");
        check(s.jump < 1.2 * each, "it is held back in jumps of " + std::to_string(s.jump));
        check(s.late == 0, "it stays held back");
    }
    Seen s = hears([](double t) { return Heard{t < 8.5 ? t : t + 60, true}; });
    check(s.held > .5 && s.first == 99 && s.surge == 0 && s.late == 0, "gone on in the song: the wave comes all the same");
    s = hears([](double t) { return Heard{t < 8.5 ? t : 8.5, t < 8.5}; });
    check(s.first == 99 && s.surge == 0 && s.late == 0, "paused before the drop: the wave comes, or it stays held back");
    s = hears([](double t) { return Heard{t < 9 ? t : t < 12 ? -1 : t + 60, true}; });
    check(s.first == 99 && s.surge == 0 && s.late == 0, "the next song is loading: the wave of the one before comes");
    s = hears([](double t) { return Heard{t < 9 ? t : t < 12 ? -1 : t - 3, true}; });
    check(s.first > 12 && s.first < 12.6 && s.surge > .15 && s.late == 0, "the sound stopped for a while before the drop: the wave comes at " + std::to_string(s.first));
    s = hears([](double t) { return Heard{t < 11 ? t : 11, t < 11}; });
    check(s.first < 9.5 && s.last > 11.9 && s.late == 0, "paused under the wave: it doesn't run out");
    s = hears([](double t) { return Heard{t + 10.5, true}; });
    check(s.held < .01 && s.first == 99, "come in just after the drop: a wave comes");
    s = hears([](double t) { return Heard{t + 8, true}; });
    check(s.first > 1 && s.first < 1.6 && s.surge > .5 && s.jump < .02, "come in just before the drop: no wave, or it jumps");

    // Seen: darker before it, the wave behind which it is light, and as ever a while after.
    World r;
    if (!ready(r, 1280, 760, {440, 120, 400, 400}, sunset()))
        return;
    double usual = 0, before = 0, left = 0, right = 0, after = 0;
    for (int k = 0; k < 30 * 34; ++k) {
        const double t = k / 30., to = 12 - t;
        if (k % 15 == 0)
            r.strike(0, .8f);
        Music m{.6f};
        if (to < 8 && to > -4)
            m.to = to, m.hard = 1;
        r.hear(m);
        r.tide(nullptr);
        r.advance(1 / 30., true);
        const auto light = [&](int from, int upto) {
            const Picture p = picture(r, 1280, 760);
            double sum = 0;
            int n = 0;
            for (int y = 20; y < 740; y += 6)
                for (int x = from; x < upto; x += 6, ++n)
                    sum += p.at(x, y, 1);
            return sum / n;
        };
        if (t > 4 && t < 6.5 && k % 15 == 0)
            usual += light(0, 1280) / 5;
        if (k == 30 * 11)
            before = light(0, 1280);
        if (k == 30 * 12 + 8)
            left = light(0, 420), right = light(900, 1280);
        if (t > 30 && k % 24 == 0)
            after += light(0, 1280) / 5;
    }
    std::printf("  light %.1f, held back %.1f, under the wave %.1f and before it %.1f, long after %.1f\n", usual, before, left, right, after);
    check(before < .75 * usual, "the river doesn't darken before a drop");
    check(left > 1.8 * right, "no wave comes from the left");
    check(after > .7 * usual && after < 1.5 * usual, "it doesn't become what it was");
    r.close();
}

// A wave pulled through it carries the water, far less of it further off, and is gone when it is over.
void sweeps()
{
    const auto prow = [](bool lies, float at, float speed) {
        Prow p;
        p.lies = lies;
        p.at = at;
        p.hand = 480;
        for (int i = 0; i < Prow::cells; ++i) {
            const float d = (float(i) / (Prow::cells - 1) - .8f) * 2.5f;
            const std::array<float, 8> v{at, std::exp(-d * d / .6f), speed, .9f, 0, .5f, 0, 0};
            for (size_t k = 0; k < 8; ++k)
                p.v[size_t(i) * 4 + k % 4 + (k / 4) * Prow::cells * 4] = v[k];
        }
        return p;
    };
    float with[2], off[2];
    for (int k : {0, 1}) {
        Pace pace;
        River r;
        r.resize(960, 600);
        r.source({40, 180, 240, 240});
        const Prow p = prow(false, 700, 1);
        r.sweep(k ? &p : nullptr);
        for (int i = 0; i < 12; ++i) {
            pace.advance(.05, {}, true);
            r.advance(.05f, pace);
        }
        const auto at = [&](float x, float y) { // a little round there
            float all = 0;
            for (int j = -2; j <= 2; ++j)
                all += r.vx[size_t((std::lround(y / r.cell) + j) * r.columns + std::lround(x / r.cell))] / 5;
            return all;
        };
        with[k] = at(700, 480);
        off[k] = at(700, 40);
        double most = 0;
        for (float v : r.vx)
            most = std::max(most, double(std::abs(v)));
        check(most < 3, "it tears the water along at " + std::to_string(most));
    }
    // Not all of what the hand pulls: the rest of the river weighs, too, and gives way.
    check(with[1] - with[0] > .2f, "it carries nothing: " + std::to_string(with[0]) + " " + std::to_string(with[1]));
    check(off[1] - off[0] < .2f * (with[1] - with[0]), "far from the hand it carries as much: " + std::to_string(off[0]) + " " + std::to_string(off[1]));

    World r, same; // both live the same, but through one a wave goes
    for (World *w : {&r, &same}) {
        if (!ready(*w, 960, 600, {40, 180, 240, 240}, sunset()))
            return;
        run(*w, 0, 4);
    }
    check(apart(picture(r, 960, 600), picture(same, 960, 600)) == 0, "two of them aren't alike");
    for (int i = 0; i < 40; ++i) {
        const Prow p = prow(false, 400 + 10.f * float(i), 1);
        r.tide(&p);
        run(r, 4 + i / 30., 1 / 30.);
        run(same, 4 + i / 30., 1 / 30.);
    }
    check(apart(picture(r, 960, 600), picture(same, 960, 600)) > 1, "one sees nothing of it");
    { // the water heaps up before it: the same current with a lower one and a higher
        World low, high;
        for (World *w : {&low, &high}) {
            if (!ready(*w, 960, 600, {40, 180, 240, 240}, sunset()))
                return;
            run(*w, 0, 2);
            for (int i = 0; i < 24; ++i) {
                Prow p = prow(false, 400 + 10.f * float(i), 1);
                for (int k = 0; k < Prow::cells; ++k)
                    p.v[size_t(k) * 4 + 3] = w == &low ? .7f : 1.6f;
                w->tide(&p);
                run(*w, 2 + i / 30., 1 / 30.);
            }
        }
        const double more = apart(picture(low, 960, 600), picture(high, 960, 600));
        check(more > .4, "a high wave looks like a low one: " + std::to_string(more));
        low.close();
        high.close();
    }
    r.tide(nullptr);
    run(r, 6, 12);
    const Picture p = picture(r, 960, 600);
    check(p.edges() > .1 && p.light() < 150, "it leaves the river in ruins");
    r.close();
    same.close();
}

} // namespace

// What the card made of a drawing is kept between two starts; one that is damaged, or gone, is made anew.
void kept()
{
    const auto folder = std::filesystem::temp_directory_path() / ("afloat-drawings-" + std::to_string(std::random_device{}()));
    const auto file = [&] { std::error_code no; for (const auto &e : std::filesystem::directory_iterator(folder, no)) return e.path(); return std::filesystem::path(); };
    const char *vertex = World::vertex;
    const std::string text = World::fragment("in vec2 uv;\nout vec4 is;\nvoid main() { is = vec4(1, .5, 0, 1); }\n");
    const auto draws = [&](Program &p, const char *when) {
        const std::string wrong = p.make(vertex, text);
        check(wrong.empty(), std::string("a drawing isn't made ") + when + ": " + wrong);
        GLuint points = 0;
        glGenVertexArrays(1, &points);
        glBindVertexArray(points);
        Sheet s;
        s.make({GL_RGBA8, GL_RGBA, GL_UNSIGNED_BYTE}, 8, 8, {});
        s.aim();
        glUseProgram(p.id());
        glDrawArrays(GL_TRIANGLES, 0, 3);
        uint8_t is[4] = {};
        glReadPixels(4, 4, 1, 1, GL_RGBA, GL_UNSIGNED_BYTE, is);
        check(is[0] > 250 && is[1] > 120 && is[1] < 135 && is[2] < 5, std::string("another picture ") + when);
        glUseProgram(0);
        glBindVertexArray(0);
        glDeleteVertexArrays(1, &points);
        s.drop();
    };
    Program::keepIn(folder);
    {
        Program p;
        draws(p, "the first time");
        std::filesystem::create_directories(folder);
        std::ofstream(folder / "drawing-of-another") << "x";
        Program::keep();
        p.drop();
    }
    const auto it = file();
    std::error_code no;
    const auto size = std::filesystem::file_size(it, no);
    check(!no && size > 16, "nothing is kept");
    check(std::distance(std::filesystem::directory_iterator(folder, no), {}) == 1, "what no drawing uses stays");
    const auto written = std::filesystem::last_write_time(it, no);
    {
        Program p;
        draws(p, "out of the folder");
        Program::keep();
        check(std::filesystem::last_write_time(it, no) == written, "it is made again though it is there");
        p.drop();
    }
    std::filesystem::resize_file(it, size / 2, no);
    {
        Program p;
        draws(p, "from half of it");
        Program::keep();
        p.drop();
    }
    check(std::filesystem::file_size(it, no) == size, "a damaged one stays");
    {
        std::fstream f(it, std::ios::in | std::ios::out | std::ios::binary);
        f.seekp(long(size / 2));
        f.put('~').put('~');
    }
    {
        Program p;
        draws(p, "from a damaged one");
        p.drop();
        Program::keep(); // of one that is gone
    }
    Program::keepIn({});
    std::filesystem::remove_all(folder, no);
}

int main()
{
    if (!card()) {
        std::puts("no graphics card with OpenGL ES 3 here");
        return 1;
    }
    std::printf("on %s\n", reinterpret_cast<const char *>(glGetString(GL_RENDERER)));
    for (const auto &[name, test] : {std::pair{"sizes", sizes}, {"covers", covers}, {"lights", lights}, {"leaks", leaks}, {"rims", rims}, {"grows", grows}, {"turns", turns}, {"rests", rests}, {"weeks", weeks}, {"coarse", coarse}, {"stands", stands}, {"shelters", shelters}, {"plucks", plucks}, {"glides", glides}, {"leaves", leaves}, {"sweeps", sweeps}, {"kept", kept}, {"holds", holds}}) {
        std::printf("%s\n", name);
        const int before = things();
        test();
        check(things() == before, std::to_string(things() - before) + " things are left on the card");
        for (GLenum e = glGetError(); e; e = glGetError()) {
            char s[40];
            std::snprintf(s, sizeof s, "the card says 0x%x", e);
            check(false, s);
        }
    }
    std::puts(failed ? "failed" : "passed");
    return failed ? 1 : 0;
}
