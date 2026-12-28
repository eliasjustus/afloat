#include "sung.h"
#include "ids.h"
#include <algorithm>

// More of them don't stand at once, though a file may give a whole song one time.
constexpr size_t mostWords = 90;

std::vector<Sentence> sentences(const std::vector<Player::Line> &given, double length)
{
    constexpr double least = 1.3, longest = 9; // a line shorter than this is sung as one with the next
    const auto blank = [](const Player::Line &l) { return l.text.trimmed().isEmpty(); };
    std::vector<Player::Line> lines; // a blank one ends the one before it, but not while that one is only beginning
    for (const Player::Line &l : given) {
        if (l.at < 0)
            return {};
        if (!blank(l) || lines.empty() || l.at - lines.back().at >= .6)
            lines.push_back(l);
    }
    const size_t n = lines.size();
    const auto after = [&](size_t i) {
        const double at = lines[i].at, most = at + longest;
        return std::max(at + .001, i + 1 < n ? std::min(lines[i + 1].at, most) : length > at ? std::min(length, most) : most);
    };
    std::vector<Sentence> all;
    for (size_t i = 0; i < n;) {
        if (blank(lines[i])) {
            ++i;
            continue;
        }
        size_t last = i;
        qsizetype letters = lines[i].text.size();
        while (last + 1 < n && !blank(lines[last + 1])
               && (after(last) - std::max(lines[i].at, lines[last].at - .3) < .6 || (after(last) - lines[i].at < least && letters + lines[last + 1].text.size() < 72)))
            letters += lines[++last].text.size();
        Sentence s;
        s.from = lines[i].at;
        const double next = after(last), leave = std::clamp((next - s.from) * .26, .42, 1.2);
        if (next - s.from < .3) { // the song has no more time for it
            i = last + 1;
            continue;
        }
        for (size_t k = i; k <= last; ++k) {
            if (s.words.size() >= mostWords)
                break;
            const QStringList words = lines[k].text.left(4000).simplified().split(' ', Qt::SkipEmptyParts);
            double total = 0, before = 0;
            for (const QString &w : words)
                total += double(w.size()) + 2;
            const double room = std::max(0., (k < last ? lines[k + 1].at : next - leave - .42) - lines[k].at), spread = std::min(total * .078, k < last ? room * .8 : room);
            for (const QString &w : words) {
                if (s.words.size() == mostWords)
                    break;
                s.words.push_back({w.left(200), lines[k].at + spread * before / total});
                before += double(w.size()) + 2;
            }
        }
        // Nothing stays long after it was sung, however long the music goes on without words.
        s.letGo = std::max(s.from + .001, std::min(next - leave, s.words.back().at + 2 + .022 * double(letters)));
        all.push_back(std::move(s));
        i = last + 1;
    }
    return all;
}

int sungAt(const std::vector<Sentence> &all, double now)
{
    const auto i = std::upper_bound(all.begin(), all.end(), now, [](double t, const Sentence &s) { return t < s.from; });
    return i != all.begin() && now < (i - 1)->letGo ? int(i - all.begin()) - 1 : -1;
}

void Sung::arrange()
{
    const Player::Now &now = on_.player_.now();
    const float s = on_.l_.s, top = on_.l_.note.y + on_.l_.note.h + 8 * s, room = on_.l_.h - 12 * s - top;
    if (!now.sung || on_.turn_.key.isEmpty() || on_.player_.words().key != on_.turn_.key || room < 44 * s) {
        key_.clear();
        now_ = -1;
        words_.clear();
        return;
    }
    if (key_ != on_.turn_.key || length_ != now.length) {
        key_ = on_.turn_.key;
        length_ = now.length;
        all_ = sentences(on_.player_.words().lines, now.length);
        now_ = -1;
        words_.clear();
    }
    const double at = on_.player_.position();
    const float high = std::min(std::clamp(on_.l_.h / 29, 18 * s, 38 * s), room / 1.45f);
    if (const int which = sungAt(all_, at); which != now_ || w_ != on_.l_.w || h_ != on_.l_.h) {
        times_ += which != now_;
        now_ = which;
        w_ = on_.l_.w;
        h_ = on_.l_.h;
        words_.clear();
        const int most = room > high * 2.8f ? 2 : 1;
        for (float size = high; which >= 0; size = std::max(13 * s, size * .93f)) {
            float x = 0, widest = 0;
            words_.clear();
            rows_ = 1;
            for (const Sentence::Word &w : all_[size_t(which)].words) {
                const float long_ = float(wide(w.text, serif(size)));
                if (x > 0 && x + long_ > on_.l_.line.w) {
                    x = 0;
                    ++rows_;
                }
                words_.push_back({w.text, x, rows_ - 1, w.at});
                x += long_ + size * .27f;
                widest = std::max(widest, x - size * .27f);
            }
            size_ = size;
            if ((rows_ <= most && widest <= on_.l_.line.w) || size <= 13 * s)
                break;
        }
        int late = 0; // come upon in its middle: what was sung follows quickly
        for (Word &w : words_)
            if (at - w.due > .25)
                w.due = at + .045 * late++;
    }
    const float y = top + std::min(room * .5f, high * 1.7f), size = size_;
    for (size_t i = 0; i < words_.size() && i < mostWords; ++i) {
        Word &w = words_[i];
        if (at < w.due && !w.up)
            continue;
        const float left = on_.l_.title.x + w.x, middle = y + (float(w.row) - float(rows_ - 1) / 2) * size * 1.24f;
        const int64_t id = sungId + times_ % 40 * 100 + int64_t(i);
        if (!w.up) {
            w.up = true;
            on_.things_.start(id, {left - 8 * s, middle + size * .55f, Inks::height * .8f, .9f, 0});
            on_.world_.drip(left + float(wide(w.text, serif(size))) / 2, middle, .10f);
        }
        Want &t = on_.line(id, w.text, serif(size), left, middle, on_.l_.line.w);
        t.quick = 11;
        t.swell = 0;
    }
}
