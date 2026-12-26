#include "method.h"

void Method::letGo(double now)
{
    if (letGo_ = !composed_.isEmpty(); letGo_)
        told_ = now;
}

std::optional<QString> Method::says(const QString &settled, const QString &composed, double now)
{
    if (cut()) {
        composed_ = composed;
        return {};
    }
    const bool soon = now < told_ + 2;
    if (begunOn_ == page_ || (!soon && composed_.isEmpty()))
        return settled;
    if (settled.isEmpty() && composed.isEmpty())
        return {};
    // It was told to let go. What it settles then may come late, in parts, and be written otherwise than it was shown.
    const bool late = soon || settled == composed_;
    composed_.clear();
    if (!late)
        return settled;
    if (composed.isEmpty())
        return {};
    return QString();
}

void Method::composes(const QString &text)
{
    composed_ = text;
    begunOn_ = page_;
    letGo_ = false;
}
