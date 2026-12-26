#pragma once
#include <QString>

// What the window remembers till it is opened again. A file that can't be read counts as none.
struct Kept {
    int w = 1280, h = 760;
    bool bends = false;
    float calm = .5f;
    int hand = 2;
    bool still = false, light = false;
    bool operator==(const Kept &) const = default;

    static Kept read(const QString &path);
    bool write(const QString &path) const; // whole or not at all
};
