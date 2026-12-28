#pragma once
#include "../world/world.h"
#include "crest.h"
#include "heard.h"
#include <array>
#include <string>
#include <vector>

// The song's line as one length of folded cloth, lit as far as the song was heard. Nothing of it leaves its box, and it
// doesn't answer the music: that belongs to the river. The card draws it, in the river's light.
class Strand {
public:
    std::string open(); // what is wrong, or nothing
    void close();

    Heard heard; // how loud the song really was

    struct State {
        world::Box box;            // in the view's pixels
        float scale = 1;           // of which so many make one of the line's
        double at = 0;             // where the song is, 0 to 1
        std::string song;
        bool still = false;        // nothing moves but the time
        float deep = 0;            // 0 on top, 1 gone down
        float day = 0;             // on light water it is printed, in this ink on this paper
        world::Colour ink{}, paper{};
    };
    void advance(double dt, Crest &, const State &);
    void paint(world::World &);
    float loudAt(double) const; // 0 to 1
    const std::array<float, 3> &lit() const { return heardInk_; } // its cloth's colours
    const std::array<float, 3> &other() const { return otherInk_; }
    bool moves() const { return sinks_ || std::abs(at_ - s_.at) > 1e-3 || (born_ < 1 && !s_.song.empty()); }

private:
    static constexpr int threads = 20;
    world::Program program_, column_;
    world::Sheet runs_; // where the threads run, for each column of pixels from left_ on
    float left_ = 0;
    GLuint points_ = 0, columns_ = 0, threads_ = 0, memory_ = 0;
    State s_;
    std::vector<float> loud_;
    int laid_ = -1, songs_ = -1;
    bool sinks_ = false;
    double born_ = 0, at_ = 0;
    float hand_ = 0, spot_ = 0, zoom_ = 0, sound_ = 0; // a hand is there, where, how far it spreads the moments round it; how much of the sound has come
    float phase_ = 0;                                  // the cover's own bend
    std::array<float, 3> heardInk_{}, otherInk_{}, waitInk_{};

    bool shows() const { return s_.deep <= .99f && columns_ && threads_ && memory_; }
    void tell(world::Program &);
    void run();
    void lay(Crest &);
    void remember();
};
