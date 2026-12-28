#include "draft.h"
#include <QDateTime>
#include <QFile>
#include <QFileInfo>
#include <QSaveFile>
#include <QStringDecoder>
#include <utility>
#ifdef Q_OS_WIN
#include <io.h>
#include <windows.h>
#else
#include <sys/file.h>
#endif

namespace {

// Lock a neighbour, not the file that changes under us. Closing it releases the lock, also if a window dies.
// It stays there empty so that even a full disk needn't prevent clearing an existing draft.
bool lock(QFile &f)
{
    if (!f.open(QIODevice::ReadWrite))
        return false;
#ifdef Q_OS_WIN
    OVERLAPPED at{};
    return LockFileEx(reinterpret_cast<HANDLE>(_get_osfhandle(f.handle())), LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &at);
#else
    return flock(f.handle(), LOCK_EX) == 0;
#endif
}

constexpr int limit = 1 << 16;
} // namespace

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
            one.lock();
            safe_ = well;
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
    const auto is = read();
    if (!is || (!is->exists && !seen_.text.isEmpty())) {
        safe_ = false; // somebody took it away: keep the words here and try again
        return {};
    }
    if (*is == seen_ && before_.isEmpty())
        return {};
    before_.clear();
    seen_ = *is;
    return seen_.text;
}

std::optional<Draft::Mark> Draft::read() const
{
    const QFileInfo info(file_);
    if (info.isSymLink() || (info.exists() && !info.isFile()))
        return {};
    QFile f(file_);
    if (!info.exists())
        return Mark{};
    if (!f.open(QIODevice::ReadOnly))
        return {};
    const auto bytes = f.read(limit + 1);
    QStringDecoder decode(QStringDecoder::Utf8, QStringDecoder::Flag::Stateless);
    const QString text = decode(bytes);
    if (f.error() != QFileDevice::NoError || bytes.size() > limit || decode.hasError())
        return {};
    return Mark{text, f.fileTime(QFileDevice::FileModificationTime).toMSecsSinceEpoch(), true};
}

bool Draft::write(const QString &text)
{
    QFile guard(file_ + ".lock");
    if (!lock(guard))
        return false;
    const auto is = read();
    if (!is)
        return false;
    // Edits can queue up before this window has seen the other one's words. Keep those ahead of every such edit.
    QString before = before_;
    if (*is != seen_ && !is->text.isEmpty() && is->text != text)
        before = is->text;
    const QString all = before.isEmpty() ? text : text.isEmpty() ? before : before + "\n\n" + text;
    if (all.isEmpty()) {
        if (is->exists && !QFile::resize(file_, 0))
            return false;
    } else if (all != is->text || before.isEmpty()) {
        const QByteArray raw = all.toUtf8();
        QSaveFile f(file_);
        if (raw.size() > limit || !f.open(QIODevice::WriteOnly) || !f.setPermissions(QFile::ReadOwner | QFile::WriteOwner)
            || f.write(raw) != raw.size() || !f.commit())
            return false;
    }
    seen_ = {all, QFileInfo(file_).lastModified().toMSecsSinceEpoch(), is->exists || !all.isEmpty()};
    before_ = before;
    return true;
}
