#pragma once
#include "../world/cover.h"
#include <GLES3/gl3.h>
#include <QHash>
#include <QString>
#include <array>
#include <condition_variable>
#include <deque>
#include <memory>
#include <mutex>
#include <thread>
#include <vector>

// Songs' pictures, read beside the drawing: small ones for lists, large ones for the song that plays. They go by their
// file. What isn't seen any more makes room.
class Pictures {
public:
    static constexpr int small = 192, large = 732;

    Pictures();
    ~Pictures();
    void open();
    void close();

    struct Lies {
        int layer = -1; // -1: not there yet, or never
        long since = 0; // drawn pictures ago
    };
    Lies find(const QString &path, bool large);
    bool failed(const QString &path) const;
    // Of a large one that is there: what the river is made of, and a colour of it that can be read on it.
    std::shared_ptr<const world::Cover> cover(const QString &path) const;
    std::array<float, 3> colour(const QString &path) const;

    void take(); // once for every picture: brings what was read to the card
    bool busy() const;
    GLuint texture(bool large) const { return shelves_[large].texture; }

private:
    struct Shelf {
        GLuint texture = 0;
        std::vector<QString> held; // by layer
    };
    struct Kept {
        int layer[2] = {-1, -1};
        long since[2] = {0, 0}, used = 0;
        bool asked[2] = {};
        long retry[2] = {}; // after a miss, wait a while before reading that size again
        std::shared_ptr<const world::Cover> cover;
        std::array<float, 3> colour{.86f, .89f, .95f};
    };
    struct Read {
        QString path;
        bool large = false;
        std::vector<std::vector<uint32_t>> levels; // none: it can't be read
        std::shared_ptr<const world::Cover> cover;
        std::array<float, 3> colour{};
    };
    struct Job { QString path; bool large = false; };

    long now_ = 1;
    QHash<QString, Kept> all_;
    Shelf shelves_[2];

    mutable std::mutex shared_;
    std::condition_variable more_;
    std::deque<Job> todo_;
    std::deque<Read> done_;
    int reading_ = 0;
    bool over_ = false;
    std::vector<std::thread> readers_;

    void work();
    static Read read(const Job &);
};
