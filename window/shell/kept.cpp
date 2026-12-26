#include "kept.h"
#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSaveFile>
#include <algorithm>

Kept Kept::read(const QString &path)
{
    Kept k;
    QFile f(path);
    if (!f.open(QIODevice::ReadOnly))
        return k;
    const QJsonObject o = QJsonDocument::fromJson(f.read(1 << 16)).object();
    k.w = std::clamp(o["width"].toInt(k.w), 480, 16000);
    k.h = std::clamp(o["height"].toInt(k.h), 300, 16000);
    k.bends = o["bends"].toBool(k.bends);
    k.calm = float(std::clamp(o["calm"].toDouble(k.calm), 0., 1.));
    k.hand = std::clamp(o["hand"].toInt(k.hand), 0, 2);
    k.still = o["still"].toBool(k.still);
    k.light = o["light"].toBool(k.light);
    return k;
}

bool Kept::write(const QString &path) const
{
    QSaveFile f(path);
    if (!f.open(QIODevice::WriteOnly))
        return false;
    f.setPermissions(QFile::ReadOwner | QFile::WriteOwner);
    f.write(QJsonDocument(QJsonObject{{"width", w}, {"height", h}, {"bends", bends}, {"calm", double(calm)}, {"hand", hand}, {"still", still}, {"light", light}}).toJson());
    return f.commit();
}
