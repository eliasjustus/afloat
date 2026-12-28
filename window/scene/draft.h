#pragma once
#include <QString>
#include <QThreadPool>
#include <mutex>
#include <optional>

// What is written and not sent: one file, for the listener only, that every window reads and writes. Without a file it is
// kept nowhere. Writing is done beside the picture, as a busy disk can take seconds.
class Draft {
public:
    void keepIn(const QString &file) { file_ = file; }
    void keep(const QString &text); // from now on this is it
    bool safe();                    // the last one is there, or on its way
    std::optional<QString> news();  // what another window has written since
    qint64 since() const { return seen_.at; } // when that was, in milliseconds as clocks count
    void written() { beside_.waitForDone(); } // for tests

private:
    struct Mark {
        QString text;
        qint64 at = 0;
        bool exists = false;
        bool operator==(const Mark &) const = default;
    };
    QString file_;
    Mark seen_;
    QString before_; // from another window, kept until the next news()
    std::mutex now_;
    std::optional<QString> next_; // to be written
    bool busy_ = false, safe_ = true;
    QThreadPool beside_; // whoever closes it waits for it

    std::optional<Mark> read() const;
    bool write(const QString &);
};
