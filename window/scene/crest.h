#pragma once
#include "print.h"
#include <QPointF>
#include <QRectF>
#include <memory>
#include <vector>

// The song's own line without its looks (see Strand): how its cover folds it, where the song is loud, and the hand on it.
class Crest {
public:
    // Another song: its cover's print and, once it is known, how loud it is along the way (0 to 1). What lies there goes
    // down first; the sound swells into the print that is there.
    void take(const Print &);
    void hear(std::vector<float> levels); // none: only the print

    // The hand: where on the line it is, 0 to 1.
    void point(bool over, double fraction = 0);
    // It holds the line: lifting it makes its way finer. Says where in the song it is. The line may move and grow meanwhile.
    double drag(QPointF at, QRectF line, double length, double scale = 1);
    void let(bool lands);
    bool held() const { return scrub_.held; }
    double hand() const { return hand_; } // 0 to 1: how much it is there
    double spot() const { return spot_; } // where it is, or was
    double finer() const { return 1 + (1 / scrub_.gear - 1) * scrub_.depth * (scrub_.held ? 1 : fall_); } // than usual: 1 to nearly 0

    void advance(double dt);
    bool moves() const { return moving_ || shown_ < 1 || next_ || (!signal_.empty() && grown_ < 1); }
    const Print &print() const { return print_; }

    static constexpr int across = 793;
    struct Shape {
        int number = 0;           // another one: another shape
        int layers = 0;
        std::vector<float> folds; // layer after layer from the top, how high each runs
        bool sounds = false;      // whether it is known how loud the song is, and how loud
        std::vector<float> loud;
    };
    const Shape &shape();
    double grown() const { return grown_; } // how much of the sound has come
    int songs() const { return songs_; }    // how many lay here

private:
    void lay();
    bool engaged() const { return over_ || scrub_.held; }

    Print print_;
    std::vector<float> signal_;
    struct Next { Print of; std::vector<float> signal; };
    std::unique_ptr<Next> next_;
    double shown_ = 0, grown_ = 0;
    int songs_ = 0;
    Shape shape_;
    bool laid_ = false;

    struct Scrub { double value = 0, depth = 0, gear = 1, fromY = 0, lastX = 0; bool fine = false, held = false; } scrub_;
    bool over_ = false, moving_ = false;
    double hand_ = 0, spot_ = 0, fall_ = 0;
};
