#pragma once
#include <array>
#include <string>
#include <vector>

// How loud a song really was where it was heard, so that its line is truer the next time. A small file for each song, whose
// name says nothing of the song; of so many songs that it stays a few megabytes. Without a folder it forgets.
class Heard {
public:
    static constexpr int moments = 1024;
    static constexpr size_t most = 1000; // songs

    void keep(const std::string &folder) { folder_ = folder; }
    void turn(const std::string &song); // to this one; what the last one gave is kept
    void hear(const std::string &song, double at, float low, float middle, float high); // at: 0 to 1; of another song it wants nothing
    void save();

    // For the card, by moment: how loud (1: its loudest), nothing, how loud it is round there, how sure that is.
    std::vector<float> told() const;
    bool fresh = true; // another one since this was last taken away

private:
    struct Moment { float loud = 0, high = 0, times = 0; };
    std::array<Moment, moments> all_{};
    std::string folder_, song_;
    bool new_ = false; // something isn't kept yet
    int last_ = -9;

    void load();
    void forget();
};
