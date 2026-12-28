#pragma once
#include "shared.h"

// A timestamp can hold several voices. They travel together, on one spine.
class Drift {
public:
    explicit Drift(Shared &on) : on_(on) {}
    struct Visible { int index; world::Box box; QString text; float strength; int rows; };
    std::string open();
    void close();
    void reset() { fresh_ = true; }
    bool prepare(float scale, double dt);
    bool advance(bool requested, float scale, double dt);
    float opacity() const { return world::ease(entrance_); }
    int index() const { return index_; }
    const std::vector<Visible> &visible() const { return visible_; }
    float growth(int index) const // for tests
    {
        for (const Line &l : lines_)
            if (cues_[size_t(l.cue)].index == index)
                return l.growth;
        return 0;
    }
    void paint();

private:
    struct Cue { int index; double at, until; QString text; };
    struct Point { float x, y; };
    struct Part { float left, right, top, bottom, when; };
    struct Line {
        int cue;
        std::array<Point, 15> points{};
        std::vector<Part> parts{};
        GLuint texture = 0;
        int rows = 0, pixels = 0;
        bool coloured = false, crossing = false;
        float surface = 1;
        QImage mask{};
        float width = 0, height = 0, size = 0, shown = 0, growth = 1, bend = 1;
        world::Box box{0, 0, 0, 0};
        bool shape(const QString &, float width, float height, float band, float unit, float scale);
    };
    Shared &on_;
    std::vector<Cue> cues_;
    std::vector<Line> lines_;
    std::vector<Visible> visible_;
    world::Program letters_, told_; // the second for coarse water, made when it is first needed
    bool toldFails_ = false;
    GLuint vao_ = 0, buffer_ = 0;
    int index_ = 0;
    bool fresh_ = true, riding_ = false;
    double position_ = -1;
    float unit_ = 1, entrance_ = 0;
    float width_ = 0, top_ = 0, room_ = 0;
    struct Unfit {
        int cue = -1;
        float w = 0, room = 0, scale = 0;
        bool operator==(const Unfit &) const = default;
    } unfit_;
    float shapedW_ = 0, shapedRoom_ = 0, shapedScale_ = 0;
    void clear();
};
