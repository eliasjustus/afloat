#include "drift.h"
#include <QFontMetricsF>
#include <QPainter>
#include <QTextLayout>
#include <algorithm>
#include <cmath>
#include <utility>

using world::Box;
using world::ramp;

namespace {
float any(int line, int n)
{
    const double z = std::sin(line * 127.1 + n * 311.7 + 4.2) * 43758.5453;
    return float(z - std::floor(z));
}

const char *const vertex = R"(#version 300 es
precision highp float;
uniform vec2 size;
layout(location=0) in vec4 point;
layout(location=1) in vec3 rise;
out vec2 uv, at;
out vec3 state;
void main()
{
    uv = point.xy / size;
    at = point.zw;
    state = rise;
    gl_Position = vec4(uv.x * 2. - 1., 1. - uv.y * 2., 0, 1);
}
)";

const char *const fragment = R"glsl(
uniform sampler2D letters;
uniform vec4 ink;
uniform bool coloured;
uniform vec4 extent; // width, height, unit, lod
in vec2 uv, at;
in vec3 state; // depth, above the water, strength
out vec4 o;
void main()
{
    float deep = state.x, dry = state.y, s = extent.z;
    if (deep < -1.5) {
        vec2 c = at + lookHere(uv).lean * .06;
        float r = length(c), x = r - dry * .86;
        float wave = sin(x * 26.) * exp(-x * x * 34.) * smoothstep(0., .12, r);
        float lit = dot(c / max(.02, r), normalize(vec2(-.35, -.9))) * wave;
        o = vec4(vec3(step(0., lit)), 1.) * abs(lit) * state.z * ink.a * (1. - smoothstep(.84, 1., r));
        return;
    }
    if (deep < 0.) {
        float r = dot(at, at);
        o = vec4(ink.rgb, 1.) * (1. - smoothstep(.12, 1., r)) * state.z * ink.a;
        return;
    }
    vec2 px = extent.xy;
    Look l = lookHere(uv);
    vec2 q = at + l.lean * vec2(.65, 5.) * (.08 + 1.8 * deep) * s / px;
    float lod = extent.w + log2(1. + 9. * pow(deep, 1.4) * s);
    vec4 mask = textureLod(letters, q, lod);
    float k = coloured ? mask.a : mask.r;
    float glint = -.85 * l.lean.y + .35 * l.lean.x;
    vec3 c = ink.rgb * mix(1., .48 + 1.1 * l.light, deep);
    if (dry > .001) {
        float h = textureLod(letters, q, lod + 1.8).r;
        vec4 d = inkHere(uv);
        vec3 own = sqrt(d.rgb / max(d.a, .002) + 1.e-6);
        own /= max(.2, max(own.r, max(own.g, own.b)));
        float rim = 1. - smoothstep(.28, .8, h);
        vec3 lit = mix(vec3(1., .988, .965), own, .05 + .27 * rim + .12 * smoothstep(.1, .9, -glint));
        lit *= .94 + .12 * smoothstep(-.6, .6, glint) + .13 * exp(-20. * (glint - .5) * (glint - .5));
        c = mix(c, mix(lit, ink.rgb * (.85 + .25 * glint), smoothstep(.4, .75, second.a)), dry);
        k = mix(k, smoothstep(.20, .74, k), dry);
    }
    if (coloured && min(mask.r, min(mask.g, mask.b)) < .94 * mask.a)
        c = mask.rgb / max(.01, mask.a);
    o = vec4(c, 1.) * k * state.z * ink.a;
}
)glsl";
} // namespace

std::string Drift::open()
{
    if (auto why = letters_.make(vertex, world::World::fragment(fragment)); !why.empty())
        return why;
    glGenVertexArrays(1, &vao_);
    glGenBuffers(1, &buffer_);
    glBindVertexArray(vao_);
    glBindBuffer(GL_ARRAY_BUFFER, buffer_);
    glEnableVertexAttribArray(0);
    glEnableVertexAttribArray(1);
    glVertexAttribPointer(0, 4, GL_FLOAT, GL_FALSE, 7 * sizeof(float), nullptr);
    glVertexAttribPointer(1, 3, GL_FLOAT, GL_FALSE, 7 * sizeof(float), reinterpret_cast<void *>(4 * sizeof(float)));
    glBindVertexArray(0);
    glBindBuffer(GL_ARRAY_BUFFER, 0);
    return {};
}

void Drift::clear()
{
    for (const Line &l : lines_)
        glDeleteTextures(1, &l.texture);
    lines_.clear();
    visible_.clear();
}

// A departing page immediately gives up its hit targets. Keep carrying
// the words while they sink, unless the song, words or position changed.
bool Drift::advance(bool requested, float scale, double dt)
{
    const bool changed = fresh_ || std::abs(on_.player_.position() - position_) > .35 + dt;
    const bool leaving = !requested && entrance_ > 0 && !changed;
    const bool ready = (requested || leaving) && prepare(scale, dt);
    const bool up = requested && ready;
    if (changed && !up)
        entrance_ = 0;
    entrance_ = std::clamp(entrance_ + (up ? 1 : -1) * float(dt / .30), 0.f, 1.f);
    if (!up && !entrance_ && !lines_.empty())
        clear();
    return up;
}

