#include "heard.h"
#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <filesystem>
#include <fstream>

namespace fs = std::filesystem;

namespace {

constexpr char mark[] = "afloat heard 1\n";
constexpr size_t head = sizeof mark - 1, whole = head + Heard::moments * 3;
constexpr float top = 1.25f; // of what is kept

fs::path place(const std::string &folder, const std::string &song)
{
    uint64_t h = 14695981039346656037ull;
    for (const unsigned char c : song)
        h = (h ^ c) * 1099511628211ull;
    char name[24];
    std::snprintf(name, sizeof name, "%016llx", static_cast<unsigned long long>(h));
    return fs::path(folder) / name;
}

} // namespace

void Heard::turn(const std::string &song)
{
    if (song == song_)
        return;
    save();
    song_ = song;
    all_ = {};
    last_ = -9;
    fresh = true;
    load();
}

void Heard::hear(const std::string &song, double at, float low, float middle, float high)
{
    if (song_.empty() || song != song_)
        return;
    const int i = std::clamp(int(at * moments), 0, moments - 1), from = i > last_ && i - last_ < 6 ? last_ + 1 : i;
    const float v = std::max({low, .9f * middle, .8f * high});
    if (!(v >= 0)) // no number
        return;
    for (int k = from; k <= i; ++k) {
        Moment &m = all_[size_t(k)];
        if (i != last_)
            m = {}; // heard again: anew
        m.loud += v;
        m.high += high;
        ++m.times;
    }
    fresh = fresh || i != last_;
    last_ = i;
    new_ = true;
}

std::vector<float> Heard::told() const
{
    std::vector<float> v(moments * 4, 0), at(moments, 0), there(moments, 0);
    float loudest = .15f;
    for (size_t i = 0; i < moments; ++i)
        if (const Moment &m = all_[i]; m.times > 0) {
            at[i] = m.loud / m.times;
            there[i] = 1;
            loudest = std::max(loudest, at[i]);
        }
    for (int pass = 0; pass < 2; ++pass) { // a moment is as wide as one can see
        const std::vector<float> was = at;
        for (int i = 0; i < moments; ++i) {
            float all = 0, much = 0;
            for (int k = std::max(0, i - 2); k <= std::min(moments - 1, i + 2); ++k)
                all += was[size_t(k)] * there[size_t(k)], much += there[size_t(k)];
            at[size_t(i)] = there[size_t(i)] > 0 ? all / much : 0;
        }
    }
    double sum = 0, n = 0;
    constexpr int round = 26;
    for (int i = -round; i < moments; ++i) {
        if (i + round < moments) { sum += at[size_t(i + round)]; n += there[size_t(i + round)]; }
        if (i - round - 1 >= 0) { sum -= at[size_t(i - round - 1)]; n -= there[size_t(i - round - 1)]; }
        if (i < 0)
            continue;
        const float mean = n > .5 ? float(sum / n) : 0;
        float near = 0; // what is known begins softly
        for (int k = -9; k <= 9; ++k)
            near += there[size_t(std::clamp(i + k, 0, moments - 1))] / 19;
        float *q = &v[size_t(i) * 4];
        q[0] = (there[size_t(i)] > 0 ? at[size_t(i)] : mean) / loudest;
        q[2] = mean / loudest;
        q[3] = near * near * (3 - 2 * near);
    }
    return v;
}

// A lost or broken file only means that the song is new again.
void Heard::save()
{
    if (!new_ || folder_.empty() || song_.empty())
        return;
    new_ = false;
    std::string out = mark;
    for (const Moment &m : all_)
        for (const float x : {m.times > 0 ? m.loud / m.times / top : 0, m.times > 0 ? m.high / m.times / top : 0, m.times > 0 ? 1.f : 0.f})
            out += char(uint8_t(std::clamp(x, 0.f, 1.f) * 255 + .5f));
    std::error_code e;
    fs::create_directories(folder_, e);
    if (!fs::is_directory(folder_, e))
        return;
    fs::permissions(folder_, fs::perms::owner_all, e);
    const fs::path to = place(folder_, song_), first = to.string() + ".new";
    fs::remove(first, e); // or a link there would be written through
    {
        std::ofstream f(first, std::ios::binary);
        if (!f.write(out.data(), std::streamsize(out.size())).flush())
            return void(fs::remove(first, e));
    }
    fs::permissions(first, fs::perms::owner_read | fs::perms::owner_write, e);
    fs::rename(first, to, e);
    forget();
}

void Heard::load()
{
    if (folder_.empty() || song_.empty())
        return;
    if (std::error_code e; !fs::is_regular_file(place(folder_, song_), e))
        return;
    std::string in(whole + 1, 0);
    std::ifstream f(place(folder_, song_), std::ios::binary);
    f.read(in.data(), std::streamsize(in.size()));
    if (size_t(f.gcount()) != whole || in.compare(0, head, mark) != 0)
        return;
    for (size_t i = 0; i < moments; ++i) {
        const auto at = [&](size_t k) { return float(uint8_t(in[head + i * 3 + k])) / 255; };
        if (at(2) > .5f)
            all_[i] = {at(0) * top, at(1) * top, 1};
    }
}

// Those not heard for the longest time go first.
void Heard::forget()
{
    std::error_code e;
    std::vector<std::pair<fs::file_time_type, fs::path>> v;
    for (fs::directory_iterator i(folder_, e), end; !e && i != end; i.increment(e))
        if (std::error_code none; i->path().filename().string().size() == 16 && i->is_regular_file(none))
            v.emplace_back(i->last_write_time(none), i->path());
    if (v.size() <= most)
        return;
    std::sort(v.begin(), v.end());
    v.resize(v.size() - most);
    for (const auto &[when, file] : v)
        fs::remove(file, e);
}
