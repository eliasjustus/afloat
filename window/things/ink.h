#pragma once
#include <GLES3/gl3.h>
#include <QHash>
#include <QImage>
#include <QString>
#include <functional>

class QPainter;

// Words and signs as they lie in the water: each drawn once, large and white on nothing, in a layer of one picture on the
// card. The one unused for longest makes room.
class Inks {
public:
    static constexpr int width = 1024, height = 112, most = 240;
    struct Ink {
        int layer = -1;
        float w = 0; // of the width above
        float top = 0, foot = 1; // between these, of the height above, is all its ink
    };

    void open();
    void close();
    // draw paints at up to width by height and says how wide it came out. It is called when key isn't there.
    Ink get(const QString &key, const std::function<qreal(QPainter &)> &draw);
    void hold(int layer); // it is still seen, though nobody asks for it any more
    void picture() { ++now_; } // a new one begins: what was used before it may go
    GLuint texture() const { return texture_; }

private:
    struct Kept { Ink ink; long used = 0; };
    GLuint texture_ = 0;
    QImage sheet_;
    long now_ = 1;
    QHash<QString, Kept> all_;
    QString keys_[most]; // by layer
};

struct Face {
    enum Kind { Serif, Sans, Mono, Small } kind = Serif;
    qreal size = 32; // pixels
    int weight = 400;
    bool italic = false;
    qreal spread = 0; // between letters, in sizes
};

QString clockTime(double seconds); // 3:07, 1:02:45

// Where a line of text has to stand to lie about a height as a whole: so much below it.
qreal lower(const Face &);
// How wide a line of text is.
qreal wide(const QString &text, const Face &);
// Text is drawn in whole pixels and on a sheet of a certain size: this brings both to what is drawn, and returns how much larger it is shown.
qreal fitted(Face &, qreal &room);
// Whether a line of text is drawn whole in this room, by the same measure as it is drawn.
bool whole(const QString &text, Face, qreal room);
// Keep both ends of a name in view, including the part that tells two names apart.
QString bothEnds(const QString &text, Face face, qreal room);
// Where a second line begins when the text is wider than this; its length when it isn't. Between words, if they aren't very long.
qsizetype broken(const QString &text, const Face &, qreal widest);
// One line of text, its base line at y; what is wider than widest ends in "…". Returns how far right it goes.
qreal letters(QPainter &, const QString &text, qreal x, qreal y, const Face &, qreal widest, qreal strength = 1);