void Drift::close()
{
    clear();
    letters_.drop();
    told_.drop();
    toldFails_ = false;
    glDeleteBuffers(1, &buffer_);
    glDeleteVertexArrays(1, &vao_);
    buffer_ = vao_ = 0;
    reset();
}

// Shape the complete text before cutting the picture at spaces. Qt takes care
// of joining, bidirectional runs, fallback fonts and grapheme-safe wrapping.
bool Drift::Line::shape(const QString &text, float w, float room, float band, float unit, float scale)
{
    QFont font;
    font.setFamilies({"IBM Plex Serif", "Noto Serif", "serif"});
    font.setWeight(QFont::DemiBold);
    font.setHintingPreference(QFont::PreferNoHinting);
    font.setPixelSize(80);
    const float ems = float(QFontMetricsF(font).horizontalAdvance(text)) / 80;
    const float target = std::min(w * .86f, std::max(640 * unit, w * .5f));
    // There must be a stretch big enough for a whole line on at least
    // one side of the singer, even when it is in the middle. Wrap long
    // text for that space up front instead of scaling it as it moves.
    const float clear = band - 12 * unit;
    const float area = std::sqrt(.62f * w * clear / std::max(1.f, ems));
    const float readable = std::min(52 * unit, std::max(34 * unit, w / 57));
    const float minimum = 14 * scale;
    const float ideal = std::max(minimum, std::min(area, std::max(readable, std::min(74 * unit, target / std::max(1.f, ems)))));
    QTextLayout layout(text, font);
    QTextOption option;
    option.setWrapMode(QTextOption::WrapAtWordBoundaryOrAnywhere);
    layout.setTextOption(option);
    // When just one row would stretch across the whole view, balance two
    // shorter rows instead of leaving the final word out on its own.
    const float broad = .88f * w / ideal;
    const float limit = 80 * (ems * ideal <= target * 1.02f ? target * 1.04f / ideal : std::min(broad, ems * .58f));
    float wide = 0, high = 0;
    layout.beginLayout();
    for (;;) {
        QTextLine row = layout.createLine();
        if (!row.isValid())
            break;
        row.setLineWidth(limit);
        row.setPosition({0, high});
        wide = std::max(wide, float(row.naturalTextWidth()));
        high += float(row.height());
    }
    layout.endLayout();
    rows = layout.lineCount();
    if (!high || !wide)
        return false;
    // When many rows of short glyphs run out of space at the minimum
    // size, use some of the leading. Leave accents and tall scripts alone.
    if (rows > 2 && high * minimum / 80 > clear && high * minimum / 80 < 1.2f * room &&
        QFontMetricsF(font).tightBoundingRect(text).height() < .8f * high / rows) {
        const float gap = .1f * high / rows;
        for (int n = 1; n < rows; ++n) {
            QTextLine row = layout.lineAt(n);
            row.setPosition({0, row.y() - n * gap});
        }
        high -= gap * (rows - 1);
    }
    wide += 28;
    high += 8;
    // Exceptionally long text can borrow more space from submerged
    // lines, but never start smaller than the readable minimum.
    const float k = std::min({ideal / 80, w * .92f / wide, std::max(minimum / 80, clear / high), (room - 16 * unit) / high});
    width = k * wide;
    height = k * high;
    size = k * 80;
    if (size < 14 * scale)
        return false;
    const float raster = std::min({1.f, 1920 / wide, 1536 / high});
    mask = QImage(int(std::ceil(wide * raster)), int(std::ceil(high * raster)), QImage::Format_ARGB32_Premultiplied);
    mask.fill(Qt::transparent);
    QPainter painter(&mask);
    painter.setRenderHint(QPainter::TextAntialiasing);
    painter.scale(mask.width() / wide, mask.height() / high);
    painter.setPen(Qt::white);
    for (int n = 0; n < layout.lineCount(); ++n) {
        const QTextLine row = layout.lineAt(n);
        const float dx = (wide - float(row.naturalTextWidth())) / 2 - float(row.naturalTextRect().x());
        row.draw(&painter, {dx, 4});
        const float top = n ? (float(row.y()) + 4) / high : 0;
        const float bottom = n + 1 == layout.lineCount() ? 1 : (float(layout.lineAt(n + 1).y()) + 4) / high;
        const int start = row.textStart(), end = start + row.textLength();
        std::vector<float> cuts{0, 1};
        for (int i = start + 1; i + 1 < end; ++i)
            if (text[i].isSpace())
                cuts.push_back(std::clamp((dx + float(row.cursorToX(i) + row.cursorToX(i, QTextLine::Trailing)) * .5f) / wide, 0.f, 1.f));
        std::sort(cuts.begin(), cuts.end());
        for (size_t j = 1; j < cuts.size(); ++j) {
            const float x = (cuts[j - 1] + cuts[j]) / 2;
            const int pos = row.xToCursor(x * wide - dx);
            parts.push_back({cuts[j - 1], cuts[j], top, bottom, float(pos) / float(text.size())});
        }
    }
    painter.end();
    // A colour emoji can fill a whole square. Its silhouette alone loses it.
    for (QChar ch : text)
        coloured |= ch.isHighSurrogate() || (ch.unicode() >= 0x2600 && ch.unicode() < 0x2800);
    mask = mask.convertToFormat(coloured ? QImage::Format_RGBA8888_Premultiplied : QImage::Format_Alpha8);
    pixels = mask.height();
    const float first = std::min_element(parts.begin(), parts.end(), [](Part a, Part b) { return a.when < b.when; })->when;
    for (Part &part : parts)
        part.when -= first;
    return true;
}

