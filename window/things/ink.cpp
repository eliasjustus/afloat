#include "ink.h"
#include <QFont>
#include <QFontMetricsF>
#include <QPainter>
#include <QTextBoundaryFinder>
#include <algorithm>
#include <cmath>

namespace {

constexpr int levels = 6;
constexpr int margin = 32; // empty beside every one, so that its smaller sizes don't catch what lay there before

QFont fontOf(const Face &f)
{
    QFont font;
    switch (f.kind) {
    case Face::Serif:
        font.setFamilies({"IBM Plex Serif", "Noto Serif", "serif"});
        break;
    case Face::Sans:
        font.setFamilies({"IBM Plex Sans", "Noto Sans", "sans-serif"});
        break;
    case Face::Small: // round and open: it is still read when it is tiny
        font.setFamilies({"Inter", "IBM Plex Sans", "Noto Sans", "sans-serif"});
        break;
    case Face::Mono:
        font.setFamilies({"IBM Plex Mono", "Noto Sans Mono", "monospace"});
        break;
    }
    font.setPixelSize(std::max(1, int(std::lround(f.size))));
    font.setWeight(QFont::Weight(f.weight));
    font.setItalic(f.italic);
    font.setHintingPreference(QFont::PreferNoHinting); // it is shown at any size
    if (f.spread != 0)
        font.setLetterSpacing(QFont::AbsoluteSpacing, f.spread * f.size);
    return font;
}

} // namespace

QString clockTime(double seconds)
{
    const qint64 n = std::max<qint64>(0, qint64(seconds));
    const auto two = [](qint64 v) { return QString::number(v).rightJustified(2, '0'); };
    return n < 3600 ? QString::number(n / 60) + ':' + two(n % 60) : QString::number(n / 3600) + ':' + two(n / 60 % 60) + ':' + two(n % 60);
}

qreal lower(const Face &face)
{
    const QFontMetricsF m(fontOf(face));
    return (m.ascent() - m.descent()) / 2;
}

qreal wide(const QString &text, const Face &as)
{
    const QString line = text.left(2000).simplified();
    const auto drawn = [&](qreal room) { // in whole pixels, and shown so much larger
        Face face = as;
        const qreal larger = fitted(face, room);
        return larger * QFontMetricsF(fontOf(face)).horizontalAdvance(line);
    };
    const qreal w = drawn(1);
    return w > 990 ? std::max(w, drawn(w)) : w; // a long one is drawn smaller
}

qreal fitted(Face &face, qreal &room)
{
    const qreal size = std::max(4., std::round(face.size * std::min({1., 80 / face.size, 1000 / room}))), larger = face.size / size;
    room /= larger;
    face.size = size;
    return larger;
}

bool whole(const QString &text, Face face, qreal room)
{
    fitted(face, room);
    return wide(text, face) <= room;
}

QString bothEnds(const QString &text, Face face, qreal room)
{
    fitted(face, room);
    const QString name = text.size() > 2000 ? text.left(990) + "…" + text.right(990) : text;
    return QFontMetricsF(fontOf(face)).elidedText(name, Qt::ElideMiddle, room - 2);
}

qsizetype broken(const QString &text, const Face &as, qreal widest)
{
    Face face = as;
    fitted(face, widest);
    const QFontMetricsF m(fontOf(face));
    if (m.horizontalAdvance(text) <= widest)
        return text.size();
    QTextBoundaryFinder words(QTextBoundaryFinder::Line, text), signs(QTextBoundaryFinder::Grapheme, text);
    const auto last = [&](QTextBoundaryFinder &f) {
        qsizetype good = 0;
        for (qsizetype i; (i = f.toNextBoundary()) > 0 && m.horizontalAdvance(text.left(i).trimmed()) <= widest;)
            good = i;
        return good;
    };
    const qsizetype at = last(words);
    return at > 0 && m.horizontalAdvance(text.left(at)) > widest * .3 ? at : std::max<qsizetype>(1, last(signs));
}

qreal letters(QPainter &p, const QString &text, qreal x, qreal y, const Face &face, qreal widest, qreal strength)
{
    const QFont font = fontOf(face);
    const QFontMetricsF m(font);
    QString line = text.left(2000).simplified();
    qreal w = m.horizontalAdvance(line);
    if (w > widest) {
        line = m.elidedText(line, Qt::ElideRight, widest);
        w = m.horizontalAdvance(line);
    }
    p.setFont(font);
    p.setPen(QColor::fromRgbF(1, 1, 1, float(strength)));
    p.drawText(QPointF(x, y), line);
    return x + w;
}

