#include "names.h"
#include "../scene/ids.h"
#include "window.h"
#include <QAccessible>
#include <QAccessibleObject>
#include <QGuiApplication>
#include <map>

namespace {

struct Root;

struct Item : QAccessibleInterface, QAccessibleActionInterface {
    Root *root;
    Window *in;
    int64_t id;
    Item(Root *r, Window *w, int64_t i) : root(r), in(w), id(i) {}

    const Scene::Spot *spot() const
    {
        for (const Scene::Spot &s : in->scene.spots())
            if (s.id == id && !s.name.isEmpty())
                return &s;
        return nullptr;
    }
    bool isValid() const override { return spot(); }
    QObject *object() const override { return nullptr; }
    QWindow *window() const override { return in; }
    QAccessibleInterface *parent() const override;
    QAccessibleInterface *child(int) const override { return nullptr; }
    QAccessibleInterface *childAt(int, int) const override { return nullptr; }
    int childCount() const override { return 0; }
    int indexOfChild(const QAccessibleInterface *) const override { return -1; }
    QString text(QAccessible::Text t) const override
    {
        const Scene::Spot *s = spot();
        return s && t == QAccessible::Name ? s->name : s && t == QAccessible::Value && s->act == Scene::Act::Name ? in->scene.typed() : QString();
    }
    void setText(QAccessible::Text, const QString &) override {}
    QRect rect() const override
    {
        const Scene::Spot *s = spot();
        return s ? in->lies(s->box) : QRect();
    }
    QAccessible::Role role() const override
    {
        const Scene::Spot *s = spot();
        return s && s->act == Scene::Act::Row ? QAccessible::ListItem : s && s->act == Scene::Act::Name ? QAccessible::EditableText : s && s->act == Scene::Act::None ? QAccessible::StaticText : QAccessible::Button;
    }
    QAccessible::State state() const override
    {
        QAccessible::State q;
        const Scene::Spot *s = spot(), *hand = in->scene.inHand();
        if (!s) {
            q.invalid = true;
            return q;
        }
        q.focusable = true;
        q.focused = hand && hand->id == id;
        if (s->act == Scene::Act::Row) {
            q.selectable = true;
            q.selected = q.focused;
        }
        return q;
    }
    void *interface_cast(QAccessible::InterfaceType t) override { return t == QAccessible::ActionInterface ? static_cast<QAccessibleActionInterface *>(this) : nullptr; }
    QStringList actionNames() const override
    {
        const Scene::Spot *s = spot();
        return s && s->act == Scene::Act::None ? QStringList() : QStringList{pressAction()};
    }
    QStringList keyBindingsForAction(const QString &) const override { return {}; }
    void doAction(const QString &what) override
    {
        if (const Scene::Spot *s = spot(); s && what == pressAction()) {
            const Scene::Spot copy = *s;
            in->act(copy);
        }
    }
};

struct Root : QAccessibleObject {
    Window *in;
    mutable std::map<int64_t, QAccessible::Id> items;
    explicit Root(Window *w) : QAccessibleObject(w), in(w) {}
    ~Root() override { forget(); }

    void forget() const
    {
        for (const auto &[id, item] : items)
            QAccessible::deleteAccessibleInterface(item);
        items.clear();
    }
    QAccessibleInterface *item(int64_t id) const
    {
        auto i = items.find(id);
        if (i == items.end()) {
            if (items.size() > 3000)
                forget();
            i = items.emplace(id, QAccessible::registerAccessibleInterface(new Item(const_cast<Root *>(this), in, id))).first;
        }
        return QAccessible::accessibleInterface(i->second);
    }
    std::vector<int64_t> all() const // the rows last, from above
    {
        std::vector<std::pair<std::pair<int, int>, int64_t>> v;
        for (const Scene::Spot &s : in->scene.spots())
            if (!s.name.isEmpty())
                v.push_back({isRow(s.id) ? std::pair{1 + s.n, int(s.id % 8)} : std::pair{0, s.id >= noteMoreId && s.id < noteMoreId + 10 ? 2 * int(whoId + s.n) - 1 : 2 * int(s.id)}, s.id});
        std::sort(v.begin(), v.end());
        std::vector<int64_t> ids;
        for (const auto &[order, id] : v)
            ids.push_back(id);
        return ids;
    }
    QAccessibleInterface *parent() const override { return QAccessible::queryAccessibleInterface(qApp); }
    int childCount() const override { return int(all().size()); }
    QAccessibleInterface *child(int n) const override
    {
        const auto ids = all();
        return n >= 0 && size_t(n) < ids.size() ? item(ids[size_t(n)]) : nullptr;
    }
    int indexOfChild(const QAccessibleInterface *c) const override
    {
        const auto ids = all();
        const auto i = std::find_if(ids.begin(), ids.end(), [&](int64_t id) { return item(id) == c; });
        return i == ids.end() ? -1 : int(i - ids.begin());
    }
    QAccessibleInterface *childAt(int x, int y) const override
    {
        for (int64_t id : all())
            if (QAccessibleInterface *q = item(id); q->rect().contains(x, y))
                return q;
        return nullptr;
    }
    QString text(QAccessible::Text t) const override { return t == QAccessible::Name ? in->scene.name() : QString(); }
    QRect rect() const override { return {in->mapToGlobal(QPoint(0, 0)), in->size()}; }
    QAccessible::Role role() const override { return QAccessible::Window; }
    QAccessible::State state() const override
    {
        QAccessible::State s;
        s.active = in->isActive();
        s.focusable = true;
        return s;
    }
};

QAccessibleInterface *Item::parent() const { return root; }

} // namespace

void giveNames()
{
    QAccessible::installFactory([](const QString &, QObject *o) -> QAccessibleInterface * {
        auto *w = qobject_cast<Window *>(o);
        return w ? new Root(w) : nullptr;
    });
}

void speaks(Window &w, const QString &what)
{
#if QT_VERSION >= QT_VERSION_CHECK(6, 8, 0)
    if (QAccessible::isActive()) {
        QAccessibleAnnouncementEvent e(&w, what);
        QAccessible::updateAccessibility(&e);
    }
#endif
}

void focused(Window &w, int64_t id)
{
    if (auto *root = static_cast<Root *>(QAccessible::queryAccessibleInterface(&w))) {
        QAccessibleEvent e(root->item(id), QAccessible::Focus);
        QAccessible::updateAccessibility(&e);
    }
}