bool Drift::prepare(float scale, double dt)
{
    const auto &lines = on_.player_.words().lines;
    const auto &river = on_.world_.river();
    const float w = on_.l_.w, h = on_.l_.h;
    const Layout strip = playlists(w, h, scale);
    const float top = strip.rows.y + 4 * strip.s, bottom = strip.rows.y + strip.rows.h - 4 * strip.s;
    const float room = bottom - top;
    // A resize changes the banks, not the release points. Transform both
    // the spines and their occupied intervals into the new stretch of water.
    if (!lines_.empty() && room > 0 && w > 0 && (width_ != w || top_ != top || room_ != room)) {
        const float kx = w / width_, ky = room / room_;
        for (auto &a : lines_) {
            for (auto &p : a.points)
                p = {p.x * kx, top + (p.y - top_) * ky};
            if (a.box.y > 0) {
                const float k = std::min(kx, ky);
                a.growth *= k;
                a.box = {a.box.x * kx + a.box.w * (kx - k) / 2, top + (a.box.y - top_) * ky, a.box.w * k, a.box.h * ky};
                // The old words may still be fading over the list when
                // the new window is too small to keep drifting.
                for (auto &v : visible_)
                    if (v.index == cues_[size_t(a.cue)].index)
                        v.box = a.box;
            }
        }
    }
    if (w > 0 && room > 0) {
        width_ = w;
        top_ = top;
        room_ = room;
    }
    if (lines.empty() || lines.front().at < 0 || room < 175 * strip.s || river.columns < 2 || river.rows < 2)
        return false;
    const double now = on_.player_.position();
    if (std::exchange(fresh_, false)) {
        clear();
        cues_.clear();
        unfit_ = {};
        for (size_t i = 0; i < lines.size();) {
            const size_t first = i;
            const double at = lines[i].at;
            QString text;
            do {
                const QString voice = lines[i++].text.simplified();
                if (!voice.isEmpty())
                    text += (text.isEmpty() ? "" : "   ") + voice;
            } while (i < lines.size() && lines[i].at == at);
            if (!text.isEmpty())
                cues_.push_back({int(first), at, i < lines.size() ? lines[i].at : std::max(at + 1, on_.player_.now().length), text});
        }
    }
    if (cues_.empty())
        return false;
    if (std::abs(now - position_) > .35 + dt)
        clear();
    position_ = now;
    const bool start = lines_.empty();
    const auto &song = on_.player_.now();
    // A pause leaves a current for a while. Ease out with the river as
    // it becomes a pool. Opening on an already paused line is still.
    const bool playing = song.playing || song.waiting;
    riding_ = playing || (!start && riding_);
    const float flow = playing ? 1 : riding_ ? 1 - ramp(0, .85f, float(on_.world_.pace().pool())) : 0;
    const float step = std::min(.06f, float(dt)) * flow;
    const float s = unit_ = std::clamp(std::min(w / 1280, room / 515), .63f * strip.s, 1.65f * strip.s);
    const bool reflow = start || scale != shapedScale_ || std::abs(w - shapedW_) > .04f * w ||
                        std::abs(room - shapedRoom_) > .04f * room;
    if (reflow) {
        shapedW_ = w;
        shapedRoom_ = room;
        shapedScale_ = scale;
    }
    const int count = int(cues_.size());
    const int next = int(std::upper_bound(cues_.begin(), cues_.end(), now, [](double t, const Cue &c) { return t < c.at; }) - cues_.begin());
    const int active = next && now < cues_[size_t(next - 1)].until ? next - 1 : -1;
    const int focus = active >= 0 ? active : std::min(count - 1, next);
    index_ = cues_[size_t(focus)].index;
    const auto current = [&](Point p) {
        const float x = std::clamp(p.x / river.cell, 0.f, river.columns - 1.01f);
        const float y = std::clamp(p.y / river.cell, 0.f, river.rows - 1.01f);
        const size_t k = size_t(int(y) * river.columns + int(x)), j = k + size_t(river.columns);
        const auto of = [&](const auto &v) {
            return std::lerp(std::lerp(v[k], v[k + 1], x - int(x)), std::lerp(v[j], v[j + 1], x - int(x)), y - int(y)) * river.cover();
        };
        return Point{of(river.vx), .5f * of(river.vy)}; // an eddy lifts a whole line less than the water in it
    };
    const auto carried = [&](Point p, float seconds) {
        // The last timestamp may stand for minutes. Sample the whole
        // journey with bounded work, including on an untrusted time tag.
        const float span = std::max(0.f, seconds);
        const int steps = int(std::clamp(std::ceil(span / .35f), 1.f, 24.f));
        for (int j = 0; j < steps; ++j) {
            const Point v = current(p);
            p.x += v.x * (span / steps);
            p.y += v.y * (span / steps);
        }
        return p;
    };

    // Bound the look-ahead by line count as well as time, even in a burst.
    std::erase_if(lines_, [&](const Line &l) {
        if (l.cue >= next - 3 && l.cue <= next + 4 && now < cues_[size_t(l.cue)].until + 8)
            return false;
        glDeleteTextures(1, &l.texture);
        return true;
    });
    visible_.clear();
    struct Floating {
        Line *line;
        float text, height, offset, centre;
        Box previous;
    };
    const int order[] = {focus, focus == next ? next - 1 : next, next - 2, next + 1, next - 3, next + 2, next + 3, next + 4};
    lines_.reserve(std::size(order)); // no reallocation while afloat holds pointers
    std::vector<Floating> afloat;
    afloat.reserve(std::size(order));
    for (int i : order) {
        if (i < 0 || i >= count)
            continue;
        const Cue &cue = cues_[size_t(i)];
        const float ahead = float(cue.at - now), past = float(now - cue.until);
        if (ahead > 14 || past > 8)
            continue;
        // The list stays for a line that has no room here. Shaping a very
        // long one again for each picture would only slow the list down.
        if (i == active && unfit_ == Unfit{i, w, room, scale})
            return false;
        auto found = std::find_if(lines_.begin(), lines_.end(), [&](const Line &l) { return l.cue == i; });
        const bool born = found == lines_.end();
        Line &a = born ? lines_.emplace_back(Line{i}) : *found;
        // In a rapid burst several cues rise together. Leave room for
        // their handovers when shaping, rather than resizing mid-word.
        const float spacing = float(std::min(cue.until - cue.at, i ? cue.at - cues_[size_t(i - 1)].at : 1.));
        const float band = room / (5 - 2 * ramp(.16f, .4f, spacing));
        if (born || reflow || a.width > .94f * w || a.height > room - 14 * s) {
            glDeleteTextures(1, &a.texture);
            const auto points = a.points;
            const auto box = a.box;
            a = Line{i};
            a.points = points;
            a.box = box;
            if (!a.shape(cue.text, w, room, band, s, strip.s))
                a.size = 0;
        }
        if (!a.size) {
            if (i == active) {
                unfit_ = {i, w, room, scale};
                return false;
            }
            continue;
        }
        const Box previous = a.box;
        const float width = a.width, half = .5f * width, side = std::min(.025f * w, 24 * s);
        const float left = half + side, right = w - left;
        // A deep line takes up less space, including its bend. Leave enough
        // open water for other words to pass above and below it.
        a.growth = 1 - .36f * ramp(0, 6, std::max(ahead, past));
        // In shallow water keep the bend within a third of the view,
        // leaving a full line on either side at the handover.
        const float bend = std::min({width * .09f, 32 * s, std::max(0.f, (band - a.height) / 2 - 6 * s)}) * a.growth;
        const float halfH = a.height / 2 + bend + 6 * s;
        const float lo = top + halfH, hi = bottom - halfH;
        auto &p = a.points;
        Point &mid = p[7];
        if (born) {
            // Try releases upstream. Prefer one whose predicted journey leaves
            // room to read, both now and when the other voices reach it.
            float least = 1e20f;
            for (int n = 0; n < 28; ++n) {
                const float f = any(cue.index, 2 * n + 1) * (1 - .52f * ramp(1, 7, ahead));
                const Point from{std::lerp(half + side - std::min(.43f * w, std::max(0.f, ahead) * 52 * s), w - side - half, f),
                                 std::lerp(lo, hi, any(cue.index, 2 * n + 2))};
                const Point to = carried(from, ahead), end = carried(to, -past - std::max(0.f, ahead));
                float bad = std::max(0.f, half + side - to.x) + std::max(0.f, end.x + half + side - w)
                    + std::max(0.f, lo - to.y) + std::max(0.f, to.y - hi)
                    + std::max(0.f, lo - end.y) + std::max(0.f, end.y - hi);
                for (const auto &other : afloat) {
                    const Box b = other.line->box;
                    if (to.x + half > b.x && to.x - half < b.x + b.w)
                        bad += std::max(0.f, halfH + b.h / 2 - std::abs(to.y - middle(b)));
                }
                if (bad < least)
                    least = bad, mid = from;
                if (bad < 1)
                    break;
            }
            if (ahead <= .3f)
                mid.x = std::max(left, mid.x);
            if (past <= 0)
                mid.x = std::min(mid.x, right - .08f * (right - left));
            const Point v = current(mid);
            const float slope = std::clamp(v.y / std::max(1.f, std::abs(v.x)), -.15f, .15f);
            for (int j = 0; j < 15; ++j) {
                const float x = (j - 7) * width / 14;
                p[size_t(j)] = {mid.x + x, mid.y + x * slope};
            }
        }

        // Every point samples the actual current. Neighbours share the strain,
        // keeping a bend in the baseline without stretching individual glyphs.
        const float centre = previous.h > 0 ? middle(previous) : mid.y;
        const float dy = current({mid.x, centre}).y;
        const float edge = dy < 0 ? centre - top : bottom - centre;
        const float travel = dy * step * ramp(a.height / 2 + 6 * s, 2 * halfH, edge);
        float dx = 0;
        for (Point &q : p) {
            const Point v = current(q);
            dx += v.x / 15;
            q.y += v.y * step * ramp(0, 2 * halfH, v.y < 0 ? q.y - top : bottom - q.y);
        }
        // An eddy may turn back. The words still go on down the river.
        dx = std::max(dx, .4f * river.comes() * river.cover());
        // Spend the distance left to the bank over the whole remaining
        // phrase. Even a sustained line still moves when it reaches the edge.
        if (past <= 0) {
            const float time = std::max(.65f, -past);
            const float speed = std::max(std::abs(dx), 1.f);
            const float distance = dx > 0 ? right - mid.x : mid.x - left;
            dx *= std::clamp(distance / (speed * time), 0.f, 1.f);
            if (mid.x < left)
                dx = std::max(dx, (left - mid.x) / std::max({.01f, step, ahead + float(dt) - .25f}));
        }
        mid.x += dx * step;
        if (past <= 0 && (born || dt == 0))
            mid.x = std::min(mid.x, right);
        if (ahead <= 0 && past <= 0)
            mid.x = std::max(mid.x, left);

        for (int pass = 0; pass < 4 && step > 0; ++pass)
            for (size_t j = 1; j + 1 < p.size(); ++j)
                p[j].y = std::lerp(p[j].y, .5f * (p[j - 1].y + p[j + 1].y), std::min(.5f, step * 12));
        const float oldY = mid.y;
        for (int dir : {-1, 1})
            for (int j = 7 + dir; j >= 0 && j < 15; j += dir) {
                Point &q = p[size_t(j)];
                const Point b = p[size_t(j - dir)];
                q.x = b.x + dir * width / 14;
                q.y = oldY + std::clamp(b.y - oldY + std::clamp(q.y - b.y, -width / 72, width / 72), -bend, bend);
            }
        float low = oldY, high = oldY;
        for (Point q : p)
            low = std::min(low, q.y), high = std::max(high, q.y);
        // A line gets time to rise and to leave even in a burst. The two
        // ends of its stay also taper to zero at the limits of the cache.
        const float coming = .42f * (1 - ramp(0, 7, ahead)) + .35f * (1 - ramp(8, 14, ahead));
        const float leaving = .57f * (1 - ramp(0, 8, past));
        a.shown = ahead > 0 ? coming + .23f * (1 - ramp(0, .18f, ahead))
                            : leaving + .43f * (1 - ramp(0, .25f, past));
        if (i != active) {
            double start = i >= 5 ? cues_[size_t(i - 5)].at : cue.at - 14;
            // Do not fill the gaps in a burst with a later verse. When
            // there is time, let the previous line submerge before the
            // following one claims the same stretch of water.
            for (int j = std::max(0, i - 4); j < i; ++j) {
                const auto &prior = cues_[size_t(j)];
                if (prior.until - prior.at < 1.2)
                    start = std::max(start, std::min(cue.at - .25, prior.at + .28));
            }
            double end = i + 3 < count ? cues_[size_t(i + 3)].at : cue.until + 8;
            if (i + 4 < count) // gone before the next one but three looks for a place
                end = std::min(end, std::max(cue.until + .2, cues_[size_t(i + 4)].at - .25));
            const float up = float((now - start) / std::clamp(cue.at - start, .001, .30));
            const float down = float((end - now) / std::clamp(end - cue.until, .001, .30));
            // Tight views and many-row lines need fewer neighbours. Let the
            // furthest ones sink earlier instead of reducing every font.
            const float tight = ramp(.27f, .52f, (a.height + 12 * s) / room);
            const float span = std::lerp(ahead > 0 ? 14.f : 8.f, 1.1f, tight);
            // In a burst, or in a shallow window, overlap the ends of
            // adjacent lines instead of shrinking a whole verse to fit.
            const float interval = float(cue.until - cue.at);
            const float gap = ahead > 0 && i > 0 ? float(cue.at - cues_[size_t(i - 1)].at)
                            : past >= 0 && i + 1 < count ? float(cues_[size_t(i + 1)].until - cue.until) : span;
            const float crowd = std::min(ramp(1, 2.4f, std::min(interval, gap)), ramp(285, 460, room / strip.s));
            const float horizon = std::lerp(std::clamp((ahead > 0 ? .98f : .45f) * gap, .245f, 2.4f), span, crowd);
            const float out = (horizon - std::max(ahead, past)) / std::min(.65f * span, std::max(.245f, .8f * horizon));
            a.shown = std::max(0.f, std::min({a.shown, .999f, up, down, out}));
        }
        const float halfW = half * a.growth, pad = a.height * .5f * a.growth + 6 * s;
        const float above = oldY - low + pad, below = high - oldY + pad;
        a.box = {mid.x - halfW, oldY - above, 2 * halfW, above + below};
        // An approaching line can still be wholly outside the left bank.
        if (a.box.x + a.box.w <= 0 || a.box.x >= w)
            a.shown = 0;
        if (a.shown > .01f)
            afloat.push_back({&a, 2 * pad, above + below, above - below, centre + travel, previous});
        else
            a.box = {0, 0, 0, 0};
    }

    // If the following line needs more than a third of the window,
    // start its predecessor nearer a bank while it is still underwater.
    const auto release = [&](Floating &v, bool upper) {
        for (const auto &line : lines_) {
            if (line.cue != v.line->cue + 1 || line.height + 12 * s <= room / 3)
                continue;
            const float need = line.height + 20 * s + v.height / 2;
            v.centre = upper ? std::min(v.centre, bottom - need) : std::max(v.centre, top + need);
            v.centre = std::clamp(v.centre, top + v.height / 2, bottom - v.height / 2);
        }
    };

    // Keep the singer's place. Each side gives up space independently.
    const auto singing = [active](const Floating &v) { return v.line->cue == active; };
    const auto voice = std::find_if(afloat.begin(), afloat.end(), singing);
    const float limit = std::clamp(135 * s, 135.f, 175.f) * step; // larger letters have further to go
    float first = top, last = top;
    if (voice != afloat.end()) {
        if (!voice->previous.y)
            release(*voice, voice->centre < (top + bottom) / 2);
        float y = voice->centre;
        // One that rose close to a bank comes away from it to its full size,
        // and leaves the next line the room it needs on its side.
        if (const float h = voice->height / 2; !start && voice->previous.h > 0 && 2 * h < bottom - top) {
            float low = top + h, high = bottom - h;
            for (const auto &v : afloat)
                if (const float need = v.text + 10 * s; v.line->cue == next && v.previous.h > 0 && !v.line->crossing && low + need < high)
                    middle(v.previous) < middle(voice->previous) ? low += need : high -= need;
            y += std::clamp(std::clamp(y, low, high) - y, -limit / 3, limit / 3);
        }
        const float reach = std::min(y - top, bottom - y);
        float radius = std::min(voice->height / 2, reach);
        if (!start && voice->previous.h > 0) {
            const float old = voice->previous.h / 2;
            const float change = std::max(0.f, limit - std::abs(y - middle(voice->previous)));
            radius = std::clamp(radius, old - change, old + change);
        }
        first = y - radius;
        last = y + radius;
    }

    // A newcomer can enter any gap. Once visible it keeps its neighbours
    // in the same order. Only change sides completely under water.
    for (auto &v : afloat) {
        Line &a = *v.line;
        if (singing(v)) {
            if (v.previous.y == 0)
                v.previous = {0, first, 0, last - first};
            continue;
        }
        float low = top, high = bottom;
        if (a.cue == next && voice != afloat.end()) {
            const float above = first - top, below = bottom - last;
            const float need = std::min(v.text + 10 * s, std::max(above, below));
            if (above < need)
                low = voice->previous.y + voice->previous.h;
            if (below < need)
                high = voice->previous.y;
            if (v.previous.y > 0 && (middle(v.previous) < low || middle(v.previous) > high) &&
                cues_[size_t(next)].at - now > .8)
                a.crossing = true;
        }
        a.surface = std::clamp(a.surface + (a.crossing ? -1 : 1) * float(dt / .26), 0.f, 1.f);
        if (!a.surface) {
            v.previous = {0, 0, 0, 0};
            a.crossing = false;
        }
        a.shown = std::min(a.shown, a.surface);
        if (a.cue == next) {
            const bool upper = v.previous.y > 0 ? middle(v.previous) < (first + last) / 2 : low == top && (high < bottom || v.centre < (top + bottom) / 2);
            release(v, upper);
        }
        if (v.previous.y > 0)
            continue;
        // In a burst there is no time to change sides later. What counts is
        // the room between the lines sung before it: the others are leaving.
        const bool burst = a.cue > next && cues_[size_t(a.cue)].at - cues_[size_t(a.cue - 1)].at < 1.2;
        float best = -1.e9f;
        const auto gap = [&](float from) {
            float to = high;
            for (const auto &other : afloat)
                if (&other != &v && other.previous.h > 0 && middle(other.previous) >= from)
                    to = std::min(to, other.previous.y);
            const float space = std::clamp(to - from, 0.f, v.height);
            const float spot = std::clamp(v.centre, from + space / 2, std::max(from + space / 2, to - space / 2));
            float score = space - .025f * std::abs(spot - v.centre);
            if (burst) {
                float above = top, below = bottom;
                for (const auto &other : afloat)
                    if (other.previous.h > 0 && other.line->cue >= active && other.line->cue < a.cue && other.line->cue >= next - 1)
                        middle(other.previous) < from ? above = std::max(above, other.previous.y + other.previous.h)
                                                      : below = std::min(below, other.previous.y);
                score += 4 * std::min(v.text, below - above);
            }
            if (score > best) {
                best = score;
                v.previous = {0, spot - space / 2, 0, space};
            }
        };
        gap(low);
        for (const auto &other : afloat) {
            const float from = other.previous.y + other.previous.h;
            if (&other != &v && other.previous.h > 0 && from > low && from < high)
                gap(from);
        }
        v.centre = middle(v.previous);
    }
    std::stable_sort(afloat.begin(), afloat.end(), [](const Floating &a, const Floating &b) {
        return middle(a.previous) < middle(b.previous);
    });

    const auto place = [&](Floating &v, float y, float height) {
        Line &a = *v.line;
        // Approach both edges at the same bounded rate. Since the old and
        // new intervals are ordered, the intermediate ones cannot overlap.
        const auto move = [&](float from, float to) {
            return start ? to : std::clamp(to, from - limit, from + limit);
        };
        const float lo = move(v.previous.y, y);
        const float hi = move(v.previous.y + v.previous.h, y + height);
        // Flatten the bend and give up the margin for drops before
        // reducing the type of the deeper lines.
        const float space = std::max(0.f, hi - lo);
        const float k = std::min(1.f, space / (v.text - 6 * s));
        a.bend = std::clamp((space - v.text) / std::max(.01f, v.height - v.text), 0.f, 1.f);
        const float shift = (lo + hi + v.offset * a.bend) * .5f - a.points[7].y;
        for (auto &p : a.points)
            p.y += shift;
        // A gap can close completely. Sink the words before it does.
        a.shown = std::min(a.shown, space / std::min(48.f, v.text - 6 * s));
        a.growth *= k;
        const float wide = a.width * a.growth;
        a.box = {a.points[7].x - wide / 2, lo, wide, space};
        const float reach = std::min(a.box.x + wide, w - a.box.x);
        a.shown *= ramp(0, std::max(1.f, std::min(wide / 2, .14f * w)), reach);
    };
    const auto pack = [&](auto begin, auto end, float bank, float far) {
        // Reserve the next line first. The deeper ones share what is left.
        float reserve = 0, total = 0;
        for (auto it = begin; it != end; ++it)
            if (it->line->cue == next)
                reserve = std::min(it->height, far - bank);
            else
                total += it->height;
        const float free = std::max(0.f, far - bank - reserve);
        const float scale = total > free ? free / total : 1;
        total = reserve + scale * total;
        for (auto it = begin; it != end; ++it) {
            const float high = it->line->cue == next ? reserve : it->height * scale;
            const float at = std::clamp(it->centre - high / 2, bank, std::max(bank, far - total));
            place(*it, at, high);
            bank = at + high;
            total -= high;
        }
    };
    const auto sung = std::find_if(afloat.begin(), afloat.end(), singing);
    if (sung == afloat.end())
        pack(afloat.begin(), afloat.end(), top, bottom);
    else {
        place(*sung, first, last - first);
        pack(afloat.begin(), sung, top, first);
        pack(sung + 1, afloat.end(), last, bottom);
    }
    for (const int i : order)
        for (const auto &v : afloat) {
            const Line &a = *v.line;
            if (a.cue == i && a.shown > .01f && a.box.x < w && a.box.x + a.box.w > 0)
                visible_.push_back({cues_[size_t(i)].index, a.box, cues_[size_t(i)].text, a.shown, a.rows});
        }
    return true;
}

