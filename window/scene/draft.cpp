#include "draft.h"
#include <QDateTime>
#include <QFile>
#include <QFileInfo>
#include <filesystem>
#include <utility>

void Draft::keep(const QString &text)
{
    if (file_.isEmpty())
        return;
    const std::lock_guard one(now_);
    next_ = text;
    if (std::exchange(busy_, true))
        return;
    beside_.start([this] {
        std::unique_lock one(now_);
        while (next_) {
            const QString text = *std::exchange(next_, {});
            one.unlock();
            const bool well = write(text);
            const Mark is = mark();
            one.lock();
            safe_ = well;
            seen_ = is;
        }
        busy_ = false;
    });
}

bool Draft::safe()
{
    const std::lock_guard one(now_);
    return safe_;
}

std::optional<QString> Draft::news()
{
    const std::lock_guard one(now_);
    if (file_.isEmpty() || busy_)
        return {};
    const Mark is = mark();
    if (is == seen_)
        return {};
    QFile f(file_);
    if (is.size < 0 || !f.open(QIODevice::ReadOnly)) { // a window leaves an empty one: somebody else took it away
        safe_ = seen_.size <= 0;
        return {};
    }
    seen_ = is;
    return QString::fromUtf8(f.read(1 << 16));
}

Draft::Mark Draft::mark() const
{
    const QFileInfo f(file_);
    return f.exists() ? Mark{f.lastModified().toMSecsSinceEpoch(), f.size()} : Mark{};
}

// Another file takes its place, so that it is never half there. An empty one needs no room, also on a full disk.
bool Draft::write(const QString &text) const
{
    if (text.isEmpty() && !QFile::exists(file_))
        return true;
    const QByteArray raw = text.toUtf8();
    QFile f(raw.isEmpty() ? file_ : file_ + ".new");
    if (!f.open(QIODevice::WriteOnly | QIODevice::Truncate))
        return false;
    f.setPermissions(QFile::ReadOwner | QFile::WriteOwner);
    if (raw.isEmpty())
        return true;
    std::error_code wrong;
    bool well = f.write(raw) == raw.size() && f.flush();
    f.close();
    if (well)
        std::filesystem::rename(std::filesystem::path(f.fileName().toStdU16String()), std::filesystem::path(file_.toStdU16String()), wrong);
    if (well = well && !wrong; !well)
        f.remove();
    return well;
}
