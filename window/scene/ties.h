#pragma once
#include "shared.h"
#include "threads.h"
#include <map>

// What hangs on a thread: a setting on the thing it changes, a source on where its music goes. Whoever draws one says in each
// picture from where to where; both ends swim there. One that nobody asks for any more goes back into what it came from.
class Ties {
public:
    struct Hold { float x = 0, y = 0, dx = 0, dy = 0, far = 0; }; // where a thread is held, which way it leaves there, and for how far (0: as fits)

    explicit Ties(Shared &on) : on_(on) {}

    std::string open() { return threads_.open(); } // what is wrong, or nothing
    void close() { threads_.close(); }
    void tie(int key, const Hold &from, const Hold &to, float lit, bool loose = false, float show = 1);
    void changed(int key) { changed_[key] = on_.time_; } // what hangs there: a light runs along the thread
    void advance(float dt, const std::array<float, 3> &lit, const std::array<float, 3> &other); // in these colours
    void paint() { threads_.paint(on_.world_); }

    int count() const { return int(tied_.size()); }
    int loose() const;

private:
    struct Tied {
        std::array<float, 10> aims{}, at{}, v{};
        float lit = 0, loose = 0, show = 0, pulse = -9; // where a light is that runs along it
        struct { float lit = 0, show = 0; bool loose = false; } to{};
        double since = -1, told = -99;
        bool used = false;
    };

    Shared &on_;
    Threads threads_;
    std::map<int, Tied> tied_;
    std::map<int, double> changed_; // when

    void swim(Tied &, double changed, float dt);
};
