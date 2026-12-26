#pragma once
#include <QString>
#include <optional>

// What an input method composes belongs to the page where it was begun, however and however long ago that one was left, and
// whatever was written or pasted there meanwhile.
class Method {
public:
    void turn() { ++page_; } // what is written from now on belongs to another page
    bool cut() const { return !composed_.isEmpty() && begunOn_ != page_ && !letGo_; } // it is to let go of what it composes
    void letGo(double now); // it was told so
    // What of the settled is to be written; nothing: this is of a page that was left.
    std::optional<QString> says(const QString &settled, const QString &composed, double now);
    void composes(const QString &); // that was written

private:
    QString composed_; // whether it is shown or not
    int page_ = 0, begunOn_ = 0;
    bool letGo_ = false;
    double told_ = -9;
};
