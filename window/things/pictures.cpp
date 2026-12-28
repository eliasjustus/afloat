#include "pictures.h"
#include <QImageReader>
#include <algorithm>
#include <cmath>

namespace {

constexpr int layers[2] = {220, 5}, levels[2] = {6, 8}, sides[2] = {Pictures::small, Pictures::large};

double seen(double v) { return v <= .04045 ? v / 12.92 : std::pow((v + .055) / 1.055, 2.4); }

} // namespace

Pictures::Pictures()
{
    for (int i = 0; i < 3; ++i)
        readers_.emplace_back([this] { work(); });
}

Pictures::~Pictures()
{
    {
        std::lock_guard g(shared_);
        over_ = true;
        todo_.clear();
    }
    more_.notify_all();
    for (std::thread &t : readers_)
        t.join();
}

void Pictures::open()
{
    for (int i : {0, 1}) {
        Shelf &s = shelves_[i];
        glGenTextures(1, &s.texture);
        glBindTexture(GL_TEXTURE_2D_ARRAY, s.texture);
        glTexStorage3D(GL_TEXTURE_2D_ARRAY, levels[i], GL_RGBA8, sides[i], sides[i], layers[i]);
        glTexParameteri(GL_TEXTURE_2D_ARRAY, GL_TEXTURE_MIN_FILTER, GL_LINEAR_MIPMAP_LINEAR);
        glTexParameteri(GL_TEXTURE_2D_ARRAY, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
        glTexParameteri(GL_TEXTURE_2D_ARRAY, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
        glTexParameteri(GL_TEXTURE_2D_ARRAY, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
        s.held.assign(size_t(layers[i]), {});
    }
}

void Pictures::close()
{
    for (Shelf &s : shelves_) {
        glDeleteTextures(1, &s.texture);
        s = {};
    }
    std::lock_guard g(shared_);
    todo_.clear();
    done_.clear();
    all_.clear();
}

Pictures::Lies Pictures::find(const QString &path, bool large)
{
    if (path.isEmpty())
        return {};
    Kept &k = all_[path];
    k.used = now_;
    if (k.layer[large] < 0 && !k.asked[large] && now_ >= k.retry[large]) {
        k.asked[large] = true;
        {
            std::lock_guard g(shared_);
            if (large)
                todo_.push_front({path, large});
            else
                todo_.push_back({path, large});
        }
        more_.notify_one();
    }
    return {k.layer[large], k.layer[large] < 0 ? 0 : now_ - k.since[large]};
}

bool Pictures::failed(const QString &path) const
{
    const auto i = all_.constFind(path);
    return i != all_.constEnd() && (i->retry[0] || i->retry[1]);
}

std::shared_ptr<const world::Cover> Pictures::cover(const QString &path) const
{
    const auto i = all_.constFind(path);
    return i == all_.constEnd() ? nullptr : i->cover;
}

std::array<float, 3> Pictures::colour(const QString &path) const
{
    const auto i = all_.constFind(path);
    return i == all_.constEnd() ? Kept().colour : i->colour;
}

bool Pictures::busy() const
{
    std::lock_guard g(shared_);
    return !todo_.empty() || !done_.empty() || reading_ > 0;
}

void Pictures::take()
{
    ++now_;
    for (int n = 0; n < 6; ++n) {
        Read r;
        {
            std::lock_guard g(shared_);
            if (done_.empty())
                break;
            r = std::move(done_.front());
            done_.pop_front();
        }
        const auto k = all_.find(r.path);
        if (k == all_.end())
            continue;
        const int i = r.large;
        k->asked[i] = false;
        if (r.levels.empty()) {
            k->retry[i] = now_ + 240;
            continue;
        }
        k->retry[i] = 0;
        Shelf &s = shelves_[i];
        size_t layer = 0;
        long oldest = now_;
        for (size_t l = 0; l < s.held.size(); ++l) {
            const long used = s.held[l].isEmpty() ? -1 : all_.constFind(s.held[l])->used;
            if (used < oldest) {
                oldest = used;
                layer = l;
            }
        }
        if (!s.held[layer].isEmpty()) {
            const auto old = all_.find(s.held[layer]);
            old->layer[i] = -1;
            if (r.large)
                old->cover.reset();
            if (old->layer[!i] < 0 && !old->asked[!i])
                all_.erase(old);
        }
        s.held[layer] = r.path;
        const auto now = all_.find(r.path); // erasing may have moved it
        now->layer[i] = int(layer);
        now->since[i] = now_;
        now->colour = r.colour;
        if (r.large)
            now->cover = r.cover;
        glActiveTexture(GL_TEXTURE0);
        glBindTexture(GL_TEXTURE_2D_ARRAY, s.texture);
        for (size_t l = 0; l < r.levels.size(); ++l)
            glTexSubImage3D(GL_TEXTURE_2D_ARRAY, GLint(l), 0, 0, GLint(layer), sides[i] >> l, sides[i] >> l, 1, GL_RGBA, GL_UNSIGNED_BYTE, r.levels[l].data());
    }
    if (now_ % 240 == 0 || all_.size() > 4000) // those that never came
        all_.removeIf([this](const QHash<QString, Kept>::iterator &k) { return k->layer[0] < 0 && k->layer[1] < 0 && !k->asked[0] && !k->asked[1] && k->used < now_ - 1000; });
}

void Pictures::work()
{
    for (;;) {
        Job j;
        {
            std::unique_lock g(shared_);
            more_.wait(g, [&] { return over_ || !todo_.empty(); });
            if (over_)
                return;
            j = std::move(todo_.front());
            todo_.pop_front();
            ++reading_;
        }
        Read r = read(j);
        std::lock_guard g(shared_);
        done_.push_back(std::move(r));
        --reading_;
    }
}

Pictures::Read Pictures::read(const Job &j)
{
    Read r{j.path, j.large, {}, nullptr, {}};
    QImageReader in(j.path);
    in.setAutoTransform(true);
    QImage whole = in.read();
    int side = std::min(whole.width(), whole.height());
    if (side < 4)
        return r;
    const int want = sides[j.large];
    whole = whole.copy((whole.width() - side) / 2, (whole.height() - side) / 2, side, side)
                .convertToFormat(QImage::Format_RGBA8888)
                .scaled(want, want, Qt::IgnoreAspectRatio, Qt::SmoothTransformation)
                .convertToFormat(QImage::Format_RGBA8888);
    if (whole.isNull())
        return r;
    std::vector<uint32_t> px(size_t(want) * want);
    for (int y = 0; y < want; ++y)
        std::copy_n(reinterpret_cast<const uint32_t *>(whole.constScanLine(y)), want, px.begin() + ptrdiff_t(y) * want);
    const auto part = [](uint32_t p, int i) { return double(p >> 8 * i & 255); }; // red first

    // The colour: the mean of what is colourful, light enough to be read.
    double sum[3] = {}, all = 0;
    for (uint32_t p : px) {
        const double top = std::max({part(p, 0), part(p, 1), part(p, 2)}), low = std::min({part(p, 0), part(p, 1), part(p, 2)});
        const double much = (top - low) / 255, k = much * much * top + .001;
        for (int i = 0; i < 3; ++i)
            sum[i] += part(p, i) * k;
        all += k;
    }
    const double top = std::max(std::max({sum[0], sum[1], sum[2]}) / all, 1.);
    for (int i = 0; i < 3; ++i)
        r.colour[size_t(i)] = float(.25 + .75 * sum[i] / all / top);
    for (int n = 0; n < 40 && .2126 * seen(r.colour[0]) + .7152 * seen(r.colour[1]) + .0722 * seen(r.colour[2]) < .55; ++n)
        for (float &v : r.colour)
            v += (1 - v) * .05f;

    if (j.large) {
        constexpr int n = 256;
        auto c = std::make_shared<world::Cover>();
        c->side = n;
        for (auto *v : {&c->r, &c->g, &c->b})
            v->resize(n * n);
        for (int y = 0; y < n; ++y)
            for (int x = 0; x < n; ++x) {
                double t[3] = {};
                int count = 0;
                for (int b = y * want / n; b < (y + 1) * want / n; ++b)
                    for (int a = x * want / n; a < (x + 1) * want / n; ++a, ++count)
                        for (int i = 0; i < 3; ++i)
                            t[i] += part(px[size_t(b) * want + a], i);
                c->r[size_t(y * n + x)] = float(t[0] / 255 / count);
                c->g[size_t(y * n + x)] = float(t[1] / 255 / count);
                c->b[size_t(y * n + x)] = float(t[2] / 255 / count);
            }
        r.cover = std::move(c);
    }

    int at = want;
    for (int l = 0; l < levels[j.large]; ++l) {
        if (l + 1 == levels[j.large]) {
            r.levels.push_back(std::move(px));
            break;
        }
        r.levels.push_back(px);
        const int half = at / 2;
        std::vector<uint32_t> q(size_t(half) * half);
        for (int y = 0; y < half; ++y)
            for (int x = 0; x < half; ++x) {
                const uint32_t *p = &px[size_t(2 * y) * at + 2 * x];
                uint32_t o = 0;
                for (int s = 0; s < 32; s += 8)
                    o |= ((p[0] >> s & 255) + (p[1] >> s & 255) + (p[at] >> s & 255) + (p[at + 1] >> s & 255) + 2) / 4 << s;
                q[size_t(y) * half + x] = o;
            }
        px.swap(q);
        at = half;
    }
    return r;
}