void Inks::open()
{
    glGenTextures(1, &texture_);
    glBindTexture(GL_TEXTURE_2D_ARRAY, texture_);
    glTexStorage3D(GL_TEXTURE_2D_ARRAY, levels, GL_R8, width, height, most);
    glTexParameteri(GL_TEXTURE_2D_ARRAY, GL_TEXTURE_MIN_FILTER, GL_LINEAR_MIPMAP_LINEAR);
    glTexParameteri(GL_TEXTURE_2D_ARRAY, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D_ARRAY, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
    glTexParameteri(GL_TEXTURE_2D_ARRAY, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
    sheet_ = QImage(width, height, QImage::Format_ARGB32_Premultiplied);
}

void Inks::close()
{
    glDeleteTextures(1, &texture_);
    texture_ = 0;
    sheet_ = {};
    all_.clear();
}

void Inks::hold(int layer)
{
    if (layer < 0 || layer >= most)
        return;
    if (const auto i = all_.find(keys_[layer]); i != all_.end())
        i->used = now_;
}

Inks::Ink Inks::get(const QString &key, const std::function<qreal(QPainter &)> &draw)
{
    if (const auto i = all_.find(key); i != all_.end()) {
        i->used = now_;
        return i->ink;
    }
    int layer = int(all_.size());
    if (layer >= most) {
        const auto old = std::min_element(all_.begin(), all_.end(), [](const Kept &a, const Kept &b) { return a.used < b.used; });
        if (old->used == now_)
            return {}; // more at once than there is room for
        layer = old->ink.layer;
        all_.erase(old);
    }

    sheet_.fill(Qt::transparent); // letters may reach beyond where they say they end
    qreal right = 0;
    {
        QPainter p(&sheet_);
        p.setRenderHints(QPainter::Antialiasing | QPainter::TextAntialiasing);
        right = draw(p);
    }
    const float w = float(std::clamp<qreal>(right + 8, 1, width));

    // Its smaller sizes by hand: the card would make those of every other one again. The lightest of the three colours is
    // how much there is, so that a coloured sign (emoji) is still a picture and not a blot.
    int across = std::min(width, (int(std::ceil(w)) + margin + 31) / 32 * 32), down = height;
    std::vector<uint8_t> a(size_t(across) * down);
    int first = down, last = 0; // lines with ink
    for (int y = 0; y < down; ++y) {
        const auto *line = reinterpret_cast<const QRgb *>(sheet_.constScanLine(y));
        for (int x = 0; x < std::min(across, int(std::ceil(w))); ++x)
            a[size_t(y) * across + x] = uint8_t(std::max({qRed(line[x]), qGreen(line[x]), qBlue(line[x])}));
        if (std::any_of(a.begin() + qsizetype(y) * across, a.begin() + qsizetype(y + 1) * across, [](uint8_t v) { return v; })) {
            first = std::min(first, y);
            last = y + 1;
        }
    }
    first = std::min(first, last);
    glActiveTexture(GL_TEXTURE0);
    glBindTexture(GL_TEXTURE_2D_ARRAY, texture_);
    glPixelStorei(GL_UNPACK_ALIGNMENT, 1);
    for (int level = 0; level < levels; ++level) {
        glTexSubImage3D(GL_TEXTURE_2D_ARRAY, level, 0, 0, layer, across, down, 1, GL_RED, GL_UNSIGNED_BYTE, a.data());
        if (level + 1 == levels)
            break;
        const int half = across / 2, low = std::max(1, down / 2);
        std::vector<uint8_t> b(size_t(half) * low);
        for (int y = 0; y < low; ++y)
            for (int x = 0; x < half; ++x) {
                const uint8_t *q = &a[size_t(2 * y) * across + 2 * x];
                b[size_t(y) * half + x] = uint8_t((q[0] + q[1] + q[across] + q[across + 1] + 2) / 4);
            }
        a.swap(b);
        across = half;
        down = low;
    }
    glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
    keys_[layer] = key;
    return all_.insert(key, {{layer, w, float(first) / height, float(last) / height}, now_})->ink;
}
