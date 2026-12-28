#pragma once
#include "shared.h"

// When the words of a song come up, and when they go. Lyrics only say when a line begins: its words follow one another over
// the line, each by its length. A line is let go early enough that little of it is left when the next one begins. In seconds.
struct Sentence {
    struct Word { QString text; double at = 0; };
    double from = 0, letGo = 0;
    std::vector<Word> words;
};
std::vector<Sentence> sentences(const std::vector<Player::Line> &, double length);
int sungAt(const std::vector<Sentence> &, double now); // the one that stands, -1 between two of them

// The line that is sung, under the signs of the song that plays and where there is room: each word comes up when it is sung,
// and what is done sinks and goes with the current.
class Sung {
public:
    explicit Sung(Shared &on) : on_(on) {}
    void changed() { key_.clear(); }
    void arrange();

private:
    struct Word { QString text; float x = 0; int row = 0; double due = 0; bool up = false; };

    Shared &on_;
    QString key_; // of the song that all_ is of
    double length_ = -1;
    std::vector<Sentence> all_;
    int now_ = -1, times_ = 0, rows_ = 1; // which one, how many there were, and on how many rows it stands
    float w_ = 0, h_ = 0, size_ = 0;
    std::vector<Word> words_;
};
