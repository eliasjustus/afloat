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
        w.hear({float(std::exp(-beat / .19)), .6f, std::abs(t - 5) < 1 / 60.});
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
        Pace pace(age);
        River r(age);
        r.resize(960, 600, 1);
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
        edges = p.edges();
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
    run(r, 0, 6);
    r.detail(half);
    r.detail({});
    check(apart(picture(r, 960, 600), fine) < 3, "a while of being drawn coarsely changes the river");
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
        r.resize(960, 600, 1);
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
    check(with[1] - with[0] > .25f, "it carries nothing: " + std::to_string(with[0]) + " " + std::to_string(with[1]));
    check(off[1] - off[0] < .2f * (with[1] - with[0]), "far from the hand it carries as much: " + std::to_string(off[0]) + " " + std::to_string(off[1]));

    World r, same; // both live the same, but through one a wave goes
    for (World *w : {&r, &same}) {
        if (!ready(*w, 960, 600, {40, 180, 240, 240}, sunset()))
            return;
        run(*w, 0, 4);
    }
    check(apart(picture(r, 960, 600), picture(same, 960, 600)) == 0, "two of them aren't alike");
    for (int i = 0; i < 40; ++i) {
        const Prow p = prow(i % 80 > 60, 400 + 10.f * float(i), 1);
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
    for (const auto &[name, test] : {std::pair{"sizes", sizes}, {"covers", covers}, {"lights", lights}, {"leaks", leaks}, {"rims", rims}, {"grows", grows}, {"turns", turns}, {"rests", rests}, {"weeks", weeks}, {"coarse", coarse}, {"sweeps", sweeps}, {"kept", kept}}) {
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