void Drift::paint()
{
    // As in Things::paint: coarse water has told what it is like.
    const bool told = on_.world_.tells() && !toldFails_ && (told_.id() || !(toldFails_ = !told_.make(vertex, world::World::fragment(fragment, true)).empty()));
    world::Program &program = told ? told_ : letters_;
    told ? on_.world_.shareTold(program) : on_.world_.share(program);
    glBindVertexArray(vao_);
    glBindBuffer(GL_ARRAY_BUFFER, buffer_);
    glActiveTexture(GL_TEXTURE8);
    glUniform1i(program["letters"], 8);
    glUniform4f(program["ink"], on_.ink_[0], on_.ink_[1], on_.ink_[2], opacity());
    glEnable(GL_BLEND);
    glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
    struct Vertex { float x, y, u, v, deep, dry, seen; };
    std::vector<Vertex> vertices;
    for (Line &a : lines_) {
        if (a.shown <= .01f || a.box.h <= 0 || a.box.x > on_.l_.w || a.box.x + a.box.w < 0)
            continue;
        if (!a.texture) {
            glGenTextures(1, &a.texture);
            glBindTexture(GL_TEXTURE_2D, a.texture);
            glTexImage2D(GL_TEXTURE_2D, 0, a.coloured ? GL_RGBA8 : GL_R8, a.mask.width(), a.mask.height(), 0,
                         a.coloured ? GL_RGBA : GL_RED, GL_UNSIGNED_BYTE, a.mask.constBits());
            a.mask = {};
            glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR_MIPMAP_LINEAR);
            glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
            glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
            glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
            glGenerateMipmap(GL_TEXTURE_2D);
        } else
            glBindTexture(GL_TEXTURE_2D, a.texture);
        const Cue &cue = cues_[size_t(a.cue)];
        const float span = float(cue.until - cue.at), tau = float(position_ - cue.at);
        const float spread = std::min(.68f, .29f * span);
        const float wide = a.width * a.growth, high = a.height * a.growth;
        glUniform1i(program["coloured"], int(a.coloured));
        glUniform4f(program["extent"], wide, high, unit_, std::max(0.f, std::log2(a.pixels / high) - .4f));
        vertices.clear();
        for (const Part &part : a.parts) {
            const float since = tau + .21f * spread - part.when * spread;
            const float e = std::clamp(1 + since / .42f, 0.f, 1.f);
            const float rise = e * e * (.45f + .55f * e);
            const float sink = std::max(1 - opacity(), ramp(0, 2.2f, tau - span));
            const float dry = ramp(-.08f, .02f, since) * (1 - ramp(0, .35f, sink));
            const float depth = (1 - rise) * (1 + .24f * std::max(0.f, -since - .4f)) + 1.55f * sink;
            const float deep = std::min(.50f, depth * .20f);
            const float lift = dry * std::min(6 * unit_, a.size * .12f) * a.growth;
            const float swell = 1 - .08f * (1 - rise) - .035f * std::exp(-7 * std::max(0.f, since));
            const float seen = a.shown * std::lerp(1.f, .42f, ramp(.1f, 2.8f, depth));
            const auto vertexAt = [&](float u, float v) {
                const float along = u * 14;
                const int j = std::min(13, int(along));
                const auto &p = a.points[size_t(j)], &q = a.points[size_t(j + 1)];
                const float y = std::lerp(a.points[7].y, std::lerp(p.y, q.y, along - j), a.bend);
                const float centre = (part.top + part.bottom) / 2;
                return Vertex{a.box.x + u * wide, y + (centre - .5f + (v - centre) * swell) * high - lift, u, v, deep, dry, seen};
            };
            const bool breaks = since > 0 && since < 1.25f && a.size >= 30 * unit_ && a.rows <= 2;
            const float word = (part.right - part.left) * wide;
            const float centre = (part.left + part.right) / 2;
            const Vertex start = vertexAt(centre, (part.top + part.bottom) / 2);
            if (breaks) {
                // A wavelet behind the word, bent by the same slopes as the letters.
                const float age = since / 1.25f, grow = .4f + .45f * since;
                const float alpha = .42f * seen * ramp(0, .16f, age) * (1 - age) * (1 - age);
                const auto ring = [&](float u, float v) {
                    return Vertex{start.x + u * (word + 80 * unit_) * grow,
                                  start.y + a.size * .16f + v * (a.size + 60 * unit_) * grow, u, v, -2, age, alpha};
                };
                vertices.insert(vertices.end(), {ring(-1, -1), ring(-1, 1), ring(1, -1), ring(1, -1), ring(-1, 1), ring(1, 1)});
            }
            float u = part.left;
            while (u < part.right) {
                const float end = std::min(part.right, (std::floor(u * 14 + .001f) + 1) / 14);
                const Vertex a0 = vertexAt(u, part.top), a1 = vertexAt(u, part.bottom);
                const Vertex b0 = vertexAt(end, part.top), b1 = vertexAt(end, part.bottom);
                vertices.insert(vertices.end(), {a0, a1, b0, b0, a1, b1});
                u = end;
            }
            // Small drops leave the water only once. Their age comes from the
            // song clock, so a pause freezes them and a seek leaves none behind.
            if (!breaks || since > .45f)
                continue;
            for (int j = 0; j < std::min(14, int(word / a.size * 3)); ++j) {
                const int id = cue.index % 10000 * 233 + int(part.when * 1000) + j;
                const float speed = 105 + 154 * any(id, 4), off = any(id, 2) - .5f;
                const float t = since * 570 / speed;
                if (t >= 1)
                    continue;
                const float x = start.x + word * off + (40 + 140 * off) * since * unit_;
                const float y = start.y + a.size * .22f - speed * since * (1 - t) * unit_;
                const float r = (1.5f + 2.6f * any(id, 1)) * unit_;
                if (y - r < a.box.y || y + r > a.box.y + a.box.h || x - r < a.box.x || x + r > a.box.x + a.box.w)
                    continue;
                const auto drop = [&](float u, float v) {
                    return Vertex{x + u * r, y + v * r, u, v, -1, 0, seen * .86f * ramp(0, .12f, t) * (1 - ramp(.65f, 1, t))};
                };
                vertices.insert(vertices.end(), {drop(-1, -1), drop(-1, 1), drop(1, -1), drop(1, -1), drop(-1, 1), drop(1, 1)});
            }
        }
        glBufferData(GL_ARRAY_BUFFER, GLsizeiptr(vertices.size() * sizeof(Vertex)), vertices.data(), GL_STREAM_DRAW);
        glDrawArrays(GL_TRIANGLES, 0, GLsizei(vertices.size()));
    }
    glDisable(GL_BLEND);
    glBindVertexArray(0);
    glBindBuffer(GL_ARRAY_BUFFER, 0);
}
